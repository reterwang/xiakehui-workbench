package zloop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	businessesTool     = "zloop_chat_businesses"
	remoteChatTool     = "zloop_chat_remote"
	businessCallPrefix = "zloop-selected-business:"
	businessRunTimeout = 10*time.Minute + 15*time.Second
)

var businessIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

// BusinessDomain is a queryable business visible through the caller's Zloop binding.
type BusinessDomain struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ValidBusinessID checks the syntax of a CLI business identifier, not its authorization.
func ValidBusinessID(id string) bool { return businessIDPattern.MatchString(id) }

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
	remoteClient := *session.client
	remoteHTTP := *remoteClient.http
	remoteHTTP.Timeout = businessRunTimeout
	remoteClient.http = &remoteHTTP
	session.client = &remoteClient
	data, err := session.Call(ctx, sessionID, businessCallPrefix+rand.Text(), remoteChatTool, arguments)
	if err != nil {
		return "", err
	}
	var result struct {
		Answer string `json:"answer"`
	}
	if json.Unmarshal(data, &result) != nil {
		return "", &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	if strings.TrimSpace(result.Answer) == "" {
		return "", &Failure{Code: "REMOTE_EMPTY"}
	}
	return result.Answer, nil
}
