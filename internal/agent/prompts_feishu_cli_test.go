package agent

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSystemPromptAddsFeishuCLIGuidanceOnlyWithRegisteredTools(t *testing.T) {
	const role = "Preserve the existing Wiki role."
	for _, scenario := range []struct {
		name  string
		tools []string
		want  bool
	}{
		{name: "disabled"},
		{name: "shell_only", tools: []string{"shell_exec", "read_file"}},
		{name: "discovery_only", tools: []string{"discover_feishu_cli"}},
		{name: "execution_only", tools: []string{"call_feishu_cli"}},
		{name: "enabled", tools: []string{"discover_feishu_cli", "call_feishu_cli"}, want: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			prompt := BuildSystemPromptWithOptions(nil, false, &BuildSystemPromptOptions{SelectedTools: scenario.tools}, role)
			require.Contains(t, prompt, role)
			if !scenario.want {
				require.NotContains(t, prompt, "Feishu CLI is enabled")
				return
			}
			require.Contains(t, prompt, "Feishu CLI is enabled: prefer the Feishu tools")
			require.Contains(t, prompt, "discover_feishu_cli, then execute the command with call_feishu_cli")
			require.Contains(t, prompt, "A login page or command help is not document content")
		})
	}
}
