package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/stretchr/testify/require"
)

func TestFeishuUserExportUsesNativeMarkdownAndDoesNotReadDeniedDocs(t *testing.T) {
	for _, testCase := range []struct {
		name             string
		allowed          bool
		withMedia        bool
		attachmentDenied bool
		nativeTargets    bool
	}{
		{name: "no media", allowed: true},
		{name: "with media", allowed: true, withMedia: true},
		{name: "native token and HTML image", allowed: true, withMedia: true, nativeTargets: true},
		{name: "attachment denied", allowed: true, withMedia: true, attachmentDenied: true},
		{name: "export denied"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			markdown := "# Feishu Markdown\n\nExported document.\n"
			if testCase.withMedia {
				markdown += "![Diagram](https://feishu.cn/file/image-1)\n" +
					"[附件.pdf](https://feishu.cn/file/asset-1)\n<whiteboard token=\"board-1\"></whiteboard>\n"
				if testCase.nativeTargets {
					markdown = strings.ReplaceAll(markdown, "https://feishu.cn/file/image-1", "image-1")
					markdown += `<img caption="Diagram" src="image-1"/>`
				}
			}
			image := []byte("\x89PNG\r\n\x1a\nexample")
			mux := http.NewServeMux()
			permissionPath := "GET /open-apis/drive/v1/permissions/doc-1/members/auth"
			mux.HandleFunc(permissionPath, func(w http.ResponseWriter, request *http.Request) {
				if request.URL.Query().Get("action") != "export" || request.URL.Query().Get("type") != "docx" {
					t.Error("incorrect export permission check")
				}
				_, _ = fmt.Fprintf(w, `{"data":{"auth_result":%t}}`, testCase.allowed)
			})
			markdownPath := "POST /open-apis/docs_ai/v1/documents/doc-1/fetch"
			mux.HandleFunc(markdownPath, func(w http.ResponseWriter, request *http.Request) {
				var payload map[string]string
				err := json.NewDecoder(request.Body).Decode(&payload)
				if err != nil || payload["format"] != "markdown" {
					t.Errorf("incorrect export request: %v (%v)", payload, err)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{"document": map[string]string{"content": markdown}},
				})
			})
			blocksPath := "GET /open-apis/docx/v1/documents/doc-1/blocks"
			mux.HandleFunc(blocksPath, func(w http.ResponseWriter, _ *http.Request) {
				if testCase.withMedia {
					_, _ = fmt.Fprint(w, `{"data":{"items":[
						{"file":{"token":"asset-1","name":"附件.pdf"}},
						{"image":{"token":"image-1"}},
						{"image":{"token":"image-1"}},
						{"board":{"token":"board-1"}}
					]}}`)
					return
				}
				_, _ = fmt.Fprint(w, `{"data":{"items":[]}}`)
			})
			assetPath := "GET /open-apis/drive/v1/medias/asset-1/download"
			mux.HandleFunc(assetPath, func(w http.ResponseWriter, _ *http.Request) {
				if testCase.attachmentDenied {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				_, _ = fmt.Fprint(w, "source attachment bytes")
			})
			imagePath := "GET /open-apis/drive/v1/medias/image-1/download"
			mux.HandleFunc(imagePath, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(image)
			})
			boardPath := "GET /open-apis/board/v1/whiteboards/board-1/download_as_image"
			mux.HandleFunc(boardPath, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(image)
			})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				if request.Header.Get("Authorization") != "Bearer personal-token" {
					t.Error("request did not use the configured user token")
				}
				_, pattern := mux.Handler(request)
				if pattern == "" || (!testCase.allowed && !strings.Contains(request.URL.Path, "/members/auth")) {
					t.Errorf("unexpected call to %s", request.URL.Path)
				}
				mux.ServeHTTP(w, request)
			}))
			defer server.Close()
			client := NewUserClient(func(context.Context, string) (string, time.Time, error) {
				return "personal-token", time.Now().Add(time.Hour), nil
			})
			client.baseURL = server.URL
			input := DocxFetchInput{DocToken: "wiki-1", ObjToken: "doc-1", Title: "document"}
			items, err := ExportDocxWithAttachments(context.Background(), client, input)
			if !testCase.allowed {
				require.ErrorIs(t, err, errUserExportPermission)
				require.Empty(t, items)
				return
			}
			if testCase.attachmentDenied {
				require.ErrorContains(t, err, "status=403")
				require.Empty(t, items)
				return
			}
			require.NoError(t, err)
			if testCase.withMedia {
				require.Len(t, items, 4)
				require.Equal(t, "document/图片和附件/附件.pdf", items[0].FileName)
				require.Equal(t, "source attachment bytes", string(items[0].Content))
				require.Equal(t, "document/图片和附件/image-1.png", items[1].FileName)
				require.Equal(t, image, items[1].Content)
				require.Equal(t, "document/图片和附件/board-1.png", items[2].FileName)
				require.Equal(t, "document/document.md", items[3].FileName)
				require.Contains(t, items[3].Metadata["attachment_ids"], items[0].ExternalID)
				require.Contains(t, string(items[3].Content), "![Diagram](data:image/png;base64,")
				require.Contains(t, string(items[3].Content), "![画板](data:image/png;base64,")
				if testCase.nativeTargets {
					require.Contains(t, string(items[3].Content), `src="data:image/png;base64,`)
				}
				require.False(t, items[3].ReplacesSubtree)
			} else {
				require.Len(t, items, 1)
				require.Equal(t, "document.md", items[0].FileName)
				require.Equal(t, markdown, string(items[0].Content))
			}
		})
	}
}

func TestFeishuUserTokenRejectionRefreshesOnce(t *testing.T) {
	for _, renewed := range []bool{true, false} {
		t.Run(fmt.Sprint(renewed), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				if renewed && request.Header.Get("Authorization") == "Bearer renewed" {
					_, _ = fmt.Fprint(w, `{}`)
					return
				}
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = fmt.Fprint(w, `{"code":99991677}`)
			}))
			defer server.Close()
			var refreshes int
			client := NewUserClient(func(_ context.Context, refused string) (string, time.Time, error) {
				if refused == "" {
					return "initial", time.Now().Add(time.Hour), nil
				}
				refreshes++
				require.Equal(t, "initial", refused)
				return "renewed", time.Now().Add(time.Hour), nil
			})
			client.baseURL = server.URL
			err := client.DoRequest(context.Background(), http.MethodGet, "/wiki", nil, &ApiResponse{})
			if renewed {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, datasource.ErrFeishuUserReauthorization)
			}
			require.Equal(t, 1, refreshes)
		})
	}
}
