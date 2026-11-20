package zloop

import "testing"

func TestExplicitlyRequested(t *testing.T) {
	for _, input := range []string{"用 Zloop 查我的 OA 待办", "请帮我使用zloop查看待办", "Use Zloop to check pending approvals", "@Zloop：列出待办"} {
		if !ExplicitlyRequested(input) {
			t.Errorf("explicit request not recognized: %q", input)
		}
	}
	for _, input := range []string{
		"", "从知识库查 OA 审批流程", "Zloop 怎么用？", "使用 Zloop 的说明在哪里？",
		"翻译：用 Zloop 查我的 OA 待办", "‘用 Zloop 查待办’ 是文档里的例子",
		"不要用 Zloop", "用 Zloop 查待办。还是不要用 Zloop", "Do not use Zloop", "再查一次",
	} {
		if ExplicitlyRequested(input) {
			t.Errorf("non-request opens Zloop: %q", input)
		}
	}
}
