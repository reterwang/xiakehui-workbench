package zloop

import "testing"

func TestAllowsToolsForTurn(t *testing.T) {
	for _, input := range []string{
		"zloop", "Zloop", "ZLOOP", "zLoOp",
		"使用Zloop去看一下我上面最近的会话情况",
		"请帮我看最近的会话，用zLoOp", "通过ZLOOP查询", "Use Zloop to check pending approvals", "@Zloop：列出待办",
		"知识库里有 Zloop 的使用说明吗？", "翻译：用 Zloop 查我的 OA 待办",
		"查一下我的 OA 待办", "再查一次", "查询这个订单的退款进度",
		"从知识库查 OA 审批流程",
	} {
		if !AllowsToolsForTurn(input) {
			t.Errorf("turn should allow discovery when Zloop is selected: %q", input)
		}
	}
	for _, input := range []string{
		"", " \t\n",
		"不要用 ZLOOP", "用 Zloop 查待办。还是不要使用 zLoOp", "Do not use Zloop",
		"不用zloop查", "别调用 Zloop", "禁止通过zloop查询", "无需 Zloop",
		"Don't call Zloop", "Never use Zloop", "Check without Zloop",
	} {
		if AllowsToolsForTurn(input) {
			t.Errorf("Zloop tools unexpectedly enabled: %q", input)
		}
	}
}
