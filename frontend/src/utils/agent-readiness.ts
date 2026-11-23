import type { CustomAgentConfig } from '@/api/agent'
import type { ModelConfig } from '@/api/model'
import { allowedToolsInclude } from './legacy-tool-names'

export type AgentNotReadyReasonKey = 'summary_model' | 'rerank_model' | 'allowed_tools'

/**
 * An agent is chat-ready only when it explicitly references a usable chat
 * model. Merely having some built-in/default model in the tenant must not hide
 * incomplete agent configuration.
 *
 * A filtered catalog cannot tell whether a saved binding is still valid.
 * Require its ID and leave existence validation to the backend in that case.
 */
export function agentHasConfiguredChatModel(
  config: Pick<CustomAgentConfig, 'model_id'> | undefined,
  models: Pick<ModelConfig, 'id' | 'type'>[],
  catalogIsFiltered = false,
): boolean {
  const modelID = config?.model_id?.trim()
  if (!modelID) return false
  if (catalogIsFiltered) return true
  return models.some(model => model.type === 'KnowledgeQA' && model.id === modelID)
}

/**
 * Keep this aligned with backend agentRequiresRerankModel.
 *
 * Rerank is needed only when search_knowledge can actually run. Explicitly
 * disabling the knowledge-base scope makes KB tools ineffective, even if an
 * older agent configuration still contains the tool in allowed_tools.
 *
 * Stored configs may still carry the retired `knowledge_search` name (and
 * `grep_chunks`, which was folded into search_knowledge); those count too.
 */
export function agentRequiresRerankModel(
  config: Pick<CustomAgentConfig, 'kb_selection_mode' | 'allowed_tools'> | undefined,
): boolean {
  if (!config || config.kb_selection_mode === 'none') return false

  // An unset list selects the backend's DefaultAllowedTools, which include
  // search_knowledge. An empty list registers no built-in tool.
  if (config.allowed_tools == null) return true

  return allowedToolsInclude(config.allowed_tools, 'search_knowledge')
}

export function getAgentNotReadyReasonKeys(
  config: Pick<
    CustomAgentConfig,
    'model_id' | 'rerank_model_id' | 'kb_selection_mode' | 'allowed_tools' | 'agent_mode'
  > | undefined,
  models: Pick<ModelConfig, 'id' | 'type'>[],
  options: { isAgentMode: boolean; isSharedAgent: boolean; catalogIsFiltered?: boolean },
): AgentNotReadyReasonKey[] {
  const reasons: AgentNotReadyReasonKey[] = []
  const catalogIsFiltered = options.isSharedAgent || options.catalogIsFiltered

  if (!agentHasConfiguredChatModel(config, models, catalogIsFiltered)) {
    reasons.push('summary_model')
  }

  if (options.isAgentMode && agentRequiresRerankModel(config)) {
    const rerankModelID = config?.rerank_model_id?.trim()
    const rerankExists = !!rerankModelID && (
      catalogIsFiltered
      || models.some(model => model.type === 'Rerank' && model.id === rerankModelID)
    )
    if (!rerankExists) {
      reasons.push('rerank_model')
    }
  }

  return reasons
}

/** Shared agents are owned by another tenant; receivers cannot edit their config. */
export function canLocallyConfigureAgent(sourceTenantId?: string): boolean {
  return !sourceTenantId
}

/** Map missing-config reasons to the agent editor section that fixes them. */
export function resolveAgentNotReadySection(reasons: AgentNotReadyReasonKey[]): string {
  if (reasons.includes('summary_model') || reasons.includes('rerank_model')) {
    return 'model'
  }
  if (reasons.includes('allowed_tools')) {
    return 'tools'
  }
  return 'model'
}

/** First missing item — used to highlight the corresponding editor field after navigation. */
export function resolveAgentNotReadyHighlight(
  reasons: AgentNotReadyReasonKey[],
): AgentNotReadyReasonKey | undefined {
  return reasons[0]
}
