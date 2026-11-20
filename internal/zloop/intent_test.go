package zloop

import "testing"

func TestAllowsToolsForTurn(t *testing.T) {
	for _, input := range []string{
		"zloop", "Zloop", "ZLOOP", "zLoOp",
		"使用Zloop去看一下我上面最近的会话情况",
		"请帮我看最近的会话，用zLoOp", "通过ZLOOP查询", "Use Zloop to check pending approvals", "@Zloop：列出待办",
		"知识库里有 Zloop 的使用说明吗？", "翻译：用 Zloop 查我的 OA 待办",
	} {
		if !AllowsToolsForTurn(input) {
			t.Errorf("standalone Zloop keyword did not enable tools: %q", input)
		}
	}
	for _, input := range []string{
		"", "从知识库查 OA 审批流程", "再查一次",
		"zlop", "zlooop", "azloop", "zloopcli", "zloop2", "zloop_v2", "z loop",
		"不要用 ZLOOP", "用 Zloop 查待办。还是不要使用 zLoOp", "Do not use Zloop",
	} {
		if AllowsToolsForTurn(input) {
			t.Errorf("Zloop tools unexpectedly enabled: %q", input)
		}
	}
}
