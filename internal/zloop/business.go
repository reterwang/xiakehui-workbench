// Package zloop provides the client for the delegated Zloop adapter.
package zloop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	businessesTool     = "zloop_chat_businesses"
	remoteChatTool     = "zloop_chat_remote"
	businessStatusTool = "zloop_chat_task_status"
	businessCallPrefix = "zloop-selected-business:"
	businessRunTimeout = 15*time.Minute + 15*time.Second
)

var businessIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

// BusinessDomain is a queryable business visible through the caller's Zloop binding.
type BusinessDomain struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ValidBusinessID checks the syntax of a CLI business identifier, not its authorization.
func ValidBusinessID(id string) bool { return businessIDPattern.MatchString(id) }

// BusinessTimelineCall is the display-only tool call for an explicit domain query.
func BusinessTimelineCall(messageID, businessID string) types.ToolCall {
	return types.ToolCall{
		ID:   types.PipelineToolCallIDPrefix + "zloop-business-" + messageID,
		Name: "zloop",
		Args: map[string]any{"business_id": businessID},
	}
}

// ListBusinessDomains reads the caller's current queryable business domains.
func (client *Client) ListBusinessDomains(ctx context.Context, actor Actor) ([]BusinessDomain, error) {
	session, err := client.OpenToolSession(ctx, actor)
	if err != nil {
		return nil, err
	}
	return session.businessDomains(ctx, "zloop-business-directory")
}

func (session *ToolSession) businessDomains(ctx context.Context, sessionID string) ([]BusinessDomain, error) {
	args := json.RawMessage(`{"flags":{"format":"json"}}`)
	data, err := session.Call(ctx, sessionID, rand.Text(), businessesTool, args)
	if err != nil {
		return nil, err
	}
	var result struct {
		Businesses []struct {
			ID       string `json:"businessId"`
			Name     string `json:"name"`
			Code     string `json:"business_code"`
			AskMode  string `json:"ask_mode"`
			HasSkill bool   `json:"has_skill"`
		} `json:"businesses"`
	}
	if json.Unmarshal(data, &result) != nil || result.Businesses == nil {
		return nil, &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	domains := make([]BusinessDomain, 0, len(result.Businesses))
	seen := make(map[string]bool, len(result.Businesses))
	for _, row := range result.Businesses {
		if !row.HasSkill || row.Code == "d_zai" || row.Code == "d_kaoqin" ||
			(row.AskMode != "data_analysis" && row.AskMode != "knowledge_qa") {
			continue
		}
		name := strings.TrimSpace(row.Name)
		if !ValidBusinessID(row.ID) || name == "" || seen[row.ID] {
			return nil, &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
		}
		seen[row.ID] = true
		domains = append(domains, BusinessDomain{ID: row.ID, Name: name})
	}
	return domains, nil
}

// QueryBusiness authorizes and sends one remote turn to the selected domain without fallback.
func (client *Client) QueryBusiness(
	ctx context.Context, actor Actor, sessionID, businessID, question string,
) (string, error) {
	if sessionID == "" || !ValidBusinessID(businessID) || strings.TrimSpace(question) == "" {
		return "", &Failure{Code: "INVALID_ARGUMENTS"}
	}
	session, err := client.OpenToolSession(ctx, actor)
	if err != nil {
		return "", err
	}
	domains, err := session.businessDomains(ctx, sessionID)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(domains, func(domain BusinessDomain) bool { return domain.ID == businessID }) {
		return "", &Failure{Code: "BUSINESS_FORBIDDEN"}
	}

	arguments, err := json.Marshal(map[string]map[string]string{
		"flags": {"business-id": businessID, "message": question, "format": "jsonl"},
	})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, businessRunTimeout)
	defer cancel()
	callID := businessCallPrefix + rand.Text()
	data, err := session.Call(ctx, sessionID, callID, remoteChatTool, arguments)
	if err != nil {
		return "", err
	}
	return session.waitForBusinessAnswer(ctx, sessionID, callID, data)
}

type businessTask struct {
	Kind      string `json:"kind"`
	ID        string `json:"task_id"`
	Status    string `json:"status"`
	Answer    string `json:"final_answer"`
	ErrorCode string `json:"error_code"`
}

func (session *ToolSession) waitForBusinessAnswer(
	ctx context.Context, sessionID, callID string, data json.RawMessage,
) (string, error) {
	var task businessTask
	if json.Unmarshal(data, &task) != nil || task.ID == "" || task.Kind != "zloop_remote_task" {
		return "", &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	id := task.ID
	for {
		switch task.Status {
		case "completed":
			if strings.TrimSpace(task.Answer) == "" {
				return "", &Failure{Code: "REMOTE_EMPTY"}
			}
			return task.Answer, nil
		case "waiting_input":
			return "", &Failure{Code: "REMOTE_NEEDS_INPUT"}
		case "failed", "interrupted", "cancelled":
			return "", &Failure{Code: errorCode(adapterError{Code: task.ErrorCode})}
		case "running":
		default:
			return "", &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", &Failure{Code: "UPSTREAM_TIMEOUT"}
		case <-timer.C:
		}
		args, _ := json.Marshal(map[string]string{"task_id": id})
		data, err := session.Call(ctx, sessionID, callID, businessStatusTool, args)
		if err != nil {
			return "", err
		}
		task = businessTask{}
		if json.Unmarshal(data, &task) != nil || task.ID != id || task.Kind != "zloop_remote_task" {
			return "", &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
		}
	}
}
