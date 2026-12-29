package openaicompletions

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/stretchr/testify/require"
)

func TestImageRejectionDoesNotRetryRequiredImages(t *testing.T) {
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	const image = "data:image/png;base64,aW1hZ2U="
	messages := []api.Message{{Role: "user", Content: "What is shown?", Images: []string{image}}}
	for _, mode := range []string{"chat", "stream"} {
		t.Run(mode, func(t *testing.T) {
			for _, strict := range []bool{false, true} {
				name, requestCount := "legacy", 2
				if strict {
					name, requestCount = "required", 1
				}
				t.Run(name, func(t *testing.T) {
					bodies := make(chan string, requestCount+1)
					server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
						body, _ := io.ReadAll(request.Body)
						bodies <- string(body)
						http.Error(writer, "image input is not supported", http.StatusBadRequest)
					}))
					defer server.Close()
					client := New(Config{Endpoint: api.Endpoint{BaseURL: server.URL, Model: "reject-images"}, Settings: api.DefaultOpenAICompletions()})
					ctx := t.Context()
					if strict {
						ctx = api.WithRequiredImageInput(ctx)
					}
					var err error
					if mode == "chat" {
						_, err = client.Chat(ctx, messages, nil)
					} else {
						_, err = client.ChatStream(ctx, messages, nil)
					}
					require.Error(t, err)
					require.Len(t, bodies, requestCount)
					require.Contains(t, <-bodies, image)
					if !strict {
						require.NotContains(t, <-bodies, "image_url")
					}
				})
			}
		})
	}
}
