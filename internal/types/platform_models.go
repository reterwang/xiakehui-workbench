package types

// PlatformModelDefaults is a singleton. Model rows keep their original tenant
// and ID for compatibility; visibility and configuration are platform-wide.
type PlatformModelDefaults struct {
	ID       uint            `gorm:"primaryKey" json:"-"`
	Settings DefaultSettings `gorm:"type:jsonb" json:"settings"`
	Prepared bool            `json:"-"`
}

// PinResourceModelDefaults materializes only empty bindings. Explicit choices
// and inherited, resource-local fallback chains are never overwritten.
func PinKnowledgeBaseModels(kb *KnowledgeBase, models []*Model) {
	pin := func(id *string, kind ModelType) {
		if *id == "" {
			if m := PickDefaultModel(models, kind); m != nil {
				*id = m.ID
			}
		}
	}
	pin(&kb.EmbeddingModelID, ModelTypeEmbedding)
	pin(&kb.SummaryModelID, ModelTypeKnowledgeQA)
	if kb.VLMConfig.Enabled && kb.VLMConfig.ModelName == "" {
		pin(&kb.VLMConfig.ModelID, ModelTypeVLLM)
	}
	if kb.ASRConfig.Enabled {
		pin(&kb.ASRConfig.ModelID, ModelTypeASR)
	}
}

func PinAgentModels(agent *CustomAgent, models []*Model) {
	if UsesWorkspaceModelFallback(agent) {
		return
	}
	pin := func(id *string, kind ModelType) {
		if *id == "" {
			if m := PickDefaultModel(models, kind); m != nil {
				*id = m.ID
			}
		}
	}
	pin(&agent.Config.ModelID, ModelTypeKnowledgeQA)
	pin(&agent.Config.RerankModelID, ModelTypeRerank)
	pin(&agent.Config.VLMModelID, ModelTypeVLLM)
	pin(&agent.Config.ASRModelID, ModelTypeASR)
}
