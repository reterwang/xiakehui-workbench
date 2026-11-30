package zloop

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestZloopBusinessUsesPersonalCatalogBeforeTheFirstRemoteCall(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	actor := Actor{UserID: "person", WorkspaceID: 123}
	const question = "  自由市场本周量是多少？\n请按天返回。"
	const expectedAnswer = "| 商品 | 数量 |\n| ---- | ---: |\n| 样例 | 6 |"
	type invocation struct {
		Name      string `json:"name"`
		Arguments struct {
			Flags  map[string]string `json:"flags"`
			TaskID string            `json:"task_id"`
		} `json:"arguments"`
	}
	type receipt struct {
		call invocation
		SID  string
	}
	var calls []receipt
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, readErr := io.ReadAll(request.Body)
		if !assert.NoError(t, readErr) {
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		claims := jwt.MapClaims{}
		signed := strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer ")
		token, parseErr := jwt.ParseWithClaims(signed, claims,
			func(*jwt.Token) (any, error) { return &key.PublicKey, nil }, jwt.WithValidMethods([]string{"RS256"}))
		if !assert.NoError(t, parseErr) || !assert.True(t, token.Valid) {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		digest := sha256.Sum256(body)
		assert.Equal(t, actor.UserID, claims["sub"])
		assert.Equal(t, "123", claims["workspace_id"])
		assert.Equal(t, hex.EncodeToString(digest[:]), claims["body_sha256"])
		if request.URL.Path == "/v1/me" {
			_, _ = io.WriteString(writer, `{"data":{"authorization":{`+
				`"status":"active","binding_id":"own","revision":2},"workspace":{"enabled":true}}}`)
			return
		}
		message := struct {
			ID     int        `json:"id"`
			Method string     `json:"method"`
			Params invocation `json:"params"`
		}{}
		if !assert.NoError(t, json.Unmarshal(body, &message)) {
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		var result any
		switch message.Method {
		case "initialize":
			result = map[string]string{"protocolVersion": protocolVersion}
		case "notifications/initialized":
			writer.WriteHeader(http.StatusAccepted)
			return
		case "tools/list":
			result = map[string]any{"tools": []Tool{
				{Name: businessesTool}, {Name: remoteChatTool}, {Name: businessStatusTool},
			}}
		case "tools/call":
			name := message.Params.Name
			assert.Equal(t, name, claims["tool"])
			assert.Equal(t, "own", claims["binding_id"])
			assert.Equal(t, float64(2), claims["binding_revision"])
			sessionID, _ := claims["session_id"].(string)
			calls = append(calls, receipt{call: message.Params, SID: sessionID})
			var payload any
			if name == businessesTool {
				payload = json.RawMessage(`{"businesses":[
					{"businessId":"7","name":"Analytics","ask_mode":"data_analysis","has_skill":true},
					{"businessId":"163","name":"Free Market","ask_mode":"knowledge_qa","has_skill":true},
					{"businessId":"40","name":"Missing Skill","ask_mode":"data_analysis","has_skill":false},
					{"businessId":"41","name":"Attendance","ask_mode":"data_analysis",
					 "business_code":"d_kaoqin","has_skill":true},
					{"businessId":"42","name":"ZAI","ask_mode":"knowledge_qa",
					 "business_code":"d_zai","has_skill":true},
					{"businessId":"43","name":"Default","ask_mode":"default","has_skill":true}
				]}`)
			} else if name == remoteChatTool {
				assert.True(t, strings.HasPrefix(claims["tool_call_id"].(string), businessCallPrefix))
				payload = map[string]string{"kind": "zloop_remote_task", "task_id": "job", "status": "running"}
			} else {
				assert.Equal(t, businessStatusTool, name)
				assert.Equal(t, "job", message.Params.Arguments.TaskID)
				payload = map[string]string{
					"kind":         "zloop_remote_task",
					"task_id":      "job",
					"status":       "completed",
					"final_answer": expectedAnswer,
				}
			}
			result = map[string]any{"structuredContent": map[string]any{"tool": name, "data": payload}}
		default:
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"jsonrpc": "2.0", "id": message.ID, "result": result})
	}))
	t.Cleanup(server.Close)
	client := &Client{baseURL: server.URL, keyID: "fixture", key: key, pilot: actor, http: server.Client()}
	_, err = client.ListBusinessDomains(t.Context(), Actor{UserID: "other", WorkspaceID: actor.WorkspaceID})
	require.EqualError(t, err, "FORBIDDEN")
	require.Empty(t, calls)
	domains, err := client.ListBusinessDomains(t.Context(), actor)
	require.NoError(t, err)
	require.Equal(t, []BusinessDomain{{ID: "7", Name: "Analytics"}, {ID: "163", Name: "Free Market"}}, domains)
	for _, forbidden := range []string{"999", "40", "41", "42", "43"} {
		_, err = client.QueryBusiness(t.Context(), actor, "chat", forbidden, question)
		require.EqualError(t, err, "BUSINESS_FORBIDDEN")
		require.Equal(t, businessesTool, calls[len(calls)-1].call.Name)
	}
	before := len(calls)
	for range 2 {
		answer, err := client.QueryBusiness(t.Context(), actor, "chat", "163", question)
		require.NoError(t, err)
		require.Equal(t, expectedAnswer, answer)
	}
	require.Len(t, calls[before:], 6)
	for index, receipt := range calls[before:] {
		require.Equal(t, "chat", receipt.SID)
		switch index % 3 {
		case 0:
			require.Equal(t, businessesTool, receipt.call.Name)
			require.Equal(t, map[string]string{"format": "json"}, receipt.call.Arguments.Flags)
		case 1:
			require.Equal(t, remoteChatTool, receipt.call.Name)
			flags := map[string]string{"business-id": "163", "message": question, "format": "jsonl"}
			require.Equal(t, flags, receipt.call.Arguments.Flags)
		case 2:
			require.Equal(t, businessStatusTool, receipt.call.Name)
		}
	}
}
