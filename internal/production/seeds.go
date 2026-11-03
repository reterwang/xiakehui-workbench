package production

// seedTags are the initial formal dictionary for a tenant. Every GoodCase is a
// short, source-backed excerpt from the Feishu wiki "01-业务运营 / 3）自由市场 /
// 业务介绍". Statements marked as pending or planned in the source are excluded.
func seedTags() []Tag {
	return []Tag{
		seedTag(
			"Concept",
			"业务概念",
			"解释业务对象、角色、状态、字段、指标、渠道、术语或业务关系的含义、范围与组成，回答“是什么、包含什么、如何区分、由哪些部分组成”；用于建立共同理解，不规定必须执行的动作，也不把个别做法写成规则。",
			GoodCases{
				{
					Text:          "自由市场是面向同行的自由贸易市场，同行价是基础。",
					SourceTitle:   "功能介绍-卖家视角",
					SourceSection: "6.2 如何提高转化",
					SourceURL:     "https://zhuanspirit.feishu.cn/wiki/Lb2GwE3maihoqnkNAp1cA3kxnNg",
					Why:           "解释自由市场的定位与定价基础，回答“是什么”，没有规定必须执行的动作。",
				},
				{
					Text:          "当前主要是先款模式：买家先付款，卖家后发货。",
					SourceTitle:   "交易履约与订单规则",
					SourceSection: "二、当前支付形态",
					SourceURL:     "https://zhuanspirit.feishu.cn/wiki/Qd0xwV9aAiuAq6kn4KWcLaAlnlh",
					Why:           "说明当前支付形态，属于业务模式概念；其中先付款后发货可作为概念与规则的边界案例。",
				},
				{
					Text:          "商品图片：外观/细节/瑕疵实拍；机型信息：机型 + 内存 + 成色描述（靓机/小花/大花/爆屏/资源机等全成色）；保修状态：在保/过保；卖家信息：认证标签、成交率、侠龄（入驻天数）等；价格情况：卖家设定的售价及邮费承担方式。",
					SourceTitle:   "功能介绍-买家视角",
					SourceSection: "三、商品详情页",
					SourceURL:     "https://zhuanspirit.feishu.cn/wiki/Q3qDwqrFPinI4bkt2SRcglTinVc",
					Why:           "解释商品详情页由哪些信息组成，属于结构或术语定义。",
				},
			},
		),
		seedTag(
			"Rule",
			"业务规则",
			"对业务行为、流程或结果具有约束力的规范性描述，包括准入条件、禁止或限制事项、状态流转、时限、阈值、费用、权限、处罚、例外与平台边界；通常可按“当满足…时，应/必须/不得…”理解。标签只表示内容性质，不表示规则已批准、已生效或适用于所有场景。",
			GoodCases{
				{
					Text:          "实名认证（营业执照 + 法人身份验证）；提交营业执照等经营资料；开通 365 基础权益和自由市场发布功能。",
					SourceTitle:   "准入审核、风控与排序规则",
					SourceSection: "一、卖家准入",
					SourceURL:     "https://zhuanspirit.feishu.cn/wiki/Mxf2wcMgJiUUobkw8DEcu8ahnoe",
					Why:           "明确成为卖家必须满足的准入条件，具有约束力。",
				},
				{
					Text:          "禁止或限制发布：来源不明、锁机、涉法风险货品；假货、违禁品、诈骗和高风险“炸弹机”；非平台支持品类；虚假商品信息；违规广告、联系方式和站外导流；侮辱性内容；明显低价引流或异常高价发布。",
					SourceTitle:   "准入审核、风控与排序规则",
					SourceSection: "二、禁止或限制发布的内容",
					SourceURL:     "https://zhuanspirit.feishu.cn/wiki/Mxf2wcMgJiUUobkw8DEcu8ahnoe",
					Why:           "明确禁止或限制事项，具有约束力。",
				},
				{
					Text:          "平台内成交后商品会自动下架；若在其他平台或线下卖出，卖家需要主动下架，避免超卖。",
					SourceTitle:   "功能介绍-卖家视角",
					SourceSection: "4.1 编辑和上下架",
					SourceURL:     "https://zhuanspirit.feishu.cn/wiki/Lb2GwE3maihoqnkNAp1cA3kxnNg",
					Why:           "规定成交后的状态变化和卖家主动下架的义务。",
				},
			},
		),
		seedTag(
			"Experience",
			"业务经验",
			"来自业务实践、复盘、访谈或案例总结的做法、技巧、注意事项、判断经验与教训，回答“怎样做更有效、常见问题如何处理、曾遇到什么”；不具强制约束力，不应上升为普遍规则或平台承诺。",
			GoodCases{
				{
					Text:          "翻库：将发布的商品下架重新上架。由于当前卖场主要按发布时间排序，重新上架后会获得更多新曝光。",
					SourceTitle:   "功能介绍-卖家视角",
					SourceSection: "6.1 如何获得更多流量",
					SourceURL:     "https://zhuanspirit.feishu.cn/wiki/Lb2GwE3maihoqnkNAp1cA3kxnNg",
					Why:           "总结提升曝光的运营做法，属于经验技巧，不具强制约束力。",
				},
				{
					Text:          "商品描述清楚：将商品瑕疵参数描述清楚，照片/视频拍清楚，售出前信息拉齐减少二次沟通和售后。",
					SourceTitle:   "功能介绍-卖家视角",
					SourceSection: "6.2 如何提高转化",
					SourceURL:     "https://zhuanspirit.feishu.cn/wiki/Lb2GwE3maihoqnkNAp1cA3kxnNg",
					Why:           "总结提高转化和减少售后的操作经验，不是平台规则。",
				},
				{
					Text:          "积极回复：有客户咨询时代表已有明确诉求，及时回复转化效果最好。",
					SourceTitle:   "功能介绍-卖家视角",
					SourceSection: "6.2 如何提高转化",
					SourceURL:     "https://zhuanspirit.feishu.cn/wiki/Lb2GwE3maihoqnkNAp1cA3kxnNg",
					Why:           "总结客户咨询时的回复经验，属于经验判断。",
				},
			},
		),
	}
}

func seedTag(key, name, definition string, goodCases GoodCases) Tag {
	example := ""
	if len(goodCases) > 0 {
		example = goodCases[0].Text
	}
	return Tag{Key: key, Name: name, Definition: definition, Example: example, GoodCases: goodCases, Status: "active"}
}

// legacySeedTags identifies untouched rows from the first seed version. Only
// those rows are backfilled, so an administrator edit is never overwritten.
var legacySeedTags = map[string]struct {
	Definition string
	Example    string
}{
	"Concept":    {"定义业务对象、术语及其含义、边界或关系。", "示例：冻结期是指规则中约定的暂不允许操作的时间段。"},
	"Rule":       {"描述业务约束、条件、判定或执行规则；保留原文适用条件与是否已确认的表述，标签本身不表示规则已批准。", "示例：当订单满足条件 A 时，按照文中规则进入状态 B。"},
	"Experience": {"来自实践、复盘或观察的经验、建议与教训，不将个别经验提升为普遍规则。", "示例：本次复盘发现，提前核对资料有助于减少返工。"},
}
