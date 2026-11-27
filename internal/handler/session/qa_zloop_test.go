package session

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestQARequestZloopDiscoveryAndResume(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		input   string
		resume  bool
		allowed bool
		want    bool
	}{
		{name: "business_without_keyword", input: "查一下我的 OA 待办", want: true},
		{name: "followup", input: "再查一次", want: true},
		{name: "explicit_refusal", input: "不要用 Zloop，只查知识库"},
		{name: "resume_keeps_permission", resume: true, allowed: true, want: true},
		{name: "resume_keeps_refusal", input: "查一下我的 OA 待办", resume: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			rc := &qaRequestContext{
				ctx: context.Background(), session: &types.Session{ID: "session"},
				assistantMessage: &types.Message{ID: "answer"},
				userInput:        scenario.input, zloopRequested: scenario.allowed,
			}
			if scenario.resume {
				rc.resume = &types.AgentResume{}
			}
			require.Equal(t, scenario.want, rc.buildQARequest().ZloopRequested)
		})
	}
}
