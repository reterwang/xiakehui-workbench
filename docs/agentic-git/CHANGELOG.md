# Agentic Git 变更日志

本文件保存中文批次记录，最新记录置顶，当前规则见根目录 AGENTS.md。历史记录反映当时的决策与执行，不作为当前指令；0001 中的旧审批、索引及回滚说明已由当前规范替代，其历史校验结论不代表本轮重新验证。

## 0274 第274批－修复 Langfuse v4 Trace 跳转链接并支持自动发现项目 ID（修复，2026-12-31）

- **Plan** 解决生产环境（`192.168.95.82`）对接自建 Langfuse v4.15.0（`events_only` 模式，`http://192.168.24.90:3000`）时，AI 测评页「在 Langfuse 中查看」使用旧短链 `{Host}/trace/{traceID}` 报错 `Trace not found` 的问题。在不改动数据库表结构与前端代码的前提下，支持显式配置或自动发现 Langfuse 项目 ID，并将 Trace 详情链接与顶部 UI 入口链接统一升级为 Langfuse v4 的 `/project/{projectID}/...` 格式，同时保证 Langfuse 不可达时不阻塞启动与接口请求并平滑回退。
- **Do** 在 `internal/tracing/langfuse/config.go` 新增可选字段 `Config.ProjectID` 并从环境变量 `LANGFUSE_PROJECT_ID` 读取（去除首尾空白）。在 `internal/tracing/langfuse/manager.go` 增加受 `projectMu` 保护的项目 ID 缓存、并发去重与重试冷却字段（默认 4s 超时、30s 冷却），以及随 `Shutdown()` 取消的后台 `bgCtx`/`bgCancel`；当启用且未显式配置 `ProjectID` 且非 `testExporter` 测试模式时，`Init()` 异步触发项目发现。在 `internal/tracing/langfuse/scores.go` 实现通过 Basic Auth 调用 `GET {Host}/api/public/projects` 解析 `data[0].id` 的异步发现与冷却期懒重试逻辑，更新 `TraceURL()` 在有 `projectID` 时返回 `{Host}/project/{projectID}/traces/{traceID}`（对路径段做去空白与 `url.PathEscape` 转义）、未获取时回退 `{Host}/trace/{traceID}`，并更新 `Status().UIBaseURL` 在有 `projectID` 时返回 `{Host}/project/{projectID}`、否则回退 `{Host}`。在 `internal/tracing/langfuse/config_test.go` 与 `internal/tracing/langfuse/recorder_test.go` 补充环境变量解析、显式配置、Mock 自动发现与缓存复用、非 200/空列表/慢响应/不可达回退及冷却期懒重试、`testExporter` 跳过网络发现等单元测试。
- **Check** `go test -race -count=1 ./internal/tracing/langfuse/...`、`go test -count=1 ./internal/tracing/langfuse/... ./internal/application/service/ai_eval/... ./internal/models/vlm/...`、`go vet ./internal/tracing/langfuse/... ./internal/application/service/ai_eval/...`、`make build && make clean` 与 `git diff --check` 均通过（本机未安装 `golangci-lint`，未执行 `make lint`；尚未在正式服联调验证线上跳转效果）。
- **Act** 在 `agy/fix/langfuse-v4-trace-url` 分支（基于最新 `origin/main` `b5ea44e`）仅显式暂存本次任务相关的 6 个文件完成本地提交并推送至 `origin/agy/fix/langfuse-v4-trace-url`，保留工作区其他未提交修改不受影响；待 PR 合入 `main` 后按正式服核验流程构建上线并验证线上跳转链接。

## 0273 第273批－新增 AI 测评中台全链路观测、自动采集与可视化工作台（功能，2026-12-30）

- **Plan** 建设面向智能体与知识库问答的 AI 测评中台，支持单题实测与历史会话回放、测评集管理与批量评测、全链路 Trace/Span 采集与 RAG 检索对比分析、LLM-as-a-Judge 自动打分与人工标注归因，并将普通 Web 会话及 MCP 工具调用自动纳入测评报告以便持续诊断线上质量；同时补齐消息快捷诊断/入库入口、深色主题优化及项目协作文档同步。因 `origin/main`（PR #37）已占用第 0272 批，本分支暂不合并 `main` 并直接顺延为第 0273 批。
- **Do** 新增 PostgreSQL（`000161_ai_evaluation`、`000162_ai_evaluation_auto_capture`）与 SQLite（`000078_ai_evaluation`、`000079_ai_evaluation_auto_capture`）双迁移，创建 `ai_eval_datasets`、`ai_eval_cases`、`ai_eval_runs`、`ai_eval_results` 表及自动采集会话聚合/留存清理索引，同步更新 `internal/database/migration_sqlite_versioned_schema_test.go` 版本断言至 `79`。在 `internal/tracing/langfuse/` 新增 `recorder.go`、`sanitize.go`、`scores.go` 并扩展 `tracer.go`、`retrieval_obs.go` 与上下文透传（`internal/types/const.go`、`context_clone.go`、`internal/logger/logger.go`），为 `internal/models/{chat,rerank,embedding,vlm,asr}/langfuse_wrapper.go`、`internal/reranking/observability.go`、`internal/agent/tools/search_knowledge.go` 与 `chat_pipeline/rerank.go` 接入按请求 `ShouldObserve(ctx)` 动态观测与统一 Rerank Span 输出。新增 `internal/types/ai_evaluation.go`、`internal/application/repository/ai_evaluation.go`、`internal/application/service/ai_eval/`（测评服务、批量执行器、Trace 归一化、规则指标、LLM Judge、Web/MCP 自动采集与留存定时清理，并在 `.env.example` 增加 `WEKNORA_EVAL_AUTO_CAPTURE` 与 `WEKNORA_EVAL_AUTO_CAPTURE_RETENTION_DAYS` 配置说明）、`internal/handler/ai_evaluation.go`、`internal/router/routes_ai_evaluation.go` 及容器装配，同时在 `internal/handler/session/qa.go` 与 `internal/mcpserver/{server.go,tools_ask.go,capture.go}` 接入 Web 问答与 MCP 全量自动采集。前端新增 `frontend/src/api/aiEvaluation/index.ts` 与 `frontend/src/views/evaluation/` 工作台（单题/回放、测评集、报告与对比弹窗、Trace 检查器、步骤时间线、Span 瀑布图、RAG 差异面板、Judge 面板）及 6 套语言包，接入路由、侧栏菜单与 `AgentStreamDisplay.vue` 快捷诊断/加入测评集入口，同步优化侧栏主题切换与深色主题样式（`useTheme.ts`、`theme.css`、`dropdown-menu.less`、`tdesign-overrides.less`），并更新 `GEMINI.md` 同步项目协作规范。
- **Check** `git diff --check` 无告警；`go test -count=1 ./internal/database/... ./internal/types/... ./internal/tracing/langfuse/... ./internal/reranking/... ./internal/models/chat/... ./internal/models/rerank/... ./internal/models/embedding/... ./internal/models/vlm/... ./internal/models/asr/... ./internal/agent/tools/... ./internal/application/repository/... ./internal/application/service/ai_eval/... ./internal/application/service/chat_pipeline/... ./internal/handler/... ./internal/mcpserver/... ./internal/router/... ./internal/container/... ./internal/logger/...` 全部通过（含 SQLite 79 迁移测试、TraceRecorder 测试、AI 测评仓储/服务/接口测试、MCP 自动采集测试及 API Key 能力路由测试）；`go vet` 覆盖上述全部改动包通过，`make build && make clean` 通过（本机未安装 `golangci-lint`，未执行 `make lint`）。前端 Node 24 下 `npm run type-check`、`npx tsx --test src/views/evaluation/evalUtils.test.ts`（6/6 通过）及 `npm run build`（19.65s）全部通过；全量 `npm run test` 运行 2619 项通过 2599 项，失败 19 项均为未改动文件的既有 `creatChat`/composer 基线用例。未操作线上环境。
- **Act** 按用户明确指示，在 `agy/feat/ai-evaluation` 分支显式暂存全部改动（不含无关文件或敏感信息）、完成本次本地 commit 并推送至 `origin/agy/feat/ai-evaluation`；本次不合并 `main`，待后续继续在本分支迭代开发，合并 `main` 前需常规同步 `origin/main`（PR #37）并解决 `docs/agentic-git/CHANGELOG.md` 与 `internal/models/rerank/langfuse_wrapper.go` 的合并差异后重跑验证。

## 0272 第272批－修复 Rerank（bge-reranker-base）单条超 512 tokens 报 HTTP 400 导致检索降级（修复，2026-12-30）

- **Plan** 解决正式服 `192.168.95.82` 使用自建 `bge-reranker-base`（`generic` provider，`http://algoagent.zhuaninc.com/algo/rerank`）时，最近 24 小时 290 次 Rerank 调用出现 16 次（约 5.5%）因单条 `(query + passage)` 超过 512 tokens 报 HTTP 400 并触发 `api_error_fallback` 的问题；避免下游 `Merge` 触发 `empty_rerank_result` 兜底将 12 条父块整段展开塞入 LLM（prompt 暴涨至近 10 万字符、单轮 9.35s 且混入噪音）。同时不误改 `MaxRequestChars`（保持 200 条单请求不拆批），不破坏 `internal/models/parity` 的 catalog 基线断言。
- **Do** 新增 `internal/models/rerank/context_limit.go`，按模型名识别已知 512-token cross-encoder 模型（`bge-reranker-base`、`bge-reranker-large`、`bce-reranker-base` 及其前缀/后缀变体，排除 `bge-reranker-v2-m3` 等长上下文模型），并支持行级 `Spec.ContextWindow` 显式覆盖（服务端已开启自动截断或厂商已声明文档字符上限时不重复施加保守限制）；按保守 token/rune 密度从 512 tokens 预留 16 special tokens 并扣减 `query` 消耗折算单条 `MaxPassageRunes` 与 `MaxQueryRunes`，同时提供 `ParseContextLengthError` 与 `ShrinkRunesForContextRetry`。在 `internal/models/rerank/reranker.go`、`protocol.go`、`llm_debug.go`、`langfuse_wrapper.go` 中新增并透传 `QueryLimiter`/`MaxQueryRunes`，并将 `maxContextTokens` 接入 `protocolReranker.MaxPassageRunes`。在 `internal/reranking/rerank.go` 中于调用模型前先执行 `fitQuery` 与 `fitPassages`（仅裁剪打分输入，不修改原始 `SearchResult.Content`），并在 `scoreCandidates` 遇到上游 400/422 `maximum context length` 报错时按报错 token 上限收紧截断并最多重试一次，清晰记录警告日志，失败仍走原降级路径。在 `internal/models/rerank/passage_limit_test.go` 与 `internal/reranking/rerank_test.go` 补充全链路单测。
- **Check** `go test -count=1 ./internal/models/rerank/... ./internal/reranking/... ./internal/application/service/chat_pipeline/... ./internal/models/parity/...`（含 `TestCatalogMigrationBaseline` 及 200 条单请求不拆批、512 上限事前裁剪、400 重试成功/二次收缩/失败降级等专项单测）、`go vet ./internal/models/rerank/... ./internal/reranking/... ./internal/application/service/chat_pipeline/...`、`gofmt -l` 及 `make build && make clean` 全部通过。本机未安装 `golangci-lint`，`make lint` 留待 PR CI 执行。本次为纯后端改动，未修改前端、catalog JSON 与数据库迁移。
- **Act** 在独立 worktree 的 `agy/fix/rerank-context-limit` 分支显式暂存并提交推送，经 PR 合入 `main` 后，从最新 `main` 构建 `linux/amd64` 后端镜像并按生产核验流程仅热换正式服 `192.168.95.82` 的 `app` 容器。

## 0271 第271批－按模型视觉能力自动开放 MCP ask 图片解析并补齐默认 VLM 回退与入参兼容（修复，2026-12-30）

- **Plan** 解决外部 MCP 调用方在调用 `ask` 传图时出现 `McpAskError · MCP ask does not support images` 以及图片解析受限于智能体手动开关的问题。当端点绑定智能体未显式开启 `image_upload_enabled` 但已配置视觉对话模型或空间/平台具备可用 VLM 时，自动开放 `ask.images` 并支持图片解析；同时保留第 0270 批 `images: null`/空数组及无视觉能力场景下的纯文字兼容降级，并增强内联 Base64/Data URI 入参兼容（仍严格拒绝 URL 与 `file_id`）。
- **Do** 在 `internal/mcpserver/server.go` 为 `Server` 注入 `interfaces.ModelService`（由 `dig` 容器自动装配），`filterTools` 与 `internal/mcpserver/tools_ask.go` 的 `handleAsk` 统一改用 `askSupportsImages` 判定图片能力；在 `internal/mcpserver/ask_images.go` 新增 `askSupportsImages`（覆盖智能体 `ImageUploadEnabled`、`VLMModelID`、`ModelID` 视觉能力及工作空间/平台 `types.PickDefaultModel(..., ModelTypeVLLM)`），并在 `parseAskImages` 兼容 `data:image/jpg` 别名、空白/换行/无填充 Base64、纯字符串 Data URI 及可选 `mime_type`/`mimeType`/`type:"image"` 字段。在 `internal/application/service/session_chat_images.go` 新增 `resolveQAVLMModelID`，于 `requireQAImageDescription` 及 `internal/application/service/session_knowledge_qa.go` 中为要求图片理解且无显式 `VLMModelID` 的带图请求自动回退默认 VLM。同步更新 `NewServer` 测试调用，并在 `internal/mcpserver/ask_contract_test.go` 与 `internal/application/service/session_chat_images_test.go` 补充专项单测。
- **Check** `go test -count=1 ./internal/mcpserver/... ./internal/router/... ./internal/container/...`、`go test -v -count=1 -run 'TestResolveQAVLMModelIDAndRequireDescriptionFallback' ./internal/application/service`、`go vet ./internal/mcpserver/... ./internal/router/... ./internal/application/service/... ./internal/container/...`、`make build && make clean`、`git diff --check` 全部通过。本地启动 `image-fix` 后端实测 `tools/list` 正常暴露 `ask.images`，`tools/call` 发送红底白字 `TEST 2026` PNG 准确识别出红色背景与“TEST 2026”文字（会话 `9ca30273-99c8-4118-96af-64b62308b06f`）。本次为纯后端改动，未修改前端与数据库迁移。
- **Act** 在 `orca/image-fix` 分支完成显式暂存、本地提交并推送至 `origin`，待用户创建并合并 PR 至 `main` 后，从最新 `main` 构建 `linux/amd64` 后端镜像并按生产发布核验流程上线正式服 `192.168.95.82`。

## 0270 第270批－修复 MCP ask 未开启图片上传时的兼容性并按智能体能力隐藏 images 参数（修复，2026-12-29）

- **Plan** 第 0269 批上线正式服 `192.168.95.82` 后，「智能客服Ai」端点（绑定 `builtin-quick-answer`，其 `image_upload_enabled=false`）出现调用方 101ms 内返回 `McpAskError` 且未写入 `messages` 的问题；已立即回滚至旧镜像恢复。定位原因系合入 `codex/mcp-ask-images-evidence` 后，`tools/list` 无条件向调用方暴露了 `ask.images` 参数，且 `handleAsk` 在入口对 `images`（含 `images: null`、非 `{data}` 格式或任意带图参数）直接报错拒绝。本次修复在不影响开启图片上传端点的前提下恢复纯文字调用兼容性，并补齐入口错误日志便于后续排查。
- **Do** 在 `internal/mcpserver/ask_images.go` 将 `images: null` 视作未传图，并新增 `hasSuppliedAskImages`；在 `internal/mcpserver/tools_ask.go` 调整 `handleAsk` 顺序先解析智能体：未开启图片上传时，纯发图（`question` 为空）仍返回 `images_unsupported`，带文字的问题忽略 `images` 参数并打警告日志后按文字问答继续执行；所有 `handleAsk` 工具错误返回补充精简 `logger.Warnf`（不打印 Base64 或敏感正文）。在 `internal/mcpserver/server.go` 的 `filterTools` 中，若端点绑定智能体未开启图片上传（或解析失败），浅拷贝 `ask` 工具定义并移除 `images` 属性，不修改共享工具目录。同步更新并新增 `internal/mcpserver/ask_contract_test.go` 单测覆盖 `null`、带图文字降级、纯图拒绝及 `filterTools` 隔离行为。
- **Check** `go test -count=1 ./internal/mcpserver/... ./internal/router/...`（2.176s / 2.310s）、`go vet ./internal/mcpserver/... ./internal/router/...`、`make build && make clean`、`git diff --check` 全部退出码 0 通过。本次为纯后端改动，未修改前端与数据库迁移。
- **Act** 在 `agy/fix/mcp-ask-images-compat` 分支完成修复并提交推送，待用户创建并合并 PR 至 `main` 后，从最新 `main` 重新构建后端（复用 BuildKit 缓存）并仅热换正式服 `app` 容器即可重新上线。

## 0269 第269批－MCP 端点支持问答系统提示词、字数限制与纯净回复模式（功能，2026-12-29）

- **Plan** 解决外部 MCP 调用方请求 `ask` 工具（如线上「智能客服Ai」端点接入「智能客服 QA」知识库）时回复偏长、缺少真人客服口吻及纯文本返回附带 `Sources:` / `session_id:` 尾巴的问题；同时纳入快速问答未配置 `max_completion_tokens` 时的默认值兜底、项目协作文档与架构图。基于已合入 PR #33 的最新 `origin/main`（`ede5764`）实施，不硬编码特定端点名，不影响网页端及其他 MCP 端点。
- **Do** 新增 PostgreSQL（`000160_mcp_endpoint_ask_settings`）与 SQLite（`000077_mcp_endpoint_ask_settings`）双迁移（紧接线上 `000159` / `000076`），并更新 `internal/database/migration_sqlite_versioned_schema_test.go` 版本断言至 `77`。为 `mcp_endpoints`、管理服务及接口新增 `ask_system_prompt`、`ask_min_chars`、`ask_max_chars`、`ask_plain_text` 四个字段与入口校验（提示词最多 4000 字、字数 0～10000、局部更新亦校验 `min <= max`）。`PipelineRequest` 新增 `RunNote`、`QARequest` 新增可选 `CitationEnabled` 覆盖；在 `chat_pipeline/references.go` 的 `registry.ProtocolPrompt()` 之后及 `prepareFallbackMessages` 末尾追加高优先级 `RunNote`，`AgentQA` 复用 `SetRunNote`。`SessionService` 新增 `CondenseAnswer` 复用当前对话模型执行非流式精简（关闭 thinking、温度 0.3）；`internal/mcpserver/tools_ask.go` 新增 `BuildAskPromptNote`，兼容新主线的 MCP 图文输入输出与 `resolveAskEvidence` 证据校验，仅在回答超限时触发一次 20s 超时的精简（失败降级保留原回答），开启纯净模式时关闭引用角标并仅返回纯正文（`structuredContent` 保留完整字段）。前端更新 `mcp-endpoint.ts`、`mcpServerIntegration.ts`（新增 `buildCustomerServiceAskPreset`）、`McpServerIntegrationSettings.vue`（新增「一键填入真人客服预设」按钮与表单项）及 6 个语言包。一并纳入 `session_qa_helpers.go` / `session_reasoning_effort_test.go` 的快速问答默认 `MaxCompletionTokens` 补全与测试，以及更新后的 `AGENTS.md`、新增 `GEMINI.md` 与 `weknora2.0-architecture.drawio`。
- **Check** `git diff --check` 无告警、零冲突标记；`go test -count=1 ./internal/database/... ./internal/types/... ./internal/application/service/... ./internal/handler/... ./internal/mcpserver/... ./internal/router/...` 全部通过（含新增端点校验、`RunNote` 末尾注入、`BuildAskPromptNote`/纯净模式/超长精简与降级测试、SQLite 77 迁移及快速问答默认 token 测试）；`go vet` 与 `make build && make clean` 通过；前端 Node 24 下 `npm run type-check`、`npx tsx --test src/views/integrations/mcpServerIntegration.test.ts`（13/13）及 `npm run build`（16.96s）通过。本机未安装 `golangci-lint`，`make lint` 未执行；未操作线上环境。
- **Act** 在 `agy/feat/mcp-endpoint-ask-settings` 分支完成全部 35 个文件显式暂存，待用户审阅本条记录确认后统一创建本地 commit 并推送至 `origin` 创建合入 `main` 的 PR；合入并按正式服流程发布后，即可在「平台管理 → MCP Server」编辑「智能客服Ai」端点一键填入真人客服预设并保存生效。

## 0268 第268批－按功能拆分当前分支 PR 并统一变更记录（GitHub 协作，2026-12-23）

- **Plan** 按用户确认将当前分支相对 main 的 59 个提交、212 个文件按功能拆分为独立 PR，复用已有开放 PR，目标分支使用 main。
- **Do** 核对远端 main 为 0868d54，并确认 #17、#18、#19、#20、#23、#24 六个相关 PR。更新六个现有 PR，其中 #19 增加问答图片输出，#24 增加技能远程引用和权限拒绝分类，其余统一冲突的批次记录。推送独立功能分支并创建 draft PR #25–#32，分别覆盖飞书换绑、聊天草稿、租约续期、会话时区、管理端会话历史、授权过期提示、对话继承及项目记录。PR #25、#26、#27、#30、#31 标明对相应现有 PR 的依赖。所有远端分支头均与本地候选一致。GitHub 访问通过单次 Git 命令代理参数完成，未修改系统代理配置。
- **Check** 聊天草稿与断线恢复前端专项 20 项通过，Zloop 授权及技能引用专项 3 项通过，14 个 PR 差异均通过 git diff --check。Go 工具链不可用。Zloop 全套适配器测试受 Windows 符号链接权限、SQLite 文件占用和子进程可执行格式影响。Vue 类型检查受缺少 @vue/compiler-sfc 与 @intlify/core-base 阻挡。本次相关代码 PR 的 GitHub Actions 检查当前均显示 failure。抽查 jobs 未分配 runner且没有执行步骤，API 未提供失败日志；PR #32 文档变更未触发检查。
- **Act** 已按用户指示更新 PR #17、#18、#19、#20、#23、#24，并创建 draft PR #25–#32。未合并任何 PR。后续合并前需定位 GitHub Actions jobs 未执行的原因，并完成受阻验证。

## 0267 第267批－正式服上线「继承对话记录」（增量发布，2026-12-21）

- **Plan** 按用户确认先上线第 0265 批，发布 PR 后续提交。以已核验的正式后端 `b244edc` 和前端 `d6819ea` 为基线，发布本地候选 `65b99bbd2c2de370b948fdd2262cfe0e62eef8d9`。
- **Do** 由候选提交构建 AnyDoc 后端和前端，核对源码、压缩包和镜像文件清单。首次离线后端构建缺少模块缓存，挂载已有缓存后重试通过。正式服 `192.168.95.82` 保存原 Compose 和回退镜像，确认协作、问答、自动化、同步和知识库处理活动计数均为 0，切换应用后端和前端镜像。
- **Check** 北京时间 14:34:48 完成线上核验，前后端实际修订均为 `65b99bb`、重启计数均为 0，后端健康。后端二进制 SHA-256 为 `a7488b23cab1fb28c24528c63a1b4e226f6c66c47bca0ae0a074c63be601dd59`，621 个后端资源、242 个前端静态文件和正式实例功能脚本通过摘要校验。数据库为 `159|f`，容器内存限额、运行配置和其余容器核验与切换前一致。内网入口及功能脚本返回 200，正式域名返回统一登录跳转，匿名继承接口返回 401。AnyDoc 会话专项和前端生产构建通过，正式服真实账号继承待验收。上线后回读 GitHub `main` 为 `0868d54`，此次为先行增量上线。
- **Act** 线上 `/home/work/apps/weknora-inherit-chat-official-0267/` 保留 `verified.json`、原 Compose、产物清单和发布脚本。核对后续版本及脚本保护条件后，可用 `python3 release.py restore` 回退前后端。本地提交发布记录，PR 留待后续。

## 0266 第266批－核验正式服并准备对话记录继承候选（发布准备，2026-12-21）

- **Plan** 核对「继承对话记录」的正式服源码来源和 GitHub 主线，准备发布候选。
- **Do** 默认连接目标超时后，按近期发布记录和官方脚本核验 `work@192.168.95.82`。在基线 `d6819ea` 上应用 `19809a9` 的会话功能、测试和接口契约补丁。
- **Check** 正式服后端为 `b244edc`，前端及适配器为 `d6819ea`。候选补丁与原提交核对一致，会话专项、Swagger 契约、27 项前端专项和 Vue 类型检查通过。GitHub `main` 直连回读为 `0868d54`。系统代理已登记 `github.com` 绕过项，常规 DNS 解析仍受代理影响，使用临时直连解析完成核验。
- **Act** 在独立工作树提交候选 `65b99bb`。发布动作见第 0267 批。

## 0265 第265批－从最近一轮完整问答继承对话记录（功能，2026-12-21）

- **Plan** 按用户确认，在侧栏个人对话菜单提供「继承对话记录」，以最近一轮完整问答为截点创建并打开独立对话。
- **Do** `frontend/src/components/menu.vue` 新增入口、未完成问答提示和创建后跳转，移除消息上的分叉入口。会话接口增加 `inherit_history` 模式，服务端核对来源归属，从持久历史选择截点，在同一事务保存新会话和消息。复制对话上下文、智能体与知识库选择，生成新的消息和请求标识。新会话的沙箱按需独立分配，源对话的运行可继续。
- **Check** Go 会话服务、接口和仓库分支专项通过，覆盖源对话正在生成、失败回复、旧记录、同时间排序、归属和无完整问答。Linux 服务端默认构建、Swagger 契约、Vue 类型检查、27 项前端专项及 Vite 生产构建通过。
- **Act** 核对差异后提交到当前本地分支。线上部署和真实账号验收待安排。

## 0264 第264批－只读复查测试服存储并延续告警去重（运维，2026-12-21）

- **Plan** 读取测试环境连接 Skill 与上次摘要，仅检查 `192.168.24.143`，根文件系统超过 70% 后限时只读盘点，不延续历史清理授权。
- **Do** 显式 `start --env test`、`attach --env test`，再次核验 `work`、`tjtx168-24-143.zhuanos.com` 和目标 IP。检查文件系统、容器与挂载、镜像共享层、当前 Compose 和挂载配置引用、业务卷、日志缓存及发布归档。结束 detach 保留专用会话。
- **Check** 北京时间 09:05:54 根分区总计 `52417516 KiB`、已用 `52412640 KiB`、可用 `4876 KiB`，`df -P=100%`；09:07:22 复测已用 `52412160 KiB`（49.98 GiB）、可用 `5356 KiB`（5.23 MiB），较上次末测增加约 3.04 MiB，无实质容量改善。inode 首次 97%、末次 96%（总 898776、已用 858028、空闲 40748；XFS 读数可动态变化）。14 个容器引用 11 个镜像 ID，共 22 个唯一镜像；其余 11 个中 10 个全部层被容器镜像覆盖，CLI 镜像 `8431dedf67b8` 的 8 个额外层仍有配置引用，必要沙箱基础镜像保留。核对 18 个当前 Compose 或挂载配置文件及容器 Config，0 读取错误，未穷尽动态引用，不将镜像显示大小累计为可回收量。PostgreSQL、ClickHouse、知识库文件分别为 `6122036`、`4316780`、`2179548 KiB`，均为保护数据；docreader 临时卷为 0。`/home/work/apps` 为 `11728 KiB`，深度 6、5 秒预算扫描 363 文件，无截断或读取错误，按归档后缀和 backup/archive 名称匹配 0 项，无硬链接候选可计量。按占用排序的待核定线索为 `/var/log/journal` `1014892 KiB`（991.11 MiB）、`/var/cache/dnf` `75228 KiB`（73.46 MiB），仅为占用上限，保留要求、具体可删文件及权限待确认，实际可回收量未知。`/tmp`、`/var/tmp` 可见部分为 8、16 KiB，目录统计存在权限限制。Docker 总量 8 秒超时；MinIO 容器内 du 经 5 秒 timeout 终止，完整 Docker 写入层与 MinIO 分布仍未知，未按零占用处理。
- **Act** 与既有已通知满盘状态相比，使用率和候选无实质变化，无新增行动项，不重复发出告警；仍需扩容或在有权限的维护窗口定位增长来源。保护业务卷、知识库文档图片、沙箱工作区、授权库和仍被挂载的历史目录。更新自动化去重摘要并本地提交，无删除、清缓存、改配置、重启、部署、模型恢复、GitHub 推送或 subagent。

## 0263 第263批－只读复查测试服满盘状态并去重（运维，2026-12-20）

- **Plan** 执行专属测试服务器存储自动检查，先读连接 Skill 与上次摘要，仅检查 `192.168.24.143`；不延续历史清理授权，不访问其他环境。
- **Do** 显式 `start --env test`、`attach --env test`，复核 `work`、`tjtx168-24-143.zhuanos.com` 和目标 IP。根分区超过 70% 后，限时只读盘点文件系统、容器与镜像层、当前 Compose 和挂载配置引用、业务卷、日志缓存及历史发布材料。只输出统计和引用判断，结束 detach 保留专用会话。
- **Check** 北京时间 08:59:34 根分区总计 `52417516 KiB`、已用 `52401128 KiB`、可用 `16388 KiB`，`df -P=100%`；09:01:20 复测已用 `52415272 KiB`（49.99 GiB）、可用 `2244 KiB`（2.19 MiB），较上次末次增加 0.41 MiB，仍为 100%。inode 首次 96%、末次 100%（总 893224、已用 888155、空闲 5069；XFS 读数可动态变化），入口 HTTP 200。14 个容器引用 11 个镜像 ID，共 22 个镜像 ID；11 个非容器引用镜像中 10 个全部层被现有容器镜像覆盖，CLI 镜像 `8431dedf67b8` 的 8 个额外层仍被配置引用，必要沙箱基础镜像继续保留。核对 27 个当前 Compose 或挂载配置文件及容器 Config，0 读取错误，未穷尽动态引用，不累计镜像显示大小作为可回收量。PostgreSQL、ClickHouse、知识库文件分别为 `6144888`、`4355020`、`2162024 KiB`，均为保护数据；docreader 临时卷为 0。`/home/work/apps` 为 `11728 KiB`；深度 6、5 秒预算扫描 363 文件，无截断或读取错误，按归档后缀和 backup/archive 名称未发现候选或可计量硬链接。按占用排序的待核定线索为 `/var/log/journal` `994796 KiB`（971.48 MiB）、`/var/cache/dnf` `75228 KiB`（73.46 MiB），仅为占用上限，保留要求、具体可删文件及权限待确认，实际可回收量未知。`/tmp`、`/var/tmp` 可见部分为 8、16 KiB，存在权限限制。Docker 总量 10 秒超时，MinIO 容器内 du 经 5 秒 timeout 终止，完整 Docker 写入层与 MinIO 分布仍未知，未按零占用处理。
- **Act** 与上次已通知的满盘状态和候选相比，无新增行动项，不重复发出扩容告警；已有扩容及有权限维护窗口定位增长来源的建议仍有效。业务卷、知识库文档图片、沙箱工作区、授权库和挂载目录继续保护。更新自动化去重摘要并本地提交，无删除、清缓存、改配置、重启、部署、模型恢复、GitHub 推送或 subagent。

## 0262 第262批－只读检查测试服容量与 inode 接近耗尽（运维，2026-12-19）

- **Plan** 执行测试服存储自动检查，读取连接 Skill 与去重记忆；仅检查 `192.168.24.143`，不延续历史清理授权。
- **Do** 显式 `start --env test`、`attach --env test`，再次核验 `work`、`tjtx168-24-143.zhuanos.com` 及目标 IP。根分区超过 70% 后，限时只读检查文件系统、镜像层和容器挂载、当前 Compose 与配置引用、在线数据卷、日志缓存及历史发布材料。仅输出统计和引用关系，结束 detach 保留专用会话。
- **Check** 北京时间 08:56:34 根分区总计 `52417516 KiB`、已用 `52417392 KiB`、可用 `124 KiB`，随后短时可用约 5.6 MiB；08:58:43 复测已用 `52415692 KiB`（约 49.99 GiB）、可用 `1824 KiB`（1.78 MiB），`df -P=100%`，比昨天末次减少 378.80 MiB。inode 从首次 99% 至复测 100%（总 889088、已用 888006、空闲 1082；XFS 此读数可动态变化），昨天为 52%。应用入口 HTTP 200。14 个容器引用 11 个镜像 ID，共 22 个镜像；11 个非容器引用镜像中 10 个全部层被现有容器镜像覆盖，另一个 CLI 镜像 `8431dedf67b8` 有 8 个额外层但仍被配置引用，必要沙箱基础镜像继续保留。核对 16 个当前 Compose 或挂载配置文件及容器 Config，0 读取错误，未穷尽动态引用，镜像显示大小不等于可回收量。PostgreSQL、ClickHouse、知识库文件分别占 `6186348`、`4314336`、`2075372 KiB`，均属保护数据；docreader 临时卷为 0。`/home/work/apps` 为 `11728 KiB`；深度 6、6 秒预算扫描 363 文件，按归档后缀及 backup/archive 名称匹配无候选，未发现有意义的旧备份或归档，无可加总的硬链接候选。按占用排序，待核定线索 `/var/log/journal` 为 `1037252 KiB`（1012.94 MiB）、`/var/cache/dnf` 为 `75228 KiB`（73.46 MiB），仅是占用上限，保留要求、具体可删文件及权限待确认，实际可回收量未知。普通用户 journalctl 仅见 102.7 MiB；`/tmp`、`/var/tmp` 可见部分为 8、16 KiB，存在权限限制。Docker 总量 12 秒超时，MinIO 容器内 du 6 秒超时并终止，均未当作零占用；完整 Docker 写入层、MinIO 分布及 inode 增长来源尚未查明。
- **Act** 因剩余容量从 380.58 MiB 降至 1.78 MiB，且 inode 达 100%，报告实质恶化，建议尽快扩容并在有权限的维护窗口定位增长来源。未确认可安全回收的大项；日志缓存需先核定保留要求，业务卷、知识库文档图片、沙箱工作区、授权库及挂载目录继续保护。记录本地提交并更新自动化摘要，无删除、清缓存、改配置、重启、部署、模型恢复、生产访问、GitHub 推送或 subagent。

## 0261 第261批－先行发布 Zloop 个人授权过期提示修复（增量发布，2026-12-18）

- **Plan** 按用户要求将第 0260 批发布到侠客汇正式服，延续后续统一 PR 的安排。
- **Do** 在正式服前端 `b244edc` 与适配器 `f106c2b` 的基线上应用 `94ef44c`，从同一候选 `d6819ea8a5347ce10d0f8d55f0268a009731a6cb` 构建产物。切换前保存 Compose 与回退镜像，核对无运行中的 Zloop 远端任务或未完成的有效授权尝试。北京时间 17:25 切换前端与适配器。
- **Check** 候选的 29 项适配器测试、Vue 类型检查、Vite 构建通过。生产前端和适配器均为 `d6819ea`，重启计数为 0，242 个静态文件、17 个适配器文件及线上入口摘要通过核对。适配器与应用后端健康，其他容器、前端运行时配置、内存限额及数据库版本 `159|f` 复核一致，匿名 Zloop 接口返回 401。17:26 在运行容器内用新判断只读复核现有绑定，识别出 4 个凭证已过期和 3 个仍可使用或续期的绑定。未用真实账号扫码或撤销授权。GitHub `main` 回读超时。
- **Act** 正式服 `/home/work/apps/weknora-zloop-auth-official-0261/` 留存核验结果、原 Compose 和回退材料。核对后续发布与脚本保护条件后，可执行 `python3 release.py restore` 回退前端与适配器。本地提交发布记录。

## 0260 第260批－纠正 Zloop 个人授权的过期提示（修复，2026-12-18）

- **Plan** 按用户确认修正工具箱「Zloop 连接」的个人授权状态。正式服 CLI 0.0.110 已有自动续期成功的记录，过期绑定的页面状态此前未随凭证变化。
- **Do** 适配器读取已确认格式的本人 CLI 会话时间，仅在访问和续期令牌都已到期时提示重新授权。显式授权失效继续使用已有的重新授权流程；仅访问令牌过期时仍由 CLI 按需续期。超时、限流、权限不足及未明确原因的上游鉴权失败保留绑定。连接卡显示对应提示和重新授权入口。
- **Check** Zloop 适配器 29 项、Vue 类型检查、16 项翻译检查和 Vite 构建通过。回归覆盖可续期、两类令牌过期、显式撤销及临时错误。撤销使用模拟响应，未使用真实授权执行撤销。
- **Act** 核对差异后本地提交，尚未部署。

## 0259 第259批－重启正式服五个关键容器（运维，2026-12-18）

- **Plan** 按用户要求重启第 0258 批调整过内存的五个容器，等待正在执行的任务结束后再操作。
- **Do** 正式服 `192.168.95.82` 待协作任务完成，复核近期未完成回复、运行中的自动化、同步、知识库处理及长查询后，先正常停止应用后端，再逐个重启 PostgreSQL、Redis、Docreader 和 Zloop 适配器，每项通过健康检查后再继续，最后启动应用后端。
- **Check** 北京时间 16:30:12 后端正常退出，16:31:14 完成核验，五个容器均健康。Docker 和 cgroup 回读限额分别为 PostgreSQL 5 GiB、后端 2.5 GiB、Docreader 2 GiB、Redis 和 Zloop 适配器各 512 MiB。数据库版本 `159|f`，入口、后端健康检查及匿名鉴权通过。五个容器重启后当次 cgroup 的 OOM 杀进程计数均为 0，观察窗口截至重启验收时。
- **Act** `/home/work/apps/weknora-production-restart-0259/` 保留重启前快照与 `verified.json`，本地提交运维记录。

## 0258 第258批－上调正式服关键容器内存并复查任务中断（运维，2026-12-18）

- **Plan** 按用户要求降低正式服 OOM 风险，核对宿主机容量、容器内存事件、数据库恢复日志及当天的会话异常。
- **Do** 在 `192.168.95.82` 通过 Docker 在线调高内存硬限额。PostgreSQL 从 1024 MiB 调至 5120 MiB，应用后端从 1536 调至 2560 MiB，Docreader 从 1024 调至 2048 MiB，Redis 和 Zloop 适配器各从 256 调至 512 MiB。同步更新正式 Compose，沿用内存与交换空间组合限额的比例。宿主机没有启用 swap。保留原 Compose、部署环境备份和限额读数。
- **Check** Compose 校验通过，Docker 和 cgroup 限额回读一致。北京时间 16:21 核验五项均健康，容器身份、启动时间及重启计数保持一致，数据库为 `159|f`，五项 OOM 杀进程计数均无新增。宿主机可用约 12.5 GiB。在运行容器都达到当前上限的估算下，宿主机剩约 3.25 GiB，供系统与新增容器使用。数据库 12 月 17 日至 18 日共见 3 次 PostgreSQL 进程被 SIGKILL；18 日 16:00:35 的恢复窗口令该轮检索及回复保存失败，16:01:02 写入中断。容器累计 9 次 OOM 杀进程，宿主机内核日志权限不足，无法逐次对应。当天 6 条有效助手消息中仅此一条有无检查点中断。同一会话随后两轮均完成且回复已保存。另查到模型调用有两次请求遇到 429，其中一轮完成，另一轮是随后因数据库恢复而中断的同一轮。
- **Act** 正式服 `/home/work/apps/weknora-production-memory-0258/` 保留 `verified-final.json`、原 Compose 及调整后配置。回退前以最终配置摘要和运行容器身份作校验，按记录恢复限额和对应 Compose。PostgreSQL 共享内存约 3.9 GiB，查询、维护与并发仍可增加用量，当前核验只覆盖调整后的观察窗口。发布无源码变更，本地提交本批记录。

## 0257 第257批－先行发布平台管理完整会话历史（增量发布，2026-12-18）

- **Plan** 按用户指示在侠客汇正式服 `192.168.95.82` 上线第 0256 批，沿用先发布、后统一 PR 的安排。
- **Do** 核对正式服后端 `b152ca4` 和前端 `47814b6`，仅叠加 `cc07c04` 的功能及回归，从共同候选 `b244edc634eeb5e03eefc7347a21b0e953e404cf` 构建两个产物。切换前确认无进行中的协作任务，保存原 Compose 和镜像。北京时间 15:35 切换后端与前端。
- **Check** 固定候选的 Go AnyDoc 专项、Vue 类型检查及 Vite 构建通过。专项验证一次请求返回 205 条有序消息。正式服前后端均为 `b244edc`，重启计数为 0，后端健康，数据库为 `159|f`。后端二进制、621 个资源、242 个前端静态文件及线上会话页面脚本通过摘要校验，运行配置与切换前一致，匿名会话历史接口返回 401。正式域名正常跳转统一登录。未使用已登录管理员账号在正式服读取历史。GitHub `main` 回读超时。
- **Act** 正式服 `/home/work/apps/weknora-session-history-official-0257/` 留存 `verified.json`、原 Compose 和产物清单。在核对脚本保护条件后，可执行 `python3 release.py restore` 回退前后端。记录本地提交，后续统一 PR。

## 0256 第256批－平台管理一次加载完整会话历史（修复，2026-12-18）

- **Plan** 平台管理打开只读会话时，直接从第一条消息展示到最后一条，移除消息分页操作。
- **Do** 只读抽屉发起一次请求，后端按创建时间及消息 ID 升序返回该会话的全部可见消息。继续复用会话范围校验和消息响应处理，兼容显式带分页参数的已有调用。
- **Check** Vue 类型检查和 Vite 构建通过。Go handler、router、repository 专项通过，覆盖 205 条历史消息、同时间排序、软删除、跨空间拒绝及原有分页读取。
- **Act** 核对差异后本地提交，尚未发布。

## 0255 第255批－先行发布用户会话北京时间显示并复查中断（增量发布，2026-12-18）

- **Plan** 按用户确认先更新侠客汇正式服 `192.168.95.82`，PR 后续统一提交。仅发布第 0254 批的前端改动，并只读复查指定工作空间中该用户当天的会话。
- **Do** 回读在用前端 `401dc1b` 和后端 `b152ca4`，从前端基线仅叠加 `858f2ae` 的页面补丁，固定候选 `47814b64013175bca18e8dd3851ff759d52135a6`。北京时间 14:37 仅切换前端，保留原 Compose 和前端镜像。
- **Check** 固定源码的 Vue 类型检查和 Vite 构建通过。运行中前端修订为 `47814b6`，镜像为 `sha256:3e58fadf81887e9e73cb5f32bdbabbfe8b22a802f29b855c1d743d44eb78a553`，重启计数为 0。242 个静态文件、线上入口及平台会话脚本与清单一致，运行时配置摘要一致。后端健康，其他容器及数据库版本 `159|f` 与切换前一致，匿名平台会话接口返回 401。14:37:25 只读查询确认指定用户当天有 1 个会话、1 条提问及 1 条非空完整回复，协作任务已完成。对应请求日志未发现无检查点中断、准备超时或 429。历史截图对应消息创建于 12 月 15 日北京时间 11:38:40，11:39:11 更新为中断结果。未通过登录页面代用户发起任务。GitHub `main` 本次网络超时，未能实时回读。
- **Act** 正式服 `/home/work/apps/weknora-session-time-official-0255/` 留存 `verified.json`、产物清单与回退材料。核对脚本保护条件后，可运行 `python3 release.py restore` 回退前端。本地提交记录，等待后续统一 PR。

## 0254 第254批－统一平台用户会话的北京时间显示（修复，2026-12-18）

- **Plan** 核对平台管理「用户会话」中的时间显示及 12 月 15 日旧版任务中断提示。
- **Do** 在 `frontend/src/views/system/PlatformManagement.vue` 固定用户会话列表的更新时间和只读抽屉的消息时间为 `Asia/Shanghai`，页面标注北京时间。时间换算仅在展示时执行。
- **Check** 从正式服内网入口的前端产物确认两处此前均采用浏览器默认时区。Vue 类型检查、Vite 构建及 UTC、上海、洛杉矶时区专项核对通过，覆盖带时区偏移的同一时刻、跨日零点及无效值。截图为 12 月 15 日的消息创建时间，采用第 0247 批修复前的提示；正式入口要求统一登录，运维连接超时，未取得该消息的原始时间戳和中断日志。
- **Act** 本地提交显示修复。待取得正式服只读访问后，按会话核对消息时间、执行记录及中断原因。

## 0253 第253批－只读复查测试服根分区持续满载（运维，2026-12-18）

- **Plan** 执行专属测试服存储自动检查，先读连接 Skill 与上次摘要，仅连接 `192.168.24.143`，超过 70% 后限时盘点；只检查和报告。
- **Do** 显式使用 `start --env test`、`attach --env test`，再次核验 `work`、`tjtx168-24-143.zhuanos.com` 和目标 IP。只读检查文件系统、容器挂载、镜像层、当前 Compose 与运行配置引用、在线卷、日志缓存及历史发布材料；不输出配置正文或凭据。结束 detach 保留专用会话，未操作生产或用户连接。
- **Check** 北京时间 09:02 根分区总计 `52417516 KiB`、已用 `52026032 KiB`、可用 `391484 KiB`，`df -P=100%`；09:04:57 复测已用 `52027804 KiB`（约 49.62 GiB）、可用 `389712 KiB`（380.58 MiB），仍为 100%，比上次末次可用量减少 133.65 MiB。inode 52%，指定应用入口 HTTP 200。PostgreSQL、ClickHouse、知识库文件占用分别为 `6093780`、`4224444`、`2006348 KiB`，均为保护数据。14 个容器引用 11 个镜像 ID，共 22 个镜像；11 个非容器引用镜像中 10 个全部层被现有容器镜像覆盖，CLI 镜像 `8431dedf67b8` 有 8 个额外层，但仍有配置引用，保留。检查 14 个当前 Compose 或挂载配置文件及容器 Config 的镜像引用，无读取错误，未穷尽动态引用，不按显示大小累计回收量。`/home/work/apps` 为 `11728 KiB`；深度 6、8 秒预算扫描 363 文件，名称宽匹配得到 8 项、8 独立 inode、60 KiB 分配块，实际为现有配置、检查元数据和传输回执，不能当作数据库备份或发布归档候选。日志 `/var/log/journal` 为 `1017172 KiB`（993.33 MiB），缓存 `/var/cache/dnf` 为 `75228 KiB`（73.46 MiB），仅为保留要求、权限和具体可删文件待确认的占用上限；普通用户 journalctl 仅见 99.1 MiB。`/tmp`、`/var/tmp` 分别 4、16 KiB，docreader 临时卷为 0。Docker 总量 12 秒超时、MinIO 6 秒超时，宿主目录统计部分权限受限，完整 Docker 层、写入层及 MinIO 占用仍未知，未将失败当作零。
- **Act** 容量进一步下降且持续 100%，报告实质变化，优先建议扩容；尚未确认可安全回收的大项，日志缓存需核定保留要求，在线业务卷、授权、沙箱工作区及挂载目录继续保护。本地提交检查记录并更新自动化去重摘要；没有删除、清缓存、改配置、重启、部署、调用模型恢复或推送 GitHub。

## 0252 第252批－将测试服 root 知识库增量合并至正式服（数据迁移，2026-12-17）

- **Plan** 将专属测试服 `192.168.24.143` 的 `root Workspace` 六个知识库增量合并至正式服 `192.168.95.82` 的同一工作空间。按用户确认，保留线上独有数据，同一来源合并，内容冲突保留线上版本。现有飞书同步配置、授权和共享关系沿用正式服。
- **Do** 两边核验账号、工作空间及共有知识库 ID。从测试服北京时间 17:06:15 的一致性快照通过双向 TLS 传输库、文档、分块、向量、Wiki、历史及关联文件。正式服备份应用 PostgreSQL 的 `public` schema，校验 706 项目录和 SHA-256，使用同镜像在隔离容器恢复并演练回滚。逐项比对需要的文件摘要，只补缺失文件。两次事务分别提交第一批和北京时间 17:34:48 快照中随后处理完成的 20 份文档及 5 个新 Wiki 页面。匹配 444 份同外部来源文档，保留已有线上文档 ID 和冲突 Wiki 页面。
- **Check** 正式服逐项按写入键回读，合计新增 3 个库、1,503 份文档、4,847 个 Wiki 页面、22,557 条 Wiki 修订、8,021 个分块、2,452 条图片索引、13,741 条向量索引和 3,101 个文件，增量所需文件摘要核对无缺失或冲突。六库有效文档分别为 12312311（0）、MCP测试（9）、上手文档演示知识库（13）、侠客汇产品PRD（3,089）、侠客联盟（0）、智能客服QA（35），共 3,146 份。初次正式库回滚演练在批量写索引时触发内存限制，PostgreSQL 约 3 秒完成恢复，演练数据未提交。隔离演练通过后，正式写入分批执行并临时提高 PostgreSQL 容器内存限额，完成后恢复原限额，正式写入期间无新增 OOM、无容器重启。schema 为 `159|f`，BM25、HNSW 和 B-tree 索引均有效，后端健康，登录入口返回 200，匿名知识库 API 返回 401。首批所涉正文和历史中有 2,626 个资源引用在两边都无可用记录，沿用原引用。未使用真实账号执行页面验收或模型问答。
- **Act** 正式服受限目录 `/home/work/apps/weknora-root-kb-increment-0252` 保留备份、两次事务的写入清单和文件校验记录。需要回退时按新增键和文件摘要核对后定向处理，保护后续线上修改。两端临时传输已结束，传输证书和密钥已清理。本批记录只做本地提交。

## 0251 第251批－准备 MCP 问答图片输出的正式服候选（发布准备，2026-12-17）

- **Plan** 将第 0235 批的 MCP `ask` 图片输出更新至侠客汇正式服。复用已核验的线上基线，保留飞书回复卡片标题、知识库处理任务布局和后续已发布改动。
- **Do** 在独立工作树从生产后端 `b152ca4` 准备 `de30e3fe6e29ac7ebf73b6635f93d3f924131574`，只移入 `ba80b38` 的实现、回归和产品说明。暂存功能补丁与原提交逐字节相同，候选未更改前端、适配器及数据库迁移。实时回读 GitHub `main=0868d54` 及 PR #19 对应分支头 `d453d97`，已在独立暂存索引验证图片输出补丁可直接追加到该分支。
- **Check** 候选 AnyDoc 后端构建成功，二进制 SHA-256 为 `2de54a4c5b189250276524b22f277afeacf99e5b17a794dcda5ded40e34c39d0`。MCP、会话、路由、访问控制、容器五个包及应用服务专项通过。首次容器缺模块缓存，挂载现有缓存后复跑，应用服务扩大测试遇到既有 `example.com` DNS 依赖，补入实时解析结果后全组通过。正式服只读复核后端仍为 `b152ca4` 且健康，PostgreSQL 为 `159|f`，当时无运行或取消中的协作任务。
- **Act** 本地保留候选及构建产物。仓库规定 GitHub 推送和 PR 操作需用户确认，常规正式发布需从已合入的 `main` 构建。等待确认走现有 PR 还是按此前方式先行切换生产后端。本批未推送或改变正式服。

## 0250 第250批－只读复查测试服存储临界容量（运维，2026-12-17）

- **Plan** 执行存储超过 70% 检查，仅连接专属测试服 `192.168.24.143`，与第 0243 批清理后基线比较；历史人工清理授权不延续到本次。
- **Do** 先读连接 Skill 和自动化记忆，显式执行 `start --env test`、`attach --env test`，复核 `work`、`tjtx168-24-143.zhuanos.com` 和目标 IP。根分区超标后限定时长只读盘点文件系统、Docker 镜像层及容器挂载、当前 Compose 和配置引用、主要在线数据卷、日志、缓存和历史发布材料。仅输出统计及引用关系；没有删除、改配置、重启、部署、调用模型恢复或访问生产。结束后 detach，保留专用会话。
- **Check** 北京时间 09:05 根分区总计 `52417516 KiB`、已用 `51909036 KiB`、可用 `508480 KiB`，`df -P=100%`；09:08 复测已用 `51890948 KiB`、可用 `526568 KiB`、`99%`，比上次清理后可用量减少约 112.15 MiB。inode 使用率 46%，应用指定入口 HTTP 200。在线 PostgreSQL、ClickHouse、知识库文件分别占 `6016480`、`4265236`、`1943584 KiB`，均属保护数据。14 个容器引用 11 个镜像 ID，当前共 21 个镜像；10 个非运行镜像中，9 个全部层已被运行镜像覆盖，另一个 CLI 镜像 `8431dedf67b8` 的 8 个额外层仍被当前 Compose 和 app 配置引用，必须保留。核对 8 个配置文件的引用，未输出配置正文；不能按镜像显示大小累加回收量，也未穷尽动态引用。`/home/work/apps` 仍为 `11636 KiB`；深度 6、8 秒预算内扫描 347 个文件，备份名称匹配仅为 3 份历史检查元数据，共 20 KiB 分配块、3 个独立 inode，不视为有意义的业务备份候选。`/var/log/journal` 约 1016 MiB、`/var/cache/dnf` 约 73 MiB，仅为待核定保留策略和权限的候选占用上限，实际可释放量未知；普通用户 journalctl 只见 95.5 MiB，不能代表全量。`/tmp`、`/var/tmp` 仅 4、16 KiB，docreader 临时卷为 0。Docker 总量 12 秒超时、MinIO 6 秒超时、宿主部分目录权限受限，因此未得到完整 Docker 分布。首次使用推测 app 容器名查询失败，改为 inspect 已核验的实际容器 ID 后取得文件卷统计，未将失败当作空占用。
- **Act** 本地提交本批检查记录，更新自动化去重摘要。因可用量明显下降且本次触及 100% 而报告变化；没有发现可确认安全回收的大项。建议优先扩容，并在有权限且有时间预算的维护窗口继续定位 Docker 层、写入层和 MinIO 占用；日志与缓存需先核定保留要求，业务卷、授权及沙箱工作区继续保护。不推送 GitHub。

## 0249 第249批－在正式服先行部署智能体准备阶段租约修复（增量发布，2026-12-16）

- **Plan** 用户确认在侠客汇正式服 `192.168.95.82` 先行部署第 0247 批。以运行中的 `401dc1b` 为基线，仅纳入 `af8cdf7` 的后端代码及回归测试。GitHub 主线最近一次核验为 `0868d54`，本批未能实时回读。
- **Do** 从固定候选 `b152ca49e25703c0589c239b99bf4108ae79f511` 构建 AnyDoc 后端，核对压缩包、解包二进制及镜像内文件摘要。切换前确认无进行中的协作任务，保存原 Compose 和回退镜像。北京时间 19:55 仅切换后端。
- **Check** 固定候选的问答、协作、恢复和会话处理四个 Go 包专项通过。回读线上后端修订为 `b152ca4`，镜像为 `sha256:531d9d2d954c0848aff10d8b43ed43dfa04bf88220b6be2901becd924f1d94f7`，二进制 SHA-256 为 `4165c6b28ccab8da51e0448f701ab1897040753948c852dafdcb32939f738b9a`，621 个后端资源通过校验。后端健康，重启计数 0。首页、入口脚本和运行时配置回读正常，数据库版本为 `159|f`，其他服务的容器身份、镜像和启动时间与切换前一致。未在生产账号下注入延迟或重跑历史任务。
- **Act** 发布核验和回退材料保存在正式服 `/home/work/apps/weknora-agent-preparation-0249/`。原镜像仍可用，符合脚本保护条件时可在该目录执行 `python3 release249.py restore` 回退后端。记录仅本地提交。

## 0248 第248批－编写飞书个人授权接入指南（文档，2026-12-16）

- **Plan** 将企业自建应用、员工授权和第三方 Web 系统的关系整理为可复用 Markdown，说明应用协作者与用户身份对文档编辑权限的影响。
- **Do** 在 `docs/integrations/飞书企业自建应用与个人授权接入指南.md` 增加 CLI 创建和追加示例、Node.js 网页 OAuth 与 OpenAPI 示例、侠客汇设备扫码请求、飞书官方文档及项目源码链接。
- **Check** CLI v1.0.98 的创建和追加预演通过。用模拟响应验证了 Node.js 示例的 PKCE、换令牌、取身份、创建、追加及权限失败。13 个飞书开放平台链接返回 HTTP 200，6 个仓库源码链接可解析。未用真实飞书账号执行授权或写入。
- **Act** 核对差异后本地提交。

## 0247 第247批－修复智能体准备阶段租约提前失效（修复，2026-12-16）

- **Plan** 工作区历史中断提示已在本地复现。后端持续运行时，领取租约后的准备阻塞约 30 秒即可触发旧提示。按用户确认修复续期时序，并将准备上限设为 120 秒。历史日志不足以确定两次线上中断的具体阻塞点。
- **Do** Web 协作父任务取得执行租约后立即续期，覆盖引擎创建、记忆召回、输入准备和首轮模型上下文构建。进入新执行或恢复执行前核对当前执行权并解除准备计时。准备失败或取消时收尾；超时提示与主动停止分开，并记录阶段及耗时。保留 30 秒租约与检查点恢复规则，未知中断提示改为「任务执行已中断」。
- **Check** 相关四个 Go 包的问答、协作、停止、恢复等专项通过。隔离实测 32 秒准备后正常回答，持续阻塞约 120 秒时标记回答失败、释放执行权，日志准确记录 `memory_recall`。新增用例覆盖慢准备、准备期停止后立即重发及计时边界。扩展 Skill 回归首次因无网络容器无法解析外部域名失败，按真实解析结果补齐测试容器的主机映射后通过。格式与差异检查通过。
- **Act** 核对差异后本地提交。未推送、未部署。

## 0246 第246批－在正式服先行部署飞书账号换绑（增量发布，2026-12-16）

- **Plan** 用户确认先行部署到侠客汇正式服 `192.168.95.82`。回读实际前端 `f096bdd`、后端 `f106c2b`、PostgreSQL `158|f` 及 GitHub `main=0868d54`，只叠加第 0245 批的运行代码和迁移。
- **Do** 从同一固定提交 `401dc1b8f89ac6e0313f6ccef59eec3bb484d886` 构建 AnyDoc 后端与前端。核对二进制差分、本地与服务端还原结果及产物清单。备份 `data_sources`、`feishu_wiki_oauth_grants` 和 `schema_migrations`，校验备份目录及摘要，以事务新增两个绑定版本列并迁移至 `159|f`。仅替换 Compose 中前端和后端镜像。
- **Check** 固定候选 Go 专项、Vue 类型检查、前端 55 项专项及 Vite 构建通过。首次切换按静态文件校验运行时 `config.js` 触发自动回退。重试前复核旧镜像、运行配置和迁移备份，改为单独校验 `config.js` 后上线。前后端实际修订均为 `401dc1b`，重启计数为 0，后端健康。后端二进制 SHA-256 为 `5a2d2142cc68f8063a6cc925d03ef5f6fe73e7f19c3b981aa35749beccc97836`，621 个后端资源和前端镜像 243 个文件通过校验，线上静态资源、入口及飞书提示文案与清单一致。匿名状态及断开 API 返回 `401`，CLI 镜像可用。两张表的新列与预期一致，发布前后均有 4 条授权记录和 5 条未删除的飞书来源记录，其余容器未切换。未用真实账号扫码或解绑。
- **Act** 正式服 `/home/work/apps/weknora-feishu-rebind-official-0246/` 留存 `verified.json`、迁移备份及原 Compose。满足脚本保护条件时，可运行 `python3 release-retry.py restore` 回退前后端，保留新增数据库列及发布后业务数据。本地保留候选 Git 引用和发布记录，GitHub 主线仍为 `0868d54`。

## 0245 第245批－支持统一飞书连接换绑和数据源重新验证（功能，2026-12-16）

- **Plan** 在「我的飞书连接」提供可见的断开入口，允许从工具箱或飞书知识库数据源扫码换绑。使用原连接的数据源保留已导入资料，由原配置者用当前账号测试连接并保存后继续同步。
- **Do** 断开时解除本地账号绑定并使旧授权请求失效。工具箱与使用统一应用的数据源共用新授权。为授权绑定和数据源增加版本记录，续期保留原版本，换绑生成新版本。版本不匹配时暂停手动与定时同步。保存时重新验证同步范围，原本手动暂停的来源仍需手动恢复。新增 PostgreSQL 159、SQLite 76 迁移，已有授权和数据源沿用原绑定。
- **Check** 飞书授权、换绑后数据源验证、定时任务与 SQLite 迁移相关 Go 专项通过，Vue 类型检查与前端 79 项专项通过。隔离 PostgreSQL 迁移及回退核对旧记录与默认值通过。扩大的 Windows 数据源套件中，部分测试清理临时 SQLite 文件遇到文件占用。真实飞书扫码换绑待部署后验收。
- **Act** 核对差异后本地提交。

## 0244 第244批－先行发布按会话保留聊天草稿（增量发布，2026-12-16）

- **Plan** 按用户要求更新侠客汇正式服。以线上前端 `f106c2b` 为基线，只集成 `13c73f0` 的前端差异。GitHub `main` 回读为 `0868d54`。
- **Do** 从固定提交 `f096bdd5951831e139a8964d120e18095d057cd1` 导出并构建前端，使用锁文件一致的依赖。在正式服核验源码产物和原 Compose，仅切换前端镜像。
- **Check** 固定源码的 Vue 类型检查、草稿和新建会话及追问共 13 项测试、Vite 构建通过。首次预检因发布脚本与上传目录名称不一致停止，修正后通过，首次预检未切换服务。实际前端修订 `f096bdd`、镜像 `sha256:9decd2c16cfc2921913091b98b7d87c9374b512fc242d18fdd3651d0b194253d`、重启 0 次。线上入口脚本和 242 个静态文件摘要与清单一致，运行时配置摘要经回读一致，匿名会话接口返回 401，后端健康，数据库版本 `158|f`。未使用正式账号实际填写、重开或发送草稿。
- **Act** 正式服 `/home/work/apps/weknora-chat-drafts-official-0243/` 保存 `verified.json`、原 Compose 和核验材料。满足基线保护条件时，可在该目录运行 `python3 release-corrected.py restore` 回退前端。发布记录仅本地提交。

## 0243 第243批－按授权清理专属测试服旧备份（运维，2026-12-16）

- **Plan** 用户在存储告警后明确要求先删除全部旧备份，本次授权覆盖已盘点的历史备份、发布归档和补丁，不延伸为今后的自动清理。仅操作专属测试服 `192.168.24.143`。
- **Do** 按专用连接 Skill 使用 `start --env test`、`attach --env test`，复核 `work`、`tjtx168-24-143.zhuanos.com` 和目标 IP。盘点 `/home/work/apps` 后，逐项删除 72 个至少一天前的旧备份和发布文件，涉及四个大补丁、前端归档、资源包及其硬链接副本、数据库导出、旧适配器状态归档和 `*.before*`／`backup.json` 快照。删除前核对全部容器挂载与当前 Compose 引用、解析路径、目录权限、文件身份和硬链接数；清单摘要复核一致后执行。保留当前配置、授权库、数据库与文件卷、沙箱工作区、镜像和发布脚本；没有重启或部署。
- **Check** 72 个路径全部删除，硬链接去重为 63 个 inode；`/home/work/apps` 从 173520 降至 11636 KiB，减少约 158.09 MiB。11:27:38 的根分区已用从 51916076 降至 51754192 KiB，可用从 501440 升至 663324 KiB，`df -P` 从 100% 回到 99%。随后复测可用 641408 KiB（约 626 MiB），业务仍有写入。14 个容器的镜像、运行状态与重启计数相同，16 个当前挂载文件及 Compose 的摘要相同；指定应用入口 `http://192.168.24.143:8081/` 返回 HTTP 200。该端口仅绑定目标内网 IP，首次探测 localhost 同端口拒绝连接，改用实际绑定地址后通过。宿主 `/proc` 打开文件检查受权限与进程变化限制，未将其视为完整核验；此前 Docker 总量及 MinIO 扫描超时的限制仍在。
- **Act** 本地提交本批运维记录并更新自动化去重摘要，保留专用连接，不推送 GitHub。旧批次中依赖已删除备份的脚本回退说明不再保证可执行；需要回退时必须重新核验和准备材料。清理后仍为 99%，约 158 MiB 的备份无法解决主要容量压力，后续需定位增长或扩容，未扩大为删除业务数据或清理镜像。

## 0242 第242批－按会话持久保留聊天输入草稿（功能，2026-12-15）

- **Plan** 按用户确认，切换、刷新或关闭页面后恢复原会话未发送的输入。文字、图片、附件及 `@` 引用均纳入草稿；账号与工作区间隔离。新建对话先保留创建页草稿，首条消息由服务端接受后再清除。
- **Do** 新增 IndexedDB 草稿仓库，以用户、工作区和会话 ID 作为键，结构化存储浏览器 `File` 对象及引用。输入框在挂载时恢复草稿，按变更同步保存；新建会话把草稿复制到服务器生成的会话键，并用草稿修订标识避免误删并发编辑。附件不再在尚未发送时提前上传，发送时针对当前会话上传；跨会话期间完成的旧上传会清理。流式请求获得成功响应后清除已接受草稿，首个发送失败时保留。
- **Check** 草稿模块 2 项回归通过，覆盖按账号/空间/会话隔离、图片和附件 File 恢复、新会话首次发送迁移及接受后的清除。Vue 类型检查通过。最终发送链路及跨标签页竞争尚未在真实浏览器端到端验收。
- **Act** 核对差异后本地提交。

## 0241 第241批－先行发布 Zloop 技能远程引用（增量发布，2026-12-15）

- **Plan** 按用户要求更新侠客汇正式服 `192.168.95.82`。以生产后端和适配器 `3cdd998`、前端 `5de2f5d` 为基线，仅叠加远程引用与错误码修复，GitHub `main` 回读为 `0868d54`。
- **Do** 锁定候选 `f106c2b46d62a9168a760699966bca82c99addba`，从同一 Git 归档构建 AnyDoc 后端、前端和适配器应用文件。Linux 离线缓存缺少 esbuild，前端改用已核对包清单和锁文件相同的 Windows 依赖完成构建。切换前确认 Zloop 无正在运行的任务，仅更新 Compose 的三个镜像引用。
- **Check** Go 四个相关包专项、适配器 17 项、Vue 类型检查和生产构建通过。预检发现 `business.py` 的打包权限过窄，按目标机的 Docker 构建方式修正后复验。首次切换把运行时生成的 `config.js` 按静态文件校验，自动回退，经核实旧版恢复后，分别校验静态资源与运行配置并重试成功。运行中三组件修订均为 `f106c2b`、重启 0 次，后端和适配器健康。后端二进制 `c659c8bb9bdee38511f0202783bc7b3a85efb5ca2b45264bdfc0eda393b87dc1`、617 个后端资源和 17 个适配器文件与清单一致，前端镜像的 243 个文件及运行时的 242 个静态文件通过摘要检查，`config.js` 实际摘要与切换前一致。匿名列表和导入请求返回 401，其他容器及数据库版本 `158|f` 经核对一致。正式适配器在本人授权下只读取得 2 条共享记录，并验证可搜索和引用 `zloop-pay-ops` v9。未执行真实支付技能或撤回线上授权。
- **Act** 正式服 `/home/work/apps/weknora-zloop-skill-reference-0241/` 保存 `verified.json`、原 Compose 和产物核验材料。满足基线保护条件时，在该目录执行 `python3 release-retry.py restore` 可回退这三个服务。发布记录仅本地提交。

## 0240 第240批－共享和广场技能支持 Zloop 远程引用（功能，2026-12-15）

- **Plan** 采用同一张导入表和搜索框。默认展示自建及共享，输入关键词再搜索广场；共享和广场由 Zloop 执行，跟随作者当前版本和当前用户权限。
- **Do** 适配器统一返回来源，使用同一稳定标识去重。自建仍按所选版本下载，共享和广场只保存侠客汇生成的调用说明。创建引用和发起新任务前按技能 ID 回查详情及当前账户的可引用清单；提交远端任务时使用刚校验的引用列表，通过现有 Zloop 工具的会话归属及审批流程。轮询已启动任务沿用原流程。沿用现有技能目录和版本存储，无需新增迁移。
- **Check** 适配器 17 项、Go Zloop 相关包专项、Vue 类型检查和差异检查通过。回归覆盖默认列表、广场搜索、引用选中后不下载、拒绝已撤回的引用、已启动任务结束及恢复权限后可重新发起。用正式适配器只读确认 `zloop-pay-ops` 可按同一 ID 在详情和可引用清单匹配，且共享分页按实际页码返回。未在真实环境执行该技能或撤回其权限。
- **Act** 核对差异后本地提交。引用的智能体调用沿用现有 Zloop 工具开关，测试发布前需用无副作用的测试技能复核真实执行、撤回与恢复。

## 0239 第239批－验证 Zloop 共享和广场的下载权限（排查及修复，2026-12-15）

- **Plan** 确认首版沿用同一张表和搜索框，默认展示本人及共享技能，关键词同时检索广场。共享和广场权限随 Zloop 变化，撤权拦截新的读取和执行，允许已启动的任务结束。
- **Do** 用正式服 `192.168.95.82` 已有适配器及本人的绑定做只读验证。修复适配器将 Zloop 的 `SKILL_FORBIDDEN` 错译为 `REAUTH_REQUIRED` 的问题。后端返回 403，前端提示当前账户无权下载该技能包。
- **Check** 正式适配器可列出共享和广场，并能按名称和简介分别搜到两类样例。共享、广场各取一条，上游详情可查，当前版本及指定版本归档均返回 `SKILL_FORBIDDEN`，CLI 将其归类为 `auth_error`。适配器 14 项测试、Go Zloop 客户端和接口专项及 Vue 类型检查通过，回归覆盖技能访问被拒后仍可用原本人连接查询。未修改线上共享或发布状态。
- **Act** 本地提交错误映射修复。共享和广场导入需先取得可通过本人授权下载指定版本的样例或上游正式接口，再验证授权、撤回和恢复。列表与搜索的页面改动仍待接入。

## 0238 第238批－先行发布 Zloop 技能导入提限（增量发布，2026-12-15）

- **Plan** 按用户要求先部署侠客汇正式服 `192.168.95.82`，线上核验后再提 PR。GitHub `main` 实时回读为 `0868d54`。
- **Do** 以生产后端 `e162ab7` 为基线，只叠加 `75d02bb` 的提限代码和专项测试，从 `3cdd998321dd38540d8e5653e82a1f760d9e84b8` 构建 AnyDoc 后端及 Zloop 适配器应用文件。核对与适配器原版 `3703e4d` 共用的源码摘要。本地与服务端验证 zstd 差分还原，仅替换 Compose 的 `app` 和 `zloop-adapter` 镜像引用。
- **Check** 固定候选的 Go 客户端、接口、服务专项通过。服务端预检首次在适配器镜像尚未生成时提前核对其标签，修正检查顺序后通过，首次失败未切换服务。两项运行镜像均为 `3cdd998`、健康且重启 0 次。后端二进制 `9e329200a40943b452c2307ea04b449a38dad0ba551311faf8ff2837dbef117f`，617 个应用资源与 17 个适配器文件与清单一致。隔离容器验证 32 MiB 通过、超出 1 字节被拒绝。匿名导入返回 401，前端入口与运行配置、其他容器及数据库版本 `158|f` 经核对一致。真实海报技能尚待有权限的用户验证。
- **Act** 发布和回退材料见正式服 `/home/work/apps/weknora-zloop-skill-limits-0238/verified.json` 及原 Compose。基线保护条件满足时可运行该目录下的 `python3 release-paired.py restore`。本次为合入前先行部署，生产修订与 GitHub `main` 分别记录。

## 0237 第237批－提高 Zloop 技能导入上限（功能，2026-12-15）

- **Plan** 先提高个人 Zloop 技能导入上限，共享和广场来源留待后续迭代。正式服海报技能 v1 的审计确认失败发生在打包阶段，具体校验项待用原包复核。
- **Do** 将解压总量从 8 MiB 提高到 32 MiB，文件数从 512 提高到 1,024。适配器与 Go 后端统一使用 37 MiB 的 ZIP 上限，为路径和归档头预留空间。后端按 ZIP 上限计算 Base64 响应预算，并预留 JSON 封装空间。
- **Check** 适配器 3 项测试以及 Go 的 Zloop 客户端、导入接口和应用服务专项通过。覆盖解压总量和文件数恰好达上限及超限的情况，以及客户端接收超过旧限制的响应。`gofmt -l` 和 `git diff --check` 均无输出。
- **Act** 核对差异后本地提交。服务端与适配器需配套发布，真实海报包待复验。

## 0236 第236批－在专属测试服验证 MCP `ask` 图文回答（测试发布，2026-12-11）

- **Plan** 按用户确认发布到 `192.168.24.143`，保留本地提交和回退入口，暂不提 PR。
- **Do** 从运行基线 `9a5d77d` 仅叠加 `ba80b38` 的功能差异，固定候选 `0edc760741de7b677567c091a36061d954496504`，构建带 AnyDoc 的后端。核对 zstd 差分包本地与测试服的还原结果，仅切换 `app` 镜像和对应 Compose 引用。
- **Check** 固定候选的 MCP、网页会话、路由、权限及容器包通过，产物与资源专项通过。扩大范围时 `TestUpdateMCPService_AppliesNonScalarUpdateWithoutName` 在无网络构建容器因 `example.com` DNS 解析失败，原工作分支 `31874bd` 同样复现。测试服实际镜像 `sha256:2efca535634fd9f197514d4a9f566cf87ccbdaa997bdf0f7657728ef33cb36e0`，二进制 SHA-256 `99e7aab926e0848f1e04ba7ec430a4c105b929ccea255d0cd9d306837edddd54`，健康且重启计数 0。真实 `tools/call` 同返一张 120206 字节的知识库 PNG 和一条引用原文，图片哈希与资源记录匹配。沙箱生成的合成 PNG 原样随回答返回，贴图识别通过。前两次生成夹具分别因命令工具未启用及模型重复转写过长命令触发超时，启用工具并缩短夹具后通过。数据库版本仍为 `158|f`，既有端点及受保护配置经核对一致。
- **Act** 清理临时端点与智能体。核验及回退材料保留在测试服 `/home/work/apps/weknora-mcp-ask-reply-images-0235/` 的 `verified.json`、`smoke.json` 和原 Compose，满足脚本保护条件时可运行 `python3 deploy.py --restore` 恢复上一后端镜像。仅本地提交，未推送、未创建 PR 或改正式服。

## 0235 第235批－MCP `ask` 返回图片块（功能，2026-12-11）

- **Plan** 为 `ask` 增加与网页回答相同来源的知识库图片和工具生成图，先提交本地并验证专属测试服。
- **Do** 复用网页对话的产物收集、历史产物引用和知识库资源授权。`ask` 输出保留文字和引用原文，新增按出现顺序排列的 MCP `image` 块，并提供结构化位置索引和遗漏数量。图片使用实际 MIME 类型和有界读取，外部图片保留链接。
- **Check** MCP、网页会话、路由、访问控制和依赖注入包测试通过，覆盖文档图、生成图、图片顺序、去重和知识库作用域。测试服发布及验收单独记录。
- **Act** 核对差异并提交本地；从最近核验的测试服版本构建仅含本批代码的候选版本。

## 0234 第234批－先行发布飞书文档个人授权读取修复（增量发布，2026-12-10）

- **Plan** 用户确认先创建 PR，再在合入前增量更新正式服。草稿 [PR #23](https://github.com/reterwang/weknora2.0/pull/23) 以 `main` 为目标并声明依赖 [PR #17](https://github.com/reterwang/weknora2.0/pull/17)。相对 #17 的新增差异是第 0232、0233 批的修复和回归。
- **Do** 核对 GitHub `main=0868d54`、PR #23 头 `a0b8e5b` 及线上后端基线 `e4424b2`。将 PR 的四个代码文件移入生产基线，固定候选 `e162ab77319ee9085c00b1126d25edb5161a63ab`。从固定源码构建 AnyDoc 后端，校验 zstd 增量本地与生产还原结果，仅切换正式服 `app` 和对应 Compose 镜像引用。
- **Check** PR 候选与发布候选的 Agent、工具、飞书 CLI、个人授权包回归通过，PR 候选的应用层飞书专项也通过。线上镜像为 `sha256:3f2cd8349713df3410bfbb9240b3034cb84bf106d4dedba2e9c2dca2705ca90e`，运行二进制 SHA-256 为 `63194f7f9e827c4de3c1619dfdb4b3259ed2ed945b345af37d9e882808348e9e`，617 个应用资源与清单一致。后端健康、重启 0 次，飞书长连接已恢复，服务用户能访问 CLI 镜像。核对前端 `5de2f5d`、其他容器及数据库版本 `158|f`。蓝海月原文档待本人会话复验。
- **Act** 核验材料与回退基线保存在正式服 `/home/work/apps/weknora-feishu-read-0233/`，符合保护条件时可运行 `python3 release.py restore` 回退后端。PR 保留草稿，发布记录仅本地提交。

## 0233 第233批－补齐仅发送飞书文档链接的场景（修复及发布准备，2026-12-10）

- **Plan** 按用户要求准备更新正式服。回查原轮用户消息，确认只发送了飞书文档链接。
- **Do** 独立发送受支持的飞书文档链接时推断为读取请求，复用第 0232 批个人 CLI 路由。带说明作为参考的链接仍走已有对话流程。
- **Check** 加入带分享参数的裸链接回归，并用裸链接走完网页父会话的工具调用及权限报错测试。Agent、工具、飞书 CLI 与个人授权包测试通过。正式服已回读至后端 `e4424b2`、前端 `5de2f5d`，GitHub `main` 为 `0868d54`。
- **Act** 固定源码与回退基线，构建和正式服核验结果另记。

## 0232 第232批－将飞书文档读取请求路由至个人 CLI（修复，2026-12-10）

- **Plan** 修复明确要求读取飞书链接时，智能体可能用沙箱打开网页而进入飞书登录页的问题。沿用统一飞书应用下的个人扫码授权。
- **Do** 新一轮对话明确要求读取受支持的飞书文档或 Wiki 链接时，由服务端调用已注册的 `docs +fetch`，清理分享跟踪参数并去重。最多处理三份文档。通过原工具校验会话归属、个人授权和资源权限。读取成功后用正文生成答复；全部失败时直接展示工具提示，并保留已有补授权卡片。混合写入任务交给原有对话和审批逻辑。
- **Check** Agent、工具、飞书 CLI 与个人授权四个包测试，以及应用服务飞书专项通过。本地回归覆盖常规网页父会话、文档及 Wiki 链接、授权失效、资源拒绝、工具缺失和非交互会话。未用生产账号或原文档进行端到端复验。
- **Act** 核对差异后本地提交。生产发布及原会话复验另记。

## 0230 第230批－更新飞书 IM 回复卡片标题（修复，2026-12-09）

- **Plan** 将侠客汇飞书 IM 渠道新发出的流式回复卡片标题改为「侠客汇知识平台」。按用户确认先创建 PR，再于合入前增量更新正式服后端。
- **Do** 按渠道平台标识设置飞书卡片标题，沿用原卡片模板和流式收尾逻辑。Lark 渠道仍使用 `WeKnora`。
- **Check** `gofmt`、`git diff --check` 及 `go test ./internal/im/...` 通过。卡片测试覆盖飞书和 Lark 标题及生成中的占位内容，现有流式收尾回归通过。
- **Act** 从已回读的 GitHub `main` 提交独立 PR，正式服发布及核验另记。

## 0228 第228批－修复知识库处理任务页面布局（修复，2026-12-09）

- **Plan** 修复正式服「知识库 → 处理任务」的布局拉伸。按用户确认先创建 PR，再于合入前增量更新正式服。
- **Do** 两个页签复用知识库列表的页面边距和滚动布局，收紧标题区与筛选控件。调整表格列宽，窄窗口将横向滚动限制在表格内。长文件名保留完整提示与详情入口。
- **Check** Vue 类型检查、Vite 构建及本地模拟数据浏览器验收通过。覆盖 1920、1280、1024、768 像素宽度，含 1.125 倍字号、失败行三个操作、文档详情及数据源同步页签。构建仍有既有的大包提示。
- **Act** 基于已回读的 GitHub `main` 准备独立 PR。正式服从实际运行前端基线移入本次页面改动，发布及回退核验另记。

## 0225 第225批－飞书 Wiki 链接支持单页面同步（功能及测试发布，2026-12-09）

- **Plan** 飞书数据源的每条 Wiki 链接可选择子文档同步或单页面同步。按用户确认部署至专属测试服，暂不提交 PR。
- **Do** 新增逐链接模式配置，旧配置默认沿用子文档同步。单页面按原有权限和内容获取流程导入链接指向的节点，表格仍作为一份文件；混合范围沿用重复及重叠校验，变更模式后重新校验并更新同步范围。以测试服原后端 `a27333f` 和前端 `bcc8c71` 为基线构建 `9a5d77db149c31ebb79000831df6c2de7196ede4`，仅更新前后端。
- **Check** 飞书连接器各包、数据源专项、前端 57 项及 Vue 类型检查通过。扩大后端测试范围时，租户解析配置旧用例及部分网络依赖和其他模块用例失败，未取得全量通过。测试服回读后端二进制及 242 个前端文件与发布包一致，入口和静态资源为 200，未登录的验证接口为 401。数据库版本仍为 `158|f`，数据源及授权的配置摘要一致。未用用户账号实际导入示例表格。
- **Act** 测试服发布与回退记录保存在 `/home/work/apps/weknora-wiki-single-0225/`，满足脚本基线条件时可执行 `python3 release.py --restore` 回退前后端。未推送 GitHub、未创建 PR、未更新生产。

## 0224 第224批－完成 MCP 图片与证据同返的测试服验收（测试发布，2026-12-08）

- **Plan** 堡垒机访问恢复后，部署第0222批去图重试补丁；用与原「智能客服Ai」端点同配置、同权限的临时端点复验，不改用户现有端点。
- **Do** 只切换 `192.168.24.143` 后端至 `a27333f2cbb09b4cdb29c7108c9d3eecd7a81cfd`，运行二进制摘要 `3117aeac75c4507224992fa7b0fdd7cbd298a2aa8137ef097423b103493b860a`。镜像和健康检查通过，环境、挂载、前端及其他容器不变，受保护配置指纹一致，schema 仍为 `158|f`。确认实际运行时继承平台 `deepseek-v4-flash` 并启用图片，不按请求工作区内同名旧内置行判断。
- **Check** 最终 MCP 协议复验通过：仅 `ask`；同一问题用 Data URI 红图和 Base64 蓝图分别正确识别，纯图成功；关闭图片的备用智能体、无效数据和 URL 均明确报错。明确区分竞拍与抢单并要求原文后，纯文本单题、双诉求和图文业务问答分别返回 1、4、3 条来源，逐条回查正文和知识库、文档、片段 ID；图文同一轮既识别蓝色也给出需另开竞拍买货权限的依据。早期联调有混淆抢单与竞拍的答复或无引用答复；缺引用时未硬补证据，非空引用也不代表结论已经通过下游核验。
- **Act** 清理本批临时端点和智能体配置；保留 `/home/work/apps/weknora-mcp-ask-0221/` 中的 `verified-r2.json`、`smoke-r2-recheck.json` 和回退材料。目标及活动配置符合校验时，用 `python3 upgrade.py --restore` 回到第0221批测试镜像。未联调下游 Runtime、未推送、未操作生产。

## 0223 第223批－测试服联调 MCP 图片和引用正文（测试发布，2026-12-08）

- **Plan** 仅更新专用测试服 `192.168.24.143` 的后端。从实际运行的 `f41253e` 加上第0221批增量，不带入当前工作分支上无关的飞书 CLI 改动；用同范围临时端点验证，不改现有端点和智能体配置。
- **Do** 带 AnyDoc 的固定候选 `422069439b3e4e565491b8ac90a193f924d5d5d5` 构建通过，核对增量还原和运行二进制摘要 `4a17fbd977022d8a4ccfe3e0823510a41946abfc51022927a8d5aab64edc3e42`。首次核验因已有的存储别名启动时间戳刷新触发回退，核实原版恢复后复用同一镜像，按排除既有运行时间戳的配置指纹复核并切换。测试服最后核验后端健康、原前端和其他容器不变、配置实质内容不变、schema 仍为 `158|f`。
- **Check** `tools/list` 只开放 `ask` 并公告 `images[].data`。坏图、图片 URL 被拒；基础会员竞拍单题及多诉求分别返回 7、4 条引用，逐条回查文档、知识库、片段 ID 与实际存储的正文一致。与现有端点同配置的临时端点通过平台 `deepseek-v4-flash` 正确识别一张红色合成图；另用工作区 `deepseek-v4-pro` 试过带图及纯图，出现超时或未识别，不能作为图片全量验收。临时端点和临时智能体配置已清理，下游 Runtime 尚未联调。
- **Act** 测试服私有目录 `/home/work/apps/weknora-mcp-ask-0221/` 保留 `verified.json`、`smoke.json`、原镜像及 Compose；上一版镜像和当前运行配置都仍匹配时，可在该目录执行 `python3 deploy.py --restore` 只回退测试后端。第0222批另已构建 `a27333f2cbb09b4cdb29c7108c9d3eecd7a81cfd`，本地核对二进制摘要 `3117aeac75c4507224992fa7b0fdd7cbd298a2aa8137ef097423b103493b860a` 与差分还原一致；堡垒机域名无法解析，未上传或部署。恢复访问后部署该补丁，并用现有端点实际平台配置复验两张对照图和纯图。不推送、不操作生产。

## 0222 第222批－禁止 MCP 图片请求在模型层去图重试（修复，2026-12-08）

- **Plan** 带图 `ask` 必须实际使用图片；补齐模型协议层的旧降级分支，网页及其他调用继续沿用原策略。
- **Do** 仅给带图的 MCP 问答标记图片为必需输入。OpenAI Chat Completions、Responses、Anthropic Messages 和 Gemini 在上游拒绝图片时不再把它移除后重试，明确拒收图片时 `ask` 报 `image_analysis_failed`。
- **Check** 模型协议包、MCP 和问答流水线专项通过；覆盖流式与非流式在必需模式只发原带图请求，兼容模式仍可去图重试。第0221批测试服首轮实际证明单题和多诉求分别返回 7、4 条可回读原文；视觉标记为真的工作区 `deepseek-v4-pro` 未稳定识别合成图，现有端点运行时实际继承平台 `deepseek-v4-flash`，同配置临时端点已正确识别一张红色合成图。
- **Act** 本地提交；不修改现有端点、平台模型配置或下游 Runtime。补丁的部署与同配置图文回归另记。

## 0221 第221批－MCP 问答补齐图片输入和引用原文（功能，2026-12-08）

- **Plan** 下游 MCP 仍只调用 `ask`。沿用网页传图结构，本轮一起返回可独立核验的来源，既不扩大工具权限，也不把缺证的答案当成已经核验。
- **Do** `images[].data` 接收图片文件的 Base64 或网页同款 Data URI，支持纯图、图文和原有纯文字。复用网页图片存储和问答链路，拒绝 URL、路径、ID 和无效图片；不把处理失败的图文请求降级成文本问答。按当前答案的引用读取权限内的实际片段，在 `structuredContent.references` 返回正文和真实知识库、文档、片段 ID，保留 `excerpt`，无可核验来源时返回空数组。MCP 访问日志不记录请求和响应正文。
- **Check** MCP、网页会话、智能体、问答流水线、中间件、路由、类型、存储、应用服务和容器相关包测试通过；覆盖三类输入、图像失败、引用原文、缺证及权限边界。未跑全量测试。
- **Act** 更新 MCP 接入文档并本地提交；不推送、不操作生产。测试服增量构建与实际联调另记；下游 Runtime 的校验和人工回退规则不变。

## 0220 第220批－正式服先行更新内置智能体飞书 CLI（增量发布，2026-12-07）

- **Plan** 按用户确认沿用第0218批先行发布方式，只向侠客汇正式服 `192.168.95.82` 上线第0219批 `d1ef1c74ab5fb621f68eca17d4c114ecc7ab0ae2`。线上基线为 `3703e4d9f2f5c4a53d5f07f3de246e781127083b`，候选相对基线的运行时代码差异仅为本次默认启用和提示词引导。
- **Do** 从同一固定提交导出独立源码，构建带 `anydoc` 的 Go 后端及按锁文件离线安装的前端。复用已核对且未变更的容器运行层，替换项目产物，持久化 Compose 语义上只更新 `app`、`frontend` 两个镜像引用。除快速问答外，支持工具调用的内置智能体默认启用飞书 CLI，保留手动关闭；仅本轮已注册相应工具时增量追加优先使用飞书工具的指引。不迁库，不修改飞书应用配置、个人授权、审批或沙箱配置。
- **Check（本地）** 重新通过 Go 四个相关包专项和 Vue 类型检查。附加前端回归使用当前仓库原夹具时有 6 项失败，在功能提交的父版本同样复现，原因是回放夹具缺少 `webAgent`、弹窗夹具缺少飞书 API 模拟。只在隔离验证目录恢复第0218批的两个夹具后，本次候选 46 项全部通过；未修改候选、仓库夹具或上传产物。
- **Check（线上）** 实际运行前后端修订均为 `d1ef1c74ab5fb621f68eca17d4c114ecc7ab0ae2`，镜像 ID 分别为 `sha256:3391fdb6116a838edd1d64110bfaf451d4dc3c0dea36697d9ee06b497998746b`、`sha256:de62f673e8c5f452984d453f304170e86abfeb25bff677b8e0a460a02b051a5b`。实际二进制摘要 `3b2a7db53c803997c93839c9b26be8df48c628da7193f4b30dc723d815215b27`、617 个应用资源、242 个前端文件及线上入口 `/assets/main-4Jv24DQi.js` 与清单匹配；`config.js` 和运行配置摘要不变。应用健康、登录及飞书入口返回 200、未登录飞书 API 返回 401；实际服务用户可访问原 CLI 镜像。PostgreSQL 仍为 `158|f`，Zloop 适配器、Docreader、PostgreSQL、Redis 容器 ID 及启动时间不变。
- **Act** 生产私有目录 `/home/work/apps/weknora-official-0220/` 保留 `verified.json`、产物清单、原 Compose 和旧镜像引用；目标与运行基线满足保护条件时，可在该目录执行 `python3 release.py restore`，只回退前后端，不回滚数据。本轮不推送、不合并；最近已核验的 GitHub `main` 是 `0868d54ac886f5540c7111cd87868046d62c6501`，本次先行版不作主线一致归档。未代用户授权或读写实际飞书文档，原报错场景待有权限的用户在新会话验收。

## 0219 第219批－默认启用内置智能体的飞书 CLI（修复，2026-12-07）

- **Plan** 除快速问答外，为支持工具调用的内置智能体默认启用飞书 CLI，包含平台提供的智能体；仅在原系统提示词上追加飞书工具使用指引，普通自建智能体维持原有默认值。
- **Do** 复用工具默认值解析让已有配置与新配置都生效，无需数据库迁移，保留手动关闭和重新开启；本轮同时注册发现和执行工具时，提示「飞书 CLI 已启用：优先走飞书工具」，要求先查准确命令再执行，不用文件工具或登录页替代文档读取。保留原角色提示词、个人授权、文档权限、审批和沙箱隔离规则。
- **Check** Go 四个相关包的专项测试通过，覆盖已有内置配置、平台新建、快速问答排除、关闭与重开、按实际工具追加提示词、飞书身份和已有写入确认；前端 34 项专项测试和 Vue 类型检查通过，`gofmt -l` 与 `git diff --check` 无问题。
- **Act** 仅本地提交，未推送或部署，未修改线上配置；真实飞书读写仍待发布后验证。

## 0215 第215批－修正断线恢复 PR 的前端测试参数（验证，2026-12-04）

- **Plan** 核对 PR #18 的合并条件，只修复阻塞前端 CI 的测试问题，不改断线恢复行为。
- **Do** 在 `useChatStreamHandler.test.mjs` 的事件回放测试中补齐 `webAgent` 参数，和实际处理函数的默认值一致。
- **Check** 用 Node.js 24 运行该测试文件，21 项通过；`git diff --check` 通过。未运行全量测试，远程 CI 尚未重跑。
- **Act** 本地提交等待推送确认。合入时按最新 `main` 处理与 PR #17 的批次日志冲突，保留两条记录；在 CI 及独立评审通过后合并，本批不操作环境。

## 0214 第214批－补齐飞书连接 PR 的前端测试替身（验证，2026-12-04）

- **Plan** 核对 PR #17 的合并条件，只修复阻塞前端 CI 的测试问题，不改飞书连接或授权行为。
- **Do** 在 `useModalShell.test.ts` 补齐飞书连接接口替身，避免隔离测试加载实际的请求模块。
- **Check** 用 Node.js 24 运行该测试文件，9 项通过；`git diff --check` 通过。未运行全量测试，远程 CI 尚未重跑。
- **Act** 本地提交等待推送确认；提交评审及 CI 通过后再合入 `main`。本批不操作环境。

## 0213 第213批－清理专属测试服历史发布存储（运维，2026-12-07）

- **Plan** 测试服根盘检查达到100%后，用户明确要求全部清理且不需备份；范围为已核验的历史备份、发布产物、旧镜像与构建缓存，保留在线数据、授权、运行配置及必要沙箱镜像。
- **Do** 经专用测试会话核验work账号、主机名和192.168.24.143，逐项复查全部容器挂载、当前Compose及运行镜像配置。删除10份整库历史备份、CLI镜像归档、9份后端归档的18个硬链接、15份发布二进制、前端归档和二进制补丁等共76个文件路径，以及22个无当前引用的旧发布镜像ID；执行Docker构建缓存清理。未另做备份、未删除整个历史目录、未清理在线卷或授权库、未重启或部署。
- **Check** 清理前df -Pk为总52417516、已用52069428、可用348088 KiB、100%；清理后末次为已用39199976、可用13217540 KiB、75%，观测净减少约12.27 GiB（包含同期后台波动，非各候选标称大小相加）。发布目录由11.01 GiB降至约17 MiB；构建缓存为0，剩16个镜像ID。核验76个路径及22个镜像ID均已移除；13个容器ID、启动时间和重启次数保持不变，健康状态正常，测试服首页直连HTTP 200，必要CLI、沙箱基础及技能镜像仍在。
- **Act** 已按用户要求清理已核验项，旧发布备份和构建产物不可用于原位回退；仍被当前Compose引用的镜像与目录继续保留。当前仍高于70%，剩余主要包含在线数据和运行所需镜像；不以Docker标称reclaimable继续盲目删除，后续可评估扩容或独立的数据保留策略。仅本地记录和提交，不操作生产或推送GitHub；后续自动巡检继续遵守原只读范围，本次授权不扩展为周期自动清理。

## 0212 第212批－部署 Web 智能体断线恢复到测试服（测试发布，2026-12-03）

- **Plan** 按用户要求更新专用测试服 `192.168.24.143`，只发布断线恢复修复的前端，不运行测试或代做业务验收。
- **Do** 从固定提交 `bcc8c714bf277f051aa8571f934e698857757867` 导出并构建前端；沿用原 Nginx 和运行配置，Compose 只更换 `frontend` 镜像，无后端或数据库改动。
- **Check** 回读实际前端修订 `bcc8c71`、镜像 `sha256:0ef91b06e9a1473a4d1a412272d52d177cec88672463ea40bc5b2fb1a0a4bd00`，容器运行、重启 0 次；后端仍为 `f41253e`，其余容器 ID、镜像和启动时间不变。未运行单元、浏览器、接口或业务测试。
- **Act** 发布目录为 `/home/work/apps/weknora-web-chat-recovery-0212/`，记录见 `verified.json`。保留前一版前端镜像和原 Compose；待回退目标、运行镜像和配置仍符合本批时，可在该目录执行 `python3 deploy.py --restore`，只恢复前端。本批未执行回退、未操作生产、未推送 GitHub。

## 0211 第211批－修复 Web 智能体断线恢复与结果提示（修复，2026-12-03）

- **Plan** 正式服 `192.168.95.82` 的 PostgreSQL 和服务日志只读确认：有连接中断后答案仍入库、上游 `429` 限流及空答现象；早期失败日志不足，不推断其根因。只改主站 Web 智能体前端，保留向用户询问、审批、暂停和答复后续跑。
- **Do** 复用 SSE 续流与消息历史，按本轮助手消息 ID 或原请求 ID 恢复，不自动重发问题。更新本轮时保留追加消息；停止、切会话或开始新一轮后丢弃旧恢复结果。展示工具等待耗时、恢复中、状态未知和明确限流；保留收到的正文和产物，继续接收错误后的持久化完成事件。
- **Check** 前端 190 项专项测试及 Vue 类型检查通过，覆盖首包前断线、续流不可用后回填、超时不串轮、`429`、空答及产物、提问审批后的暂停和续跑；`git diff --check` 通过。
- **Act** 本地提交；未修改正式库、后端、部署配置或模型重试策略，未推送或发布，本次修复尚未在线上验收。

## 0210 第210批－部署飞书全部与勾选授权到测试服（测试发布，2026-12-03）

- **Plan** 将0209批更新部署到专用测试服，由用户完成真实飞书授权验收。
- **Do** 从 `f41253e` 导出同一份源码构建前后端；核对带 AnyDoc 的后端、前端修订、增量还原和上传摘要。仅更新 `192.168.24.143` 的前后端，保留旧镜像和 Compose，无迁移、不清理旧备份。
- **Check** 固定提交的构建及 Go 专项通过，前端保留原有大包提示；回读镜像、二进制、应用及前端资源、健康及 schema 均符合预期。页面直连 200，两种匿名授权请求均为 401。原个人授权等受保护摘要和其他容器未变；最终磁盘约剩 1.13 GiB。
- **Act** 将实际修订、证据和回退入口记入测试发布说明。未代用户授权、未操作生产、未推送 GitHub。

## 0209 第209批－支持飞书全部授权与勾选授权（功能，2026-12-03）

- **Plan** 在「我的飞书连接」提供全部、勾选两个授权入口，只给可申请的「待你授权」项加复选框；不扩大对话补授权，不绕过应用或资源权限。
- **Do** 全部模式读取当前应用开放的用户权限，勾选模式重新校验所选项；旧客户端仍按文档范围申请。复用扫码和浏览器回调，浏览器大批量授权可继续确认；同账号的有效原授权仅在飞书返回本次与旧权限均完整时更新。去掉页面配置下载按钮，保留下载 API 及应用缺项提示。
- **Check** 前端连接、权限及国际化 29 项测试和 Vue 类型检查通过；合成浏览器验证默认无勾选、鼠标与键盘跨组选择、两种授权及列表刷新。Go OAuth、飞书 CLI、智能体工具和飞书处理器专项通过；新增用例覆盖无效选择、拒绝、部分同意、原权限保留、不同账号和浏览器分批。增量 lint 无问题。
- **Act** 更新个人连接设计说明并本地提交；从固定提交构建并验证测试发布另记，真实飞书授权由用户验收。不推送、不操作生产。

## 0208 第208批－部署飞书全部权限列表到测试服（测试发布，2026-12-03）

- **Plan** 将0207批部署到专用测试环境；本人飞书账号和真实授权留给用户验收。
- **Do** 从 `b19b6f6` 构建前后端，核对 AnyDoc 构建配置、本地增量还原和上传摘要。仅切换 `192.168.24.143` 的前后端，保留前一批镜像和 Compose；无数据库迁移，未新增整库备份。
- **Check** 同提交前后端构建、Go 回归和合成浏览器验收通过。回读测试服镜像、二进制和前端资源，与构建产物一致；连接页本机直连 200，受保护接口匿名 401。schema 保持 `158` 且干净，原个人授权等受保护摘要、CLI 和其他容器未变。测试夹具仅整理行长，复跑专项和增量 lint 通过，不改变已发布业务源码。
- **Act** 补充实际版本和镜像级回退入口。未代用户授权、未操作生产、未推送 GitHub。

## 0207 第207批－展示飞书应用的全部用户权限（功能，2026-12-03）

- **Plan** 仅扩大「我的飞书连接」的权限列表，不扩大一键扫码、配置下载或对话补授权；应用未开通或资源拒绝仍不发个人授权链接。
- **Do** 复用应用权限元数据查询，在连接状态中附带已开放的用户权限；列表按文档、消息、日历、审批等分组，按现有个人授权记录区分状态，保留文档权限缺项提示。未知业务分类归入其他权限，不展示仅应用身份的权限和续期标识。
- **Check** 前端权限与国际化 18 项测试和 Vue 类型检查通过；Go OAuth、飞书 CLI、智能体与处理器的飞书专项通过。合成数据覆盖非文档显示和计数、不扩大扫码、应用或资源拒绝不渲染链接。
- **Act** 更新连接设计说明，核对差异并本地提交；固定提交构建及测试服发布另记，真实授权由用户验收。

## 0206 第206批－部署飞书按需授权到测试服（测试发布，2026-12-03）

- **Plan** 接续0205批，先将飞书连接页面和按需补授权部署到用户专用测试环境，真实飞书功能由用户验收。
- **Do** 从 `c5dbdff` 导出同一份源码构建前后端，核验二进制增量本地还原及上传摘要。在 `192.168.24.143` 备份数据库、配置和旧镜像，仅更新前后端，沿用 CLI 1.0.98，不迁移数据库。
- **Check** 回读实际前后端镜像、二进制、静态资源和健康状态；连接页可访问、新补授权接口 GET/POST 匿名返回 401。schema 仍为 158 且干净，原授权等受保护摘要和其余容器未变。备份目录校验通过，未进行完整恢复演练。
- **Act** 记录上线版本和回退入口；未代用户授权或读写真实文档，未更新生产或推送 GitHub。

## 0205 第205批－精简飞书连接并支持按需补授权（功能，2026-12-03）

- **Plan** 精简「我的飞书连接」并列出真实文档权限；智能体遇到个人缺权时提供本次授权入口，应用未开通和资源拒绝分别提示，不扩大到其他业务域。
- **Do** 保留账号、文档权限和工作文件三块，权限按业务分组折叠。解析固定 CLI 的文档权限错误，从已开通的替代项中选一项缺失权限，对话展示服务端请求。请求绑定用户、工作空间、应用，有效期十分钟且仅能发起一次；扫码或浏览器确认后校验同账号及新旧权限再更新授权。不迁移数据库，不自动重试或放宽写入确认。
- **Check** Go OAuth、CLI、智能体、HTTP/SSE、路由、容器与模型上下文测试通过，固定 CLI 容器隔离测试通过，增量 golangci-lint 无问题；前端 27 项测试和 Vue 类型检查通过。合成浏览器验收确认三块布局、权限折叠、账号菜单、单项申请与授权后计数刷新。未操作真实飞书账号或文件。
- **Act** 更新飞书 CLI 设计说明并在本地提交；测试服发布及实际运行核验单独记录，真实授权和业务操作留给用户验收。

## 0204 第204批－完成飞书文档授权测试服更新（测试发布，2026-12-03）

- **Plan** 接续0203批，按用户要求先更新 `192.168.24.143`，只做发布核验，真实扫码及文档操作由用户验收。
- **Do** 核验测试专用会话、固定提交 `d32e4d8`、发布包摘要和候选镜像；备份数据库并保留原配置、镜像，仅切换前端和后端，沿用CLI镜像，不迁移数据库。
- **Check** 固定提交前后端构建、专项Go测试、全仓扫描的增量golangci-lint（0项问题）、前端26项测试和Vue类型检查通过。测试服回读镜像、二进制、静态资源、服务健康和匿名访问状态符合预期，schema仍为158且干净；个人授权、知识记录身份和数据源配置等受保护摘要一致，其他运行容器未重启。备份可列出目录，未做完整恢复演练。
- **Act** 在《飞书 CLI 测试发布》补充当前版本、证据和回退入口；未代用户登录、扫码或执行文档操作，未推送GitHub或操作生产。

## 0203 第203批－统一扫码申请全部文档用户权限（功能，2026-12-03）

- **Plan** 用户将全部飞书业务授权收敛为文档相关完整权限，继续使用既有企业应用与本人扫码，数据源和智能体共用个人授权。排查测试服此前创建文档失败的99991679：应用已开放用户身份 `docx:document:create`，旧数据源授权未确认该项；错误中的替代scope不能解释为必须同时满足。
- **Do** 新增文档专用设备／浏览器授权入口，仅申请应用已开放的文档用户scope及续期权限，不拼入旧消息、日历等授权；保持原数据源授权路径。按官方CLI八个文档域111项用户scope快照及应用额外文档权限分别核验应用缺项、个人缺项和完整授权状态；旧scope未知时保留绑定，部分同意不覆盖原grant。工具箱与智能体显示真实缺项，提供不含凭据的飞书后台批量导入JSON，更新工具描述和设计说明。
- **Check** OAuth、CLI、智能体工具、Feishu handler专项及路由／容器／模型上下文测试通过；前端26项与类型检查通过。真实Vue浏览器配合合成接口验收旧授权警告、扫码完成、应用缺项不误报完成及JSON下载。测试服只读核验当前158项用户scope，官方文档基线尚缺两项思维笔记及一项幻灯片截图权限；未代用户扫码、修改应用权限或执行文档写入。全仓库增量golangci-lint期间本机WSL出现WSAETIMEDOUT，未取得静态检查结果；检查新增Go行宽后修正一处测试长行，不把检查发起记作通过。
- **Act** 按仓库规则核对并本地提交；测试服尚未切换，仍为3171b0f／schema158。已准备固定提交构建与无迁移发布脚本，等待恢复WSL构建通道；重启会中断既有本地服务，已向用户说明并请求确认。后续发布结果单独记录，不推送GitHub或操作生产。企业应用新增权限仍需管理员在飞书后台导入、按要求开通发布，再由本人扫码；代码不会绕过应用审批或资源权限。

## 0202 第202批－完成飞书CLI测试发布与运行核验（测试发布，2026-12-03）

- **Plan** 沿用用户明确的测试发布授权与第0201批固定产物，目标仅为 `192.168.24.143`。用户提供堡垒机凭据后按连接技能保存DPAPI，排除专用tmux进程继承的过期WSL互操作环境，重新核验work账号、主机名和IP；未连接生产或推送GitHub。
- **Do** 确认测试服仍为0868d54、schema157，校验全部上传包及增量还原二进制。保留旧镜像／Compose／环境配置，演练scope列up/down/up事务回滚并比较原授权；停app完成数据库备份后正式升级158。仅更新同提交 `3171b0f1871cf1f0247e548a4a8efbe9928d822f` 的前后端并增加CLI1.0.98镜像，复用原应用密钥文件与Docker socket挂载，仅增加 `FEISHU_CLI_IMAGE`。发布目录 `/home/work/apps/weknora-feishu-cli-test-0201/`，详情见《飞书CLI测试发布》。
- **Check** 实际镜像修订、后端二进制、616项非挂载应用资源及242项前端静态资源逐项匹配；运行时配置保留。后端healthy、前后端重启0，schema158且非dirty。知识记录身份、数据源、原个人授权、模型／MCP／角色／Skill等配置摘要一致，原MCP资源改造表不存在，其他容器未变化。首页、新入口及脚本200，匿名新增接口401；临时验证会话下连接、工具列表和个人文件接口通过，验证令牌随后删除。实际应用元数据含158项用户scope且设备授权发起成功，实际appuser通过socket运行官方CLI帮助成功；未代用户扫码、调用付费模型或执行飞书文档写入。数据库备份602,903,993字节、SHA-256为 `68a4543ca90fd4725b28e2537f0ed9211811ee04668359c333e2bc8e6227f44e`，目录可读，未完整恢复演练。
- **Act** 测试发布完成，记录及回退入口已保存并本地提交。用户可在工具箱扫码，再启用智能体飞书CLI；真实用户权限下的文档增删改查仍待本人授权后验收。本次实际运行源码为3171b0f，日志提交不作为新发布版本；保留专用测试连接，不修改生产或GitHub。

## 0201 第201批－准备飞书CLI测试发布，等待堡垒机认证（测试发布准备，2026-12-03）

- **Plan** 用户明确要求将第0200批部署到专属测试服 `192.168.24.143`，并指定 `weknora-cloud-connect` 技能。核对本地分支 `codex/feishu-cli`、工作区干净，功能提交为 `3171b0f1871cf1f0247e548a4a8efbe9928d822f`。本轮授权不含生产或GitHub推送。
- **Do** 按技能显式选择test，连接及状态返回 `credential_unavailable`；确认当前Windows用户的堡垒机DPAPI凭据文件不存在，未尝试其他环境或绕过认证。已打开本机隐藏输入终端运行 `save-password`，等待用户录入。并行从同一Git提交导出隔离源码，构建带anydoc的后端、前端及标注完整修订的CLI镜像，准备后端增量包、617项应用资源、242项前端文件与逐包SHA-256清单。发布材料位于本机 `.standard-runtime/feishu-cli-test-0201/`，不包含真实凭证。
- **Check** 固定提交的后端构建和飞书CLI／OAuth／智能体工具三包回归通过；前端构建通过，保留现有大包提示。新CLI镜像的真实容器帮助、用户身份dry-run、工作文件及跨用户隔离集成通过，后端增量包本地还原后与完整二进制摘要一致。后端SHA-256为 `245717020897bf678d48d81dfab67efbb0870546d75f7ad286bd111cd6b1592d`；源码归档SHA-256为 `3bed407c3ceca4c7c18b0667f899c9e8b3ef5ef7264989ebdec7fe88071e2c0d`。首次前端构建早于解包完成而缺少资源，完整解包后重新构建通过。测试服尚未登录，不能据此声明远程版本、备份、迁移或功能已通过。
- **Act** 本地提交本条实际进度；测试发布未完成，服务器尚未改动。恢复凭据后按同一test环境清理失败会话并重新连接，核验账号／主机／IP与当前运行版本，完成配置和数据库备份、迁移演练、更新、实际产物及服务回读后再记录发布结论。后续继续使用上述固定提交的产物，不以本条日志提交冒充已部署版本。

## 0200 第200批－统一个人飞书连接与智能体CLI工具（功能，2026-12-02）

- **Plan** 用户确认工具箱新增“我的飞书连接”扫码入口、智能体工具配置新增“飞书CLI”；复用数据源现有统一企业应用，所有业务操作按当前扫码用户的实际飞书权限执行，共享智能体不得借用创建者授权。仅实现本批需求，保持第0197批恢复后的MCP基线；本轮未授权GitHub推送或线上发布。
- **Do** 增加个人连接状态／扫码／轮询／补充授权／断开／工作文件接口和页面，数据源保留原同步配置并关联统一连接入口。复用现有加密个人grant与刷新逻辑，从应用元数据筛选用户scope，新增PG158／SQLite75保存授权scope，不重建旧授权。智能体显式勾选后注册官方CLI发现与执行工具，按版本帮助判定风险、沿用写入确认，原生API始终确认，确认后复核身份与会话。固定官方CLI1.0.98与两架构归档摘要，独立短期非root容器仅注入当前用户短期令牌，按用户及空间隔离工作卷；支持本会话文件复制与结果下载。补充Compose环境透传及《飞书CLI与统一个人连接》说明，未保存真实应用凭证。
- **Check** OAuth、工具注册／确认／身份复核、当前用户接口、数据源相关服务回归通过；容器／路由／模型上下文及SQLite完整数据库测试通过。真实官方Linux CLI镜像构建及容器集成通过，验证帮助、个人身份dry-run、文件读写下载和跨用户隔离，未调用真实飞书业务。Python执行器3项、前端相关76项回归通过，最终连接／工具箱／国际化24项复验及类型检查通过；真实Vue页面配合合成授权走通二维码、授权成功与断开确认。前后端构建及Compose配置核对通过，前端保留现有大包提示。扩大handler检查中的 `TestPutTenantParserConfigAdminPreservesRedactedSecrets` 预期200实际400，已在未改基线同环境复现；专项通过不表述为全量通过。修正新增代码的行宽与导出注释后，最终增量golangci-lint为0问题；完整暂存差异、UTF-8与凭据检查通过。
- **Act** 本地完成本批代码、测试、中文说明及提交，不推送、不创建PR、不部署服务器。部署需独立CLI镜像、Docker socket及统一应用配置；真实扫码、应用权限与用户有权／无权文档的业务联调待部署后验收，持续事件监听不在本轮短期执行模式内。本机容器直连GitHub下载失败，沿用已有代理取得并核对官方归档；直连未成功，未修改VPN规则。

## 0199 第199批－补充网络故障直连测试与持久化规则（协作规范，2026-12-02）

- **Plan** 用户在内网开发并开启VPN访问国外网络，已确认先直连测试、成功后为目标配置持久化直连的处理要求，授权更新项目AGENTS.md。
- **Do** 在根目录AGENTS.md的项目约束中加入已确认条款：网络连接故障先绕过代理测试，直连成功后识别生效客户端及配置，备份后仅为精确域名或IP添加持久化直连规则并验证；保留已有规则，区分认证／权限问题，配置方式不明时报告具体阻碍。
- **Check** 核对新增条款与用户确认文本一致，检查完整差异、UTF-8及换行格式和差异空白；本轮仅更新两份文档，未针对具体目标测试或修改VPN配置，无需运行业务测试。
- **Act** 按仓库规则本地提交本批规范与记录；后续遇到符合条件的网络故障按新增条款处理，本轮不推送或部署。

## 0198 第198批－关闭已撤销的MCP改造PR（GitHub协作，2026-12-02）

- **Plan** 用户要求继续撤销GitHub仓库上的对应PR，范围为本次文档资源关联与MCP返回改造PR #16，沿用第0197批恢复后的代码和服务器基线。
- **Do** 实时确认PR #16仍打开且未合并，来源为 `codex/document-assets-mcp`、head为 `c9447c85728514e1a542ff77a678a06dacb383d0`，目标为main；按本轮明确授权将状态改为closed，保留分支及提交历史。GitHub连接器返回404后，使用本机现有GitHub登录与代理完成操作，凭据未输出或入库。
- **Check** 关闭后重新读取PR和main：PR为closed、merged=false，head未变化；远程main仍为 `0868d54ac886f5540c7111cd87868046d62c6501`，操作前后一致。本轮仅关闭未合并PR及补充本地记录，无业务代码改动，不重复构建或部署。
- **Act** PR地址：https://github.com/reterwang/weknora2.0/pull/16 。本地提交本条记录，继续以第0197批恢复基线接收后续需求；本轮未推送本地日志提交。

## 0197 第197批－撤销MCP文档资源改造并恢复main基线（回退，2026-12-02）

- **Plan** 用户明确要求撤销截图红框之后全部MCP知识返回改造，本地代码及部署过该改造的服务器恢复至 `0868d54ac886f5540c7111cd87868046d62c6501`，之后再提供新需求。先阅读项目协作、近期进度、服务器及发布文档，保留原分支、业务资料、文件和个人授权。
- **Do** 初始工作区干净，原 `codex/document-assets-mcp` 停在 `c9447c8`；保留该分支及全部历史，新建 `codex/rollback-mcp-20261202` 从指定提交继续，业务源码和原有文档与目标提交一致，仅本变更日志补充历史及本批记录。核验24.143当前为 `8f20dbb`、schema158后，备份当前数据库与配置，复用第0194批同提交且重新核对摘要的原镜像恢复app／frontend；适配器本已是目标提交，无需重启。事务执行第158迁移的原始逆向SQL，删除新增document_assets表（回退前1630条关系）及MCP输出格式字段，恢复schema157和改造前APP_EXTERNAL_URL；不回写整库旧备份，不删除原有知识、文件或资源绑定。
- **Check** 通过本机已有代理实时回读GitHub `refs/heads/main`，仍为完整目标SHA；直连GitHub失败、连接器404后未据此推断远端状态。实际三组件修订均为 `0868d54`，后端二进制SHA-256为 `5c8cb6f6eaf4d3796f96fde6a389da3d52645494ef2c89097e41283f17b1199e`，612项应用资源、241项前端及18项适配器文件按原清单核对（挂载配置单独保留）。schema为 `157|f`，新增表／字段不存在，应用healthy、重启0，适配器健康200；登录页、智能体页、入口脚本200，匿名API401。知识、分块、资源、原MCP配置、账号角色、Skill、飞书授权等受保护数据摘要一致，挂载不变，其他容器未变化。真实MCP初始化、工具列表及read_document通过，工具不含本批新增output_format，返回原版document结构；匿名请求401，临时只读验证端点已删除，无付费模型调用。恢复前完整备份728,989,978字节、SHA-256为 `b0a4e0dc6cc2a41d48d7e1b8ee354ca9055f081a319717d1f98e6aca5175813f`，pg_restore目录可读，未完整恢复演练。首次镜像预校验因docker run未保留标准输入而失败，补上-i后通过，失败发生在停服和数据变更之前；后续审计脚本传输超过tmux单消息上限，改为分段发送后完成，不影响已恢复应用。
- **Act** 测试服回退完成，受限证据及备份位于 `/home/work/apps/weknora-mcp-rollback-0197/`，含执行脚本、配置前后、数据摘要、verified.json及mcp-smoke.json；旧镜像和本次回退前数据继续保留。按仓库规则仅将本日志本地提交，不推送、不改写GitHub历史、不操作PR #16；该PR中的方案本轮已撤销，未经后续需求确认不重新部署。既往记录表明改造只发布24.143；本轮正式环境连接返回credential_unavailable，未实际重验或更改正式环境，不能宣称所有远程服务器均已实测一致。后续需求以当前恢复基线继续。

## 0196 第196批－发布文档资源关联并完成MCP真实验收（测试发布，2026-12-02）

- **Plan** 按用户明确授权，先推送功能并创建PR，再更新24.143和定向补齐确定关系；保留其他环境、业务原文、文件和授权，不猜配缺失附件。
- **Do** 已创建PR #16，正常追加性能与历史副本修复，最终功能提交 `8f20dbb`。从同提交构建AnyDoc后端及前端，备份后只替换app／frontend，数据库升至158。9批预览与令牌应用后，PRD库125篇主文档形成1625条关系（1607图片、18附件）；QA库2篇检查无新增项。仅“智能客服Ai”启用文档格式，测试APP_EXTERNAL_URL改为自身8081 origin，避免资源落到正式域名HTML。缺失项留报告，未修改原文、删除历史文件或重跑图片模型。
- **Check** PG157→158→157→158隔离演练、SQLite完整数据库包及新增迁移回归通过；最终功能提交GitHub Go／前端全量、lint和Docker构建全部通过。实际前后端修订 `8f20dbb`、二进制和241项前端／应用资源摘要匹配，schema `158|f`，健康与匿名拒绝通过，受保护业务、个人绑定和其他容器一致。真实MCP返回截图文档两张JPEG并实际GET200，即使其图片索引为0；附件归并及下载200、原问题hybrid返回4篇文档、legacy及跨库拒绝通过。首次批量预览超时、历史双副本和外部URL错指均定位修正并复验；未运行完整外部Agent或付费问答。最终586,849,599字节数据库备份可读，未完整恢复演练。
- **Act** 发布证据与恢复边界见《文档资源关联测试发布与验收》，最终目录 `/home/work/apps/weknora-document-assets-0195-r4/`。391处来源附件缺入库子项、372处未解析引用可能重叠，保留待确认清单，不视为全部历史资料已恢复。补记发布结果后正常推送同一PR并更新说明，保持打开等另一位开发者评审，不合并、不发布生产。

## 0195 第195批－文档图片附件实体关联与MCP文档返回（功能，2026-12-02）

- **Plan** 用户确认从输入到输出的完整关联方案，附件正文允许检索并归到主文档；明确授权修改、推送GitHub创建PR，随后发布24.143测试服并定向补齐确定的存量关系。生产和历史资源删除不在本批范围。
- **Do** 从实时核对的 `origin/main=0868d54` 建立独立任务分支。新增PG158／SQLite75关系表及按来源版本校验的服务，复用既有文件目录、存储和授权；清洗目录需明确勾选，精确引用和飞书双向来源身份可自动关联，缺文件／冲突进入预览清单，人工确认与事务令牌支持定向补齐。修复飞书裸token与HTML图片链接，保留同字节不同来源及目录路径身份。新增知识库关联界面和不启动worker的运维预览／应用子命令。MCP按端点选择文档返回格式，原端点默认legacy；文档模式在召回前约束主文档和有效附件，图片／附件命中归并并保留证据，原图链接不依赖OCR；Wiki取可信结构化来源，不从可编辑正文推测归属。
- **Check** 关联／引用／MCP／飞书核心／仓库／容器／路由／类型专项、相关服务和处理器及Wiki工具回归通过，SQLite迁移升降升通过，前端类型检查及67项上传／目录／国际化／MCP配置回归通过。真实Vue配合隔离合成接口走通预览、缺失引用提示、保存及人工选择交互；前端正式构建通过，保留已有大包提示。扩大检查中的租户配置400、外网URL／沙箱DNS失败已在未改主线同环境复现；不放宽权限或修改无关实现。157→158隔离数据库升降升演练通过，原技能目录摘要一致；最终增量lint、同提交构建及部署／补齐实测另记，不以本条作为上线凭证。
- **Act** 本地提交实现、设计说明和测试专用发布脚本后，按用户本轮明确授权推送独立分支并创建以main为目标的PR，不合并。测试发布仅更新app／frontend，保留适配器及其他服务、运行配置和个人授权；从PR同一功能提交构建，备份后迁移158，再只对目标知识库预览并应用可靠关系。PR地址、实际产物、备份、补齐数量与MCP实测写入后续记录。

2026-12-02迭代：PR #16已创建。首次测试发布的实际修订为 `4eef661`，迁移158、产物及个人绑定核验通过；QA库2篇资料检查无关联项，PRD首批预览因逐引用反复解析全库来源元数据达到时间限制，未写入该批PRD关系。只终止该预览子进程，主服务保持健康。将元数据改为单次扫描缓存并预计算当前附件集合及单主文档判定，2000资源／40引用单次基准由4.207秒降至0.095秒；关联与MCP回归通过。优化单独提交并正常更新同一PR，再从新提交构建发布，保留首次发布、失败预览和备份证据。

后续真实验收：优化版补齐9批，初次关联123篇PRD、3061项资源。截图样本存在独立源图与正文提取图的双份历史资源；按同一明确图片子项身份合并，引用合并且优先保留提取副本，不按文件名或猜测内容合并。MCP新增只针对有效主文档关联及独立文件绑定的原始附件读取，通用文本资源改写仍维持exports限制。补充回归验证原始附件可用且通用原文件不开放。GitHub后端全量仅发现5个SQLite用例仍断言74，实际迁移75；更新预期为本批新增版本，不修改迁移或放宽检查。最终运行版本及数量以发布记录为准。

## 0194 第194批－测试服对齐远程main并评估MCP图片方案（测试发布与分析，2026-12-02）

- **Plan** 先不修复MCP图片问题，将24.143对齐远程main，保留配置、授权和恢复方式，再比较代码与配置方案。
- **Do** 回读远程main为 `0868d54`，复用已核对同提交源码与构建，更新app／frontend／adapter，数据库156升至157；未修改图片业务实现。
- **Check** 三项实际修订与main相同，二进制及前端／适配器摘要匹配，schema为 `157|f`，健康与匿名拒绝检查通过；受保护配置、个人绑定及其他容器一致。569,422,353字节数据库备份可读，未完整恢复。专项与隔离升降迁通过，样本图片索引仍为0。
- **Act** 独立本地提交 `7cd4edb` 记录先前发布，保留原分支及服务器 `/home/work/apps/weknora-main-test-0194/` 证据。本条补入主线后续功能记录以保持上下文，不重复发布或推送上一批的独立分支。

## 0193 第193批－统一待合并PR、本地文档与正式发布准备（合流，2026-12-01）

- **Plan** 用户明确要求将本轮盘点的有效本地改动及全部未合并PR合入main，并发布官方域名 `xkhub.zhuanspirit.com`。范围包括PR #10～#14；已关闭且被#14替代的#1不重复引入。保留业务资料、账号、个人授权、服务器配置、原stash和旧分支，从最终GitHub main同一提交构建并回读。
- **Do** 从最新 `origin/main=75a6b50` 建立 `codex/release-all-20261201`，以合并提交保留五个PR的历史，变更日志冲突按不同标题合并保留。提取旧stash中的知识生产身份／更新方案及演示文件改名，补入95.82历史对齐和19条遗漏发布记录；服务器说明整理为本项目连接与发布入口，其他服务清单和个人配置继续保留本地。旧飞书实现及旧迁移不重新叠加。补齐工具模型上下文策略与平台会话读取授权的detach决策；修正旧权限／模型默认配置／会话归属测试夹具、图片追踪替身和浏览器DOM适配，保留现行产品权限；字号改为等值设计令牌。CLI CI通过bash执行未标记可执行的检查脚本，保留依赖升级。
- **Check** 官方95.82当前app／frontend／adapter均为 `75a6b50`，数据库157且无dirty，连接身份与Compose位置已核验。CLI1297项及vet通过，前端全量2577项通过、3项环境跳过；本地Go全量19677项通过、vet、desktop容器测试、标准构建、前端类型检查和增量lint通过。首轮暴露的历史权限断言、缺少夹具表／有效模型、过短网络时序及图片错误追踪替身均逐项定位并修正，未修改接口授权以迎合测试。GitHub前端测试通过后类型检查触及默认2GiB堆限制，前端workflow显式设置6GiB再复验。正式发布尚未执行，不将本条提交视为上线成功。
- **Act** 已创建总合并PR #15，检查通过后以merge方式合入main，使#10～#14提交均在main历史；回读最终main后才构建正式产物。正式脚本 `scripts/deploy/official-release.py` 锁定95.82当前基线、数据库157及最终main，重建三个服务的全部项目应用文件，保留第三方运行依赖、业务挂载和公司SSO配置，仅增加飞书统一应用的受限只读凭据文件。发布前备份数据库、配置和适配器状态，按实际资源摘要和健康接口验收，发布结果写入后续记录及服务器受限核验材料。

## 0192 第192批－测试服发布统一Skill管理并核验（测试发布，2026-12-01）

- **Plan** 按用户授权更新PR及专属测试服24.143，保留旧业务数据、个人授权、知识库处理任务和飞书免填凭证；不发布正式域名服务器、不替用户修改业务Skill或Loop。
- **Do** 从同一组合提交 `7b0ff481dd1af06bf41b536ad1027e13efc36ea9` 构建AnyDoc后端、前端和适配器；先备份数据库、Compose与适配器私有状态，再仅切换三个服务。前端传输超时后从确认断点续传；后端差分还原后完整SHA-256与本地一致。发布脚本曾因变量／挂载数组顺序变化两次自动回退，已修正为完整键值和按目标排序比较，复用验证后的备份与原产物发布成功。
- **Check** 组合版364项Go专项、94项前端回归、类型检查、标准及AnyDoc构建、10项旧适配器回归通过。实际三项修订均为 `7b0ff48`，后端二进制、241项前端及16项适配器文件摘要匹配，后端／适配器健康、重启0，首页与脚本200、匿名API401；数据库仍 `156|f`，受保护业务配置、技能版本、飞书授权和适配器个人绑定均一致，其他容器不变。数据库备份539,382,239字节且可列目录，适配器归档153,600字节；未完整恢复演练。独立PR的GitHub全量前端16项、Go含子测试52个失败名称与main真实日志分别完全一致，无新增失败；远端lint及Docker构建通过，不宣称全量CI通过。
- **Act** 测试更新已生效，实际镜像、备份摘要与恢复入口见 `docs/deployment/Skill管理测试发布.md`；服务器 `/home/work/apps/weknora-skill-management-0190/` 保留 `verified.json`、`final-verified.json` 和受限备份，恢复只切换旧镜像和Compose且有后续版本保护。将发布记录及脚本核验修正同步到PR #13，不合并。用户可用已开启该工具的智能体在测试服验收新建／更新流程；真实模型及远端Forge发布仍待本人验收。

## 0191 第191批－保留测试服既有功能并组合Skill更新（测试准备，2026-12-01）

- **Plan** 用户授权提交PR并更新24.143；测试服当前为 `8d98317`，保留知识库处理任务、飞书免填凭证及现有长任务能力，不把尚未合流的功能写入本次独立PR。
- **Do** 第0190批独立PR #13已创建，head为 `265ba30`，base为 `75a6b50`、22个文件、可合并。另从测试服准确基线创建本地 `codex/skill-management-test`，移入同一功能；解决适配器调用分支、个人创建服务及变更日志冲突，保留旧接口及测试版本实现，用包装层增加创建后回读；未引入主线其他功能或迁移。
- **Check** 组合源码364项Go专项及标准构建通过，包含Skill、Zloop、处理任务及飞书回归；对应旧适配器10项测试通过。保留脚本、资源、飞书凭据文件挂载和权限；前端正式构建与AnyDoc构建从本条提交继续执行，结果另记。
- **Act** 本地提交组合源码后从同一提交构建前后端及适配器，测试发布前备份当前配置、数据库和适配器状态；PR保持独立，不将测试组合分支推送为产品PR。部署后回读修订、所有文件摘要及业务配置，完成状态另记。

## 0190 第190批－统一智能体Skill创建与平台内更新（功能，2026-12-01）

- **Plan** 用户确认将创建与更新整合到现有Skill工具，并修复正式会话暴露的技能包存储读取、跨沙箱传文件和笼统错误；授权提交PR及发布专属测试服24.143，不更新正式域名服务器，不修改已有业务Skill或Loop。
- **Do** 保留 `create_personal_skill` 标识与原勾选，同一工具支持创建、查找、读取原始包、准备草稿、发布回读；复用现有目录权限和版本账本，保留稳定ID、脚本、参考及二进制文件，按基线修订阻止过期覆盖，同调用草稿去重。技能包读取使用资源实际绑定后端，不删除隔离校验。Zloop调用增加服务端复制本会话文件到适配器相对路径，沿用原读取范围与会话绑定；适配器提示持久工作区、必需文件和脱敏校验原因。平台发布与远端Forge候选／发布明确区分。设计与测试发布脚本同步更新，无新增数据库迁移。
- **Check** 218项Go专项、34项前端回归、前端类型检查、标准后端构建和增量lint通过，lint为0问题；适配器13项通过。覆盖原始包保留、只读与越权拒绝、版本冲突、发布重试／回滚、实际后端选择、会话文件复制、相对路径及缺失manifest。适配器一次并行复验遇到既有150ms时序夹具失败，单项及全组重跑通过，未改业务行为或放宽隔离。首次Go检查缺依赖缓存，接入既有模块卷后通过；静态检查发现的格式／行宽已修正。未用真实用户模型修改业务Skill，未替用户发布远端Forge。
- **Act** 在最新已核对 `origin/main=75a6b50` 上准备独立 `codex/skill-management` PR；按已核对提交组合测试服既有处理任务及飞书免填凭证版本再构建发布，实际镜像、版本、备份和验证结果在后续批次补记。GitHub代理恢复后已拉取主线；本批提交不等同测试发布完成。

## 0189 第189批－提交飞书免填凭证独立PR（GitHub协作，2026-12-01）

- **Plan** 用户明确要求将飞书统一应用及免填凭证改动推送GitHub并提交PR，目标为main；保留测试服部署，不合并或重新发布。
- **Do** 通过现有代理拉取并回读 `origin/main` 为 `75a6b50`。从最新主线创建 `codex/feishu-shared-credentials`，只移入本地第0187／0188批功能及测试发布记录，保留原 `codex/feishu-unified-app` 与测试源提交 `8d98317`；不重复纳入尚未合入的处理任务PR #11。仅变更日志冲突，完整保留主线历史；补充使用合成数据的页面截图和PR说明，密钥不入库。
- **Check** 对照原功能提交核对业务文件字节一致，完整PR差异仅含飞书相关文件及记录，差异空白检查通过，真实应用ID／密钥与本地生成物均未进入PR。以最新主线为基线的飞书核心／Wiki／个人授权及服务／处理器Go专项、标准后端构建、前端类型检查、76项数据源／国际化回归、Vite构建及增量lint全部通过，lint为0问题，保留既有Vite大包提示。截图使用隔离接口合成数据。测试服既有产物与真实设备授权就绪验证复用第0188批证据；真人扫码及真实同步仍待本人验收，本轮未连接服务器或重跑授权，未重跑全仓检查。
- **Act** 正常推送独立任务分支，已创建 PR #12：https://github.com/reterwang/weknora2.0/pull/12 。创建后回读head为 `d8cd05d0603af4f7e4b0c0fc38413cb985fed668`、base为 `75a6b507b55e044c0a70a8ae065407dea70ce982`，16个文件、可合并，标题／正文／来源目标均核对一致。远端lint模块检测成功，Go lint、前后端检查和Docker构建仍在运行，不视为通过。本条结果补记单独提交后正常推送同一PR，最终head以远端回读为准；保持打开等待另一位开发者评审，不合并、不修改测试或域名服务器。

## 0188 第188批－测试服启用飞书统一应用（测试发布，2026-12-01）

- **Plan** 将用户确认的免填App ID／App Secret流程先更新专属测试服24.143，沿用旧数据源、个人授权和公司SSO，不更改其他连接器、不推送GitHub。
- **Do** 从 `8d98317e02cb04a87ddaea60a8bdde04576627f9` 构建AnyDoc后端和前端，备份后仅替换app/frontend。服务器配置统一设备授权应用，密钥仅用受限文件只读挂载，不写入源代码、静态包、二进制或新数据源。已有凭证继续使用原应用，不批量重新授权或同步。详见《飞书统一应用测试发布》。
- **Check** 实际运行修订、后端二进制及241项前端文件摘要匹配，后端健康、重启0，首页／知识库入口／脚本200、匿名接口401，数据库仍156且无脏标记；旧飞书配置及个人绑定、账号角色、沙箱等受保护摘要一致，其他容器不变。运行容器中读取密钥并请求飞书设备授权成功，错误码0；未将设备码或令牌输出。Go飞书专项、类型检查、76项前端回归、增量lint及正式构建通过；真实Vue隔离接口确认无两项输入框且二维码可生成。真人扫码、父链接和实际同步待本人验收，未代授权。526,167,118字节数据库备份目录可读，未完整恢复演练。
- **Act** 测试更新完成，本地提交发布记录，应用源提交仍为 `8d98317`，不推送。服务器 `/home/work/apps/weknora-feishu-unified-0187/` 保留受控凭证、原配置、旧镜像、备份和带后续版本保护的恢复脚本；恢复不覆盖在线数据库和个人授权。本次未连接或更新域名服务器。

## 0187 第187批－飞书数据源免填应用凭证（功能，2026-12-01）

- **Plan** 用户确认移除飞书知识库数据源填写App ID、App Secret的流程，后台使用指定统一应用，个人账号仍需扫码授权；已有数据源保留原应用与个人绑定，不批量重绑，先更新24.143测试服，不推送GitHub。
- **Do** 从测试服在用 `58e36f8` 的对应源码分支继续，新增独立服务端统一设备授权应用配置及只读密钥文件支持；复用原抽屉二维码、个人授权和续期，不影响公司SSO或飞书登录。新数据源配置不保存共享密钥，授权／父链接校验均在服务端选取统一应用；已有凭证继续按原身份解析。前端隐藏该连接器的应用凭证、替换／删除操作及管理员配置提示，保留名称、个人授权与父文档测试。密钥不写入前端、代码或文档。
- **Check** 飞书核心、Wiki、个人授权及服务／处理器定向Go回归通过，覆盖统一设备应用不依赖回调、配置缺失失败关闭、个人／空间隔离、无密钥入库及旧应用保留。前端类型检查及76项数据源／国际化回归通过；真实Vue配隔离接口确认两个输入框均不存在且扫码二维码仍可生成；增量lint通过，0问题。初轮旧用例仍以编辑应用密钥模拟授权失效，已按新的连接器切换场景调整复验。正式构建、真实应用授权就绪及部署结果另记。
- **Act** 在 `codex/feishu-unified-app` 独立本地提交，再从同一提交构建前后端、备份并只更新24.143；原处理任务功能保留，不把GitHub最新主线中的其他功能或迁移带入该测试实例。应用密钥仅写测试服受控文件，以只读挂载提供给后端；本批不代用户扫码或触发全量同步。

## 0186 第186批－提交知识库处理任务 PR（GitHub协作，2026-12-01）

- **Plan** 用户明确要求把已完成并发布测试服的知识库处理任务提交GitHub PR，目标为 `main`；本轮不合并、不更新部署。
- **Do** 经现有代理实时拉取主线 `75a6b50`，在 `codex/kb-processing-tasks` 正常合流，业务代码自动合并，仅解决变更日志冲突。保留主线0178～0180批，将本地原0178～0182顺延为0181～0185；服务器历史发布目录和归档标识保持原值。PR覆盖任务入口、持久处理记录及失败恢复、配套测试和真实部署／存储后续记录。
- **Check** 完整差异核对仅含本任务和本分支已有的相关记录，差异空白检查通过；合流后Go服务／处理器／路由／类型定向回归、容器包编译、后端标准构建、前端类型检查、23项相关回归及Vite构建通过。增量lint首轮并发检查达到8分钟超时，输出0问题但退出失败；利用已完成缓存单独复跑通过，0问题。使用合成数据补充当前前端截图，未改业务代码。原测试服应用来源仍为 `58e36f8`，复用原产物证据；真实登录交互及模型恢复未验收。本轮未连接服务器、未执行迁移或重跑模型任务。
- **Act** 正常推送现有任务分支并创建 PR #11：https://github.com/reterwang/weknora2.0/pull/11 。创建时回读head为 `ffd32eb666b19abb239ece96c67066ff1f0cd56c`、base为 `75a6b507b55e044c0a70a8ae065407dea70ce982`，38个文件、可合并，标题／正文／来源和目标核对一致。远端lint模块检测成功，Go lint、前端检查／Docker构建及后端检查仍在运行，不视为通过。本条结果补记单独本地提交后正常推送同一PR，最终head以远端回读为准；保持打开等待另一位开发者评审，不合并、不发布。

## 0185 第185批－独立定时检查测试服存储阈值（自动化，2026-12-01）

- **Plan** 用户要求单独建立定时检查：测试服存储超过70%才盘点缓存等可清理内容，否则结束。执行频率及自动清理尚未收到选择，采用每天北京时间09:00、仅检查并报告的默认方案；不将先前单次清理授权扩大为周期删除授权。
- **Do** 通过Codex应用工具创建并启用独立定时任务「测试服存储超过70%检查」，ID为`70`，绑定本地WeKnoRA项目。任务每次按 `weknora-cloud-connect` Skill 显式连接并核验24.143测试环境，先读根文件系统使用率，小于或等于70%即结束；严格超过70%才盘点Docker、缓存、临时文件和历史发布目录，核对在用镜像、按需沙箱镜像、挂载及配置，输出有依据的候选和容量估计。正常或重复无变化时安静，仅超标出现有意义变化、失败或需要操作时通知。
- **Check** 创建工具返回ACTIVE，随后回读任务卡片及实际保存配置，核对独立任务类型、项目路径、每天09:00计划、阈值和只读边界一致；未重复已有两项无关自动化。本批没有手动执行服务器探测或清理，不将任务创建视为首次运行成功。官方说明页读取失败，以应用工具返回及实际保存配置确认本次创建结果。
- **Act** 本地提交本批记录，不推送GitHub。任务在本机Codex环境运行，依赖本机可执行与堡垒机认证可用；需要动态口令或连接失败时报告并停止，不能当作未超标。后续可按用户选择调整频率或操作范围，当前任务不自动删除文件或镜像。

## 0184 第184批－回收测试服备份与旧镜像（运维，2026-12-01）

- **Plan** 用户进一步明确确认：回收测试服旧镜像、数据库备份、历史发布包及归档，仅保留当前服务及在线业务数据。本批替代第0183批的备份和回退材料保留范围，沿用已核验的 `work@192.168.24.143` 测试会话，未连接生产。
- **Do** 根据13个运行容器、实际挂载、对应服务的Compose来源和沙箱配置核对保留范围，显式回收20种旧镜像及4个历史复制别名；保留当前服务使用的11种镜像及新建沙箱所需基础镜像，共12种。删除4270个历史文件，逻辑大小10,269,599,417字节，包含约6.73GB备份及校验材料、历史发布包、第0183批归档和旧构建副本。保留原路径下仍被挂载的配置、当前Compose、授权及全部数据卷；未使用全量数据卷清理、未拉取升级镜像或重启服务。
- **Check** 删除清单全部执行，无文件变化跳过或镜像删除失败；历史候选文件无残留，仅保留运行配置与本批审计记录。13个容器的ID、镜像、启动时间、重启数及挂载一致，11个数据卷名称一致，25项在用文件SHA-256一致；模型、MCP、空间成员、沙箱、工具配置及账号角色摘要一致，数据库仍`156|f`。首页、实际处理任务页、入口脚本、后端健康200，匿名API401。可用空间由1,255,419,904增至约21,320,679,424字节，本轮净增约18.7GiB，最终约19.9GiB可用，50GiB系统盘使用率由98%降至61%；运行中占用会波动。
- **Act** 仅本地提交本批记录，不推送GitHub。服务器 `/home/work/apps/weknora-storage-cleanup-0181/` 保留删除明细、保留镜像清单及配置／服务核验摘要，已移除临时完整环境变量快照，不保留业务备份。第0183批归档、恢复入口和历史回退材料均已按新授权回收，旧发布记录不能再作为可用恢复材料；后续使用保留的当前镜像、实际运行配置及原业务数据卷。测试专用连接保留。

## 0183 第183批－清理测试服历史构建存储（运维，2026-12-01）

- **Plan** 用户确认仅清理 `192.168.24.143:8081` 所在测试服的构建缓存、临时文件及无用镜像，保留业务数据、配置、授权、全部备份和必要回退材料；按指定 `weknora-cloud-connect` Skill 建立并核验测试会话。
- **Do** 盘点50GiB系统盘，初始可用143,224,832字节，构建缓存为0。核对容器及发布引用后，显式移除3个无标签旧构建镜像，不清理有名称镜像或数据卷。逐文件核验并移除57份历史前端／资源展开目录：25份复用原压缩包，32份新增压缩归档，保留12,916个文件的SHA-256、原路径、权限及所有者和不覆盖现存路径的恢复脚本。业务备份、在用配置、所有有名称镜像和用途不明文件保留，未部署或重启服务。
- **Check** 16份原备份共6,734,388,212字节，清理前后完整SHA-256一致；519项配置摘要核对通过，其中30项历史展开配置副本保存在已校验归档。在对挂载顺序归一化后，13个容器的ID、镜像、启动时间、重启数及挂载一致，11个数据卷保留。首页、实际处理任务页、入口脚本和后端健康200，匿名API401，数据库仍`156|f`，后端源修订仍`58e36f8`。分别从原压缩包及新增归档完整恢复229、227个文件，内容及原权限核验后移除验证目录；未重跑模型任务或完整恢复数据库。最终可用约1.18GiB，较初始净增约1.05GiB；在线运行中的磁盘占用会波动。
- **Act** 仅本地提交本批记录，不推送GitHub。服务器 `/home/work/apps/weknora-storage-cleanup-0180/` 保留实际清理明细、前后摘要、归档、恢复验证及 `restore-expansion.py`；恢复某历史目录需先按该目录README核对登记原路径，恢复展开目录不等于应用回退。系统盘仍约98%使用，后续构建前检查容量，未更改备份或回退材料保留策略。测试专用连接保留。

## 0182 第182批－测试服发布知识库处理任务（测试发布，2026-11-30）

- **Plan** 按用户授权只更新24.143测试服，保留业务数据、配置、个人授权和原有其他组件，不推送GitHub。
- **Do** 从 `58e36f8fa0f89ba04379cfa44f8f8913b43aa69a` 构建配套前后端，备份后发布；处理任务入口位于知识库设置图标右侧。构建上下文和本地基镜像引用的兼容问题均在切换前修复；最终不更换已校验的功能产物。详情见《知识库处理任务测试发布》。
- **Check** 实际运行修订、后端二进制及241项前端文件匹配，后端健康、重启0，首页／任务页／入口脚本200，匿名接口401，数据库仍156且无脏标记，受保护配置、账号角色、沙箱及其他容器一致。只读确认存量失败记录可用，未新建恢复任务或调用模型。Go专项、前端类型、23项回归、增量lint和构建通过；Vue隔离接口交互通过。云端登录页未取得认证，Windows控制通道不可用，真实登录交互及模型恢复未验收。512,600,650字节数据库备份目录验证可读，未完整恢复演练。
- **Act** 已部署，仅本地提交发布记录和脚本兼容修复；应用运行源提交仍为 `58e36f8`。服务器发布目录保留配置、备份、旧镜像、摘要核验和带后续版本保护的恢复入口。旧展开二进制经完整解压／哈希核验后归档，发布后清理构建缓存，保留业务及备份，最终可用约271MiB；后续发布先检查容量。用户可刷新测试服，从知识库设置右侧进入处理任务并在解决模型配额后按需验收恢复。

## 0181 第181批－知识库处理任务与失败恢复（功能，2026-11-30）

- **Plan** 用户确认在知识库设置图标右侧增加处理任务图标，查看该库导入、同步及后续处理，支持失败恢复；复用原页面、组件和权限，完成后仅发布专属测试服24.143，不推送GitHub。
- **Do** 新增知识库任务页及三个受权限保护的接口，复用持久处理记录、同步日志、任务状态、TDesign表格／抽屉和处理时间线，区分成功与部分失败，支持筛选、分页和刷新。新上传与同步保存批次；历史缺失明确标注。独立恢复任务读取服务器原图，补做失败OCR／描述或摘要，保留成功结果及旧失败事实；按文档、空间、原文与解析批次隔离，限制重复提交、执行租约和旧任务写入，完整重建及重新同步各自确认。无数据库迁移，管理员全局队列保留。细节见《知识库处理任务与失败恢复》。
- **Check** Go服务、处理器、路由、类型及容器构建相关专项通过，覆盖隔离、重复提交、原文更新、处理中拒绝、部分图片失败、历史状态及提交失败；前端类型检查、23项国际化／上传／时间线／分页回归及增量lint通过。真实Vue配隔离接口验证列表、失败详情、确认提交和同步页。检查过程发现的类型、测试夹具及格式问题已修正。模型额度未调整，未自动重试存量模型任务；真人模型恢复和登录后的云端验收与部署结果另记。
- **Act** 在 `codex/kb-processing-tasks` 本地提交实现，从同一提交隔离构建前后端后发布 `192.168.24.143:8081`，不改域名服务器。发布前保留备份和恢复材料，回读运行修订与实际产物；本条不代表部署完成。

## 0180 第180批－联合验证 Zloop 与 IM 合流（GitHub 合流，2026-11-30）

- **Plan** 合并 PR #6、#7、#8、#9，排除 Dependabot，仅以 GitHub `main` 对齐的提交更新 82 单机，不调整回源或其他环境。
- **Do** 在隔离工作树保留四个 PR 的合并历史。选域接口接入合流后的错误映射，不改变鉴权；显式选域只走指定域长任务，清除选择后恢复按需发现。
- **Check** 前端定向、类型、构建、断网适配器测试及 SQLite 74 迁移通过；前端全量失败与主线相同。已修复首次构建的函数改名冲突和回归发现的选域标记冲突；最终构建、Go 回归与部署回读另行核验。
- **Act** 发布前先核对 `main` 修订，预演 PostgreSQL 157 和适配器 SQLite 升级并备份，再更新应用、前端和适配器。真人 Zloop 取数、技能导入和飞书机器人回包单独验收。

## 0179 第179批－在输入框显式选择 Zloop 查数业务域（功能，2026-11-28）

- **Plan** 在输入框 `@` 右侧增加业务域图标和提示，不用 `/` 唤醒、不用 Skill 代选；原批次只开 PR。
- **Do** 读取本人可用业务域，发送明确的域 ID 和问题正文；同一对话保留选择，可更换或清除。合流后复用第 0175 批长任务轮询，确认返回域与选择一致，并只读核对本轮原文；不重发、不切域。沿用个人绑定和会话标识，无 CLI 升级。
- **Check** 原 PR 在模拟接口验证选择、清除、首问和追问；固定 CLI `0.0.110` 的断网夹具验证 `163 → 163 → 7` 每轮只发一次且保留表格原文。联合版本的检查另行记录。
- **Act** 原 PR #9 的 `0171` 与技能导入重号，顺延为本批。真人授权查数仍需独立验收，不将夹具视为已取生产数仓数据。

## 0178 第178批－修复内置 IM 会话归属（修复，2026-11-27）

- **Plan** 线上飞书事件已到达，但 IM 新建会话未写入归属，后续按工作区 IM 身份查不到会话，消息未进入问答队列。本批仅提交修复 PR。
- **Do** IM 私聊和话题会话创建时写入当前工作区 IM 运行身份。仅在映射仍有效且与当前渠道、工作区、智能体匹配时，按需补写旧会话的空归属与未知来源，保留会话 ID 和历史；只有会话确实删除或不存在时才回收映射。不改通用会话鉴权、飞书配置或库表结构。
- **Check** 本地 SQLite 使用真实会话和消息服务、模拟模型和飞书适配器：新私聊两轮回复与落库、旧话题跨成员续聊、角色与工作区隔离、冲突映射不变、已删除会话重建均通过。`internal/im/...` 全部通过；扩大检查仍有主线已有的会话权限断言及 `PlatformSessionRead` 上下文登记失败，不在本批修改。
- **Act** 基于 GitHub `main` 的 `9e0b77c` 在独立工作树提交。原 PR #8 的第 0175 批与 Zloop 长任务重号，合流后顺延；正式上线后需用已配置机器人确认私聊首问和追问均收到回复。

## 0177 第177批－更新 Zloop 发现与长任务 PR（GitHub 协作，2026-11-30）

- **Plan** 用户明确要求将已完成的本地修复更新到 GitHub PR，继续保留测试服发布和域名服务器不更新的边界。
- **Do** 通过现有代理拉取并核对 `origin/main` 仍为 `9e0b77c`；确认 PR #7 尚未合并，远端分支 `8fe1b15` 是本地长任务分支的祖先。正常快进推送 `39af17c`、`f068ae6` 到现有 `codex/zloop-auto-discovery`，将 PR 标题改为「功能：支持 Zloop 按需发现与远端长任务跟踪」，重写说明以覆盖两项功能、配套更新要求、测试部署及实际验收边界。
- **Check** 推送后 GitHub 回读 head 为 `f068ae6742f622b92afcb2c4638cff255769a006`、base 为 `9e0b77c00a656924621b06ce13bfbb221214a961`，23个文件，可合并，标题、正文和分支核对一致。完整差异及 `git diff --check origin/main...HEAD` 通过，功能源码未再修改，复用第0172～0176批定向回归、15项适配器测试、增量lint、构建及31.12秒测试服隔离验证结果。远端 lint 模块检测通过，Go lint、后端和前端检查仍在运行，不视为通过；未重新跑全仓或真实模型取数验收。
- **Act** PR 为 https://github.com/reterwang/weknora2.0/pull/7 ，保持打开等待评审，不合并。本条仅记录 GitHub 同步，本地提交后正常推送到同一 PR；最终 head 以远端回读为准。本次未连接或更新任何部署环境，测试服历史发布来源仍为 `39af17c`。

## 0176 第176批－仅测试服发布 Zloop 长任务修复（测试发布，2026-11-27）

- **Plan** 按用户授权只更新 `192.168.24.143:8081`，不推送 GitHub、不更新域名指向的95.82服务器；保留授权、配置与业务数据。
- **Do** 从第0175批提交 `39af17c9de41831b34ab03511a41ee35406dc303` 构建 AnyDoc 后端与适配器源码包，备份后仅替换两个服务，前端原容器保留。无应用数据库迁移，适配器私有 SQLite 新增任务表。发布证据、产物及恢复脚本见 `docs/deployment/Zloop远端长任务测试发布.md`。
- **Check** Go定向回归、15项适配器测试、增量lint及正式构建通过。线上回读两项镜像修订、后端二进制及17项适配器应用文件一致；首页、智能体页、入口脚本200，匿名接口401，服务健康、重启0，数据库仍156且无脏标记，受保护业务摘要、个人绑定、配置、沙箱和其他容器一致。在实际适配器中运行31.12秒隔离前台进程并输出超过原限额的过程信息，最终答案完整返回，业务调用0次；首轮夹具因 `/tmp` noexec 停止，独立临时目录复验通过，安全设置未改。未执行真实模型取数验收。数据库备份目录可读，未完整恢复演练。
- **Act** 测试更新已生效，本地提交本批记录，不推送。服务器 `/home/work/apps/weknora-zloop-long-0175/` 保留504,043,268字节数据库备份、153,600字节状态归档、实际校验及有后续版本保护的恢复脚本。按哈希核验清理可完整还原的历史及本批展开二进制副本，保留旧镜像及所有备份；最终可用约635 MB，后续先检查容量。真实用户可在测试服原智能体发起同类分析验收。

## 0175 第175批－修复 Zloop 远端分析长任务处理（修复，2026-11-27）

- **Plan** 用户要求修复30秒超时、重试／取消和过程输出过大导致的长任务异常，仅更新专属测试服 `192.168.24.143:8081`，不推送 GitHub、不更新域名指向的95.82服务器。
- **Do** 新增适配器持久任务状态、签名归属隔离及调用去重，持有同一前台 CLI 增量流，只提取明确完成后的最终答案；中断及重启最多续接两次，不重新提交问题。工作台程序跟踪任务并显示取数状态，保留待用户输入与取消确认；错误返回恢复说明，过程输出与最终答案预算分开。应用无新增数据库迁移，适配器私有 SQLite 新增任务表。实现及边界见 `docs/design/Zloop远端长任务处理.md`。
- **Check** Linux 隔离 Go 客户端、Agent及工具层定向回归、增量 lint 通过；15项适配器回归通过，覆盖签名、隔离、重放、恢复、待输入、进程流和大过程输出。首轮源码归档未完成导致检查提前失败，归档完成后重跑通过；lint发现的格式及提示词行宽已修正复验。未使用真实员工授权重跑业务取数；正式构建及测试服发布另行回读记录，不将本条视为部署完成。
- **Act** 在独立 `codex/zloop-long-tasks` 分支本地提交实现；从同一提交构建后端及适配器，核对目标身份、备份、运行产物和恢复材料后只发布24.143，结果续记。不推送远程仓库。

## 0174 第174批－提交 Zloop 无关键词发现 PR（GitHub 协作，2026-11-27）

- **Plan** 用户明确要求将本批代码推送远程并提交 PR，以 `main` 为目标，保留当前两台测试部署。
- **Do** 拉取并确认 `origin/main` 仍为 `9e0b77c`，检查 `codex/zloop-auto-discovery` 的完整差异仅包含第0172、0173批功能、测试、文案和发布记录。正常推送任务分支，创建 PR #7「功能：开启 Zloop 后无需关键词即可发现业务工具」，说明两台部署及真人模型对话待验收的边界。
- **Check** 创建时远端回读 head 为 `3f129afe5eba475724e5b00cdda723856db496f8`，base 为 `9e0b77c00a656924621b06ce13bfbb221214a961`，10个文件、可合并；标题、正文、来源及目标分支均核对一致。完整差异检查通过；复用27项Go、7项适配器、18项前端、类型检查、增量lint及构建结果，代码未再修改。远端CI单独读取，不将启动或排队视为通过。
- **Act** PR 为 https://github.com/reterwang/weknora2.0/pull/7 ，保持打开等待评审，不合并。本条单独本地提交后同步到同一任务分支；两台测试实例继续运行功能提交 `728942f`，记录更新不重复部署。

## 0173 第173批－两台测试服发布 Zloop 无关键词发现（测试发布，2026-11-27）

- **Plan** 按用户确认将第0172批部署至 `192.168.95.82:8081` 和 `192.168.24.143:8081`，保留各自配置、个人授权、沙箱及业务数据，不推送 GitHub。
- **Do** 从提交 `728942f79b25bd98281d5788e183a2d5dbdb1e99` 构建 AnyDoc 后端、前端和适配器应用源码，依次发布95.82及24.143，仅替换三项服务。两端旧版本分别为 `9e0b77c`、`f94f4e5`，24.143同时取得主线已合入的Zloop历史导入及远端会话标识修复；无新增应用数据库迁移。先保留数据库、配置及适配器状态备份，实际镜像见 `docs/deployment/Zloop无关键词发现测试发布.md`。
- **Check** 两端回读完整修订一致，后端二进制、235个前端文件及16个适配器文件逐项匹配；首页、智能体页及入口脚本200，匿名接口401，后端／适配器健康且重启0。数据库仍 `156|f`，受保护业务摘要、其他Compose服务、运行配置、沙箱开关和个人授权绑定一致。27项Go定向、7项适配器、18项前端检查、类型检查、增量lint及正式构建通过；真人模型无关键词业务对话尚未验收。备份目录可读，未完整隔离恢复数据库。
- **Act** 两台更新已生效，服务器 `/home/work/apps/weknora-zloop-discovery-0172/` 保留包摘要、备份、实际核验和带后续镜像／配置保护的恢复脚本。95.82首次在切换前因root无法读取适配器私有目录停止，改用服务账号后继续成功。24.143逐项校验保留包和重复二进制后释放空间，未清理业务数据、备份或旧镜像。本地提交本批记录，不推送、不替既有智能体启用工具。

## 0172 第172批－开启 Zloop 后允许无关键词发现工具（功能，2026-11-27）

- **Plan** 用户确认增加“仅开启开关就自动发现”的兜底，并更新到 `192.168.24.143:8081` 和 `192.168.95.82:8081`。以当前云端主线 `9e0b77c` 开发，保留明确禁用、个人授权、空间及会话隔离和写操作确认。
- **Do** 在 `internal/zloop/intent.go` 移除本轮必须出现 `zloop` 的条件，非空请求可使用智能体已选的 Zloop 工具，明确拒绝仍禁用。更新模型提示词，按业务诉求和上下文判断是否发现及调用；不要求知识库说明类问题调用业务工具。同步中英文配置说明，保留关闭开关及快速问答限制，暂停恢复沿用保存的本轮许可。
- **Check** Linux 隔离环境五个包共 27 项定向回归及增量 lint 通过，覆盖无关键词、连续追问、开关关闭、明确拒绝、快速问答、恢复及原授权隔离；适配器 7 项兼容性测试通过。前端 18 项国际化和历史筛选检查、类型检查通过。首轮未挂载依赖缓存而停止，挂载后通过；lint 的一处提示词行宽已修正并复验。未调用真实业务接口或付费模型，正式构建及发布结果另记。
- **Act** 在 `codex/zloop-auto-discovery` 本地提交实现；不推送 GitHub。两台主机身份已核验，当前分别运行 `f94f4e5` 和 `9e0b77c`，数据库均 `156|f`。从本批提交构建配套产物，核对实际版本、备份及回退材料后部署；部署结果另记，不以本条认定发布完成。第0171批为独立本地对齐记录分支，未纳入云端主线。

## 0171 第171批－在工具箱导入 Zloop 个人技能（功能，2026-11-27）

- **Plan** 按确认的 Demo，在「工具箱 → 技能管理 → 添加技能」加入「从 Zloop 导入」。沿用本人授权，只列本人可导入的已发布技能，支持搜索、分页和多选；取消无写入，已导入和同名项整行置灰、不可选。不要求用户手动下载、打包或上传，本批做到 PR 为止。
- **Do** `deploy/zloop-adapter/` 复用验签、工作区策略及隔离 CLI，以短期句柄绑定用户、工作区、授权修订和源技能版本；确认后才下载，业务镜像复用 Landlock 隔离并清理临时目录。`internal/handler/zloop_skill_import.go` 与个人技能服务复用原生校验、归档及初始修订，管理员导入也归本人；PostgreSQL `157`、SQLite `74` 增加按工作区／用户／来源的活动记录唯一约束。导入不覆盖、不自动同步，不迁移账号授权或执行脚本，原 ZIP／来源入口保留。
- **Check** Go 导入、个人技能和 SQLite 定向回归及 Go 格式检查通过，本地差异 lint 未在验证窗口内完成。隔离 PostgreSQL 16 验证 `157` 升级、回退、重升、去重与隔离。适配器本地镜像构建和 10 项回归、前端 92 项定向测试、类型检查和构建通过。正式 Vue 页面用本地夹具验证授权提示、加载、置灰、取消、搜索分页、版本变更、确认回显及失败提示。Windows 前端全量与 `9e0b77c` 同为 19 项失败，失败集合相同。真实 CLI 只读验证了本人列表、简介搜索及指定版本下载，未向真实工作台写入技能。
- **Act** 基于 `origin/main` 的 `9e0b77c` 建立独立任务分支 `codex/zloop-skill-import`，提交后只推任务分支并提 PR。不合并、不部署；灰度前要用实际账户联验配套前端、应用、适配器与数据迁移。

## 0170 第170批－补齐 Zloop 远端调用的会话标识（修复，2026-11-27）

- **Plan** 修复工作台调用 `zloop chat remote` 缺少会话标识、未能提交远端问数的问题。本批仅提交 PR，不合并、不部署。
- **Do** 在 `deploy/zloop-adapter/` 根据已验签的人员、工作区和工作台对话生成稳定的 `--agent-session-key`，供远端发起和同一会话的续接等命令使用。调用者不可覆盖；个人授权、业务路由和只读历史接口不变，无需迁移。
- **Check** 新增签名 MCP 回归先失败后通过，覆盖会话复用、跨用户／工作区／对话隔离及拒绝自定义标识。断网 Linux 容器的 7 项适配器测试通过；实际 CLI `0.0.110` 不再因缺少标识退出，在无凭证夹具中推进至鉴权阶段。
- **Act** 基于 GitHub `main` 的 `7982f9e` 单独提交；PR 创建后停在评审。未创建真实远端会话、未取数；上线验收须确认业务 `7` 的查询结果实际回传，30 秒适配器上限另行验证。

## 0169 第169批－评审个人技能创建并同步 Zloop 主线（GitHub 合流，2026-11-27）

- **Plan** 按用户要求先评审个人技能创建 PR #4，确认无阻塞后合入 `main`，本批不部署。
- **Do** 在隔离工作树将包含 Zloop 导入的 `55778f6` 合入任务分支，只解变更日志冲突、顺延个人技能记录并对齐测试发布文档引用，保留两项功能和主工作区改动。
- **Check** Go 1.26.11 工具和服务定向回归通过（排除既有依赖外网的模板测试），覆盖个人归属、只读／确认、同名保护、重试和原 ZIP 更新。前端 69 项定向回归、类型检查、构建及提交差异检查通过。原 PR 与当前主线相比，前端均有相同 16 项全量 CI 失败，Go 未新增失败且少一项目录测试失败；合流后的远端检查和评审以 PR 回读为准。未做真实模型对话验收。
- **Act** 更新原 PR，按其确切提交评审并通过 GitHub 合入；并发冲突或事务失败留下未被技能引用的归档是后续清理项，不影响归属和同名保护。本批不发布到服务器。

## 0168 第168批－同步主线并提交个人技能创建 PR（GitHub 协作，2026-11-26）

- **Plan** 用户明确要求为个人 Skill 创建功能推送任务分支并提交 PR，目标为远程 `main`；不合并 PR，不更改两台测试部署。
- **Do** 拉取远程 `fba256c`，在 `codex/personal-skill-create` 正常合并最新主线，保留已发布功能提交和历史；只解决变更日志冲突，保留主线第0162批记录，个人技能实现和测试发布现为第0166／0167批。补充工具配置截图及 PR 说明，修整本任务新增 Go 代码的行宽、导出说明及格式，复核完整差异。
- **Check** 对比最新主线确认 PR 只含本任务。合流后 Go 工具／服务层专项、39项前端回归及类型检查通过，差异检查通过；构建及两机产物核验沿用已发布版本证据。差异 lint 首轮发现3处 gofumpt 格式，已按仓库配置格式化并复验；最终 lint 和远端检查结果在 PR 中回读。真人模型对话创建仍未验收，不将 CI 启动或 PR 创建写成全量检查通过。
- **Act** 本地记录准备推送与 PR 创建，结果由远端回读确认；合并须另一位开发者评审并完成必需检查。测试服务器仍运行 `f94f4e5`，本次不重复部署主线修复。

## 0167 第167批－两台测试服发布个人 Skill 创建工具（测试发布，2026-11-26）

- **Plan** 按用户授权将第0166批更新至 `192.168.24.143:8081` 和 `192.168.95.82:8081`，保留原添加技能及其他业务配置，暂不推送 GitHub。
- **Do** 通过堡垒机分别核验目标身份，从独立提交 `f94f4e50971c2ef8089ce8afe5b04ad6e3c9d86c` 构建配套前后端，先发布 95.82、再发布 24.143。仅替换 app/frontend，保留配置及数据库备份，无迁移，未替现有智能体启用工具。发布细节见 `docs/deployment/个人Skill创建测试发布.md`。
- **Check** Go 新增与兼容性专项、前端类型检查、构建、39项技能及国际化回归通过；本地真实页面配模拟接口验证默认关闭、勾选和取消后的最终工具集合。两机回读修订一致，二进制 SHA-256 及233项静态文件校验通过，首页／智能体页／入口脚本200，匿名相关接口401。后端健康、重启0，数据库156且无脏标记，既有数据摘要、其他容器、运行配置及沙箱开关一致。旧构建器和受限配置读取问题均在切换前停止；95.82静态目录权限403触发自动恢复，修正后重发通过；24.143基础镜像引用解析问题在切换前修正。数据库备份目录可读，未完整恢复；未验收真人模型对话创建。
- **Act** 两台测试实例已更新。服务器 `/home/work/apps/weknora-personal-skill-0162/` 保留备份、失败证据、最终核验及带后续版本保护的恢复脚本，不自动覆盖在线数据库。只本地提交记录，不推送；主工作区既有改动完整保留。

## 0166 第166批－智能体可选创建个人 Skill 工具（功能，2026-11-26）

- **Plan** 用户确认在每个智能体的工具配置中新增默认关闭的“创建个人 Skill”，保留原添加、上传、更新和历史版本，并部署至 `192.168.24.143:8081` 和 `192.168.95.82`；暂不推送 GitHub。
- **Do** 从两台测试实例一致的 `e4a4fcc` 建立独立分支 `codex/personal-skill-create`，新增工具目录、前端勾选及文案和会话写入工具。服务端只创建当前网页用户的个人资源，管理员不升为内置；复用文本校验、存储和初始修订，拒绝同名覆盖，稳定调用标识实现重试去重，无新增迁移或沙箱依赖。细节见 `docs/design/智能体创建个人技能.md`。
- **Check** 新增个人归属、共享智能体执行空间隔离、同名保护、重试、管理员个人、非网页身份拒绝及原 ZIP 更新兼容测试；工具及确认规则专项通过。原技能选择／添加更新与国际化 39 项回归、前端类型检查通过。扩展 Go 回归排除一项依赖外网 DNS 的既有模板目录测试后通过；隔离容器无网络导致其失败，未修改该测试。最终构建和两机发布核验另记结果，不将本条视为上线凭证。
- **Act** 独立本地提交实现和验证，不推送；保留主工作区既有暂存及未提交飞书改动。从此提交构建配套前后端并保留旧镜像、配置供恢复，运行版本和验收见后续发布记录。

## 0165 第165批－导入 Zloop 历史会话并在工作台续聊（功能，2026-11-26）

- **Plan** 用户确认原型后，在「我的对话」加入本人 Zloop 会话导入；不用本机文件，不重复导入，导入后使用原生会话和上下文。
- **Do** 接入个人授权和适配器签名接口；先按日期及关键词加载候选，确认后才读可见问答。按用户、工作区和来源去重，以事务写入原生会话和消息，保留时间及轮次，不导入附件、工具和运行状态，不回写 Zloop。已导入行置灰且不可选；结果页和侧栏可以打开续聊。替换独立交互原型，不新增应用数据迁移，适配器兼容已有状态库。
- **Check** 本机 CLI 实测列表与搜索返回结构及正文分页字段；隔离适配器和 Go 定向回归通过，覆盖签名、跨用户／工作区、句柄过期、并发去重、分页失败不落库，以及已有问答进入原生模型上下文构建。前端定向测试、语言检查、类型检查和构建通过；真实 Vue 页面用隔离夹具复验授权提示、筛选、跨页选择、置灰、失败重试和打开原生会话。原 PR 与主线前端 CI 均有 16 项存量失败，改用项目样式变量后，本地复跑的字号字面量计数恢复到主线的 47。未进行 82 本人授权或正式模型续聊验收。
- **Act** 在 `codex/zloop-history-import` 提交。仓库管理员授权免人工评审，直接经 PR #3 合入 `main`，技术检查仍如实记录；按已核对的 `main` 提交发布到 `192.168.95.82`，不改其他主机、不切域名。以 GitHub 和服务器实际回读为准。

## 0164 第164批－禁用已导入的 Zloop 会话候选（评审，2026-11-26）

- **Plan** 导入列表保留「已导入」记录，但整行置灰、不可选择；不影响打开会话续聊。
- **Do** 为已导入项显示静态标题和禁用复选框，不纳入选择与计数；保留重复导入跳过的兜底逻辑。
- **Check** 本地浏览器实测预置项及刚导入的候选均置灰，点击不改变选择计数，未导入项仍可选。结果页可打开已导入会话，侧栏可打开并继续模拟对话。
- **Act** 仅提交到本地原型分支，待评审通过后再实现真实导入。未推送、未部署。

## 0163 第163批－Zloop 历史会话导入交互原型（评审，2026-11-26）

- **Plan** 从 `origin/main` 建独立功能分支，先评审工作台内选择并导入本人 Zloop 会话、在原生会话里继续业务的流程，不做本机文件上传方案。
- **Do** 制作独立交互原型（见原型提交 `111ac9b`），模拟侧栏入口、本人授权提示、日期及关键词筛选、翻页多选、确认、逐条结果与重试，以及在同一个聊天页面续聊。浏览器可直接打开 HTML；数据仅在页面内存中，不注册产品路由、不连接外部服务。
- **Check** 本地浏览器走通授权过期指引、筛选、跨页保留选择、取消不创建、成功／重复跳过／失败及重试。核对旧问答顺序和时间、预设追问接在同一条会话、续聊后按新活动置于当日最前；这些仅是模拟交互，不是实际的 Zloop 或模型链路验收。
- **Act** 原型保留在本地 `codex/zloop-history-import`，待用户确认后再实现和验证真实功能。未导入真实会话、未推送、未部署。

## 0162 第162批－修复飞书合流 PR 的回归检查（修复，2026-11-25）

- **Plan** 修复 PR #2 相对 `f119c2d` 新增的测试和 lint 问题，保留现有飞书授权门禁。本批到 GitHub `main` 为止，不部署、不迁移生产数据库、不改日志脱敏。
- **Do** 补齐数据源编辑器的登录态模拟、适配知识库切换后重置表单的行为；飞书全量重同步夹具模拟已绑定配置者，并断言失败确实发生在抓取阶段。扫码页改用同尺寸字号变量，按现有规则修整新增 Go 代码的格式、导出说明、错误字符串和资源关闭处理，不修改 CI 门禁。
- **Check** 前端定向 79 项、类型检查和构建通过；同环境全量测试与 `f119c2d` 有相同 19 项失败，GitHub Linux 上两者有相同 16 项失败。Go 重同步定向回归通过；对比两份原始 GitHub Actions 日志，原 PR 比主线多出的两个 Go 失败均为重同步夹具。首轮复跑余下的格式和错误字符串问题继续在本批修正；最终 PR 检查以最新提交的 GitHub Actions 回读为准。
- **Act** 在独立工作树提交并更新现有 PR；核对合入的 `main` 提交。不将本批提交或合并视为生产发布、飞书实账号及文档同步验收。

## 0161 第161批－合流主线会话功能与本地飞书功能（功能合流，2026-11-25）

- **Plan** 从 GitHub `main` 的 `f119c2d` 接续，保留 `80cfa01`、`0f5f176`、`b9d51fa`、`f119c2d` 的历史和主线已有的会话管理、项目侧栏、同空间分享与引用及模型账号权限；在其上纳入本地飞书功能，不改原工作区。
- **Do** 合入测试版 `51dfdf7` 的飞书 Wiki 个人设备扫码、单／多父文档验证和同步，以及本地平台应用浏览器授权、工作空间及企业绑定和独立的飞书扫码登录。主线会话迁移保留 PostgreSQL `154/155` 和 SQLite `71/72`，飞书改用 `156/73`，并为已占用旧编号的飞书测试版提供带前置校验的数据库桥接脚本。未纳入无关文档和演示稿草稿。
- **Check** 定向前端测试 125 项、类型检查、Vite 构建、后端构建、Compose 和 Nginx 配置检查通过。Go 飞书、数据源、会话和模型权限定向回归排除 11 项在未修改的 `f119c2d` 上也失败的会话测试后通过；前端另有 20 项临时数据源测试因缺少 `useAuthStore` 模拟未通过。隔离 PostgreSQL 和 SQLite 验证正常迁移及旧版桥接，保留合成会话、飞书授权及数据源绑定；未使用真实飞书账号或文档验收。
- **Act** 在 `codex/integrate-session-feishu` 形成独立本地提交；待确认后推送并发起到 `main` 的 PR。本批不部署。专属测试服升级前核对实际版本、停写备份并在副本演练；仅确认是旧飞书迁移占号时执行桥接。部署后以真实飞书账号验收扫码、文档权限及定时同步。

## 0155 第155批－会话侧栏项目化及同空间分享（功能与合流，2026-11-24）

- **Plan** 按确认稿组织「置顶／项目／最近」，分组可折叠，操作悬停显示，长标题滚动一次。保留个人网页会话搜索和非破坏归档，其它来源沿用原入口；分享、复制入口放在侧栏，不增加输入框控件。
- **Do** 复用个人文件夹，新增项目置顶和归档／恢复；项目归档不改子会话自己的状态。新增同空间只读问答快照、可撤销的分享链接及登录回跳，原会话链接仍仅本人可用。粘贴链接随新问题发送时，服务端鉴权后按限长摘录注入当前轮次。PostgreSQL 155、SQLite 72 持久化，更新 API 和 Swagger。
- **Check** 隔离 PostgreSQL、SQLite 升降迁和分享权限测试通过，Go 会话定向、处理器、路由及 Swagger 契约通过。前端类型检查、构建、50 项相关测试和 16 项国际化检查通过。Edge 模拟接口验证侧栏悬停对齐、折叠、长标题、项目操作、正文搜索、生成／复制／预览／撤销分享、登录回跳和粘贴发送失效提示。扩展回归仍有基线已知失败 `TestSessionManagementPropagatesStorageErrorsBeforeCleanup`，未做无关修改。
- **Act** 在 `b9d51fa` 的主线上单独合入 `fa46bee` 的会话改动，不纳入 Metabase 提交，不恢复飞书父文档同步。正式发布前用隔离环境复验，并执行 PostgreSQL 155 迁移。回退优先恢复前后端版本并保留新增数据；降迁会移除项目状态和分享快照，不作为自动回退步骤。

## 0154 第154批－收敛侠客汇发布范围（发布准备，2026-11-24）

- **Plan** 本次仅发布模型按账号开放和个人网页会话管理（含文件夹、归档及恢复），飞书父文档同步留待后续单独发布，不影响既有渠道。
- **Do** 基于 GitHub `main` 的 `0f5f176` 追加撤回 `ea14500` 的改动，保留原提交与发布历史。除变更日志外，候选目录树与 `80cfa01` 一致，含 `f573dca` 的模型权限及迁移。
- **Check** 前端 164 项定向测试、类型检查和试构建通过，后端定向测试和 SQLite 迁移通过。用生产同版本 PostgreSQL 17.11、无业务数据的结构快照和合成记录验证 `152 → 154 → 152`，确认已有模型绑定及启停不变、新模型默认不开放、归档保留消息、删除文件夹仅解除关联。
- **Act** 从本批提交构建前后端 Docker 镜像。生产发布须独立核验 `main`、运行产物、迁移、健康及访问结果；本条不作为上线凭证。

## 0151 第151批－补齐个人网页会话管理（功能，2026-11-23）

- **Plan** 沿用会话侧栏，首期加入标题和可见正文搜索、归档／恢复与单层文件夹，保留日期分组、置顶、重命名及 Markdown 复制。仅管理当前工作区本人发起的普通网页会话；渠道来源和独立助手保留原入口。用户不得删除会话或历史消息。
- **Do** 扩展会话列表和 `session-folders` 接口；PostgreSQL 154、SQLite 71 持久化归档和文件夹。归档不影响打开的会话、消息、附件和任务，删除文件夹仅将其中的会话（含已归档）移至未分类。公开删除、清空和回滚接口返回 403，移除对应界面入口，更新 API 文档。
- **Check** 会话相关 Go 定向测试、SQLite 升级及外键验证、Swagger 契约、前端类型检查、构建及 66 项相关测试通过。用 Playwright 和模拟接口验证搜索及过期响应、文件夹新建／移动／重命名／删除、原会话内归档恢复及 API 来源只读。扩展回归的 `TestSessionManagementPropagatesStorageErrorsBeforeCleanup` 在基线也失败；未跑 PostgreSQL 实例或生产验收。
- **Act** 首轮本地提交 `80cfa01`。发布前须在标准版测试环境执行迁移 154，并用不同用户和工作区确认归档、文件夹及正文搜索隔离。

2026-11-24 合流：以 GitHub `main` 的 `702a892` 为基线合并 `80cfa01`，只解决日志冲突，双方代码保持原样。合并树通过 104 项前端定向测试、类型检查、构建和 Go 会话／飞书定向测试（含 SQLite 迁移）。本次只同步源码，以 GitHub `main` 回读核验推送结果；不部署或迁移生产。

## 0150 第150批－合流飞书父文档同步与按账号开放模型（发布准备，2026-11-23）

- **Plan** 按用户确认，将飞书父文档同步、模型账号开放及配套迁移纳入同一生产发布候选。排除主工作区未提交的飞书登录、方案和文档草稿。
- **Do** 在隔离工作树合并 GitHub 已知基线 `f573dca` 和本地 `dab214f`（含 `ea14500`），只解决变更日志冲突并顺延本地批次号。逐路径核对两组代码的 Git 文件模式和内容均与原提交一致。
- **Check** 前端 185 项通过，1 项模型选择器静态断言在生产源码基线 `fb7123e` 同样失败；类型检查与 Vite 构建通过。Go 飞书连接器、父链接租户校验、模型开放接口和已有绑定专项、SQLite `70` 迁移及标准后端编译通过。隔离 PostgreSQL 17 验证 `153` 升降迁、旧模型启停保留和新模型默认限制；未用线上凭据或真实飞书父文档验收。
- **Act** 仅在隔离工作树提交。GitHub 直连和本机配置代理均不可用，未能实时回读或推送。生产 `10.40.194.71` 首页、后端健康入口均为 HTTP 200，但 `work` 会话无 Docker 发布权限。未上传、未切换服务、未执行生产迁移；恢复 GitHub 连通性并取得正式发布入口后，按生产发布规程重新核对提交、构建产物及线上版本。

## 0149 第149批－核验飞书父文档生产发布条件（运维，2026-11-23）

本地原编号 0148（`dab214f`），合流后顺延。

- **Plan** 按用户授权仅将飞书父文档同步提交 `ea14500c1b502494b9274cb30efb686d7a193bd5` 发布至侠客汇生产，排除未提交的飞书登录和文档改动。
- **Do** 通过本机现有代理实时读取并拉取 GitHub `main`；经堡垒机核对生产主机及服务入口，未修改生产。
- **Check** GitHub `main` 为 `f573dca3c20c98dd7064f4d010c9fa3bf81db18b`，两端各有一个独立提交，不能按原 SHA 快进推送；合并预检仅变更日志冲突。远端新增模型按账号开放及 PostgreSQL `153`、SQLite `70` 迁移。生产前端首页、后端健康入口均返回 200；当前会话无可用 Docker 命令且不能访问其套接字，未核验镜像和迁移状态。
- **Act** 未推送、上传或部署。待确认是否扩大本次发布范围，并核对有权限的生产发布通道；合流后重新验证、构建并逐项回读。

## 0148 第148批－飞书知识库按父文档链接同步（功能，2026-11-23）

本地原编号 0147（`ea14500`），合流后顺延。

- **Plan** 将数据源第 2 步「配置凭证」的 `Base URL` 改为飞书父文档链接，复用「测试连接」确认同步范围；不导入父页面，不因源端删除而清理已入库内容。
- **Do** 新校验接口以应用凭据读取父节点并列举直接下级；页面显示父文档名称，跳过空间和目录树选择。链接配置只保存一个资源 ID，递归同步各层下级，保留父页名称作目录并沿用定时增量更新；旧飞书范围、飞书云盘和 Lark 保持兼容。
- **Check** 本地前端编辑器和语言包 69 项测试、类型检查及构建通过。Linux 容器中飞书各连接器、父链接校验、保存凭据的租户归属校验和关闭同步删除的持久化测试通过；覆盖小范围读取、权限失败、排除父页与重复运行不重复抓取。未使用真实飞书链接或线上凭据验收。
- **Act** 更新数据源使用说明并单独提交本批代码；前后端需配套发布。未推送或部署，后续在真实可读父文档上验收权限与同步。

## 0147 第147批－按账号开放平台模型（功能，2026-11-23）

- **Plan** 从生产源码基线 `fb7123e78936` 的独立工作树实现模型按账号开放，与工作区角色和模型启停相互独立。保留已有资源绑定，不增加内置或共享智能体的开放规则，不改 Skill、MCP 或工作区权限。
- **Do** 平台管理员在模型编辑中可独立保存全选、仅选择或反选规则；全选及反选自动覆盖后续新账号。按登录账号 ID 过滤普通账号的模型列表、详情及默认模型 ID，对新增选型进行服务端校验，已有绑定不重写、不自动换模。PostgreSQL `153`、SQLite `70` 保留旧模型的开放和启停状态；新建或复制模型默认不向普通账号开放。
- **Check** 通过 Go HTTP 账号矩阵和既有绑定回归、SQLite 升降迁及相关版本化 schema 回归、隔离 PGlite PostgreSQL 升降迁 SQL 检查。前端专项 123 项、i18n 16 项、类型检查及 Vite 构建通过；另有基线选择器静态正则失败，未改该用例。更广的 Go 回归发现基线用例问题；后端完整编译受 WSL 不稳定及缺少 SQLite 开发头文件影响，未确认通过。未做真实登录浏览器或完整环境端到端验收。
- **Act** 仅在 `codex/model-account-visibility` 本地提交；未推送、合并或上线，未执行生产迁移。

## 0146 第146批－建立侠客汇生产源码基线（运维，2026-11-23）

- **Plan** 仅同步生产实际运行的当前前端、后端和自有配套组件；排除历史静态缓存、生产配置、凭据及数据。不发布或改动生产。
- **Do** 以 `0144` 构建源码树还原应用，在独立 Git 索引中补齐 Docreader `0100` 的独立源码覆盖层和 Zloop `0141` 基座。不使用原暂存区或工作区作为构建源码。保留原有协作与历史记录并新增正式发布的三方核验规则。
- **Check** `0144`、`0142`、`0141` 的归档已逐路径、字节及 Git 文件模式与构建树比较；核对线上后端二进制、306 个 PostgreSQL 迁移、230 个当前前端文件、119 个 Docreader 文件、15 个 Zloop 文件及 Langfuse 自有代理的 5 个文件。前端 47 项、Zloop Linux 隔离回归 5 项通过；保留生产依赖清单原有换行字节。未重新构建或上线。
- **Act** 基线提交后仅正常推送 GitHub `main`，回读 SHA 才确认同步。以后从同一提交构建各组件、记录不可变产物摘要，部署后逐项核对本地、GitHub 与运行产物。

## 0145 第145批－清理生产服务器磁盘（运维，2026-11-23）

- **Plan** 按用户授权清理侠客汇生产服务器的构建缓存、旧构建产物、未用旧镜像和历史数据库备份。保留在用服务、技能沙箱按需镜像、数据卷及回滚配置；历史备份先离机归档并实际恢复，再删服务器副本。
- **Do** 清空 Docker 构建缓存，核对本机副本 SHA-256 后移除 4 个旧构建文件。按容器、Compose 与按需镜像保护清单，不用强制删除或全局清理，移除 85 个闲置镜像。对 27 份历史数据库备份做加密差分传输，在本机 WSL 还原为原文件，验证后仅删除对应服务器文件。
- **Check** 27 份备份 SHA-256 全部一致，逐份在无网络、无生产挂载的隔离 PostgreSQL 中恢复成功。并发文件卷复制出现时，删除前校验停止操作，待生产基线恢复后执行。最终原有 12 个容器的身份、启动时间、镜像、挂载和 11 个卷保持不变，三个健康入口均返回 200。系统盘可用从 3.63 GiB 增至 15.36 GiB，实际净增 11.73 GiB，使用率 93% 降至 70%。
- **Act** 本机受限归档保留原始备份、SHA-256 清单与恢复记录，服务器保留回滚 Compose、发布记录及未列入清理的归档。已删旧镜像不能直接按原标签回退，需要从对应发布材料重建。只提交本条日志，不推送。

## 0144 第144批－按关键词提供 Zloop 工具（修复与发布，2026-11-20）

- **Plan** 本轮用户原话含独立的 `zloop` 时允许提供工具，由智能体判断业务调用或知识库检索。快速问答使用知识库链路。
- **Do** 后端关键词匹配忽略大小写并支持紧贴中文，沿用明确否定的拦截规则。系统提示词将 Zloop 调用限定为用户要求的业务操作或实时数据查询。北京时间 21:12 发布后端 `zloop-keyword-0144`，构建源码树为 `d3e6263dc5`。
- **Check** Go 专项和正式构建通过，覆盖原句、混合大小写、普通问句、文档提及和明确否定。线上镜像与二进制摘要一致，后端健康，数据库版本 152 且无脏标记。Microsoft Edge 可到达公司统一登录页，登录后的知识库问答与 Zloop 调用待完成真人登录后验收。
- **Act** 云端 `/home/work/apps/weknora-zloop-keyword-0144` 保存发布校验和 Compose 备份，回退目标为后端 `platform-agent-policy-0143`。

## 0143 第143批－修正已停用智能体的详情响应（修复与发布，2026-11-20）

- **Plan** 普通账号直接打开已停用的智能体详情时，应看到资源不存在。
- **Do** 智能体详情和相关操作统一识别包含停用原因的未找到错误。北京时间 20:18 将后端更新到 `platform-agent-policy-0143`，构建源码树为 `a5d01f5463`。
- **Check** 后端专项回归和正式构建通过。线上普通账号读取四个已停用智能体的详情均返回 404，列表按 ID 排除四项。同名的个人维基问答副本属于独立记录。后端健康，数据库版本 152 且无脏标记。
- **Act** 云端 `/home/work/apps/weknora-platform-agent-policy-0143` 保存发布证据与 Compose 备份，回退该修复时可恢复第 0142 批后端。

## 0142 第142批－平台内置智能体全局停用与 Zloop 按轮开启（功能与发布，2026-11-20）

- **Plan** `root` 停用平台内置智能体后，全平台停用并保留恢复入口。支持工具调用的内置智能体默认勾选 Zloop，仅在用户本轮明确要求时提供工具。快速问答直接走知识库检索。
- **Do** 增加平台停用状态及 PostgreSQL 152、SQLite 69 迁移，将 `root` 已停用的数据分析师、我的 RAG 问答、智能推理副本和维基问答副本迁入平台状态。按当前用户原始消息控制 Zloop 工具发现与执行，提示词说明使用规则。北京时间 20:10 发布前后端 `platform-agent-policy-0142`，构建源码树为 `f535c7ce08`。
- **Check** Go 专项、SQLite 迁移及回退、前端 28 项测试、类型检查和构建通过。保留既有 Vite 大包提示。普通账号线上列表、搜索与新对话选择器验证通过，四个停用 ID 的新调用均返回 404。普通知识库问答产生零 Zloop 工具调用，显式 OA 查询完成且适配器审计为 `OK`。旧详情链接的错误码由第 0143 批复验。
- **Act** 云端 `/home/work/apps/weknora-platform-agent-policy-0142` 保存发布包、变更前的停用状态与 Compose 备份。回退此批需同时还原前后端与平台停用迁移。

## 0141 第141批－上线 Zloop 智能体业务工具（发布，2026-11-20）

- **Plan** 将第 0140 批 Zloop 工具配置和业务命令发布到侠客汇生产环境，复用员工已有的授权。
- **Do** 基于第 0139 批线上源码叠加 `daa4186` 的功能改动，构建源码树 `49046c66`。北京时间 18:45 切换前端、后端和适配器到 `zloop-release-0141`，沿用 Zloop 个人授权卷与签名配置。
- **Check** Go 专项、前端 42 项专项测试、类型检查和构建通过。线上通过包摘要、镜像标识、后端二进制、230 个前端文件和健康检查。数据库迁移版本为 151，脏标记为 false。适配器在隔离状态下确认 Landlock 可执行，CLI 0.0.110 目录覆盖 24 组 330 个业务命令。上传时覆盖的第 0139 批增量包已按原 SHA-256 恢复。
- **Act** 在生产新建只读智能体「Zloop 第0141批验收」，明确禁用普通 MCP 服务并勾选 Zloop。北京时间 18:53 使用原有授权调用 `zloop_oa_approval_pending`，普通 OA 待办本页 0 条，适配器审计为 `OK`。云端 `/home/work/apps/weknora-zloop-release-0141` 保存发布包、校验结果和切换前的 `compose.before.json`。

## 0140 第140批－在智能体工具配置接入 Zloop 业务命令（功能，2026-11-20）

- **Plan** 员工连接本人 Zloop 后，可在智能体工具配置勾选整组业务能力。运行时经 MCP 调用固定版本 CLI。覆盖业务命令及 `loop update`，登录、配置、诊断、升级、版本和帮助等顶层维护命令留在 CLI。
- **Do** 智能推理模式使用 `allowed_tools` 保存 Zloop 开关，与普通 MCP 服务配置独立。调用按发起员工及其工作区校验成员、对话和当前绑定，按会话权限处理写操作。适配器从 CLI `0.0.110` 枚举 24 个业务命令组、330 个命令，保留 OA 待办兼容入口，并按员工和工作区隔离文件。
- **Check** Go 专项、适配器 5 项测试及前后端构建通过，覆盖普通 MCP 关闭、取消勾选、撤销授权、共享智能体身份和文件隔离。断网实测覆盖复杂输入、multipart、CAPS 文件探针和 `loop update` 预演。前端类型检查通过，相关测试 40 项通过，2 项编辑器静态断言在原提交同样失败。
- **Act** 独立本地提交并记录前端、后端与适配器的配套发布要求。生产验收待发布，330 项为目录覆盖，真实业务调用待联调。

## 0139 第139批－开放员工自助配置个人 Zloop（功能与发布，2026-11-20）

- **Plan** 将黄荣峥试点扩展到有效工作区的全体活跃成员。员工从「工具箱」的「浏览器连接」右侧配置自己的 Zloop，Agent 使用发起者的个人授权查询普通 OA 待办。
- **Do** 后端逐请求核验员工、工作区成员关系和会话归属，按需使用公司 SSO 核验存量账号，签发短期 RS256。适配器精确比对官方 CLI 返回的 UID，按员工隔离登录态、授权申请和撤销，限制重复绑定。以前次上线源码叠加本批改动构建 `dcbea274`，发布前端、后端和适配器 `zloop-personal-0139`。
- **Check** 前端 41 项专项测试、类型检查及构建通过，Go 专项和正式构建通过。独立适配器 183 项通过、2 项跳过，模拟双员工完成交错授权、查询与独立撤销，覆盖错绑、重复绑定和授权并发上限。生产镜像、发布包摘要、健康检查及数据库版本 151 通过校验，沿用原授权卷。北京时间 17:08，黄荣峥原绑定通过连接检查，普通 OA 待办本页 0 条且审计为 `OK`。
- **Act** 更新《Zloop 个人连接试点》。云端 `/home/work/apps/weknora-zloop-personal-0139` 保存配置备份、发布包和验证结果。第二位员工完成本人扫码后即可进行真实双账号验收。

## 0138 第138批－全量发布侠客汇前后端并复验 Zloop（发布，2026-11-20）

- **Plan** 复用已连接的堡垒机终端，构建并发布完整前后端。在工具箱确认 Zloop 连接位于浏览器连接右侧，并由黄荣峥在本人默认工作区执行一条普通 OA 待办只读查询。
- **Do** 以暂存的 Agent 回答收尾改动和补齐 DOM 模拟后的测试构建源码树 `94505505`。新版区分回答生成失败与主动停止，并在生成空回答时重试一次。飞书登录草稿留在本地，线上继续使用公司 SSO。前后端发布为 `full-release-0138`，沿用现网 Zloop 适配器和个人授权卷。
- **Check** 前端 60 项专项测试、类型检查、正式构建通过。Go Agent 全包、Zloop、会话收尾专项和正式构建通过。Go 工具全包的 5 项失败在发布前基线同样复现。后端二进制和 229 个前端文件 SHA-256 校验一致，线上首页返回 200，后端健康，数据库迁移版本为 151 且无脏标记。北京时间 16:00，黄荣峥的智能推理返回本页 0 条，适配器新增一条本人绑定的 `OK` 审计，刷新后同一答案只显示一次。
- **Act** 云端 `/home/work/apps/weknora-full-release-0138` 保存 Compose 备份、镜像构建和校验结果。回退前核对后续发布，再用备份中的镜像引用恢复前后端并复查首页与健康状态。本地独立提交测试夹具和本条记录，保留原有暂存改动与文档补录。

## 0137 第137批－修复 Zloop 本人查询并完成试点验收（修复与部署，2026-11-20）

- **Plan** 复用用户已连接的堡垒机终端和黄荣峥的本人授权，在默认工作区实测「智能推理」查询普通 OA 待办，限定第一页、每页 5 条。
- **Do** 首次 Agent 工具在侠客汇后端返回 `FORBIDDEN`。原因是执行上下文使用带类型的 `Principal.StorageID()`，而原校验拿它与裸用户 ID 比较。统一比较格式，并沿用工作区成员、会话所有权和本人授权校验。基于第 0136 批发布源码构建后端镜像 `app:zloop-pilot-0137`。
- **Check** Go 签名与身份回归、模拟适配器的授权查询撤销联调及生产构建通过。线上后端健康，内网适配器可达，数据库仍为版本 151 且无脏标记。同步 Windows LAN 已有的侠客汇域名直连例外后恢复原浏览器访问。北京时间 13:40，Agent 返回本页 0 条，适配器记录两次本人 OA 工具调用成功。云端 CLI 登录态复核及本人本机 CLI 均返回总数 0、本页 0 条。
- **Act** 更新《Zloop 个人连接试点》的操作和验收记录。后端 Compose 备份和校验记录位于云端 `/home/work/apps/weknora-zloop-pilot-0136/backend-fix-0137`。扩大试点时使用第二个真实账号验证交错调用、错绑拦截和撤销隔离。

## 0136 第136批－发布 Zloop 本人 OA 待办试点（功能与部署，2026-11-20）

- Plan：沿用云端终端连接，在「工具箱」的「浏览器连接」右侧放置「Zloop 连接」。首期由黄荣峥在默认工作区授权，供本人 Agent 只读查询普通 OA 待办。
- Do：侠客汇按已登录员工、有效工作区成员关系和会话归属逐请求签发 RS256，用 MCP 调用同宿主机独立适配器。适配器通过可信 UID 映射核对本人，并在独立目录保存登录态。试点入口可发起授权、检查和解除。官方 Linux CLI 0.0.110 校验通过，适配器支持真实多行授权事件和普通 OA 空列表结构。
- Check：前端 21 项专项回归、类型检查和正式构建通过，Go 签名测试和正式构建通过，Go 与适配器的模拟 HTTP 联调验证绑定、查询与撤销，适配器 182 项测试通过、2 项跳过。两次适配器启动失败后恢复原 Compose，修复源码归属与只读配置挂载后上线。新前端曾因静态文件权限返回 403，修复后首页和工具箱返回 200。已验证适配器内网 8766、无签名请求返回 401、数据库 151 且无脏标记。黄荣峥的线上连接卡已生成官方链接。该次未完成的授权在 120 秒后失效。真实 Agent 查询等待本人重新发起并完成授权。
- Act：生产使用 `app:zloop-pilot-0136`、`frontend:zloop-pilot-0136` 和 `zloop-adapter:pilot-0136`。发布、恢复与验收步骤见《Zloop 个人连接试点》。上线记录与 Compose 备份位于云端 `/home/work/apps/weknora-zloop-pilot-0136`。本地提交关联 0136。本人授权后从 Agent 查询并对照官方 CLI 数据，跨员工实测随扩大试点进行。

## 0135 第135批－撤回 zloop 反向接入方案并核对个人鉴权（文档，2026-11-19）

- Plan：按用户确认，以侠客汇经 MCP 网关调用 zloop 为当前方向，撤回反向接入清单，只分析员工个人鉴权，不实现或部署网关。
- Do：将旧清单替换为撤回说明并指向飞书方案；保留第 0131 批历史和现有对外 MCP。对照侠客汇身份及共享 OAuth 源码、zloop CLI 0.0.110 帮助和随包说明，区分侠客汇到网关、网关到 zloop 两段鉴权。
- Check：确认飞书第 15 版已采用正确方向；CLI 支持本人浏览器授权和续期，zloop 托管沙箱支持短期 Run Token。外部容器的登录轮询、按人签发和撤销尚未联调；未调用真实业务接口。
- Act：建议首轮验证独立容器内员工首次绑定和单项 OA 只读，外部短期委托授权由 zloop 平台确认。仅本地提交文档，不推送、不改代码或线上配置。

## 0134 第134批－发布共享工具候选修复（部署，2026-11-19）

- Plan：按用户授权，通过堡垒机将第 0133 批修复发布至生产；只更新前端，保留现有共享记录、后端权限、数据库及入口配置。
- Do：核对隔离前端的 1140 个源码文件与 `d2af239` 一致，构建并上传只含静态资源及发布校验文件的产物。不覆盖 `config.js`。备份 Compose 后仅切换到 `frontend:tool-share-candidates-0133`，后端仍为 `wiki-images-0124`，不执行数据库迁移。
- Check：隔离前端 112 项回归通过，最终提交上的专项回归、类型检查与正式构建通过。上传前后发布包 SHA-256 一致，线上 229 项静态资源逐项匹配；HTTPS 返回的共享设置组件也与发布包哈希一致。实际账号能打开两个共享页，但在所访问空间没有新增权限，本轮没有在生产提交真实共享；可添加候选及新增后列表和计数更新由本地回归覆盖。线上前端零重启、后端健康，数据库保持 151 且无脏标记；23 张受保护表的摘要、后端二进制、运行配置、Nginx 及其他容器身份与启动时间复核一致。
- Act：已发布至 https://xkhub.zhuanspirit.com/ 。记录及构建证据保存在 `.standard-runtime/shared-tool-candidates-0133`；服务端 `/home/work/apps/weknora-tool-share-candidates-0133` 保留备份与验证结果。若需回滚，核对后续发布后只切回旧前端镜像 `session-restore-0130` 及原 Compose，不回滚数据库。仅本地提交，不推送，保留原有暂存和工作区修改。

## 0133 第133批－修复共享技能和共享 MCP 服务的添加候选（修复，2026-11-19）

- Plan：根据第 0132 批线上证据，修正共享空间添加菜单与服务端手动共享条件不一致的问题。保留既有共享记录、平台资源及后端权限规则。
- Do：`SharedToolsPanel.vue` 只列出当前工作区可管理、非平台且尚未共享至目标空间的资源；已共享到其他空间的合格个人资源仍可选择。切换身份或工作区时清除旧候选和选择，发送新增请求前再次检查本地候选。
- Check：四项新回归在旧实现均可复现失败；隔离前端修改后 112 项测试及 `vue-tsc --build` 通过。覆盖技能和 MCP 的候选过滤、合格资源添加后列表和数量更新、工作区切换以及只读成员。
- Act：只本地提交修复、测试及本条记录，保留其余暂存和工作区修改。按用户授权单独发布前端并记录实际线上验证结果。

## 0132 第132批－明确线上反馈默认环境并排查共享工具添加失败（排查，2026-11-19）

- Plan：用户确认未特别说明的问题默认指线上，要求写入项目规则，并通过堡垒机测试共享技能和共享 MCP 服务添加失败；本轮不修改或发布应用。
- Do：更新 AGENTS.md，区分线上实测与本地验证，保留线上写入、配置变更和发布的授权边界。复用已认证的堡垒机会话，只读核验生产主机、服务、接口日志及资源归属和共享记录。
- Check：核对现网镜像与部署记录，相关前端候选和后端共享校验源码与部署基线一致。所查日志中共享列表读取 GET 200 共 4 次，11 月 19 日 16:58 至 17:02（北京时间）添加请求 POST 404 共 11 次，其中技能 5 次、MCP 6 次。只读查询确认失败目标为 upload-check 和一项 MCP 服务，两者均标为平台资源，且在请求空间已有共享记录。前端候选未排除平台资源，后端按现有规则不允许手动添加；未重发写请求或验证个人资源的正向新增。
- Act：仅提交规则和本条记录，不推送，不改动生产数据、配置或应用。后续建议按现有权限过滤添加候选并回归技能、MCP 两类入口，修复和发布另行确认。

## 0131 第131批－整理 MCP 接入 zloop 的完整卡点清单（文档，2026-11-19）

- Plan：按用户要求交付可对接项目、zloop和运维的完整卡点清单，沿用本会话只读分析，明确原公司网关无法调整时的替代路线，不执行接入配置或部署。
- Do：新增docs/deployment/MCP接入zloop卡点清单.md，汇总截图、HTTP IP返回401与公司HTTPS入口302的实际证据，区分已确认阻断、待验证条件和独立403问题；列明HTTPS／API Hub／平台HTTP支持的前提、能力归属、关闭条件及端到端验收，说明CLI和API Hub路径前缀的边界。未复制截图中的真实令牌、Cookie或业务正文。
- Check：对照本会话请求结果、服务器脱敏日志、现有部署说明与路由／鉴权／地址生成源码核对；检查中文文档、相对链接、Markdown结构及本次差异。证据采用既有检查，不声称重新验证线上或已完成zloop握手；文档变更不运行应用测试。
- Act：仅本地提交本批文档和记录，不推送；保留原暂存及工作区修改。后续先确认可提供的HTTPS入口或API Hub MCP支持，再经用户确定路线推进。

## 0130 第130批－云端发布会话切回初始化修复并验收（部署，2026-11-19）

- Plan：按用户修复授权及后续优先处理前端的确认，发布0129最小修复，保护当前后端、数据、认证和入口配置，并以既有会话验证切走再切回。
- Do：逐文件核对隔离前端1139项源码与a9ff72c一致，按正式配置构建229项静态文件；新增scripts/deploy/session-restore.py，保存Compose、配置、运行时配置、容器及23表保护摘要，仅发布frontend:session-restore-0130。后端保持wiki-images-0124、PostgreSQL151且dirty=false，无迁移。继续保留现网nginx已补入的来源配置，不改白名单。
- Check：复用0129源码一致的36项回归、类型检查及真实组件验证，正式生产构建通过，保留既有大包提示。7,772,160字节发布包上传SHA256一致，线上229项文件逐项一致。ego-browser现有普通账号打开原历史会话，5个回答组件正常显示，切到知识库后切回再次显示；新AgentStreamDisplay组件请求200，捕获的页面及组件错误为空，截图已核对。未新建聊天、调用模型或执行业务工具；运行中恢复事件的挂载场景由0129真实组件模拟事件覆盖，本轮未制造新的线上运行任务。发布及浏览器验收后23表摘要、后端二进制、nginx及运行配置、其他容器身份与启动时间一致，前端重启0、后端healthy，认证拒绝检查通过。
- Act：已发布至https://xkhub.zhuanspirit.com/，刷新后使用。仅本地提交本批脚本与记录，不推送，保留既有暂存和工作区修改。证据、隔离源码及截图位于忽略目录.standard-runtime/session-fix-0129和session-fix-0130；服务器/home/work/apps/weknora-session-restore-0130保留备份、verified.json及final-verified.json。恢复前核对后续发布，仅切回旧前端镜像与Compose，不还原在线数据库。

## 0129 第129批－修复切回会话时回答过程组件初始化失败（修复，2026-11-19）

- Plan：依据用户诊断记录及本轮源码、组件复现和服务器只读核对，修复切回含既有思考／工具调用的会话时回答区域空白；用户确认优先处理前端。保留既有暂存及工作区修改，不扩展恢复协议或后端行为。
- Do：将 AgentStreamDisplay.vue 中的 isEventExpanded 定义移到 expandedEvents 后，使即时 watcher 同步投影恢复事件时依赖已初始化；展开状态及时间线逻辑不变。新增真实 Vue 单文件组件 setup 行为回归，覆盖空事件、活跃思考、未完成记录初次挂载和再次挂载、思路展开收起与已完成历史。
- Check：新增回归先在原代码复现 ReferenceError，修复后3项通过。隔离1d468d0仅叠加本次函数移动和测试，36项相关回归、vue-tsc通过。ego-browser真实组件验证未完成会话切走／切回、思路展开、最终回答和已完成会话再次挂载，无捕获到的组件或页面错误，截图已核对；不调用模型或业务工具。
- Act：仅本地提交本批修复、回归与记录，不推送；证据及隔离源码位于忽略目录.standard-runtime/session-fix-0129。正式前端构建、云端发布及线上验收另列批次。403已只读确认来源白名单仍有拒绝记录，本批聚焦前端，不改变入口配置。

## 0128 第128批－云端发布 MCP 工具查看入口并验收（部署，2026-11-18）

- Plan：按用户明确授权，将0127已提交的MCP只读工具查看功能同步云端，使用现有普通账号验证内置与个人服务，不调用工具或改动服务资料。
- Do：核对隔离前端1138个源码文件与62b789a一致，以该提交标识正式构建229项静态文件；新增scripts/deploy/mcp-tool-viewer.py，沿用前端发布流程，备份Compose、配置、运行时配置及容器／23表保护摘要后，仅发布frontend:mcp-tool-viewer-0128。后端保持wiki-images-0124，数据库151且dirty=false，无迁移。
- Check：复用源码一致的43项MCP回归、16项语言检查及类型检查结论，正式生产构建通过，保留既有大包提示。7,772,160字节发布包上传SHA256一致，线上229项静态文件校验通过。真实非系统管理员看到两张卡片的查看图标；无管理权的voc-mcp完整展示5项工具，说明／参数／完整定义与原目录一致；个人“天气测试”47项工具的分页、搜索和只读查看通过，关闭按钮正常。捕获的查看请求均为GET metadata，无工具调用、目录刷新或策略读写；两项服务的身份、分组、启停、管理权限与目录内容发布前后一致。当前账号共享组0项，共享资源边界沿用0127真实组件模拟验证。初次浏览器导航返回403，检查首页与公开配置200后重新从首页正常进入，未改认证配置。发布及浏览器验收后23表摘要、后端二进制、Nginx／运行配置和其他容器身份／启动时间一致，前端重启0、后端healthy，认证拒绝检查通过，截图已核对。
- Act：已发布至https://xkhub.zhuanspirit.com/，刷新“工具箱 → MCP服务”即可使用。仅本地提交本批脚本与记录，不推送，保留既有暂存和工作区修改。本地证据与截图位于忽略目录.standard-runtime/mcp-tool-viewer-0128；服务器/home/work/apps/weknora-mcp-tool-viewer-0128保留备份、verified.json及final-verified.json。恢复前核对后续发布，仅按本批备份切回旧前端镜像和Compose，不还原在线数据库。

## 0127 第127批－全部 MCP 服务卡片增加只读工具查看入口（功能，2026-11-18）

- Plan：用户确认在内置、个人及共享 MCP 服务卡片右上角增加列表图标，点击查看服务所含工具；查看不依赖管理权限，复用现有目录和详情，仅本地实现与验证。
- Do：McpSettings.vue 增加独立查看入口，McpToolsDrawer.vue 通过既有GET metadata读取已保存目录，复用McpToolsList展示名称、说明、参数和完整定义及搜索分页；不传管理用serviceId，不读取或修改工具策略，不自动连接上游。区分未同步、已同步空目录、过期目录及读取失败，支持只读重试和迟到响应隔离；新增关闭按钮及仅作用于本抽屉的窄屏宽度约束。六种语言文案放入mcpToolViewer.ts，运行入口及语言检查统一接入，保留已有语言文件改动。
- Check：从b62c212隔离前端仅叠加本批文件，43项MCP回归及16项语言检查通过，vue-tsc及最终生产构建通过，保留既有大包提示。新增回归覆盖三类服务查看、无管理权、无目录不自动同步、空目录、失败重试、切换／关闭／卸载时旧响应不覆盖。首轮类型检查发现测试替身缺少参数类型，补齐后通过。ego-browser真实组件配模拟接口验证图标、三类目录、参数详情、搜索分页、过期／未同步／空目录、失败重试和键盘关闭；请求均为GET，无上游Tools或策略接口调用，无页面错误。预览初次缺少本地图标脚本、图标名及选择器不匹配，补齐资源、改为有效view-list图标并按DOM复核；390px暗色页面曾发现滚动条宽度造成边缘裁切，仅为本抽屉增加max-width后实际宽374.67px、左边界0，无横向溢出。关闭按钮补充后再次类型检查及正式构建通过。
- Act：仅本地提交本批实现、回归和记录，不推送，未发布云端，保留原暂存及工作区差异。测试日志、隔离源码、构建产物和截图位于忽略目录.standard-runtime/mcp-tool-viewer-0127，临时浏览器与预览服务已关闭。无后端、数据库或真实服务配置变更；目录缺失仍由有权限的管理流程同步，本入口不自动修复目录。

## 0126 第126批－云端发布用户卡片姓名展示并验收（部署，2026-11-18）

- Plan：按用户明确授权，将0125卡片姓名展示同步云端，使用现有公司账号验证，不修改姓名数据或认证接口。
- Do：核对隔离前端1135个源码文件与98522e8提交一致，正式构建229项静态文件；新增scripts/deploy/user-card-name.py，保存Compose、配置、运行时配置、容器及23表保护摘要，仅发布frontend:user-card-name-0126。后端保持wiki-images-0124，PostgreSQL151且dirty=false，无迁移；保留旧镜像。
- Check：沿用0125源码一致的类型检查、25项既有回归及8项真实组件验证，正式生产构建通过，保留既有大包提示。7,772,160字节最终发布包上传SHA256一致，云端229项文件逐项校验通过。首轮环境变量数组顺序断言、第二轮挂载数组顺序断言分别触发自动恢复旧前端；按环境键值和完整挂载项排序核对后最终发布通过，实际变量、挂载、端口及配置不变。第二次上传完成后的结束标记等待超时，独立读取服务器包重新确认哈希完整；修正标记接收后最终上传正常。真实公司账号卡片由用户名变为当前用户接口姓名，刷新后保持；邮箱、头像、原用户名和下拉菜单一致。发布及浏览器验收后23表保护摘要、后端二进制、配置及其他容器身份和启动时间一致，前端重启0、后端healthy，认证拒绝检查通过。未调用模型或改写业务资料。
- Act：已发布至https://xkhub.zhuanspirit.com/，刷新页面即可查看。仅本地提交本批部署脚本与记录，不推送，保留原暂存及工作区修改。证据、失败日志和截图位于忽略目录.standard-runtime/user-card-name-0125；服务器/home/work/apps/weknora-user-card-name-0126-r3保存最终备份、verified.json及final-verified.json，前两次自动恢复证据分别保留于0126和0126-r2目录。恢复前先核对后续发布，仅按最终备份切回旧前端镜像与Compose，不还原数据库。

## 0125 第125批－左下角用户卡片优先显示姓名（界面，2026-11-18）

- Plan：用户确认所有账号统一按“姓名存在则显示姓名，否则回退登录用户名”展示左下角用户卡片，并授权同步云端。沿用0054／0055批已验证的公司身份接口和姓名字段，不改身份同步。
- Do：UserMenu.vue 新增仅供卡片使用的 userCardName，去除 display_name 首尾空白后优先展示，缺失或空白时使用原用户名；覆盖单空间和多空间卡片中的用户名称。原下拉菜单、邮箱、头像及账号标识保持原行为，无接口或数据库修改。
- Check：从715641b隔离前端仅叠加本批组件，vue-tsc和生产构建通过，保留既有大包提示；25项认证刷新／公司登录／设置权限既有回归通过。ego-browser真实组件验证姓名去空白、空值、空白、缺失、管理员有无姓名、邮箱头像及菜单保持、多空间共8项通过，截图已核对。线上现有公司账号当前用户接口200且姓名非空，旧卡片仍显示用户名，复现符合本批原因；初次直达业务路径返回403，检查首页和公开配置均200后从首页正常进入，未改认证配置。
- Act：仅本地提交本批组件与记录，保留原暂存和工作区修改，不推送。证据位于忽略目录.standard-runtime/user-card-name-0125；云端前端发布及真实账号刷新验收另列0126批。

## 0124 第124批－云端发布 Wiki 图文图片修复并验收原对话（部署，2026-11-18）

- Plan：用户恢复公司认证SSH连接后，继续已授权的线上图片修复发布，使用原普通账号及指定历史对话验收，不重新生成回答。
- Do：逐文件核对隔离源码与提交38b9a50一致，按Makefile正式配置重建AnyDoc后端及前端，排除既有暂存和工作区修改。新增scripts/deploy/wiki-message-images.py，备份数据库并校验pg_restore目录、Compose、运行配置及24项业务摘要；上传校验33,628,160字节发布包，后端25,846,041字节差分在本地和服务器还原SHA256一致。发布app／frontend:wiki-images-0124，数据库保持151、dirty=false，无迁移；旧镜像与备份保留。
- Check：沿用0123批56项后端和58项前端回归及类型检查，最终正式前后端构建通过，保留既有大包提示。发布前原普通账号四图均复现403；发布后刷新及离开重开原对话，四个PNG请求全部200，原始尺寸及字节数正确，四图均实际解码显示，截图已核对，图片放大和关闭按钮通过。首轮浏览器等待匹配两个同名标题，改按实际页面取图后完成；Escape未关闭预览的既有现象未扩展修复，采用关闭按钮完成。原四条消息JSON与发布前逐项相等，未调用模型、未改写消息。发布及验收后229项静态文件和后端二进制哈希、24项保护摘要、运行配置及其他容器身份／启动时间一致；服务healthy且重启0，认证拒绝检查通过。
- Act：已发布至https://xkhub.zhuanspirit.com/，仅提交本批部署脚本和记录，不推送Git，保留原暂存和工作区差异。用户刷新原历史对话即可查看图片。证据和截图位于忽略目录.standard-runtime/image-access-0123，服务器/home/work/apps/weknora-wiki-images-0124保留备份、verified.json及final-verified.json；真实消息与截图不入库。恢复前先核对后续发布，仅按本批记录切回旧应用／前端镜像及Compose，不自动还原在线数据库。

## 0123 第123批－修复普通用户 Wiki 图文回答图片空白（修复，2026-11-18）

- Plan：用户确认排查并修复普通用户对话图片空白；刷新后仍失败、管理员同题正常。依据用户提供的原对话只读复现，保护已有未提交内容及现有资源权限。
- Do：确认四张 PNG 在普通用户的知识库文件接口均为200，但消息文件接口均为403。Wiki 工具把知识库身份放在 XML 式页面头，原授权仅识别 JSON 检索记录，遗漏对应来源。message_files.go 补充成功的 wiki_read_page／wiki_search 持久结果识别，按单页绑定精确图片句柄与知识库，继续核对当前共享、归属及独立资源绑定；相邻页面、整次 found_kbs、失败结果和工具参数均不补授权限。前端 security.ts 与共享 Markdown 样式将403／404／网络等失败显示为明确提示，保留限频重试、消息作用域隔离及恢复能力，六种界面语言文案另存小模块，避免混入既有语言文件修改。
- Check：隔离 HEAD 仅叠加本批文件，新增后端回归在旧逻辑下复现四项正常 Wiki 读取失败，修复后56项授权／文件路由定向检查通过，含12项页面边界用例及真实对话四图来源识别；旧构建镜像缺模块的首轮未执行成功，挂载已有模块／编译缓存后完成。新增前端行为回归先复现四项失败，最终58项文件鉴权／恢复／安全渲染／Wiki 引用检查、vue-tsc、Vite生产构建和Linux AnyDoc后端构建通过，保留既有大包提示。ego-browser 使用真实加载器、稳定 DOM 指令及共享样式验证200图片、403／404／500提示、流式追加后提示保持及四图恢复，截图已核对；初次预览缺少模板编译入口，改用实际Vue单文件组件后完成。未调用模型或修改原对话。
- Act：仅本地提交本批实现、回归和记录，不推送。线上尚未发布；初始只读SSH检查成功后共享主连接中断，当前为no_master，待用户恢复公司认证连接后继续发布与原对话刷新验收。证据、独立源码和构建产物位于忽略目录.standard-runtime/image-access-0123，真实会话内容不入库。保留原暂存区及其他工作区差异，无数据库迁移。

## 0122 第122批－云端发布指定技能修复并验证实际调用（部署，2026-11-18）

- Plan：按用户明确授权，将0121修复发布云端，验证指定技能保存重开、全部／指定／禁用和@技能；仅使用本次创建的临时智能体与会话。
- Do：从提交cc57ccf逐文件核对隔离前端，重新构建7,723,293字节、229项静态文件，排除既有登录、翻译和方案修改。新增scripts/deploy/skill-selection.py，备份Compose、配置及容器／业务摘要后，仅发布frontend:skill-selection-0122。后端保持skill-versions-0120，PG151且dirty=false，无迁移。
- Check：62项前端定向检查、vue-tsc及生产构建通过；两条已有文本断言的基线失败见0121。后端14项既有范围与资源检查及1项指定外技能／路径穿越拒绝检查通过。真实普通用户在旧线上勾选后保存为空，复现原缺陷；新版多选保存、刷新重开保持两项准确勾选，未选的同名资源不勾选，@列表严格仅显示这两项。三次真实模型请求均200：指定模式无需@自动读取指定upload-check并正常回答；全部模式成功读取两个同名但不同ID的技能；禁用模式技能读取返回skills are not enabled for this reader，未获得任何技能内容。禁用检查最初错误地要求通用read_file完全不调用，实际按技能读取被拒绝验收；三个请求均无shell执行。浏览器初次命中隐藏菜单／输入框以及页面加载期间的等待失败，经检查实际DOM后完成，不计为成功。发布后及验收后229项文件哈希、原配置、后端二进制及其他原有容器身份／启动时间一致，21表保护摘要排除精确临时智能体ID后与发布前一致，认证拒绝与CORS检查通过。
- Act：已发布至https://xkhub.zhuanspirit.com/，临时智能体和3个验收会话均通过原API删除，原9个智能体配置及4项技能身份／启停／管理权限一致。仅提交本批脚本与记录，不推送Git；保留既有未提交修改。证据及截图位于忽略目录.standard-runtime/skill-selection-0121，服务器/home/work/apps/weknora-skill-selection-0122保存备份、verified.json及final-verified.json。需强制刷新并重新勾选此前已丢失的技能；本次不执行技能业务脚本或外部业务集成验收。恢复前先核对后续发布，仅切回旧前端镜像与Compose，不自动还原在线数据库。

## 0121 第121批－修复智能体指定技能保存丢失与回显（修复，2026-11-18）

- Plan：用户确认修复并更新云端；指定技能应能保存、重开回显及按范围调用，沿用全部／指定／禁用、既有权限和界面。
- Do：AgentEditorModal.vue 的复选框与保存前清理统一使用资源运行标识，新增 skillSelection.ts；旧名称仅在当前目录唯一匹配时转换，同名资源不猜测，不可用项不替换为其他资源；保持旧安装升级期间的选中状态。新增真实组件清理函数的行为回归，覆盖保存／重载／再次保存、同名隔离、旧名称、不可用项和版本变化。
- Check：在隔离的未修改HEAD上复现新增7项中5项失败，修复后7项通过。62项前端相关回归、vue-tsc及Vite生产构建通过，保留既有大包提示；原编辑器两条文本断言在HEAD已失败，最终定向回归排除这两条并保留基线日志。后端源码与第0120批一致，14项技能范围、@提及及资源读取相关检查通过；首轮旧构建镜像缺少模块，复用已有模块及编译缓存后通过。ego-browser真实组件与模拟API验证多选保存、刷新重开准确回显及同名资源区分，无Vue错误，截图已核对；模拟数据补齐组织和提示词结构后完成，不把初次等待失败计为通过。
- Act：仅本地提交本批实现、回归及记录，不推送；保留既有登录、翻译、方案和旧批次未提交修改。证据位于忽略目录 .standard-runtime/skill-selection-0121。后续从本次提交独立构建、仅发布前端并使用临时智能体验证线上，发布及真实模型结果另列批次。此前已保存成空列表的选择无法推断恢复，需重新勾选保存。

## 0120 第120批－云端发布技能版本更新、历史文件与回滚（部署，2026-11-18）

- Plan：沿用用户授权，将0119技能版本管理发布云端，保留原卡片、上传和文件抽屉样式，使用独立临时技能验收。
- Do：从提交0cb13b7归档构建AnyDoc后端与前端，源码逐文件核对，排除既有未提交登录、翻译和方案修改。新增scripts/deploy/skill-versions.py；保存数据库pg_dump并验证可读、Compose、配置和容器摘要，发布app／frontend:skill-versions-0120并迁移PostgreSQL151。后端291,700,352字节，差分还原SHA256一致；前端7,723,150字节、229个文件核对一致。
- Check：最终扩大后端135项通过、1项外部环境测试跳过；前端29项、vue-tsc、前后端生产构建通过，保留既有大包提示。迁移演练与发布后存量初始版本逐条关联当前文件一致，PG151且dirty=false，应用healthy、认证拒绝、配置及其他容器检查通过。真实普通账号新建临时version-check-0120技能1.0，ZIP预览不改变当前修订，确认后原ID更新2.0；历史1.0文件可读，确认回滚形成修订3及initial／update／rollback三条历史。原4项技能及2项MCP的ID、分组、启停与管理权限一致，普通用户内置历史接口403。测试技能已通过原界面删除，按精确临时ID排除后的19表摘要与发布前一致；229项文件、后端二进制、原配置和其他容器身份复核通过。线上浏览器脚本初次命中隐藏上传输入或隐藏对话框导致等待失败，限定目标并按实际页面复核后完成；未把等待失败算成功。来源地址更新由服务测试及真实组件模拟来源验证，未对线上既有来源执行更新；未调用模型或技能脚本。
- Act：已发布至https://xkhub.zhuanspirit.com/，完成本地部署记录提交，不推送Git，保留原工作区修改。证据与截图在忽略目录.standard-runtime/skill-versions-0119，服务器/home/work/apps/weknora-skill-versions-0120保留备份、verified.json及final-verified.json。历史从本次上线初始快照开始，无法补出此前未记录的版本；临时已删除资源的版本审计继续保留，不能再由原API读取。需恢复时先核对后续发布，优先切回旧应用／前端镜像并保留兼容版本表及业务写入，不自动还原在线数据库。

## 0119 第119批－技能原位更新、历史文件与回滚（功能，2026-11-18）

- Plan：用户确认增加ZIP／来源地址更新、历史版本列表、历史文件查看及回滚，保留原卡片、文件抽屉与两步上传的视觉和交互。
- Do：新增技能修订与私人预览存储，PostgreSQL151／SQLite68将存量当前技能回填为初始修订。按技能ID与原名称校验更新，先预览再确认发布；当前指针和已发布历史同事务提交，24小时预览绑定操作人和基线修订，并发更新返回冲突；回滚创建新修订。同名上传统一写入历史，保留ID、创建者、来源空间、平台归属、共享、启停及引用。文件抽屉增加原风格更新／历史按钮，沿用原文件树和内容预览；后台独立检查管理权限，列表分页并隐藏未发布候选。补充Swagger与docs/design/技能更新与历史版本说明.md。
- Check：隔离HEAD仅叠加本批文件，52项后端定向检查、29项前端回归及vue-tsc通过；SQLite完整升级和独立PostgreSQL回填、旧字段保护、唯一约束及降级通过。回归覆盖更新、源地址、同包幂等、历史文件、回滚、事务失败保留旧版、过期与冲突、跨技能／跨用户拒绝及管理员跨空间维护。ego-browser真实组件配模拟接口完成来源／ZIP预览、确认发布、历史文件和回滚、只读入口隐藏及暗色截图；预览环境最初因反复重写源码触发热更新、依赖真实路径白名单与抽屉动画定位失败，稳定源码、补齐验证服务白名单并核对页面后完成验证。首轮后端使用旧缓存镜像缺少模块，复用已有模块缓存后运行通过；修正上传大小函数名与测试本地来源校验设置后复验。生产构建及云端发布另行记录。
- Act：仅提交本批实现、测试、迁移、接口及中文说明，保留既有登录、翻译和方案改动。证据位于忽略目录.standard-runtime/skill-versions-0119。历史从上线初始快照起保留，无法重建此前未记录版本；本批不提供在线文件编辑或历史清理入口，后续部署需同时更新前后端与迁移。

## 0118 第118批－云端发布技能原版卡片与悬停图标（部署，2026-11-18）

- Plan：按用户明确授权，在0117批验证后更新云端技能卡片；沿用现有服务器技能、共享权限与工具箱分组折叠。
- Do：核对隔离前端全部跟踪源码与提交2a9384e一致，独立构建7,720,657字节、229项静态文件；新增scripts/deploy/skill-card-style.py，保存Compose、配置、数据摘要及原镜像引用后，仅发布frontend:skill-card-style-0118。后端保持workspace-handover-0114，数据库保持150，不执行迁移。
- Check：最终源码25项相关回归、vue-tsc及Vite生产构建通过，保留既有大包提示；发布包与线上229项静态文件哈希一致，前端运行正常且重启0，后端healthy，MCP认证拒绝及CORS检查通过。真实普通用户核对4项技能的首字母徽标、两行描述、悬停绿色边框／轻阴影与文件夹图标，键盘Enter打开对应SKILL.md；个人技能删除图标打开原确认框并取消，搜索和分组折叠正常。管理员可管理／只读和触屏暗色边界由本地真实组件模拟数据验证，未执行真实技能删除或启停。验收后4项技能及2项MCP的ID、分组、启用和管理权限与发布前一致，16表保护摘要、后端二进制、其他容器及配置一致，PG150且dirty=false。
- Act：已发布至https://xkhub.zhuanspirit.com/，仅提交本批部署脚本和记录，不推送Git，保留原工作区修改。证据及截图位于忽略目录.standard-runtime/skill-card-style-0117，服务器/home/work/apps/weknora-skill-card-style-0118保存备份、verified.json及final-verified.json。恢复前先核对后续发布，仅按本批备份切回旧前端镜像及Compose，不自动还原在线数据库。

## 0117 第117批－恢复技能原版卡片与悬停图标操作（界面，2026-11-18）

- Plan：用户确认技能管理三组卡片沿用原版布局、首字母徽标、两行描述、主题色边框过渡和轻阴影，文件夹／垃圾桶图标移回右上角，悬停及键盘聚焦时显示；保留服务器技能启停、共享、权限与分组折叠，测试后更新云端。
- Do：对照初始导入dd4dd1d的SkillSettings.vue恢复卡片结构、尺寸及交互样式，复用现有徽标方法与原版FolderIcon／DeleteIcon；触屏无悬停时直接显示操作，文件及删除沿用原处理和确认框。浏览器发现现有开关回调捕获旧列表项，补充按ID读取最新启停状态及管理权限，避免刷新后连续切换失效。
- Check：隔离HEAD仅叠加本批实现及测试，25项技能／MCP回归和vue-tsc通过。新增两项回归先在本批修复前及未修改HEAD复现失败，修复后通过，覆盖旧回调连续启停、权限撤销及资源移除。ego-browser真实组件配合模拟API核对默认／悬停边框阴影、徽标、长标题与两行描述、键盘文件预览、删除取消、启停往返、搜索折叠、390px触屏及暗色布局；无Vue错误，未执行真实资源删除或启停。预览页补齐viewport后复核实际390px，无横向溢出。生产构建及云端发布待后续批次。
- Act：仅本地提交SkillSettings.vue、SkillSettings.filters.test.ts及本条记录，保留既有未提交内容。证据位于忽略目录.standard-runtime/skill-card-style-0117；后续从最终提交独立构建前端，单列发布与真实账号验收。

## 0116 第116批－云端发布工具箱分组样式与折叠（部署，2026-11-18）

- Plan：按用户明确授权，在0115批验证通过后更新云端；仅调整技能管理和 MCP 服务的三个资源分组标题及展开／收起交互。
- Do：核对隔离前端全部跟踪源码与最终提交076f9cc一致，排除工作区已有登录、翻译和方案修改。新增 scripts/deploy/tool-sections.py，沿用前端发布流程，保存 Compose、配置、容器和数据摘要后更新 frontend:tool-sections-0116；保留后端 workspace-handover-0114、数据库150及原有配置，未执行迁移。
- Check：最终源码23项相关回归、vue-tsc及生产构建通过，保留既有大包提示；7,719,930字节前端包、229项静态文件哈希一致。线上前端运行正常且重启0，后端healthy；MCP认证拒绝、CORS、Nginx及runtime配置检查通过。真实普通用户验证两页三组默认展开、独立折叠、空分组、Enter／Space和搜索，确认图标、12px分组标题与原16px MCP卡片字号；4项技能和2项MCP的身份、分组、启用状态及管理权限与发布前一致。初次浏览器脚本误把MCP全无匹配的既有独立空态当成分组，按现有行为调整后通过；部分匹配保留折叠，清空独立空态后重新默认展开。验收后复核229项文件、16表保护摘要、后端二进制及其他容器身份／启动时间均与预期一致，PG150且dirty=false。
- Act：前端已发布至 https://xkhub.zhuanspirit.com/，仅提交本批部署脚本和记录，不推送Git，保留既有工作区修改。证据及截图在忽略目录 .standard-runtime/tool-sections-0115，服务器 /home/work/apps/weknora-tool-sections-0116 保存备份、verified.json和final-verified.json。恢复前先核对后续发布，仅按本批备份切回旧前端镜像及Compose，不自动还原在线数据库。

## 0115 第115批－工具箱分组统一图标标题与折叠交互（界面，2026-11-18）

- Plan：用户确认技能管理与 MCP 服务的「内置／我创建的／共享资源」沿用智能体页面的图标、文字、数量及箭头样式，支持点击标题展开／收起，默认全部展开；验证通过后更新云端。
- Do：新增共用 ToolResourceSection.vue，复用 resource-section-header 样式和现有分类图标，使用原生按钮支持鼠标、Enter 与 Space；每组独立维护状态和唯一 aria-controls，折叠仅隐藏内容，保留已挂载卡片状态。SkillSettings.vue 与 McpSettings.vue 接入同一组件，保留分组、搜索、数量及资源操作。发布前对照线上确认 MCP 卡片标题仍为 16px，保留其原有分组容器样式，避免标题改造连带改变卡片。
- Check：从 HEAD 提取前端，仅叠加本批三个实现文件，23 项技能／MCP 回归、vue-tsc 与 Vite 生产构建通过，保留既有大包提示。ego-browser 核对三组默认展开、独立折叠、空组、键盘操作、隐藏时数量更新与内容状态保留，完成桌面、390px 窄屏和暗色检查；初次预览缺少离线图标脚本，补齐预览资源后确认全部五个图标并复核截图。尚未发布云端。
- Act：仅提交本批实现及记录，保留既有登录、翻译、方案和历史记录改动。证据位于忽略目录 .standard-runtime/tool-sections-0115；后续从本批提交构建前端，单列发布与真实页面验收结果。

## 0114 第114批－云端发布空间交接并补齐 root 历史副本（部署，2026-11-18）

- **Plan** 按用户授权部署第 0113 批，经堡垒机核对空间 `10000` 已有一条向 `root` 的成功交接记录。`root` 个人空间 `10006` 的非临时知识库和对应复制任务均为零。
- **Do** 从提交 `4f46bff` 归档构建 AnyDoc 后端及前端，保存 PostgreSQL、Compose、配置和容器备份后发布 `workspace-handover-0114`，完成数据库迁移 150。使用指定源空间和目标空间生成可追溯的维护任务 `eef7805d-8317-5111-af5c-f09729300127`，由应用的复制队列生成副本。源空间有 16 个私人或其他会话，空间自建助手、非平台技能和可交接业务会话均为零。
- **Check** 36 项后端回归通过，1 项外部环境测试跳过。14 项前端回归、类型检查、生产构建及独立 PostgreSQL 升降级通过。线上数据库 150 且 `dirty=false`，应用健康、前端 229 个文件哈希与发布包一致，认证检查通过。任务一次完成，逐份核对 5 个知识库、749 份文档及文档状态、9,726 个分块、5,168 个 Wiki 页面和 19,155 条索引。2 份文档保留原有解析失败状态。初次摘要比较发现目标空间存储计量增加 165,887,557 字节，经备份逐字段核对，与副本的存储计量合计一致。源资料、账号及成员关系摘要一致。已使用公司账号加载线上前端，`root` 登录后的页面验收待确认。
- **Act** 审计和验证材料保存在服务器发布目录的 `verified.json`、`repair-verified.json` 和 `repair-index-verified.json`，本机操作记录位于忽略目录 `.standard-runtime/workspace-handover-deploy-0114`。保留旧镜像和发布前备份。需要恢复应用时先核对后续发布，优先切回旧镜像并保留兼容的数据库字段和已生成副本。

## 0113 第113批－空间交接复制可交接资源到个人空间（功能，2026-11-18）

- Plan：保留 `root` 接收和普通账号交接各自的成员处理规则，扩展个人空间副本，提供历史 `root` 交接补齐入口。
- Do：普通账号跨空间复制成功后执行原所有权变更。`root` 继续独立复制，已是源空间所有者时可发起补复制。复用任务进度和知识库映射，新增空间自建助手、独立技能归档和业务会话文本，映射可用的知识引用。任务表升级至 PostgreSQL 150、SQLite 67。助手的外部配置需在目标空间重新选择，会话附件和运行状态留在源空间。
- Check：本地工作空间、平台管理及复制授权后端回归通过。SQLite 初次发现测试仍断言旧版本，更新断言并检查新增字段后复验通过。前端 14 项测试及 `vue-tsc` 通过。未实测线上技能归档和实际资料交接。
- Act：仅本地提交。堡垒机检查无可复用登录连接，空间 10000 的线上数据核对和补齐待完成。

## 0112 第112批－云端发布平台知识库归属与交接字段（部署，2026-11-17）

- Plan：用户明确要求将0111批同步云端，在「平台管理 → 知识库与文档」显示当前空间所有者、知识库创建者及最近成功交接信息。
- Do：仅从57235b5提交归档构建 AnyDoc 后端及前端，逐项确认与已验证源码一致，排除工作区已有登录／翻译／方案修改。新增 scripts/deploy/platform-ownership.py，沿用差分二进制与静态文件发布流程，备份数据库、Compose、配置及容器摘要后，将应用和前端更新为 platform-ownership-0112；数据库保持149，不新增或执行数据库迁移。旧镜像及恢复材料保存在 /home/work/apps/weknora-platform-ownership-0112。
- Check：复用源码一致的后端55项、前端23项回归与 vue-tsc 通过结论；本批提交归档的前后端生产构建、二进制差分还原和SHA256校验通过，保留前端既有大包提示。上线后应用healthy、重启0，数据库149／dirty=false，229项前端文件、后端二进制、运行配置、Nginx及其他容器身份与预期一致；20张表（含空间、用户、成员、知识库和文档）的发布前后摘要完全一致，平台列表等未登录请求及错误MCP令牌均被拒绝。公网 https://xkhub.zhuanspirit.com/ 返回200并转到公司SSO，未代登录或宣称真实管理员列表验收通过。
- Act：云端发布完成，仅本地提交本批部署脚本和本条记录，不推送Git；保留既有未提交内容。证据位于忽略目录 .standard-runtime/platform-ownership-deploy-0112 及服务器 verified.json；原有归属和权限未修复或改写。用户登录后刷新平台知识库列表查看新增列；需要恢复时先核对后续发布，再按本批备份切回旧应用／前端镜像，不自动恢复在线数据库。

## 0111 第111批－平台知识库列表补充真实归属与交接信息（界面，2026-11-17）

- Plan：用户确认在截图「平台管理 → 知识库与文档」列表补充字段，直接区分旧空间名称、当前空间所有者和知识库历史创建者。本批仅落实该列表与关联弹窗称谓，不扩大到空间切换菜单或历史数据修复。
- Do：列表「名称」与「更新时间」之间新增「归属信息」列，展示当前所有者、知识库创建者及最近成功交接的双方，悬停显示时间；交接弹窗「原所有者」改为「当前所有者」。平台资源接口按当页空间批量读取有效 owner、用户基本展示字段和最近成功交接审计，完整保留多位所有者；复制和失败交接不作为归属变更，缺失字段与无记录分别提示。复用交接成功后的列表刷新，保留名称、实际成员关系及普通交接／root复制规则，无数据库迁移。关键实现为 internal/handler/platform_knowledge_ownership.go、platform_management.go 与 frontend/src/views/system/PlatformManagement.vue。
- Check：隔离 HEAD 仅叠加本批实现，后端相关55项测试通过，覆盖角色／创建者区分、有效多所有者、分页搜索、缺失账号、复制与失败审计不误判；前端23项回归、vue-tsc 与 Vite 生产构建通过，保留既有大包提示。初次前端用例因测试环境缺 URLSearchParams 失败，补齐浏览器测试全局后通过；初次类型检查发现测试数据推断过窄，补充类型后复验通过。ego-browser 在本地真实组件、模拟 API 数据下完成1500px／1180px布局、缺失资料、多所有者及交接时间提示核对；未改云端数据，未执行云端真实账号验收。
- Act：完成本地提交，不推送、不发布云端。中文说明同步到 docs/design/平台管理与全局模型实现说明.md；构建、测试及截图证据保留在忽略目录 .standard-runtime/platform-ownership-0111，本地浏览器验收空间与预览服务已关闭。仅暂存本批文件和本条日志，保留已有登录、翻译、方案及日志修改；历史错误交接仍需按真实记录另行处理。

## 0110 第110批－云端发布 root 接收空间资料复制流程（部署，2026-11-17）

- Plan：按用户明确授权，将0109批更新云端；root 接收复制资料到个人工作空间，源用户权限不变，普通用户交接不变。
- Do：从183de6a提交归档构建前后端，未包含工作区已有登录／翻译／方案修改。后端anydoc生产构建、前端229项静态文件及PG149迁移以SHA256清单核对；通过scripts/deploy/workspace-root-copy.py备份数据库／Compose／配置后，将应用与前端镜像更新为workspace-root-copy-0110。保留旧镜像和/home/work/apps/weknora-workspace-root-copy-0110恢复材料。
- Check：提交归档116项后端测试通过、1项需要外部环境的测试跳过；20项前端回归、vue-tsc、前后端生产构建及独立PG建表／写入／降级验证通过。云端PG149、dirty=false，新任务表存在；应用健康、前台访问、认证拒绝、MCP入口保护及229项静态文件哈希通过。19张表保护摘要包含用户／成员关系／知识库／文档及平台配置，与发布前一致；其余9个容器身份和启动时间、Nginx、runtime及应用配置保持不变。浏览器刷新https://xkhub.zhuanspirit.com/可访问管理员登录页；当前无登录态，本批未执行真实管理员点击复制、真实资料复制或历史成员角色修复，功能验收依据隔离数据与服务测试。
- Act：云端发布完成并创建本地记录提交，不推送Git。证据在忽略目录.standard-runtime/workspace-root-copy-0109及云端verified.json；浏览器验收空间已关闭，原工作区修改保留。需要恢复时先核对后续发布，再使用本批备份切回旧应用／前端镜像，不自动降级任务表或覆盖在线数据库。

## 0109 第109批－root 接收空间资料改为复制到个人空间（实现，2026-11-17）

- Plan：用户确认系统管理员操作空间交接、接替人为 root 时复制源空间全部知识库及文档；原用户保留资料、owner 身份和编辑权限，普通账号交接沿用原规则；同时授权更新云端。
- Do：新增 WorkspaceRootCopyService、精确跨空间 clone 授权和 PostgreSQL149／SQLite66任务表；维护队列按服务端预留目标ID复制，支持持久进度、同一请求幂等及失败续做。复用源文件、图片、分块及索引复制链，保留文档状态、目录和标签，当前Wiki页面／目录／引用改指副本；空间配置通过现有仓储解析平台共享覆盖，避免历史空间快照造成误判。原交接事务拒绝直接向root降级交接；前端选root显示复制规则、真实进度和重试结果。补充docs/design/root接收空间资料复制说明.md及scripts/deploy/workspace-root-copy.py。
- Check：后端针对空间交接、复制／移动权限、任务及SQLite迁移的回归通过；覆盖源成员关系和资料不变、root副本归属、同内容不同文档、文件与图片独立、索引映射、Wiki引用和重试幂等。前端20项回归、vue-tsc及隔离生产构建通过；PostgreSQL新迁移在独立临时容器内完成建表、写入和降级验证。既有未提交的飞书登录、翻译和文档修改未纳入测试源码或发布包。
- Act：完成本地提交；云端发布与最终验证单列0110批。解析中／删除中文档需结束后重试，root无权使用源私有存储或索引时明确失败；不复制凭证，不自动修复历史错误交接的真实成员关系，也不自动复制线上业务资料。Wiki复制当前内容，历史修订不作为本次资料副本范围。

## 0108 第108批－云端发布技能原样式与平台实际沙箱卡片（部署，2026-11-17）

- Plan：按用户明确授权，将0106及0107更新云端，只发布前端并使用现有普通用户验证；保留系统管理员已配置的服务器Docker沙箱、后端及现有权限。
- Do：确认隔离构建源码与提交6e61626的全部frontend源码一致，打包7,718,809字节、229个静态文件；新增scripts/deploy/skill-add-style.py，复用前端发布流程，备份Compose、配置及保护摘要后仅更新镜像frontend:skill-add-style-0108。保持独立MCP IP入口及Nginx／runtime配置，PostgreSQL继续148，不迁移或改写业务配置；发布目录/home/work/apps/weknora-skill-add-style-0108保留旧镜像与恢复材料。
- Check：31项回归、vue-tsc与生产构建通过；归档与静态文件SHA256全部一致，前后端健康、认证拒绝和CORS预检通过。真实普通用户通过界面上传临时ZIP返回201，确认页显示“服务器Docker沙箱”、Docker图标、实际说明和“系统管理员已配置”，卡片无输入控件。返回后再继续及完成全程只有一次POST，安装记录为空；桌面和390px窄屏截图核对通过，重新打开来源及文件清空。临时技能通过原删除界面删除，原3项技能列表与启用状态恢复；最终只排除精确临时ID后的16表保护摘要与发布前一致，229项静态文件复核通过，后端二进制、其他10个容器身份及启动时间不变。未执行技能脚本或真实模型调用，未扩大管理员操作验收。
- Act：仅提交本批部署脚本和记录，不推送Git；前端已发布至https://xkhub.zhuanspirit.com/。本地证据、清理结果及截图位于忽略目录.standard-runtime/skill-default-sandbox-0107，云端verified.json／final-verified.json记录发布和验收后核验；浏览器验收空间已关闭，既有工作区修改保留。需要恢复时先核对后续发布，再按本批备份切回原前端镜像／Compose，不还原在线数据库或其他服务。

## 0107 第107批－技能确认展示平台实际沙箱并验证授权密码连接（修复，2026-11-17）

- Plan：用户要求将0106样式更新云端，并将默认沙箱卡片显示为平台管理员已配置的实际沙箱；继续只读、不改变技能上传、绑定或执行逻辑。用户随后明确提供本次SSH凭据并授权代为登录，要求成功后更新连接说明。
- Do：SkillSettings.vue 打开抽屉时复用现有 listSandboxConfigs，只保留名称、类型、描述和ID；复用后端图标及卡片样式，显示“系统管理员已配置”，脚本关闭时显示“已停用”。不伪造就绪状态，多份配置全部只读展示，不选择首项或新增默认绑定；加载中、查询失败和无配置有真实提示，查询失败不阻止上传。更新六语文案和两项回归。SSH在原生交互提示中使用本次授权密码，未写入文件、命令参数、日志或Git；连接文档新增明确授权下的密码登录方式与实测边界，使用账号占位符。
- Check：隔离HEAD仅叠加本批前端，技能及ZIP回归15项、国际化16项共31项通过，vue-tsc及Vite生产构建通过；构建仅在验证进程关闭Less工作线程，保留既有大包提示。现有普通用户真实接口返回服务器Docker沙箱名称、类型和描述，config为空、脚本开关启用；代码只读取该既有平台范围接口，未修改后端权限。授权密码登录及独立SSH检查均成功，目标账号work、主机tjtx168-24-143.zhuanos.com、地址192.168.24.143，探针返回verified；本次未出现额外验证码。定向diff检查通过。
- Act：仅本地提交实现、回归、六语文案、SSH说明及本条记录，语言和日志仅暂存本批片段，保留既有工作区修改。独立源码、构建和验证证据在忽略目录.standard-runtime/skill-default-sandbox-0107；用户已授权发布，后续从本提交打包前端并记录云端与真实页面验收结果，不进行Git推送。

## 0106 第106批－恢复添加技能抽屉与默认沙箱展示（样式，2026-11-17）

- Plan：用户确认保留现有技能上传和执行逻辑，仅恢复原有前端样式；沿用右侧抽屉及“添加→确认”展示，将原沙箱配置区域改为只读默认沙箱卡片，不恢复安装或新增绑定。
- Do：SkillSettings.vue 复用 SettingDrawer、原步骤条、来源输入、ZIP上传区、技能信息和沙箱卡片样式；支持点击／键盘选文件、拖拽、清除和进度展示。默认沙箱仅说明执行时沿用现有配置，不查询或声明就绪、不选择或修改配置。继续调用原 registerSkillCatalogFromFile／registerSkillCatalogFromSource 及原参数；返回后再次继续使用已登记结果，避免重复提交，完成按钮仅关闭抽屉。补齐六种语言的五项展示文案，列表、权限、共享、启停、删除和后端均未修改。
- Check：13项技能组件及ZIP校验回归、vue-tsc、隔离HEAD仅叠加本批文件的Vite生产构建通过；构建仅在验证进程关闭Less工作线程，保留既有大包提示。国际化16项和样式守卫9项通过；字号字面量守卫仍失败，隔离本批与未修改HEAD均44处、基线33处，本批未增加，工作区既有修改另增1处，未扩大修复。ego-browser 在本地真实组件和模拟技能API中验证来源／文件各提交一次、返回继续不重复提交、文件选择／清除／ZIP拖拽及重开清空；桌面和390px窄屏布局正常，默认卡片无输入控件。未进行真实服务器上传或云端端到端验收；任务相关diff检查通过。
- Act：仅本地提交本批实现、回归、六语文案及本条记录；语言和日志仅暂存本批片段，保留既有飞书登录、方案、演示稿及历史补录修改，不推送、不发布云端。构建、测试、HEAD对照和截图证据保留于忽略目录.standard-runtime/skill-add-style-0106，本地浏览器验收空间和临时服务已关闭。

## 0105 第105批－管理员智能体云端发布及普通用户端到端验收（部署，2026-11-17）

- Plan：用户要求将0104更新到云端并完成端到端测试；SSH人工认证恢复后验证目标账号和主机。用户进一步明确仅验证当前普通用户，真实管理员操作暂缓。
- Do：仅从已提交851e4c4归档构建，不包含工作区飞书登录、语言和方案等既有修改。新增scripts/deploy/platform-agents.py，复用差分二进制及静态包发布流程，备份数据库、Compose、配置和业务摘要后更新前后端镜像为platform-agents-0105，PostgreSQL147→148；历史3个管理员智能体回填平台归属。云端备份和核验保留在/home/work/apps/weknora-platform-agents-0105，不推送Git。
- Check：提交源码177项后端相关检查、前端6项列表组件检查、vue-tsc和Linux AnyDoc／Vite生产构建通过；Vite仅验证进程关闭Less工作线程，保留既有大包提示。差分解压后目标哈希一致，云端229个静态文件和二进制哈希匹配，数据库148且dirty=false，应用healthy；配置、运行环境、Nginx及其他容器身份保持一致，未登录及错误MCP令牌请求均401。真实普通用户浏览器验证3个历史管理员智能体新增到“内置”、原配置只读、PUT／DELETE均403；收藏／取消收藏、通过原菜单复制、重命名副本且原名称不变、删除副本通过。真实选择历史管理员智能体发起模型对话得到“验收成功”，数据库消息归属确认跨空间执行；知识库可见数量仍为1。临时副本已删除，收藏恢复，保留“功能验收确认”会话；最终业务摘要仅排除精确临时副本ID后与备份前一致。浏览器中两次等待误用了收藏／保存的按钮文案，核对既有aria-pressed和“保存并关闭”后完成，无产品改动。关联知识库／Skill／MCP完整跨账号矩阵未执行；管理员新建和编辑按用户要求暂缓，不计为真实账号验收通过。
- Act：更新管理员智能体说明的云端状态与验收边界，本地提交本批脚本及文档。发布、构建、浏览器和最终核验证据保留于忽略目录.standard-runtime/platform-agents-deploy-0105；云端网址https://xkhub.zhuanspirit.com/，未混入既有工作区修改。

## 0104 第104批－管理员智能体统一归入平台内置（功能，2026-11-17）

- Plan：用户确认所有系统管理员新建及历史已有智能体均作为全平台内置，无需加入共享空间；沿用内置使用、收藏、复制和维护规则，最小改动并复用现有创建过程与前台样式。
- Do：新增持久平台归属标记，PostgreSQL148／SQLite65按已记录创建者回填历史管理员智能体，保留ID、来源空间、创建者及配置，不推断未知来源。列表和详情投影为调用者空间中的内置智能体，仍更新同一来源记录；普通用户、空间管理员、机器身份及旧身份回退不能维护原配置，普通用户复制品独立。管理员新建／复制自动归入内置，继续使用原入口和编辑器；仅适配编辑器字段判断，无样式改版。复用知识库可读过滤及工具鉴权，执行不借用管理员身份，历史共享选择器兼容转为调用者执行；补齐删除前拒绝以保护关联渠道，更新Swagger及中文说明。
- Check：隔离HEAD叠加本批代码，首轮92项、最终177项后端相关检查通过（含子用例）；最后增加的统一模型覆盖断言单独复验通过。扩大检查1006项通过，模型引用的2项缺少platform_model_defaults和会话作用域1项失败均在未修改HEAD对照复现，未修无关模块、不计为通过。前端7项真实组件回归、工作区vue-tsc通过；首轮Vite构建Less工作线程超时，隔离源码并仅在验证进程关闭预处理工作线程后生产构建通过，保留既有大包提示。SQLite完整升级及新迁移两轮up/down通过；独立PostgreSQL0→147→148→147→148通过，历史字段摘要一致、dirty=false。独立Linux AnyDoc生产构建通过，二进制291536128字节；未发起真实模型问答或真实账号浏览器端到端验收。
- Act：新增docs/design/管理员智能体归入平台内置说明.md；仅暂存本批文件和本条记录，保留既有飞书登录、语言、方案、演示稿及历史补录修改，不推送、不发布云端。测试、构建和HEAD对照证据保留于忽略目录.standard-runtime/platform-agents-0104，独立PostgreSQL测试容器及网络已清理。后续部署需同步更新前后端和数据库迁移，再用真实账号验收历史／新增分组、收藏、复制及管理权限；创建者未知历史资源继续保持原范围。

## 0103 第103批－服务器统一技能与个人工具权限（功能，2026-11-17）

- Plan：用户确认Skill上传一次保存在服务器，按私有／共享范围使用，不再逐账号安装；系统管理员新建工具归内置，普通用户未共享工具仅创建者可见，共享后空间授权账号可用。统一工具箱为内置／我创建的／共享资源，并要求测试后更新云端。
- Do：新增创建者、平台来源和技能启用字段，PostgreSQL147／SQLite64迁移按可确定归属回填，无法确认的历史资源保持隔离。目录、MCP读写、共享及运行时缓存均使用真实调用者授权；资源ID消除同名遮蔽，旧智能体纯名称仅唯一匹配转换。Skill直接读取服务器归档，脚本按会话及版本自动装载并准备Python／npm常规依赖，准备失败不执行脚本。重做技能工具箱、MCP分组及成员入口，移除沙箱安装门槛；共享凭据仍由来源维护。新增接口文档、权限说明和备份／核验／故障恢复发布脚本，保留原有网络放行设置。
- Check：前端41项回归及工作区／独立提交源码vue-tsc通过，最终后端定向587项、数据库迁移7项、PostgreSQL隔离5项通过；首轮扩大回归6769项通过，其余33项既有失败（含子用例）在HEAD对照复现，本批引起的5项旧流程断言已更新并复验。PostgreSQL146→147→146→147及SQLite升级通过。提交f60df95独立Linux AnyDoc与Vite生产构建通过，二进制291532064字节，34,091,312字节差分还原哈希一致；7715854字节前端包229个文件一致。云端schema147／dirty=false，app healthy、重启0，认证拒绝、业务配置及原字段数据摘要、Nginx／runtime config与其他容器身份一致。ego-browser复用现有账号确认Skill三组、MCP分组、无沙箱技能列表4项、服务器文件及SKILL.md读取200；该账号为系统管理员，普通用户与跨账号拒绝由真实PostgreSQL及服务／仓库回归覆盖，未伪称普通账号页面验收或执行真实模型／脚本。
- Act：已按用户授权发布app／frontend:server-tools-0103，代码提交f60df95；数据库pg_dump、Compose／配置备份、manifest、verified.json及final-verified.json位于服务器/home/work/apps/weknora-server-tools-0103，可用空间约14.4GiB。本地构建／测试／页面证据在忽略目录.standard-runtime/tool-server-0101，隔离测试数据库容器已移除。上传首次在manifest生成完成前启动而中断，随后校验已传前缀并补传，发布前完整哈希通过；未发布不完整包。仅本地提交本任务及本批记录，语言文件／日志只暂存本批片段，既有登录及文档修改保留，不推送。历史同名数据可能阻止降级，故恢复只切回原镜像／Compose，不自动还原业务数据库。旧安装记录中的技能专属环境值未自动映射新目录ID，特殊系统依赖／业务凭据仍需配置，旧归档暂保留待安全回收。

## 0102 第102批－归档并清理服务器旧版知识库（运维，2026-11-17）

- Plan：沿用用户确认的完整归档后清理范围，退役192.168.24.143旧版80／8080／8787服务；保护本地工作区与云端新版8081／18081和Langfuse 3000。用户随后明确要求“别验证了直接删除”，停止后续备份和恢复验证并执行已授权清理。
- Do：将3个源码／配置／历史目录、6个旧版数据卷、原镜像与旧容器可写层直接流式归档到用户指定局域网盘，保存文档附件、数据库、向量数据及恢复材料；另保存全库SQL、原始容器／镜像配置与5个独立旧构建镜像补充包。共保留35个相关镜像和191个缓存层，提供恢复说明及已取得哈希清单；备份不暂存在服务器磁盘。
- Check：用户停止验证前，主快照和补充包已完成逐文件校验，共222,279项、182,159个普通文件、17,981,245,336字节，内容、权限、属主及链接一致；SQL已读取确认完成标识，业务库66表66,022行。独立PostgreSQL补充物理包存在末尾读取异常，前端便携镜像加载后的配置哈希不一致，均未通过验证；数据库与完整应用实际恢复演练未完成，按用户要求停止，主快照中的原始数据已保留。此前本地原45个文件字节和1个既有删除状态核验保留。
- Act：按明确ID／名称移除10个旧容器、6个独立旧卷、34个旧版及构建镜像、1个旧网络及3个旧目录；无全局prune、Docker重启或/home/work/apps改动，共用Redis镜像及新版所需共享层保留。旧端口全部关闭，新版11个容器身份、启动时间、镜像、配置和排序后挂载一致，8081／18081／3000均200。根分区可用空间从763,715,584字节增至16,539,123,712字节，实际增加14.69GiB。归档保留已知未通过验证的补充材料并明确标注，未宣称完整恢复演练通过；只提交本条记录，不推送。

## 0101 第101批－统一堡垒机共享连接与目标身份核验（运维，2026-11-17）

- Plan：用户要求先解决人工终端已登录但 Codex 无法连接的问题，再继续已批准的旧版完整归档与清理；保护本地工作区和服务器新版。
- Do：确认既有 SSH 配置已开启 ControlMaster auto；旧堡垒机 Kerberos 票据过期，排查期间使用的 ControlPath=none 又禁用了新连接共享。新增 scripts/ops/Connect-WeKnoraServer.ps1、weknora-ssh-check.py 和服务器SSH共享连接说明，统一读取 ssh -G 展开的共享路径，以只读登录核对账号、主机名及 IP；重连使用 ssh -O stop 保留现有活动会话。密码与验证码仅由用户输入原生 SSH 提示，不保存个人账号或认证凭据。
- Check：修复 WSL 路径反斜杠及 PowerShell 5 中文脚本编码问题，PowerShell 5／7 语法与 Python 语法检查通过；缺少连接、禁用共享、非 socket 文件、残留 socket、正常登录、认证拒绝、错误主机、错误账号和通道关闭 9 个模拟场景通过。真实无连接检查按预期返回 no_master／退出码2；用户在 Codex 内置终端重新认证后，两次独立探针实际登录 work@192.168.24.143，账号、主机和 IP 一致，PowerShell 检查返回 verified／退出码0。Windows PowerShell 5 默认 Restricted，未修改或绕过执行策略，文档提供直接 SSH 和 WSL Python 入口。外部窗口未显示、Computer Use native pipe 不可用均如实处理，未将进程启动当作登录成功。
- Act：修复已完成并验证连接可复用；只提交本批运维脚本、说明及本条记录，保留此前45个文件校验值和既有删除状态，不修改业务实现、运行配置或服务器数据，不推送。旧版归档和删除尚未开始，接续进行资源盘点与备份校验，继续保护本地版本及8081／3000服务。

## 0100 第100批－云端启用内部网络地址放行（部署，2026-11-16）

- Plan：沿用用户同意的限制调整范围，将0099发布到当前云端，保持功能、前端、身份和业务权限；不使用截图中的真实令牌，不改公司前置网关或宿主机端口映射。
- Do：从提交 `fa02789eb5fde104ffad7d54ae81bee0e06a5f81` 独立源码完成 Linux AnyDoc 生产构建，291486624字节二进制以30049291字节差分上传并核对还原哈希。新增 `scripts/deploy/network-unrestricted.py`，备份Compose／配置及受保护数据摘要，只替换app二进制和docreader两份Python文件，镜像均为 `network-unrestricted-0100`；两服务Compose持久设置 `WEKNORA_NETWORK_UNRESTRICTED=true`，无数据库迁移。
- Check：0099最后两处调整的4项复验、生产构建、差分还原及部署脚本语法核验通过；相关回归结果和13个扩大检查失败的HEAD对照保留于0099证据。线上app／docreader均healthy且重启0，schema146、dirty=false；只增加两服务网络开关，其他环境变量、入口、挂载、端口、业务配置及前端／其他容器一致。缺失或错误MCP令牌的GET／POST／DELETE均401，账号、MCP管理、沙箱管理接口无认证仍401，跨域预检204。Python容器内原内网IP和内部域名验证通过、非HTTP协议继续拒绝；目标VOC地址无令牌返回401。复用ego-browser现有会话，以临时停用MCP服务保存同一 `http://192.168.95.47:3453/mcp` 返回200，连接测试到达上游并提示 `authorization required`，不再触发SSRF；临时服务已正常删除，未调用工具、模型或知识问答。最终排除精确临时ID后，既有账号／成员／模型／技能／端点／共享授权／沙箱配置摘要与发布前一致。
- Act：服务器备份、manifest和verified.json／final-verified.json保留于 `/home/work/apps/weknora-network-unrestricted-0100`；本地构建／测试／脱敏浏览器证据位于忽略目录 `.standard-runtime/network-unrestricted-0099`。仅回收可重建Docker source.local上下文缓存，保留全部镜像和历史备份，可用空间约605MB。只本地提交脚本和本条记录，不推送；用户可直接重新保存原MCP配置，令牌及上游服务自身认证继续生效。恢复限制需先核对后续发布，再恢复本批Compose中的原镜像／开关并重建两服务，不恢复数据库、不覆盖线上业务数据。

## 0099 第99批－内部部署统一放开网络地址限制（限制调整，2026-11-16）

- Plan：用户确认内部系统取消 IP、域名、端口及内外网地址准入限制，保留登录、空间／角色权限和 API／MCP 令牌；随后限定「不改动任何功能就只做限制修改」，因此不修改 MCP 表单、错误提示或业务流程。
- Do：新增显式部署开关 `WEKNORA_NETWORK_UNRESTRICTED`，统一覆盖 Go URL、DNS／最终连接、重定向地址与抓取浏览器解析限制，Python 文档解析 URL 和浏览器代理限制，沙箱控制面地址及嵌入渠道来源／iframe 限制。未启用时沿用原策略；开启时保留 HTTP(S) 格式、TLS、超时、跨来源凭证处理、鉴权及用户沙箱执行配置。Compose 与部署说明同步透传，网络放行不扩大原白名单的凭证信任含义。
- Check：从 HEAD 独立导出并仅叠加本次文件验证，未混入既有登录修改。Go 首轮网络／MCP／沙箱／中间件／路由 2155 项通过，补充网页抓取和云之家 106 项通过，放行模式鉴权 39 项通过，相关模块集成 396 项通过；Python URL／代理 16 项通过。初次测试因未挂载既有 Go 依赖缓存失败，补挂后通过；扩大测试的 13 个失败（含子用例）全部在未修改 HEAD 对照中复现，属于租户密钥、模型默认值及会话测试的既有问题，未扩大修改范围。最后两处布尔值大小写及浏览器 DNS 限制调整将在生产构建前复验并记录发布批次。
- Act：只提交本次网络策略、测试、Compose、部署说明及本条记录；`.env.example` 与 CHANGELOG 仅暂存本次片段，保留原有登录、语言与方案修改，不推送。云端沿用已授权范围发布并启用持久开关，实际生产构建、发布及线上验收续记0100；外部公司网关、防火墙及供应商规则仍由对应设施控制。

## 0098 第98批－云端MCP连接页改用IP端点地址（部署，2026-11-16）

- Plan：按用户明确要求，修改云端截图中的MCP「端点地址」及客户端配置，使用已验证的8081 IP入口，仅凭端点令牌连接；网页继续使用公司域名登录。
- Do：从0097提交 `22989e0fa08136cfaa41d73f6e782b374bfe10f1` 的独立frontend源码构建，设置 `VITE_MCP_BASE_URL=http://192.168.24.143:8081`，上传7723367字节前端包并核对SHA256。新增 `scripts/deploy/mcp-direct-url.py`，备份Compose、配置与保护摘要，沿用既有Nginx、运行时config.js及入口脚本，仅发布 `weknora-mcp-images/frontend:mcp-direct-url-0098`；后端仍为0096，无数据库迁移。
- Check：沿用0097的12项回归及vue-tsc，正式Vite构建和部署脚本语法核验通过，保留既有大包提示；230个静态文件哈希一致，后端healthy、前端重启0、数据库146且dirty=false。首轮环境变量列表、第二轮挂载列表因顺序比较触发自动恢复原前端；脚本分别改为按键值及排序比较后，r3发布通过，内容未发生变化。Nginx、运行配置、后端二进制、其他容器及既有账号／模型／工具／端点摘要保持一致；IP入口GET／POST／DELETE的缺失和错误令牌均401，预检204。复用ego-browser已有登录会话验证真实MCP连接抽屉和四种配置均使用IP且保留Bearer；独立无Cookie请求以有效临时端点令牌完成2025-11-25初始化、2026-07-28发现及两版工具目录读取，均200且无重定向。此前首次新协议探针遗漏Mcp-Method返回400，补齐协议头后通过，不改产品协议代码。验收端点已正常删除且原令牌401，未执行工具、模型或知识问答；最终复核既有端点与其他受保护配置一致。
- Act：生效备份、manifest、verified.json和final-verified.json保留于服务器 `/home/work/apps/weknora-mcp-direct-url-0098-r3`，前两轮恢复记录分别保留于无后缀及r2目录；本地构建、脱敏浏览器证据与截图在忽略目录 `.standard-runtime/mcp-token-only-0097`。只本地提交脚本和本条记录，保留其他工作区修改，不推送；用户刷新页面后复制新配置，已有客户端仅替换URL并保留原令牌，需公司网络或VPN可达IP。若需恢复，先核对后续发布再按r3备份恢复前端镜像和Compose，不恢复在线数据库、不修改账号或端点令牌。

## 0097 第97批－MCP端点与客户端配置支持独立IP入口（修复，2026-11-16）

- Plan：用户确认截图中的MCP「端点地址」恢复为 `http://192.168.24.143:8081/mcp/<endpoint_id>`，四种客户端配置同步使用该入口，仅凭MCP专用令牌连接。此前请求的免扫码范围通过IP接入落实，不改公司网关和网页登录，也不改为账号Token。
- Do：`mcpServerIntegration.ts` 增加独立HTTP(S) origin参数，`McpServerIntegrationSettings.vue` 通过构建变量 `VITE_MCP_BASE_URL` 统一生成展示、复制及Streamable HTTP／VS Code／Claude Code／STDIO配置；未配置或非法地址时沿用原地址。新增两项回归和 `docs/deployment/MCP专用令牌与IP接入.md`，不把本机或部署IP硬编码入通用函数。
- Check：从HEAD独立导出frontend，仅叠加本批三文件，12项MCP配置回归及vue-tsc通过，定向diff检查通过。只读核实后端及前端IP入口缺失／错误令牌均401、预检204；有效临时端点令牌完成旧协议初始化和工具目录读取，同一令牌经公司域名仍302至SSO。临时端点已通过正常接口删除，原令牌再请求401；未执行工具、知识问答或模型调用。正式构建与页面验收续记0098。
- Act：仅本地提交三份前端文件、接入说明及本条记录，保留既有登录、语言、方案文档及日志历史补录差异，不推送。用户已要求修改云端截图对应页面，后续以本提交独立构建并仅发布前端；已有客户端需更新URL，公司内网或VPN连通性仍是IP接入条件。

## 0096 第96批－云端发布 root 工具默认共享（部署，2026-11-16）

- Plan：按用户直接更新云端的授权，发布0095；用户再次明确仅覆盖 `root Workspace`，不扩大到其他系统管理员空间。堡垒机共享会话两次失效，用户恢复后继续，不代输认证口令、不修改主机信任。
- Do：从提交 `755d5dfdc304fbd9e336ef3015ab29f0695ea1ef` 独立导出源码并完成Linux AnyDoc生产构建；新增 `scripts/deploy/default-shared-tools.py`，上传约31.2MiB差分及迁移文件，验证还原哈希、备份Compose／配置及313402312字节数据库后，仅更新后端为 `app:default-shared-tools-0096`。PostgreSQL由145升146，工具来源固定10006，全局基础设施来源保持10000；root现有两个技能覆盖全部3个共享空间，共6条默认授权，保留原2条共享记录的ID、归属和发起者。发布前后仅清理可重建的source.local构建缓存，释放约315.2MB及291.5MB，保留历史镜像和备份；最终可用约910MB。
- Check：0095的1073项相关检查、正式构建、差分本地／云端还原、迁移哈希及Python语法核验通过。线上后端健康200／healthy、重启0，二进制SHA256为 `fb65f74599869a8a622ccc25255c0b6c4c9b0b0dc9aa11357427209e61bcc361`，schema146且dirty=false。账号授权、成员关系、模型、工具、智能体、全局沙箱配置摘要一致，其他容器、前端、配置文件、环境变量、挂载及SSO／401／embed404门禁核验通过。使用ego-browser复用现有登录会话，确认“123”空间的只读成员视图列出upload-check与eli5且显示可使用、来源root Workspace；个人智能体选择已有Docker沙箱后可选择这两个共享技能，随后取消且未保存。当前账号本身为系统管理员，该页面验证不代替普通账号越权验收；普通成员与未加入隔离由0095回归覆盖。未安装或执行技能、未调用模型，root当前无MCP资源，MCP新增自动共享由本地测试覆盖。
- Act：备份、manifest、保护摘要及verified.json／final-verified.json保留于服务器 `/home/work/apps/weknora-default-shared-tools-0096`；构建、测试及页面语义证据位于忽略目录 `.standard-runtime/default-shared-tools-0095`，专用测试容器已移除。仅本地提交部署脚本和本条记录，保留既有工作区修改，不进行Git远端推送。后续恢复前先核对发布状态，按需恢复旧镜像／Compose；不自动还原在线数据库或删除共享授权，避免覆盖业务写入。

## 0095 第95批－root 工具默认共享到全部共享空间（功能，2026-11-16）

- Plan：按用户确认，仅将 `root Workspace` 的技能与非内置 MCP 默认共享到全部已有及新建共享空间；普通用户须加入空间后才能在自己的智能体选择工具。用户明确同意这些公共工具免除来源空间成员要求，管理员不因此加入目标空间或获得其他资源权限；后续权责变化仍须确认。
- Do：新增独立工具来源单例 `platform_tool_sources`，首次绑定 root 系统管理员个人默认空间；保留原全局基础配置和沙箱来源。PostgreSQL000146／SQLite000063 增加默认授权标识并一次性补齐历史资源；新增工具、新建共享空间与授权在同一事务提交，用来源单例行锁协调并发。运行时仍验证使用方成员关系；其他管理员或普通空间的工具、手动共享及取消权限沿用原规则。取消不会被读取、重启或其他新增操作恢复；共享不安装技能、不改内置智能体配置、不移动源凭据。
- Check：以独立 HEAD 源码叠加本批文件，在 Linux Go1.26.10 中通过来源与仓储10项、共享服务／接口／工具18项、相关MCP／路由／技能／DTO／中间件852项、技能与MCP服务188项及独立PostgreSQL5项检查（均含子用例，共1073项）。覆盖仅root来源、与沙箱来源分离、已有／新增空间与工具、未加入拒绝、退出失效、取消保持、事务失败回滚、真实HTTP MCP复用来源token及PostgreSQL并发不漏授权；两种数据库迁移down/up/down/up及保留原共享发起者通过。本批定向diff和gofmt检查通过；未执行真实模型或安装技能，未将本地验证计作云端验收。
- Act：本批代码、双向迁移、设计说明及本条记录创建本地提交；保留既有飞书登录、语言文件、知识生产方案及历史补录等未提交修改。隔离源码与测试证据位于被忽略的 `.standard-runtime/default-shared-tools-0095`；用户已授权测试通过后直接发布云端，正式构建与发布结论另记0096。

## 0094 第94批－云端发布技能描述文本兼容修复（部署，2026-11-16）

- Plan：按用户确认及更新云端的授权，发布0093的最小兼容修复，使用未经修改的原始eli5.zip验收，保留公共配置共享、用户自行选择安装和启用的方式。
- Do：从修复提交 `7656d856922ffca29573a50ec37096405087de76` 独立导出正式源码，完成Linux AnyDoc构建；新增 `scripts/deploy/skill-description.py`，以约25.1MiB的zstd差分发布后端镜像 `weknora-mcp-images/app:skill-description-0094`，保留前端、配置、沙箱与其他容器，无数据库迁移。部署前备份Compose、配置及313301485字节数据库dump并验证可读，保留原镜像。
- Check：沿用0093的91项相关回归；正式构建、Python语法及差分本地／线上还原哈希通过，新二进制SHA256为 `3e75e032c4862a22b76f76eacb410e9659f2a94860ef6afc644137e950dd05fc`。发布后后端healthy、重启0、schema145且dirty=false，前端、配置、其他容器及受保护数据摘要一致，公共沙箱启用及socket挂载保留，SSO、embed404和未登录接口401检查通过。公网使用原始567字节eli5.zip上传返回201，刷新后仅一条eli5，描述中的 `<topic>` 正常保留显示，安装列表为空。验证脚本首次等待“完成”按钮超时，检查确认已登记、实际后续按钮为“安装到沙箱”，随后取消安装且未重复上传；未执行Skill或调用模型。最后只读复核镜像、二进制、健康及沙箱挂载通过，可用1199017984字节。
- Act：发布备份、manifest及verified.json保留于 `/home/work/apps/weknora-skill-description-0094`；本地构建、最终核验及浏览器证据位于被忽略的 `.standard-runtime/skill-description-deploy-0094`。保留测试账号中的eli5及结果页供用户测试，不代安装或启用。仅本地提交部署脚本及本条记录，保留其他未提交修改和历史补录，不推送；若需恢复先核对后续发布，再按需恢复旧后端镜像／Compose，不还原在线数据库。

## 0093 第93批－最小放开技能描述的标签文本兼容（修复，2026-11-16）

- Plan：用户确认，仅放开 Skill description 中的标签文本限制，兼容 eli5 的 `<topic>`、JSON及XML说明，保留必填、1024字符、YAML、名称与压缩包安全规则，并要求验证后更新云端。
- Do：仅删除 `internal/agent/skills/skill.go` 对description的XML模式拒绝，名称校验沿用原规则。新增描述／元数据解析和ZIP回归，覆盖占位符、JSON、XML文本、原始清单保留、平铺／单层目录及附带脚本；未改原始eli5包、前端、依赖、权限或执行能力。
- Check：从HEAD独立导出并仅叠加本批文件，离线Linux验证技能包全量61项及归档相关30项通过（含子用例）；既有必填、长度、YAML、目录穿越／符号链接等拒绝检查继续通过。首次新增用例误将YAML块尾换行计入预期，改用明确去尾换行的 `|-` 后通过，未因此扩大产品改动。gofmt和diff检查通过；原始eli5本轮发布与公网验收续记0094。
- Act：仅本地提交实现、回归及本条记录，保留已有飞书登录、国际化、方案文档和历史补录等修改，不推送。隔离源码和测试日志位于被忽略的 `.standard-runtime/skill-description-0093`；后续仅发布后端，沿用现有公共沙箱及前端配置。

## 0092 第92批－配置服务器 Docker 沙箱并清理部署残留（部署，2026-11-16）

- Plan：按用户授权在现有服务器配置技能运行沙箱，磁盘不足时先检查压缩包等部署残留；保留业务数据、数据库备份、历史镜像及已有账号权限。仅配置沙箱，不代用户安装技能、调用模型或修改现有智能体。
- Do：新增 `scripts/deploy/sandbox-cleanup.py`、`docker-sandbox.py` 及 `sandbox-probe/main.go`。原根分区50GB、使用率99%，可用851894272字节；逐项排除容器挂载并校验哈希，删除5个可从保留镜像恢复的历史二进制和32个旧差分／前端压缩包，共37个文件、2008680277字节（约1.87GiB），保留数据库dump、初始data／files归档、近期0089／0091发布包及无法确认的文件。拉取v0.9.0标准沙箱镜像并固定 `mirror.ccs.tencentyun.com/wechatopenai/weknora-sandbox@sha256:fd0f71887cde3d48ca3d8c502a12ca21b8aa87d23df9b9720f76252003dc17c4`；后端Compose启用 `WEKNORA_SANDBOX_DOCKER_ENABLED` 并挂载Docker socket，沿用入口脚本按socket组授权appuser。通过项目原生配置解析器、网络策略与Docker适配器验证后，事务新增公共来源空间10000中的「服务器 Docker 沙箱」（`cddc242e-727a-4c96-9732-714d4abcd62a`）：每会话独立容器、1核／512MiB／256进程、bridge网络、命令120秒超时、空闲900秒回收。普通账号的管理接口403不作绕过或提权，配置通过已授权服务器部署写入；账号权限及接口脱敏保持原状。
- Check：Go探针从HEAD独立源码编译，初次离线构建缺模块缓存，挂载已有缓存后通过，无依赖升级。首轮临时探针因trimpath后gojieba字典路径缺失而启动失败，自动恢复原Compose与健康后端且未落库；r2仅为探针指定镜像内已有 `JIEBA_DICT_DIR` 后部署成功。真实appuser验证daemon健康、创建／连接／删除沙箱、Python3.12／Node20／uv／Git、中文文件读写、产物目录、跨命令状态、超时和PyPI HTTPS出网均通过，沙箱内无宿主socket或应用配置挂载，临时容器及探针文件已清理。后端healthy且重启0，前后端镜像与后端二进制不变，数据库145且dirty=false；其他容器、账号授权、成员、模型、系统设置、MCP及技能目录／安装／共享摘要、配置文件、前端首页及config.js保持一致；SSO、embed404、未登录接口401及socket权限核对通过。公网登录账号GET配置200且配置内容脱敏，创建智能体的技能页实际出现新沙箱选项，已取消弹窗且未保存。清理及拉镜像后可用2294120448字节（约2.14GiB）；Python语法、gofmt及diff检查通过。技能安装仍为0，未将运行环境探针等同于技能或模型调用验收。
- Act：清理计划／删除清单、首轮恢复证据保留于 `/home/work/apps/weknora-docker-sandbox-0092`，生效配置、Compose与配置备份、探针及最终核验记录位于 `/home/work/apps/weknora-docker-sandbox-0092-r2`；本地诊断与构建记录在被忽略的 `.standard-runtime/sandbox-0092`。仅本地提交本批脚本和记录，保留既有修改及历史补录，不推送。用户刷新后可在「智能体→技能→运行沙箱」选择新配置，测试技能仍需安装再启用；若需恢复，先核对新增会话和配置引用，按需使用Compose备份，不自动还原数据库或删除已在使用的沙箱。

## 0091 第91批－云端发布技能上传预检与错误提示（部署，2026-11-16）

- Plan：按用户“更新到云端”的授权，将0090修复发布至现有云端服务。从 `187723e5b501987219b9b07176cf30029af1c775` 独立导出源码构建，排除工作区既有飞书登录、国际化和方案文档等修改；验收合法包上传、无效包本地提示以及网关HTML错误可读提示。
- Do：新增 `scripts/deploy/skill-upload.py`，将约7.36MiB前端包上传并核对SHA256，备份Compose、配置、Nginx及受保护数据摘要。基于当前前端镜像保留网关配置，仅替换静态资源并发布 `weknora-mcp-images/frontend:skill-upload-0091`，仅重建前端；后端沿用 `app:assistant-identity-0089`，无数据库迁移。保留原前端镜像和Compose备份，脚本失败时仅在Compose仍为本批版本时恢复前端引用，不还原在线数据库。
- Check：独立源码45项相关回归、vue-tsc、Vite生产构建及部署脚本Python语法检查通过，保留既有大包提示。线上230个静态文件哈希全部一致，运行时config.js和Nginx配置一致，前端重启0、后端healthy，数据库145且dirty=false；后端二进制、其他容器ID／启动时间、账号授权、模型／工具配置摘要保持一致。SSO防护、embed.html直连404及未登录接口401检查通过。复用用户已登录会话，公网加载新技能bundle；缺清单和损坏ZIP均显示中文提示且0次上传请求；453字节合法包登记返回201，刷新后仍仅1条 `upload-check`，原ID不变且正文可读；含SKILL.md但缺YAML元数据的包实际收到400 HTML，页面显示可读中文HTTP400提示、保留文件且无HTML源码。发布日志最初因终端控制字符未被本地包装器解析，读取完整日志和服务器verified.json确认发布成功，未因此重复部署或回退；浏览器验证后再次只读核对数据／配置及服务一致，剩余磁盘855203840字节。
- Act：服务器Compose和配置备份、manifest、发布脚本、verified.json及final-verified.json保留于 `/home/work/apps/weknora-skill-upload-0091`；独立源码、测试、构建、上传和浏览器验证记录位于被忽略的 `.standard-runtime/skill-upload-deploy-0091`。仅本地提交部署脚本及本条记录，保留既有未提交修改和历史补录，不推送。用户刷新工具箱页面即可使用修复；保留测试技能和结果页面，未安装沙箱、执行技能或调用真实模型。原 `eli5.zip` 未提供，仍不能确认原包具体问题；若需恢复，先核对后续发布后仅恢复前端镜像及Compose引用。

## 0090 第90批－修复技能上传错误提示并补充最小测试技能（修复，2026-11-16）

- Plan：用户确认排查截图中的本地技能 ZIP 上传失败及 HTML 源码弹窗；按用户补充创建简单测试 Skill，保护既有登录、国际化和方案文档等未提交修改。原 `eli5.zip` 未提供，不将测试包结论当作原包失败原因。
- Do：使用 ego-browser 和服务器只读日志定位：合法测试包线上登记返回201；缺少 `SKILL.md` 时后端返回具体JSON校验错误，公司外层网关将400／404替换成公司HTML错误页，前端直接显示响应字符串。新增 ZIP 目录预检，在上传前提示损坏或缺少清单；服务端继续负责内容、路径、元数据与限额校验。统一将HTML错误转为包含HTTP状态的可读提示，技能登记收到异常200 HTML也按失败处理，保留原有JSON业务错误、413提示和会话刷新流程。新增六种语言文案及 `examples/skills/upload-check/SKILL.md`、示例说明；不执行技能脚本或真实模型调用。
- Check：45项HTML识别、ZIP预检、上传限额／超时、认证续期及国际化回归通过，vue-tsc与Vite生产构建通过，保留既有大包提示；初次类型检查发现新增测试样本的联合类型不兼容，明确样本类型后通过。真实SkillSettings组件配合本地模拟接口验证缺清单／损坏包不发上传请求、合法包登记完成、400 HTML可读提示且保留选中文件、无需重选即可重试；真实Axios拦截器对400／200 HTML均拒绝且不泄露源码，无Vue错误。初版验证容器遗漏组件需要的 `#toolbox-toolbar`，补齐后完成上述检查，未因此修改产品组件。经用户扫码登录，线上实际上传453字节测试包成功，刷新后保留且文件抽屉读取正文正确；无效包复现与截图相同HTML。后端healthy；仅登记用户要求的测试技能，未变更服务镜像、网关或沙箱配置。
- Act：记录、代码和示例仅本地提交，不推送、不部署；单独暂存六种语言新增文案及本条记录，保留原有差异。测试ZIP、构建、浏览器及服务器诊断记录位于被忽略的 `.standard-runtime/skill-upload-0090` 和 `frontend/tmp/skill-upload-0090`；清理诊断产生的远端tail及本次本地服务，线上保留 `upload-check` 供查看。后续上线须从提交独立构建前端，不能使用含既有工作区修改的验证产物；原包原因仍需原文件确认。当前空间未配置沙箱，目录登记不等于安装或运行，智能体使用仍须按现有流程配置沙箱、安装并启用技能。

## 0089 第89批－云端发布内置智能体与助手身份称谓（部署，2026-11-16）

- Plan：用户授权部署0088身份调整。从 `af2286b` 独立导出源码，排除工作区其他未提交修改，仅更新原8081后端及身份提示词；功能提示词原文和资源权限沿用现状。
- Do：新增 `scripts/deploy/assistant-identity.py`，核对线上共享工具0087、数据库145及四份原提示词哈希；备份数据库、Compose和配置，上传约31.9MiB二进制差分及约20KiB提示词包，校验还原结果后发布 `app:assistant-identity-0089`。仅重新创建后端，四份模板合计14处身份称谓生效；前端保留 `frontend:shared-tools-0087`，无数据库迁移或配置数据改写。发布前后分别清理可重建的未使用构建缓存，实际释放约898MB及293MB，保留历史镜像、数据库和备份；最终剩余约1.06GB。
- Check：独立源码的类型及默认值36项、配置45项、Agent／快速问答提示词42项、接口描述／路由／权限676项及平台内置智能体10项检查通过（均含子用例，共809项），Linux AnyDoc生产构建、差分还原哈希及部署脚本语法检查通过。线上后端健康HTTP200／healthy、重启0，二进制SHA256为 `dd124dcdf4031283739354cb377171e0fc4693647cda00815241490f488e29ec`；四份提示词哈希匹配，逐份核对新身份开头5／1／7／1处。数据库145且dirty=false，账号授权、成员身份、模型、工具、共享及已保存智能体配置摘要一致；其他配置文件、环境变量、挂载、前端HTML／运行时config.js及其余容器ID／启动时间保持一致。SSO防护和未登录接口拒绝检查通过，embed.html直连404，公网首页302至公司SSO。未调用真实模型或代用户登录，不计为五个入口的真实身份回答验收。
- Act：313298637字节数据库备份经 `pg_restore --list` 验证，Compose、配置、日志、manifest、verified.json及final-verified.json保留在服务器 `/home/work/apps/weknora-assistant-identity-0089`；独立源码、构建和验证记录位于被忽略的 `.standard-runtime/identity-deploy-0089`。仅本地提交部署脚本及本条记录，保留其他未提交修改，不推送。用户刷新后分别新建对话验收新身份；如需恢复，先核对后续发布，仅恢复0087后端镜像及Compose引用，不自动还原在线数据库。

## 0088 第88批－统一内置智能体与助手的身份称谓（调整，2026-11-16）

- Plan：用户确认，仅将四个内置智能体（智能推理、维基问答、快速问答、数据分析师）及侧边助手的身份声明改为 `You are the 侠客汇知识平台助手`，保留原本能力及其他系统提示词原文。
- Do：仅替换 `config/prompt_templates/` 下 Agent、基础问答、意图及兜底模板共14处开头的身份称谓，覆盖快速问答的问候、闲聊和未检索到资料等路径；职责、工具规则、权限约束、占位符及模板元信息保持原文。`internal/types/builtin_agent_identity.go` 配合 `CustomAgent.EnsureDefaults`，对目标内置智能体已保存的主提示词、意图及兜底提示词仅替换明确匹配的旧开头，保留后续内容及其他配置；复制品、其他内部智能体、自定义身份及正文中的旧名称不作替换。无数据库迁移或前端改动。
- Check：以独立 HEAD 源码叠加本批文件，在 Linux Go 1.26.10 中通过类型及默认值相关36项、配置全量45项、Agent／快速问答提示词相关42项检查（均含子用例，共123项）；覆盖已保存配置、正文保真、非提示词设置保持、重复读取及复制品独立。14处 YAML 提示词逐项解析并比对，确认仅开头身份变化，其他正文和模板属性完全一致；gofmt及本批diff检查通过。初次无模块缓存的离线运行未完成，挂载已有Go缓存后上述检查通过；未调用真实模型验证自我介绍，未将静态检查计为线上效果验收。
- Act：仅本地提交本批提示词、兼容处理、测试与本条记录；保留飞书登录、语言文件、知识生产方案、演示稿和历史补录等既有未提交修改，不推送。隔离源码归档及验证日志位于被忽略的 `.standard-runtime/identity-0088`。现有本地运行服务和云端尚未更新，后续发布时需携带新提示词配置及后端，再以新会话验证五个入口的身份回答。

## 0087 第87批－云端上线共享空间技能与 MCP（部署，2026-11-13）

- Plan：按用户“更新上线”的授权，将0086共享工具功能发布到现有云端8081服务；从cde4260独立导出源码构建，避免携带工作区既有飞书登录、语言文件和知识生产方案修改。沿用来源管理员维护、成员使用和MCP配置一次共用的规则。
- Do：新增scripts/deploy/shared-tools.py，核对原app:admin-login-home-0084及frontend:readonly-render-0082，备份数据库、Compose和配置；上传约32.9MiB二进制差分及7.4MiB前端包，严格校验还原结果和迁移文件。前后端均更新为shared-tools-0087，后端镜像补入PostgreSQL000145双向迁移，启动后由144升级到145。首轮前端监听尚未就绪、次轮挂载列表排序误报均自动恢复原镜像；补齐前端启动等待、按挂载路径和选项比较后，r3发布成功。重试核对原备份、回退状态及保护摘要，保留新增表和在线写入，未执行全库还原或删表。
- Check：隔离源码Linux AnyDoc正式编译、后端定向18项及相关包960项检查（含子用例）、前端37项检查、vue-tsc和Vite构建通过；沿用既有测试expose警告及大包提示。独立PostgreSQL验证145 up/down/up、唯一键、类型及三项外键约束通过，临时容器和卷已移除。线上后端/health为200且healthy，前后端均运行且无重启，二进制SHA256为11f52f9cb909624dfbb00e8ee6a2aa05dd1189ec1bcb1729f24dc466fa67bea7；schema_migrations为145且dirty=false，tool_shares约束完整、初始0条。230个前端资源逐项哈希一致，首页和运行时config.js核对通过；共享GET/POST/DELETE未登录均401，公司SSO保护及embed.html直连404符合预期。公网https://xkhub.zhuanspirit.com/返回302至zzsso.zhuanspirit.com。模型、工具配置、成员授权、BGE白名单、容器环境及挂载内容保持一致，其他容器自首轮发布前起ID和启动时间不变。未代用户登录或修改真实共享资源，不计为真实账号端到端验收；0086记录的扩大回归既有失败未重测、不计为通过。
- Act：数据库备份313294471字节并经pg_restore --list验证，原配置、各轮日志及verified.json／final-verified.json保留于服务器/home/work/apps/weknora-shared-tools-0087；构建、清单和校验记录保留于被忽略的.standard-runtime/shared-tools-deploy-0087。仅本地提交本批部署脚本及记录，保留原有未提交修改和历史补录，不推送。用户刷新后可从共享空间设置中的共享技能／共享MCP服务进行实际账号验收；来源资源仍需主动添加共享，未自动发布现有工具或凭据。

## 0086 第86批－共享空间复用技能与 MCP（功能，2026-11-13）

- Plan：按用户确认，成员可在自己的智能体选用共享技能和 MCP；源资源的修改由原管理者负责，共享空间管理员可取消共享；MCP 配置一次，共用来源连接和凭据，OAuth 采用发起共享者在来源空间的授权。共享仅授予使用，不转移资源归属，不允许成员修改或再次转分享来源资源。
- Do：新增 tool_shares、PostgreSQL 000145／SQLite 000062 双向迁移，以及共享空间 GET／POST／DELETE tool-shares 接口。工具箱提供共享入口，空间设置新增共享技能和共享 MCP 列表，成员端显示来源与可用状态并禁用管理操作；智能体可选用共享资源。每次读取核验双方空间成员关系，组织删除或来源退出清理授权；MCP 调用前复查共享和启用状态，沿用来源工具策略及成员会话访问限制，隐藏来源连接参数和凭据，拒绝成员编辑授权或刷新源目录。共享技能仅复用同一可访问沙箱镜像中已安装、启用的版本，读取／按名称执行前复查授权；修正混合来源归档和个人环境变量归属、公共镜像安装归属与配置锁。公共镜像依然包含安装文件，本批不提供文件系统级隔离或撤回已披露内容。Swagger 仅补入本批接口及响应字段，中文／英文文案及语言键检查同步接入。
- Check：隔离 HEAD 源码叠加本批后端改动，新增共享权限、成员退出／组织删除、撤销后调用拒绝、真实 HTTP MCP 使用来源 token、OAuth 共用来源授权和连接、技能目录／指定镜像、个人变量及系统管理员安装门禁回归通过；相关 MCP／Skill 服务检查、internal/mcp、router、agent/skills、handler/dto、middleware 和 docs 全量及 types 相关检查通过。修正元数据 not-found 错误链回归；补入现有 AnyDoc 静态库后 Linux anydoc 正式编译通过。前端 21 项设置相关检查、16 项国际化检查、vue-tsc 和最终 Vite 构建通过，保留既有测试 expose 警告和构建大包提示。SQLite up/down 本地验证通过，PostgreSQL 迁移未执行。真实 Vue 组件配合模拟接口验证空间入口、添加／取消、工具箱共享和成员端只读；窗口最小化未取得截图，不计为视觉或真实账号验收。扩大后端回归的模型引用／共享模型凭据、默认模型设置／配置脱敏、操作审批与 Python ensurepip 失败，均在纯 HEAD 同环境复现，未修无关模块、不计为通过；详见忽略目录 .standard-runtime/shared-tools-0086/go-baseline.log。
- Act：仅本地提交本批代码、迁移、测试、Swagger 与本条记录；保留飞书登录、语言文件、知识生产方案和历史补录等既有工作区修改，不推送、不发布。验证源码／构建记录保留于被忽略的 .standard-runtime/shared-tools-0086，关闭本次浏览器测试空间及开发服务器，移除本次专用测试容器。前端验证构建含既有工作区修改，不能直接用作本批独立发布包；后续发布须从提交构建前后端并执行相应数据库迁移，再进行真实账号验收。普通成员使用已安装技能，公共镜像安装仍需系统管理员，延续现有权限。

## 0085 第85批－云端放行公司 BGE 模型域名（配置，2026-11-13）

- Plan：用户授权修复云端 Embedding 保存失败；日志确认公司域名解析至私网地址，被未配置白名单的 SSRF 校验以400拒绝。仅追加 algoagent.zhuaninc.com，不修改模型、密钥或已有向量索引。
- Do：新增 scripts/deploy/bge-whitelist.py，通过已有堡垒机运维连接备份单项配置、容器及保护摘要；短事务写入 ssrf.whitelist 并记录 operator 维护审计，复用现有 Redis 配置通知使运行实例动态加载。保留环境变量提供的内部服务及 tokenhub 白名单，无服务重启、镜像更新或数据库迁移。
- Check：Python语法及本批diff检查通过；数据库读回新增域名，1个订阅者收到通知，后端日志确认加载。服务器直测 Embedding HTTP200、1024维，Rerank HTTP200、2项结果；真实后端健康200／healthy，前端首页200，模型及其他设置摘要、全部容器ID／启动时间／重启次数、Compose和config.yaml哈希均不变。未代用户保存模型或执行真实知识库入库，未将前端SPA的/health回退页作为后端健康证明。
- Act：单项备份、加载日志和verified.json保留于服务器 /home/work/apps/weknora-bge-whitelist-20261113T111537Z-5fd77b；凭据仅在内存用于直测，不进入脚本或记录。仅本地提交本批脚本及本条记录，保留既有未提交修改，不推送。用户可重新测试并新增1024维BGE模型；如需撤销，先核对后续白名单变更，仅移除本次域名并重新通知加载，不覆盖其他条目。

## 0084 第84批－云端发布管理员登录空间落点修复（部署，2026-11-13）

- Plan：用户授权更新线上；系统管理员主动切回个人默认空间或退出后重新登录均结束当前对其他空间的浏览，现有管理员权限不变。从453a690独立构建，仅更新原8081后端。
- Do：新增scripts/deploy/admin-login-home.py，上传约16.3MiB二进制差分并校验还原结果，备份数据库、Compose及容器摘要，发布app:admin-login-home-0084。首轮环境变量列表顺序比较触发保护并自动恢复原后端；改为逐项比较变量名和值后，在r2目录完成发布。前端保留readonly-render-0082，无新增数据库迁移。
- Check：独立55项认证服务及1327项接口描述／操作目录／中间件／资源访问／路由／会话检查、Linux anydoc生产编译、差分还原及部署脚本语法检查通过。线上后端健康200／healthy且重启0、运行二进制哈希一致，数据库144且dirty=false，账号权限／成员角色／身份绑定摘要一致；环境变量、config.yaml、前端及其他容器ID／启动时间未变，SSO防护和管理接口未登录拒绝检查通过。公网首页302至公司SSO，未代执行真实账号扫码或重登验收。发布后空间降至约706MiB，清理约1.474GB可重建source.local缓存后剩约2.1GiB，复核健康及哈希通过，发布镜像与备份保留。
- Act：更新实现说明并仅本地提交部署脚本及本条记录，保留原有工作区差异，不推送。最终313284310字节数据库备份、Compose、日志、manifest、verified.json和postverified.json位于/home/work/apps/weknora-admin-login-home-0084-r2，首轮记录位于无r2目录。用户退出再登录验收个人默认空间及原管理员能力；如需恢复先核对后续发布，仅恢复platform-builtins-0078后端及Compose引用，不自动还原在线数据库。

## 0083 第83批－修复系统管理员重新登录的空间落点（修复，2026-11-13）

- Plan：用户确认，系统管理员通过平台管理进入其他空间后，重新登录直接返回本账号个人默认空间；仅修复登录落点，管理员权限不变。
- Do：在user.go分开新登录与会话内空间解析；系统管理员新登录回个人默认空间并清理最近空间偏好，续期沿用有效的当前空间。密码、公司SSO、飞书及通用OIDC共用新登录规则；普通用户最近空间行为保留。新增三种实际登录服务流程的切换／退出／重登／续期回归，覆盖有无旧跨空间标志、管理员权限及成员角色保持。无前端、数据库迁移或权限规则改动。
- Check：独立HEAD源码加本批改动中，旧逻辑复现个人空间7却重登进入42；修正测试夹具的批量空间读取及飞书姓名后，认证服务55项（含子用例）、中间件199项／资源访问76项／路由360项及登录会话权限检查通过，前端相关28项通过，Linux anydoc生产编译、gofmt及git diff检查通过。扩大internal/types全量检查发现既有TestEveryContextKeyDeclaresACloneDecision失败：PlatformSessionRead未在克隆决策表登记；相关文件与HEAD一致，本批未修复，不计为通过。未执行云端发布、真实账号扫码或浏览器端到端验收。
- Act：更新平台实现说明，仅本地提交本批代码、测试、说明与本条记录，保留飞书登录、国际化、知识生产方案及历史补录等既有未提交修改，不推送。后续发布只需更新后端；登录后验证个人默认空间、主动进入其他空间及原管理员能力。隔离源码、构建及测试记录位于被Git忽略的.standard-runtime/admin-login-home-0083。

## 0082 第82批－发布只读会话消息正文渲染（部署，2026-11-13）

- Plan：沿用当前线上功能更新范围，从70af42d独立提取已提交前端构建，排除工作区其他修改；仅更新原8081前端，保持会话数据、后端与资源权限。
- Do：新增scripts/deploy/readonly-render.py，备份Compose和容器摘要，上传约7.4MiB前端并校验哈希，发布frontend:readonly-render-0082。首轮将启动时生成的config.js误作静态构建文件校验，自动恢复builtin-editor-0080；改为运行配置前后一致性校验。续传保护拒绝覆盖已变化包后，保留首轮目录，在r2目录完成第二轮发布，无数据库迁移或后端重启。
- Check：独立66项相关回归、vue-tsc、Vite生产构建和发布脚本语法检查通过，保留既有大包提示。首页200，229项静态资源（包括59个KaTeX字体）哈希一致，运行时config.js及config.yaml保持不变；后端healthy／健康200、二进制哈希不变，其他容器ID和启动时间不变，前端重启0，会话与管理接口未登录401，embed.html直连404。0081浏览器验证图片预览打开及关闭按钮通过；最小化窗口中Escape未关闭预览，开发环境软链接字体曾被Vite文件白名单拒绝，未宣称完成截图或字体视觉验收，生产字体已逐项HTTP校验。公网首页与新主JS均跳转公司SSO，真实登录后会话验收未代执行，未更改真实消息。
- Act：更新实现说明并本地提交发布脚本及记录，保留其他未提交修改。最终Compose、摘要、日志、manifest及verified.json位于/home/work/apps/weknora-readonly-render-0082-r2，首轮记录位于无r2目录。用户登录并强制刷新后，从平台管理→用户会话→只读查看验收；如需恢复，先核对后续发布，仅恢复builtin-editor-0080前端及Compose引用。

## 0081 第81批－只读会话统一消息正文渲染（功能，2026-11-13）

- Plan：按用户确认，本次只将「平台管理→用户会话→只读查看」的消息正文与正常对话统一；工具执行记录、思考过程、引用区域、附件及产物控件和资源权限沿用现状。
- Do：新增ReadonlyMessageContent，助手正文复用chatMarkdownRenderer、共享排版、代码高亮、KaTeX、Mermaid及图片预览；用户输入保留纯文本换行。受保护图片沿用/files鉴权，显式指定会话所属空间请求头，不切换当前空间；禁用跨空间仅按图片源复用blob的优化，按完整鉴权请求缓存，空间变化重建正文。修复共有清理钩子提前移除script导致DOMPurify重复移除报错、整段回退HTML文本的问题，继续由FORBID_TAGS过滤脚本。无后端或数据库改动。
- Check：66项Markdown、安全清理、文件作用域和排版相关检查及vue-tsc通过，git diff检查通过。真实设置容器／平台页／只读抽屉配合模拟接口，验证标题、强调、列表、表格及溢出样式、代码、公式、Mermaid、图片加载和预览、脚本及事件属性过滤、用户输入原样、原有历史区域保留；图片请求携带目标空间20，当前空间10不变，无写请求，预置其他空间图片缓存也不能显示被403拒绝的图片。测试脚本修正累计重载请求数断言及嵌套抽屉滚动定位后通过；浏览器最小化，未取得截图，真实账号数据未操作。生产构建与发布结果续记后续批次。
- Act：更新实现说明并本地提交本批代码和记录，保留其他未提交修改；只读消息内容保持原始数据，统一显示不扩大任何资源访问权限。

## 0080 第80批－发布全局编辑器层级修复（部署，2026-11-13）

- Plan：沿用用户线上问题修复及发布授权，从7f8aca7独立构建前端，排除其他未提交修改，修复点击编辑器被设置窗口遮挡的问题。
- Do：新增scripts/deploy/builtin-editor.py，备份Compose及容器摘要，仅更新原8081服务前端至builtin-editor-0080；失败恢复原前端，无后端和数据库改动。
- Check：独立20项前端回归、vue-tsc、Vite生产构建及部署脚本语法检查通过，保留既有大包提示。包内确认全局编辑器层级1200，125项HTTP资源加内嵌HTML共126项哈希匹配，首页200，前端运行且重启0。后端保持platform-builtins-0078且healthy、二进制哈希不变，其他容器ID／启动时间及config.yaml不变，新配置接口未登录401，内嵌HTML直连404。0079真实组件嵌套模拟验证四项点击、关闭、保存重开已通过；公网首页和新编辑器JS仍跳转公司SSO，未代执行线上真实登录验收，未修改真实配置。
- Act：更新实现说明并本地提交部署脚本及记录，保留其他未提交修改。Compose、摘要、日志、manifest及verified.json位于/home/work/apps/weknora-builtin-editor-0080。用户强制刷新后验收；如需恢复先核对后续发布，仅恢复platform-builtins-0078前端及Compose引用。

## 0079 第79批－修复全局编辑器被设置窗口遮挡（修复，2026-11-13）

- Plan：用户反馈点击全局编辑无反应，排查并修复线上入口，沿用更新线上授权。
- Do：确认SettingsModalShell默认层级1100，AgentEditorModal固定1000；全局内置编辑器单独提升至1200，其他编辑入口保持原层级，无后端或资源权限变更。
- Check：真实设置弹窗壳、平台页、编辑器配合模拟接口复现遮挡，修复前点击命中设置、修复后四项命中编辑器且可关闭，修改提示词保存并重开一致，Vue错误为空。脚本适配滚动视口及隐藏描述字段定位后完成断言；浏览器最小化无法截图。20项相关前端回归及vue-tsc通过。0077验证遗漏外层设置弹窗，本批已覆盖。未修改真实智能体配置。
- Act：更新实现说明并本地提交修复及记录，保留其他未提交修改；从此提交独立构建前端发布，结果续记0080。

## 0078 第78批－内置智能体全局配置云端发布（部署，2026-11-13）

- Plan：按用户「更新到线上」授权，从447a4fd独立构建并更新原8081前后端，排除工作区其他修改，保留认证配置及资源权限，无新增数据库迁移。
- Do：新增scripts/deploy/platform-builtins.py，保存数据库、Compose及容器摘要，上传并校验前端包及二进制差分包，前后端发布为platform-builtins-0078，失败自动恢复原镜像。磁盘仅余679MiB，回收约2.76GB未使用构建缓存，最终剩余约2.4GiB；保留历史镜像和备份。
- Check：独立20项前端回归、类型检查、Vite生产构建，Go docs／agent operations／router／middleware／access／session全量及相关仓储／服务／handler回归、anydoc生产编译和部署脚本语法检查通过，保留大包提示。打包断言适配接口跨分包情况；Docker新缓存参数不受支持，沿用原参数成功。线上后端健康200／healthy、前后端重启0，125项HTTP资源加内嵌HTML共126项及二进制哈希匹配，数据库144且dirty=false，用户／成员／身份摘要一致，其他容器与config.yaml未变。新接口未登录GET／PUT均401，SSO防护通过，内嵌HTML直连404。公网首页及新主JS跳转公司SSO，未代执行真实账号全局编辑及权限端到端验收，未修改真实智能体配置。
- Act：更新实现说明并本地提交部署脚本及记录，不推送，保留其他未提交修改。数据库备份313253350字节、Compose、日志、manifest及verified.json位于/home/work/apps/weknora-platform-builtins-0078。用户登录并强制刷新后，从设置→平台管理→内置智能体验收；如需恢复先核对后续发布，仅恢复原ownership-0074后端和ownership-select-0076前端及Compose引用，不自动还原在线数据库。

## 0077 第77批－四个内置智能体全局配置（功能，2026-11-13）

- Plan：按用户确认，为四个内置智能体提供与原编辑器字段一致的全局配置；覆盖已有及新空间，只有系统管理员可改，复制品独立，配置不授予知识库访问权限。
- Do：平台管理新增内置智能体页及专用读写接口，复用原编辑器；仓储将四个固定ID映射到0064公共配置来源空间，读取投影回实际调用者，旧空间配置保留但不生效。未保存时沿用模板及全局模型默认值；禁止普通用户、空间管理员、机器身份及旧UserID身份回退修改。过滤未授权知识库，统一模型不受旧客户端参数覆盖；复制配置保持独立。无数据库迁移。
- Check：20项前端相关回归、vue-tsc、Vite生产构建通过（保留既有大包提示）。Go docs、agent/operations、router、middleware、application/access、handler/session全量及repository/service/handler相关配置、模型、知识范围回归通过，Linux anydoc生产编译通过。修正测试暴露的旧身份回退授权及编辑器首次挂载初始化问题；浏览器模拟接口补齐模板结构后验证四项入口、原编辑器和全局保存请求。窗口最小化无法截图，重开内容未完成可靠断言，真实账号／模型端到端未验收。git diff检查通过。
- Act：更新平台管理实现说明并创建本地中文提交，不推送、不部署；保留既有未提交修改。后续发布需同时更新前后端，以实际管理员／普通账号验收统一配置和资源权限；目标知识库仍需按既有机制分享。

## 0076 第76批－云端发布接替人账号下拉选择（部署，2026-11-13）

- Plan：沿用用户对0075修改后直接发布的授权，从297e75b独立构建已提交前端，排除工作区其他修改，沿用原8081服务和后端交接逻辑。
- Do：新增scripts/deploy/ownership-select.py，上传约7.4MiB前端并校验哈希，备份Compose和容器摘要，仅发布frontend:ownership-select-0076，失败恢复原前端；无后端或数据库改动。
- Check：独立Vite生产构建和部署脚本语法检查通过，保留既有大包提示；0075的64项相关回归、类型检查和浏览器模拟交互已通过。线上125项HTTP资源及嵌入HTML共126项哈希匹配，首页200、前端运行且重启0、后端健康200／healthy，后端二进制及其他容器ID／启动时间和config.yaml哈希不变，账号列表与平台接口未登录401，嵌入HTML直连404。新下拉选择器进入assets/index-Ci0WF5sb.js，旧邮箱输入提示已移除。公网首页及新主JS均跳转公司SSO，未完成真实登录后验收，未操作真实空间交接。
- Act：更新平台管理实现说明并本地提交本批部署脚本及记录，不推送；保留其他未提交修改。Compose、容器摘要、日志、manifest及verified.json位于服务器/home/work/apps/weknora-ownership-select-0076。用户登录并强制刷新后验收；如需恢复先核对后续发布，仅恢复原ownership-0074前端镜像及Compose引用。

## 0075 第75批－交接接替人改为现有账号下拉选择（界面，2026-11-13）

- Plan：用户确认将接替账号邮箱输入改为选择现有平台人员，显示姓名和邮箱并支持搜索；保留A只读／B所有者规则，完成后直接发布云端。
- Do：WorkspaceOwnershipDialog.vue复用listAllUsers分页读取全平台账号，包含空间外人员，排除原所有者、停用账号及空间内非活跃成员；已删除账号沿用原接口过滤。只允许提交有效选择，切换原所有者清除冲突选择；并行加载成员与账号，失败不开放部分列表，关闭／换空间／卸载使旧请求失效，复用原交接接口与服务端事务校验。
- Check：64项前端交接、空间切换、成员及设置权限／导航回归和vue-tsc构建类型检查通过。ego-browser使用真实组件及模拟接口验证下拉列表、不可用账号过滤、邮箱大小写搜索、空间外人员选择和提交参数，截图已核对；未执行真实账号交接。生产构建与线上验证在后续发布批次记录。
- Act：更新实现说明并本地提交本批代码、测试及记录，不推送；保留原有飞书登录、国际化、知识生产及CHANGELOG历史补录等修改。用户已授权云端发布，继续从本批提交独立构建，仅更新前端，无后端或数据库改动。模拟页和截图位于Git忽略的frontend/tmp/ownership-select-0075及.standard-runtime/ownership-select-0075。

## 0074 第74批－云端发布空间所有者交接（部署，2026-11-13）

- Plan：用户授权将0073整空间交接功能更新云端；A降为只读成员、B成为所有者。从8152e91独立构建前后端，排除工作区其他未提交修改，沿用原8081服务，无新增数据库迁移，不代用户执行真实交接。
- Do：新增scripts/deploy/workspace-ownership.py；上传并校验约29.8MiB增量二进制及7.4MiB前端，确认空间角色鉴权未关闭，备份数据库、Compose及容器摘要，发布前后端ownership-0074镜像。失败恢复原镜像，避免覆盖在线数据库后续写入。
- Check：独立前端48项回归、vue-tsc及Vite生产构建通过，保留既有大包提示；Linux docs、agent/operations、router、middleware、application/access及交接／平台／成员／切换登录令牌相关回归和anydoc生产构建通过，部署脚本语法通过。线上健康200／healthy，后端二进制及125项HTTP资源和嵌入HTML共126项哈希匹配，数据库144且dirty=false，用户／成员／身份摘要一致，配置及其他容器未变，交接接口未登录401及既有SSO防护通过。公网首页与新主JS均跳转公司SSO，未完成真实登录后的页面及交接端到端验收。
- Act：更新平台管理实现说明并本地提交本批文件与记录，不推送；保留原有飞书登录、国际化、知识生产及CHANGELOG历史补录等修改。约299MiB数据库备份（313251863字节）、Compose、日志、manifest及verified.json位于服务器/home/work/apps/weknora-ownership-0074。用户登录并强制刷新后验收入口和真实账号权限；如需恢复先核对后续发布，仅恢复本批前app/frontend镜像与Compose引用，不自动还原在线数据库。

## 0073 第73批－平台管理支持整空间所有者交接（功能，2026-11-13）

- Plan：用户选择原空间整体交接，并最终确认 A 降为只读成员、B 成为所有者；仅平台管理员操作，复用现有空间角色和成员机制，不迁移知识库／文档或改写历史创建人。
- Do：知识库与文档列表所属空间栏增加「空间交接」弹窗，明确整空间范围，选择原所有者及接替邮箱，支持已有成员提升及非成员加入。新增专用接口和事务服务，锁定空间及成员，复用最后所有者保护；成员变更与交接审计一起提交，失败完整回滚。保留其他所有者、账号及其他空间关系；补充短窗口／窄屏滚动和重复点击保护，记录平台特权及 API Key 不随交接撤销的边界。
- Check：前端48项交互／成员／切换回归、vue-tsc与Vite生产构建通过，保留既有大包提示；Go service／handler／router／middleware相关回归通过，覆盖各接替角色、身份及空间隔离、只读创建人限制、失败回滚和重复提交。隔离PostgreSQL同时交接实测仅一笔成功、另一笔冲突，最终一位所有者与一条审计。浏览器用真实弹窗及模拟接口验证显示、窄屏滚动和提交；未操作真实账号。初次测试的会话ID钩子及PostgreSQL测试账号外键问题已修正，回归通过。
- Act：更新平台管理实现说明，检查本批完整diff并本地提交；仅暂存本批文件和本条记录，保留既有飞书登录、国际化、知识生产及CHANGELOG历史补录等修改。不推送、不发布云端，无新增数据库迁移；上线需同时更新前后端，并用真实账号验收只读及接替权限。

## 0072 第72批－云端发布侠客汇新Logo（部署，2026-11-13）

- Plan：用户授权将0071新Logo和优化后的侧栏排版更新云端；从8c84038独立提取已提交前端，排除工作区其他未提交修改，沿用现有8081服务。
- Do：新增scripts/deploy/logo.py；通过堡垒机上传约7.4MiB前端并校验SHA-256，核对绿色书页SVG已内联到生产JS、名称与窄栏排版已进入包，备份Compose和容器摘要，仅替换frontend为logo-0072，校验失败恢复原前端。
- Check：独立前端vue-tsc、Vite生产构建和部署脚本语法检查通过，保留既有大包提示。线上125项HTTP资源及嵌入HTML容器内文件共126项哈希与发布包一致，首页200、前端运行且重启0、后端健康200／healthy；其他容器ID／启动时间和config.yaml哈希不变，嵌入HTML直连仍404。新Logo所在assets/index-BUhD5qmT.js哈希匹配；未完成公网真实登录后的Logo、折叠操作和键盘操作验收。
- Act：更新品牌说明并本地提交本批脚本及记录，不推送；保留原有飞书登录、国际化、知识生产及CHANGELOG历史补录等工作区修改。不重启后端、不执行数据库迁移。Compose、原容器摘要、日志、manifest及verified.json保留在服务器/home/work/apps/weknora-logo-0072；若需恢复先核对后续发布，仅恢复本批前branding-0070-r2前端镜像及Compose引用。用户强制刷新查看新Logo。

## 0071 第71批－接入侠客汇新Logo并优化侧栏布局（界面，2026-11-13）

- Plan：用户确认绿色书页图标和「侠客汇知识平台」设计，要求优化效果；仅接入指定侧栏位置，保持已有搜索、助手、折叠功能和其他页面布局。
- Do：新增xkhub-mark.svg矢量图标，menu.vue接入图标与原生文字，调整字重、间距、对齐及主题颜色；小于250px侧栏使用上下排版，默认横排，保留折叠态原有展开按钮。增加完整无障碍名称、原生知识库链接及键盘焦点样式；登录页与favicon沿用0070状态。
- Check：vue-tsc和Vite生产构建通过，保留既有大包提示。本地真实组件与只读模拟接口，在五种侧栏宽度220／249／250／260／280px、三档字体缩放、明暗主题下30组DOM检查通过，图标加载正常、Logo与按钮无重叠、无Vue运行错误。初次浅色页面截图已检查；后续截图因浏览器最小化失败，窗口恢复调用亦失败，未完成多主题截图、真实折叠点击和键盘操作验收；不计为通过。
- Act：更新品牌展示调整说明，仅本地提交本批文件与记录，不推送、不部署。保留工作区原有飞书登录、国际化、知识生产及CHANGELOG历史补录等修改；模拟页、构建、截图及DOM结果位于Git忽略的frontend/tmp/logo-0071。

## 0070 第70批－云端发布平台品牌调整（部署，2026-11-13）

- Plan：用户授权将0069品牌更名和Logo移除更新云端；从8838e10独立提取已提交前端，排除工作区未提交的飞书登录等修改，沿用现有8081服务。
- Do：新增scripts/deploy/branding.py，通过堡垒机上传约7.4MiB前端并校验SHA-256，备份Compose及容器摘要，只替换frontend镜像；首轮误将Nginx internal的embed.html按公开路径校验，收到预期404后自动恢复旧前端。改为容器内校验嵌入HTML并确认直连仍404，第二轮发布branding-0070-r2成功，保留首轮日志。
- Check：独立前端vue-tsc、18项国际化／登录移动布局测试、Vite生产构建和部署脚本语法检查通过，保留既有大包提示。线上125项HTTP资源及嵌入HTML容器内文件共126项哈希与发布包一致，首页200，新标题和欢迎语已在构建包核对；前端运行且重启0，后端健康200／healthy，其他容器ID／启动时间和config.yaml哈希不变。未完成公网真实登录后的页面端到端验收。
- Act：仅本地提交部署脚本、品牌实现说明及本条记录，不推送；保留其他未提交修改。不重启后端、不执行数据库迁移。Compose、原容器摘要、发布日志、manifest和verified.json保留在服务器/home/work/apps/weknora-branding-0070-r2，首轮在无r2同名目录。若需恢复先核对后续发布，仅恢复本批前端镜像及Compose引用；用户强制刷新后验收Logo移除和新名称。

## 0069 第69批－平台更名并移除旧 Logo（界面，2026-11-13）

- Plan：用户确认将界面展示名称 WeKnora 改为「侠客汇知识平台」，直接移除现有 WEKNORA Logo，原位置不放图片或替代文字；按最小改动实施，保留上游版权与技术标识。
- Do：移除侧栏、登录／邀请注册页 Logo 和附属 Lite 徽标及专属响应式／暗色样式，侧栏保留助手、搜索和折叠操作；主入口及嵌入入口更名、移除旧 favicon 引用。六种语言的欢迎语、默认助手、引导、设置／集成说明以及 FAQ 和切分示例使用新名称；保留 WeKnora Cloud 外部服务名、URL、命令、协议和存储键。新增平台品牌展示调整说明。
- Check：vue-tsc、国际化审计和既有登录移动布局测试共18项、Vite 生产构建通过，保留既有大包提示。本地浏览器复用真实侧栏／新对话／登录组件与只读模拟接口，明暗主题、侧栏展开260px／折叠48px、欢迎语宽度及桌面／390px登录布局检查通过，无旧 Logo 和横向溢出；首轮组织列表模拟响应缺字段引发的 reduce 错误修正后，最终侧栏复核无 Vue 运行错误。未进行云端真实登录验收。
- Act：仅本地提交本批文件及记录，不推送、不部署，无数据迁移；按内容分离暂存，保留原有飞书登录、六语言文案、知识生产文档及 CHANGELOG 历史补录等未提交修改。本地模拟页、截图、构建产物和验证结果保留于 Git 忽略的 frontend/tmp/branding-0069。

## 0068 第68批－云端发布知识库空间切换（部署，2026-11-12）

- Plan：用户授权将0067切换功能更新云端；从852af27独立构建前后端，排除工作区未提交修改，沿用原8081服务和认证配置，无新增数据库迁移。
- Do：新增 scripts/deploy/platform-switch.py；通过堡垒机上传校验后的增量二进制和前端，备份数据库、Compose及容器摘要，替换前后端，失败恢复原镜像。首轮构建遗漏当前 docs/docs.go，继承构建器旧接口描述，启动操作目录权限校验失败，脚本已恢复旧版且健康；补齐已提交接口描述并清理构建器旧源码后重建，第二轮成功发布 platform-switch-0068-r2。首轮失败日志及备份保留。
- Check：独立Vite生产构建、7项切换行为测试通过，保留既有大包提示；修正后的Linux docs、agent/operations、router、middleware、application/access全量及用户切换／登录落点／令牌相关回归通过，anydoc生产构建通过。云端后端healthy、健康200，前后端运行且重启0，二进制与HTML／知识库／设置等15项HTTP资源哈希匹配；数据库144且dirty=false，用户／成员／身份表摘要相同，认证配置和其他容器ID／启动时间不变，SSO交换防护和未登录访问拒绝检查通过。未完成公网真实登录后的切换页面端到端验收。
- Act：发布版本来源852af27，新增部署脚本及本条记录并更新实现说明，只本地提交、不推送；保留其他未提交修改。约299MiB数据库备份、Compose、日志、manifest及verified.json保留于服务器 /home/work/apps/weknora-platform-switch-0068-r2，首轮记录在无r2同名目录。若需恢复先核对后续发布，仅恢复本批前的app/frontend镜像及Compose引用，不自动覆盖在线数据库。用户强制刷新页面后验收「切换」直达知识库及临时管理员角色。

## 0067 第67批－平台管理切换空间并直达知识库（功能，2026-11-12）

- Plan：用户确认将知识库列表「管理／文档」合并为「切换」，点击直接打开对应知识库，系统管理员以临时空间管理员身份访问，不永久加入空间；复用现有空间切换机制，控制改动范围。
- Do：PlatformManagement.vue 先核实目标知识库及所属空间，再更新真实选中空间、最近空间偏好并关闭设置，以完整页面导航直接进入默认文档页，防止重复点击及旧 target_tenant 参数残留。服务端为 is_system_admin 访问其他空间授予临时 admin，保留真实用户／Web principal；不写成员关系，不授予 owner。同步当前空间菜单和角色显示，用户服务支持管理员最近空间落点及切换；撤权后恢复实际成员授权。
- Check：新增7项前端行为测试及设置／成员相关回归共54项通过，vue-tsc 和 Vite 生产构建通过，保留既有大包提示。Linux Go 中间件、应用访问权限全量及用户切换／登录落点／令牌相关回归通过，router/container 编译通过；覆盖非成员临时访问、原 viewer／owner 临时 admin、返回个人空间、撤权、普通用户拒绝、不存在空间、owner 操作拒绝、失败不切换与不写成员。未进行真实登录后的浏览器端到端验收。
- Act：更新平台管理实现说明并完成本地提交；不推送、不部署，无数据库迁移，后续上线需同时发布前后端。保留原有登录、国际化、知识生产文档及 CHANGELOG 历史补录等未提交修改；构建产物位于 Git 忽略的 frontend/tmp/platform-switch-0067/dist，不入库。

## 0066 第66批－云端发布平台管理滚动修复（部署，2026-11-12）

- Plan：用户授权将0065滚动修复更新到现有云端；仅发布已提交的前端，排除工作区未提交登录、国际化及文档修改，沿用原8081服务。
- Do：从1e9016d独立提取并构建前端，新增scripts/deploy/platform-scroll.py；校验发布包和平台管理编译产物，保存Compose及原容器镜像／启动信息，仅替换frontend，校验失败恢复原前端。用户完成堡垒机动态认证后发布为platform-scroll-0066，不重启后端、不执行数据库迁移。
- Check：独立Vite生产构建和部署脚本语法检查通过，保留既有大包提示；约7.4MiB载荷SHA-256一致。线上首页200，HTML、主JS、平台管理及预加载资源共14项HTTP读取哈希匹配，前端运行且重启0；后端健康200／healthy，其他容器ID及启动时间一致，config.yaml哈希不变。未完成公网SSO登录后的原生滚轮实测，由用户强制刷新后验收。
- Act：已更新现有云端前端；备份Compose、原容器摘要、发布日志、manifest和verified.json保留在服务器/home/work/apps/weknora-platform-scroll-0066，原镜像保留。本地仅提交部署脚本及本条记录，不推送，保留其他未提交修改；如需恢复须先核对无后续发布，仅恢复本批前端镜像及Compose前端引用。

## 0065 第65批－修复平台管理页面无法向下滚动（修复，2026-11-12）

- Plan：用户确认修复设置弹窗中平台管理右侧页面不能向下滚动、列表底部被截断的问题，并检查各页签；沿用现有功能、权限和界面样式。
- Do：Settings.vue 不再为平台管理套用要求子组件自行滚动的 resource-list 布局，避免固定高度与 overflow:hidden 截断内容；复用 SettingsModalShell 已有的右侧滚动容器，覆盖资源、成员、会话及模型页签。
- Check：前端 vue-tsc 类型检查、11项导航／权限／空间范围测试、Vite 生产构建通过，保留既有大包提示。本地临时验证页复用实际弹窗、平台管理与模型组件及设置容器样式，使用20条资源和30个模型模拟数据；恢复旧布局可复现内容截断，修复后六个页签在1036×568、1440×900视口的12组DOM滚动与底部可见性检查全部通过，无Vue运行错误。浏览器最小化导致原生滚轮与截图验证未完成；未验证线上真实登录数据，未部署。
- Act：仅本地提交本次布局修复及本条记录，不推送；保留原有登录、国际化、知识生产文档与变更日志历史补录等未提交修改。临时验证页面和构建产物位于Git忽略的frontend/tmp/platform-scroll-0065，不纳入提交。

## 0064 第64批－数据与扩展统一系统配置（功能，2026-11-12）

- Plan：按用户回归反馈，五项「数据与扩展」配置仅系统管理员维护并供各空间共用，普通账号包括个人空间 owner 隐藏入口、拒绝配置操作；模型管理行为不变。
- Do：新增 PostgreSQL144／SQLite61 公共配置来源单例，固定最早有效系统管理员个人空间，复用既有配置与加密表；运行时共享配置而保留租户、用户及资源隔离、历史显式绑定和文件路径。入口和直接设置路由沿用统一策略；服务端强制系统管理员，关闭空间 RBAC 也不能绕过；保留去密钥的资源选项目录，沙箱不返回连接配置。补齐智能体工具目录权限，保护跨空间存储与向量引擎引用，阻止删除公共配置所属空间；新增部署脚本。
- Check：前端4项入口测试和 vue-tsc 通过；完整 router、handler/dto、agent/operations 测试通过；基础设施仓储、处理器、服务及沙箱解析相关回归通过，router/container 构建通过。扩大仓储全量检查发现既有模型引用测试夹具缺少 platform_model_defaults、Windows SQLite 文件占用清理失败，未计为通过；本批针对性测试通过。独立Linux anydoc及前端生产构建、Linux SQLite完整迁移回归通过；云端原8081服务发布成功，schema144且dirty=false，健康200、healthy且重启0，HTML／主JS及后端哈希匹配，保护表指纹和历史模型绑定一致，其他容器与认证配置未变。公网HTTP／浏览器校验被公司SSO拦截，登录后页面回归未完成。
- Act：更新实现说明；仅提交本批文件与本条记录，保留原有登录、文案、知识生产文档等工作区修改。提交89c31fc后独立构建并发布platform-infrastructure-0064镜像；约299MiB数据库备份、日志与verified.json保留在服务器 /home/work/apps/weknora-platform-infrastructure-0064。用户登录原域名并强制刷新后继续回归；不推送。

## 0063 第63批－云端发布平台管理（部署，2026-11-12）

- Plan：用户授权先部署云端再自行回归；仅发布0062已提交版本，排除工作区其他未提交修改，沿用现有8081服务与认证配置。
- Do：独立构建82fdb8c前后端，校验增量二进制与产物；新增部署脚本，备份数据库、Compose与容器摘要，在回滚事务内检查143表结构。首轮迁移目录权限导致非root进程无法读取，自动恢复旧版；修正解压目录755／文件644、保留失败日志后，以platform-management-0063-r2镜像发布成功。
- Check：后端健康200，数据库143且dirty=false，全局默认准备完成，历史明确模型绑定及保护表指纹一致；前端HTML/主JS和二进制校验一致；SSO防护、注册参数校验、邀请认证及平台接口未登录拒绝检查通过；认证配置和其他容器ID/启动时间未变。用户登录后功能与样式回归待用户执行。
- Act：备份与verified.json保留于服务器 /home/work/apps/weknora-platform-management-0063-r2；首轮记录保留。更新实现说明，仅本地提交发布脚本和记录；不推送，不自动恢复数据库覆盖后续业务写入。

## 0062 第62批－平台管理与全局模型（功能，2026-11-12）

- Plan：按用户确认的最小改造方案，保留模块一登录、Tenant 四级角色及 Organization 共享；沿用 is_system_admin，实现跨空间资源与成员管理、所有用户会话只读查询、全部模型平台统一管理；新页面沿用原系统组件和主题。
- Do：新增平台管理路由与页面，明确目标 Tenant 且保留真实用户身份；复用资源、成员、编辑器与文件处理器，会话只挂载读接口。模型查询全局化，管理与连接配置限定系统管理员；新增启停、全局默认、旧资源及可配置内置智能体默认固化、跨空间引用删除保护，适配定时任务跨空间模型。新增 PostgreSQL143／SQLite60 迁移和实现说明，严格收紧会话所属用户范围。
- Check：Go 模型权限、会话隔离及平台路由/处理器/仓储回归通过；新增默认值固化、停用引用、内置智能体和定时任务引用测试通过；前端5项入口/范围测试、类型检查及生产构建通过，保留既有大包提示。补跑定时任务回归，旧跨租户拒绝预期按全局模型范围调整。未运行生产数据库迁移，未进行真实登录后的浏览器视觉与端到端验收。
- Act：记录于 docs/design/平台管理与全局模型实现说明.md；只提交本批文件与本条记录，保留工作区原有登录、协议、文案及知识生产文档等修改。仅本地提交，不推送、不部署；上线前须备份并演练迁移、历史绑定与各角色权限验收。

## 0061 第61批－系统管理员入口与邀请注册（功能，2026-11-11）

- Plan：用户确认使用现有is_system_admin，用户信息显示普通用户／系统管理员；入口迁至/adminlogin，旧/login停用，只允许系统管理员通过用户名或邮箱密码登录。初始化root、不强制改密，仅提升指定存量邮箱；系统管理员共用可重复使用邀请码，刷新失效；其余业务权限和扫码退出保持现状。
- Do：新增AdminAccessService、管理员邀请与注册处理器及独立邀请表；服务端验证角色与邀请码，以数据库单行锁协调刷新和注册，客户端不能指定管理员标记。设置新增管理员邀请与只读角色；迁移登录路由和失效跳转，保留/register原空间邀请分支，管理员入口不接受空间邀请绕过管理员开户。部署脚本备份数据库和Compose、校验增量二进制及前端载荷，事务创建root个人空间／owner成员并提升指定账号，明文凭据不入Git；更新模块一和BRD。
- Check：前端类型检查、25项相关测试及生产构建通过；五个Go包认证相关回归、补充邀请注册处理器回归及anydoc生产构建通过。首轮失败为旧普通账号密码登录预期及设置管理员分区清单，按新需求更新后通过。生产构建保留既有大包提示；线上结果：前后端已发布admin-access-0061，健康200、产物及二进制SHA一致；数据库142且dirty=false。初始化前14表摘要一致；初始化后除root及其个人空间／owner成员、指定邮箱系统管理员标识外，其余账号资料与角色、原成员及业务表均一致，认证配置和其他容器未变。浏览器验证旧/login停用、/adminlogin表单及必填邀请码、root真实登录进入知识库、用户信息显示系统管理员、邀请页展示与刷新；旧码注册403，新码重复root注册400，未新增测试账号。root退出返回公司二维码。普通用户／停用或已撤权管理员访问邀请码拒绝及普通密码拒绝由本地回归验证；未代输指定邮箱密码，未真实新增邀请管理员。
- Act：独立从HEAD加本批文件构建，保留既有未提交协议、文案和样式；备份数据库、Compose、原容器摘要及verified.json位于 /home/work/apps/weknora-admin-access-0061；保留原空间邀请兼容分支后重新检查、构建并仅更新前端为admin-access-0061-r2，首页及产物校验通过，后端与其他容器未变，二次发布记录位于 /home/work/apps/weknora-admin-access-0061-frontend-r2；仅本地提交，不推送。应用恢复只恢复本批前的app/frontend，新增邀请表和账号变更不自动回退，恢复前须核对后续数据与授权。

## 0060 第60批－对所有用户隐藏菜单外部链接（界面，2026-11-11）

- Plan：用户确认对所有用户隐藏个人菜单内「帮助与文档」「GitHub」，不区分角色或登录方式；其他功能、权限和退出保持现状，并更新上线。
- Do：从共用 UserMenu.vue 移除两个菜单项、对应点击函数、无用引用与专属样式；独立从HEAD加本批组件构建，排除工作区既有未提交修改。新增仅更新前端的发布脚本，校验载荷、备份Compose并保留原镜像，失败恢复原前端。
- Check：前端类型检查和生产构建通过（保留既有大包提示）；源码及菜单产物核对两个入口均已移除，未增加角色或登录方式条件。线上首页200，部署产物一致，后端健康，其他容器ID与启动时间未变；未代登录账号做浏览器菜单实测。
- Act：已发布前端镜像 weknora-mcp-images/frontend:hide-menu-0060，备份Compose、原镜像摘要与verified.json位于 /home/work/apps/weknora-hide-menu-0060；如需恢复先核对无后续发布，仅按备份恢复frontend。只本地提交本批，不推送，保留其他未提交修改。

## 0059 第59批－拆分公司扫码与独立密码入口并更新模块一（功能，2026-11-11）

- Plan：用户确认域名首页自动进入公司认证，正常进入可复用已有公司会话，扫码成功直达知识库；/login 恢复 f78aec2 基线密码页面和注册。用户澄清「清除SSO」实际指主动退出后下次公司登录必须重新扫码，不要求统一注销或影响其他系统；不改角色授权，更新模块一文档。
- Do：新增 /sso 和 CompanySignIn.vue／companySignIn.ts；普通进入尝试公司身份交换，主动退出设置本浏览器重新扫码标记并跳过旧公司会话交换，扫码回跳校验本次标识与有效期后交换平台会话。实际退出入口转到 /sso，保留平台令牌撤销和本地清理；/login 移除公司扫码切换，恢复基线表单与注册，兼容 ?admin=1。后端公司模式恢复公开／邀请注册的原策略，邀请开户令牌标记 password，保持未启用飞书直连的原入口限制。模块一及BRD按最新业务更新，明确旧退出规则被替代。独立从HEAD加本批文件构建，保留原有未提交协议／文案／样式修改。
- Check：8项公司登录流程测试及注册、语言检查合计29项通过，前端类型检查、生产构建和anydoc后端构建通过。七个Go包相关回归中6包通过，handler首轮旧飞书禁注册测试失败，收窄为仅恢复公司模式后handler相关回归通过；未修改未启用飞书直连策略。前端首次构建命令误用--root选项，改在独立目录构建后通过，保留既有大包提示。发布包增量还原及SHA校验通过；直接访问公司认证页确实展示飞书二维码，真实扫码完成回跳待用户验收。
- Act：线上已发布前后端 company-login-flow-0059，健康及产物校验通过，14表摘要一致，数据库141且dirty=false，认证配置及其他容器未变。浏览器确认首页复用公司会话直达知识库，owner及非系统管理员身份保持；退出后显示飞书二维码，再访首页仍回二维码；独立密码及创建账户表单正常。首次等待二维码iframe超时，后续页面确认已显示。真实手机扫码完成回跳尚待用户验收，未代输密码或创建账号。 发布备份及verified.json位于 /home/work/apps/weknora-permission-0059；仅本地提交本批文件，保留其他工作区差异，不推送。

## 0058 第58批－收敛模块一并解除登录方式额外限制（修复，2026-11-11）

- Plan：用户确认仅保留扫码登录、首次自动开户与资料匹配、名称为管理员登录的密码入口，取消普通账号密码登录和扫码创建工作空间的额外限制；登录后按 f78aec2 既有角色与资源授权运行。保留只退出 WeKnora、等待主动登录且不影响公司 SSO；删除旧模块二至八方案并更新模块一，要求上线。
- Do：user.go 放开普通账号密码登录，同时调整令牌校验与刷新；auth.go 恢复原有跨空间权限／自助创建设置判断，不改角色成员或资源。补充公司普通账号及管理员密码、错误密码、续期、禁用和退出撤销请求验证，以及三种登录方式和创建开关／跨空间权限组合回归。重写 BRD 与模块改动方案，仅保留模块一和相关验收；独立从 HEAD 加本批五个代码／测试文件构建 anydoc 后端，前端继续使用 logout-fix-0056，排除工作区既有协议和样式改动。
- Check：七个Go包认证、权限及空间创建相关回归通过，四项公司登录前端回归通过，anydoc构建、增量二进制还原与SHA校验通过；新增退出测试首轮误将只记录撤销请求的测试替身当成真实库，改为检查撤销调用后通过。独立前端测试首轮缺依赖路径，链接已有 node_modules 后通过。首次发布在备份阶段磁盘不足，尚未替换线上服务；清理仅本批不完整备份及临时二进制，用户额外授权删除旧 images.tar.gz 安装包（约2.7GB），保留数据、历史备份及现有Docker镜像后重发。发布脚本补充不足2GiB提前停止检查。
- Act：线上后端已更新为 login-baseline-0058，前端保留 logout-fix-0056；备份与发布记录在 /home/work/apps/weknora-permission-0058。发布校验时14表完整行摘要一致，迁移141且dirty=false，认证配置及其他容器未变。浏览器公司会话仍为owner且非系统管理员，创建能力false恢复true、共享列表200；退出、刷新、直访工作台均停登录页，主动按钮处理器复用公司SSO成功，再次退出和管理员密码表单正常。窗口最小化使原生点击不可见，改用页面DOM触发同一按钮；未重新扫码、代输真实密码或实际创建空间。 只本地提交本批文件与记录，保留原有未提交修改，不推送。

## 0057 第57批－恢复扫码会话基线权限并更新线上后端（修复，2026-11-11）

- Plan：用户暂停此前八模块权限方案，确认仅将对比清单08—10恢复为 f78aec2 基线授权：扫码沿用账号已有系统权限、空间角色及接口校验；其他登录、开户、绑定、资料同步、密码限制、工作空间创建限制与退出修复保持现状，要求上线。
- Do：login_session.go 不再屏蔽已有管理标记或限制空间角色；rbac.go 移除扫码专属管理拦截，文件与 f78aec2 一致；user.go 恢复已有跨空间超级权限的登录落点判断，使刷新和切换保持基线。调整公司与飞书登录回归，覆盖普通账号不提权和既有管理员不降权。独立使用 HEAD 加本批改动构建 anydoc 后端，排除工作区既有飞书协议及界面改动；新增受限增量发布脚本，仅替换8081后端。
- Check：types/config/service/repository/handler/middleware/router 七包的公司／飞书／登录／刷新／空间切换／密码／注册／角色／成员关系针对性回归通过，MCP服务端全包通过；anydoc生产构建、增量包本地还原与SHA-256校验通过。首次发布调用缺少目录参数，脚本入口退出且未更改线上；补齐参数后发布通过。数据库备份可读取目录；浏览器验收前，账号、成员、共享及业务14张表的完整行摘要发布前后一致，迁移仍141且dirty=false，认证配置不变，除后端外全部容器ID及启动时间不变。真实公司会话发布前为contributor，发布后刷新恢复原owner且非系统管理员；共享入口可见、列表接口200、页面可进入，can_create_tenant仍false；退出后停留登录页、主动公司登录后再次进入共享页成功。未创建共享空间、改成员关系或代输管理员密码，跨空间管理员及令牌续期由隔离回归覆盖。
- Act：线上后端已更新为 baseline-permissions-0057，前端保留 logout-fix-0056；备份、原二进制、日志及 verified.json 位于 /home/work/apps/weknora-permission-0057。暂停八模块方案并在部署说明标注当前权限行为。只本地提交本批文件与记录，保留已有未提交差异，不推送。

## 0056 第56批－修复退出后公司SSO自动返回工作台（修复，2026-11-11）

- Plan：用户确认只退出 WeKnora、保留公司 SSO 及其他系统会话；退出后停留登录页，等待用户主动登录。
- Do：将 Login.vue 加载时的公司身份交换移至登录按钮，增加提交状态和重复点击保护；公司会话失效时仅在主动登录后跳转统一认证，失败保留重试入口。不调用公司注销接口，沿用平台退出和令牌清理。新增 companySSOLogin.test.ts；从 HEAD 加本批改动独立构建，排除工作区原有飞书界面及其他未提交修改，仅更新8081前端。
- Check：8项登录针对性测试通过；补充退出飞行响应和语言键检查23项通过（其中4项公司登录重复覆盖），类型检查及工作区、独立前端生产构建通过，保留既有大包提示。新增测试首轮选中页面事件监听的 onMounted 而失败，改为认证初始化回调后通过。首次发布检查误用回环前端地址，失败后自动恢复旧前端；核对实际内网绑定后重发成功，首页产物与载荷一致，后端健康200，除前端外全部容器ID和启动时间不变。真实浏览器验证退出、刷新、直接访问工作台均停留登录页，主动登录复用公司会话成功，再次退出成功；未重新扫码或测试公司停用同步。
- Act：8081前端已更新；备份、日志及 verified.json 位于服务器 /home/work/apps/weknora-logout-fix-0056-r2，原镜像保留。只提交本批代码、测试、部署说明和新增记录，原有工作区差异保留，不推送。

## 0055 第55批－接入公司SSO并发布8081实例（功能，2026-11-11）

- Plan：用户批准公司扫码自动开户、读取身份资料，新增最小姓名及部门字段，保留原用户数据和管理员密码入口；本地回归通过后更新域名指向的8081实例，其他BRD模块后续实施。
- Do：新增公司SSO配置、服务端会话交换、独立身份绑定表和PostgreSQL141／SQLite58迁移；复用平台令牌及开户，冲突账号要求管理员核实绑定，限制公司会话管理权限。前端接入公司网关登录与只读姓名、部门展示。发布脚本备份数据库及配置，增量更新前后端，保留anydoc与MCP。只暂存本批改动，保留此前未提交的飞书优化、设计文档等差异。
- Check：七个Go包认证相关回归、SQLite迁移及迁移源校验、MCP测试通过；前端类型检查、生产构建、20项认证和语言键测试通过，保留原有大包提示。首次发布发现公开接口白名单遗漏后回退原应用，补充真实中间件组合回归；随后修正安全解包造成的目录权限和迁移未执行问题，并将匿名入口及真实迁移版本校验加入脚本。最终云端健康正常、版本141且dirty=false；无凭证／错误凭证401、跨站403、公开注册403。浏览器既有公司会话自动开户及重复登录成功，身份绑定1条、同一用户复用，姓名和部门展示正确、公司会话无系统管理权限，管理员表单正常。六张原业务表全行摘要不变，其他容器ID及启动时间不变；未重新扫码或代输管理员密码。
- Act：完成8081云端更新，备份及最终verified.json保留在服务器受限发布目录；部署与验收说明记录实际限制。公司正式应用准入契约、停用同步及旧账号人工绑定仍按说明处理。仅创建本地中文提交，不推送；用户已接管浏览器个人信息页。

## 0054 第54批－验证WeKnora后端调用公司统一身份接口（验证，2026-11-11）

- Plan：用户要求最小验证能否复刻zloop的公司身份读取，不实施开户或部署。
- Do：对照zloop公开前端流程，在8081后端容器内直连固定common/login接口；仅返回状态和字段名，新增最小接入验证说明，临时凭证文件已删除。
- Check：有效Cookie返回200及respCode=0，错误code和无Cookie均302；zloop标识与试探weknora标识均成功，但不证明正式应用注册或准入限制。未执行开户、迁移、令牌签发和完整登录验收；未修改线上应用或数据库。
- Act：已证实后端网络及身份读取可行；后续确定身份字段、应用标识与准入策略，再实现会话交换和账号绑定。仅本地提交本批说明及记录，保留已有差异，不推送。

## 0053 第53批－复核公司SSO与8081接入条件（分析，2026-11-11）

- Plan：用户确认公司域名接入8081 MCP新实例，采用跳转公司SSO扫码，保留原账号数据和管理员密码入口；先核查现状，其他BRD模块后续实施。
- Do：只读检查域名重定向、浏览器已有公司会话、检测入口、公开登录页面及服务器容器端口；按用户授权为两个精确认证域名追加本机代理直连规则，更新公司SSO问题单的当前结论。
- Check：无代理请求302至公司SSO，浏览器直连后域名登录页正常；检测入口200且标识正确，历史502未复现。容器端口确认8081新实例；公司扫码页可展示，currentUser未返回身份资料。未执行重新扫码、自动开户、应用测试或完整路径验收，未修改服务器和数据库。
- Act：当前阻碍收敛为缺少正式身份校验契约，需公司SSO或网关负责人提供校验接口或可信身份断言后继续适配；仅本地提交本次问题单和记录，保留已有差异，不推送。

## 0052 第52批－改接飞书官方扫码并核验自动注册资料（功能，2026-11-11）

- Plan：用户批准模块一改为飞书官方账号扫码，替代公司统一 SSO 接入，并明确首次自动注册需获取姓名等身份信息；仅本地代码与验证，保留指定企业准入、管理员密码及扫码权限，其他模块和运行环境沿用现状。
- Do：授权切换至 accounts.feishu.cn 新入口与 v3 Token 接口，按官方 user_info 的 code/data 结构读取 open_id、tenant_key、name、avatar_url 和可选邮箱；姓名缺失时拒绝开户。复用既有身份绑定和普通账号／个人空间自动注册及资料同步，不新增迁移。前端二维码地址按官方 QRLogin 1.0.3 实际输出匹配，并核验精确域名、路径、goto 和本 iframe 消息；移除不适用的 openid/profile/email scope，新增可选 FEISHU_AUTH_SCOPES。更新配置说明及 .env.example，保留默认关闭。
- Check：隔离 Go 容器内六个相关包的飞书及认证／OIDC／登录／续期／空间切换／注册／密码针对性回归通过，含官方响应、姓名头像、无邮箱开户、稳定身份复用、同名不合并、异常不开户和 SQLite 绑定约束；补齐测试替身的用户名查重及窗口对象行为后复测通过。前端27项检查、类型检查和生产构建通过，保留既有大分块提示。实际执行官方 SDK 验证新二维码地址生成一致；文档仍提示旧流程限制，真实应用扫码与新授权链路组合尚待联调，不能将模拟响应、SDK 核对或构建视为真实登录验收。diff检查通过，未修改运行服务、数据库及真实凭证。
- Act：本地代码和配置说明交付；真实测试仍需应用凭证、指定企业 tenant_key、直达平台的 HTTPS 测试域名与回调白名单，不沿用此前存在502的网关链路作为已通过入口。只提交本批代码、测试、说明及新增记录，保留其他未提交差异，不推送。

## 0051 第51批－按用户要求清空Langfuse旧追踪历史（运维，2026-11-11）

- Plan：用户要求清空对应旧历史，之后自行测试；范围为weknora-mcp-images项目观测历史，保留项目、密钥和WeKnora业务聊天及知识库，不发起测试问答。
- Do：核对3.227.0官方DELETE traces接口与删除流程，固定北京时间13:28:04前244条Trace ID清单，分批经项目认证API提交删除，由官方worker清理关联观测。API仍保留3条空Session索引，逐条确认无Trace且创建早于截止时间后，仅在独立weknora_langfuse数据库按项目和精确ID事务删除trace_sessions三行。ID清单保留服务器受控目录，不提交凭证或原文；更新前批排查报告说明历史链接已失效。
- Check：删除完成后API核对历史Trace=0、当前Trace=0、observations=0、sessions=0、scores=0，项目仍为weknora-mcp-images，健康OK、版本3.227.0。未运行模型请求、合成写入、重启或修改应用配置；未操作业务数据库表。文档及diff检查通过。
- Act：历史观测已清空，用户可自行真实测试；后台skill.maintenance仍每五分钟产生新记录，清理后新增记录不属于残留历史。仅本地提交本条记录和报告后续状态，保留已有差异，不推送。

## 0050 第50批－核查13点真实问答的Langfuse观测（分析，2026-11-11）

- Plan：用户批准只读排查截图中13:00的真实问答为何未在Langfuse首页出现，禁止虚构／合成测试；修复须另行确认。
- Do：核对Git与新旧实例、应用追踪环境、实际请求日志、Session／Trace公共API、现有模型目录及浏览器真实页面，新增 docs/integrations/Langfuse真实问答观测排查-20261111.md；不修改服务、不重启、不发起问答、不新增合成数据。
- Check：真实请求进入8081实例；成功Trace 096c67d903d5f40c70e44f927329ff9e包含13个观测、三轮模型与四次工具调用，输入／输出／总Token 103564/5064/108628与日志一致，13:01:04完整入库。截图235条与12:55历史计数一致，重新加载首页240条并展示真实模型108.63K，支持旧统计／时间范围，无法从截图独断原浏览器缓存机制。发现模型无匹配价格、缓存分桶警告、前两次Shared agent not found和错误Trace状态偏差；均记录证据与后续边界。文档核对及git diff --check通过，无新增应用测试。
- Act：给出真实Trace直达链接与排查结论；看板／刷新、价格与缓存口径、失败状态优化待用户确认，实际计费价格仍缺失。仅本地提交分析文档与本条记录，保留原有差异，不推送；原始日志与截图留忽略目录。

## 0049 第49批－部署 Langfuse 汉化与中英文切换（部署，2026-11-11）

- Plan：用户批准为 192.168.24.143 既有 Langfuse 添加服务器汉化及可切换语言；先查 Git 历史和线上版本，在临时 3001 验证后切换原 3000 入口，保留业务与追踪数据。
- Do：检索匹配专用汉化项目，最高 star 候选为浏览器扩展 leon30083/langfuse-zh（3 stars）；按已批准服务器方案复用 a306217762-spec/langfuse-zh-kit（0 star）固定提交的 MIT 精确词典，新增 scripts/deploy/langfuse-ui/ 代理、语言切换、部署及测试，保留来源许可。默认简体中文，可切 English，浏览器本地记忆；保护表格值、模型原文及编辑器。复用现有镜像运行只读语言代理，3000 正式入口切换、3001 撤除，内部 OTLP 地址不变。另修复原版入口已存在的 ClickHouse 内存超限／查询超时：备份后调至容器 2 GiB、服务 1.5 GiB，线程池 512、合并池 2，保留数据卷与镜像；补充云端部署说明。
- Check：真实 HTTP 代理边界测试、JS 语法、Python AST 和 diff 检查通过。正式入口浏览器登录、双向切换、刷新记忆、SPA 会话导航、动态控件及原文保护通过，无 pageerror；查看实际会话列表和 Trace 详情，合成输入输出未被翻译，语言栏布局截图核对通过。初次导航等待超时，补充 hover 稳定等待后完成实际导航与数据验收；未将失败重试计作首轮通过。原 Trace 读回、protobuf 经代理写入新合成 Session deployment-check-20261111-114556、两层调用树及 10/5/15 Token 通过，无付费模型调用。业务表完整指纹一致，新旧健康接口200；web／ClickHouse 为本次重建，另发现准备期间业务 frontend 同镜像重建（03:22:46Z，非本任务操作），保留原始基线并按精确新 ID／启动时间单独核对，其余原容器未变。最终相关容器健康、无 OOM／自动重启；可用内存约2.5 GiB、磁盘4.6 GiB。未验证长期负载、服务器重启及真实模型计费。
- Act：同一项目 URL 上线，常用导航／控件中文，部分说明仍英文；文档说明来源排名边界、语言记忆、兼容范围、资源修复与精确恢复方法。仅本地提交本批文件和新增记录，保留已有工作区差异，不推送；升级 Langfuse 时需重新验收语言层。

## 0048 第48批－整理公司SSO上游配置问题单（文档，2026-11-11）

- Plan：按用户要求整理可发送给上游的配置问题文档，说明未打通项及所需配合，不继续修改服务或代发消息。
- Do：新增 docs/deployment/公司SSO接入问题与上游配置需求.md，列出域名至8081转发、网关网络及502排查、可信凭证校验或身份断言、稳定员工字段、会话生命周期、管理员入口和本地联调方式；附检测入口、预期响应、验收步骤与责任分工。
- Check：对照0047联调记录核对地址、HTTP协议、扫码后502、检测标识及未部署身份适配的边界；明确证据来自2026-11-10，本轮未重测服务。文档无真实Cookie、Token、员工身份值或密钥；UTF-8及git diff --check通过，文档改动不运行应用测试。
- Act：问题单保存本地供用户发送；仅提交新文档与本条记录，保留原有未提交差异，不修改云端、不推送、不向上游发送消息。

## 0047 第47批－增量部署公司SSO到8081转发检测（联调，2026-11-10）

- Plan：按用户授权复用公司域名自带 SSO，以最小增量更新已部署的 8081 实例并验证转发，保护旧实例、业务数据和现有会话；用户本人在独立 Edge 窗口扫码。
- Do：新增 scripts/deploy/company-sso-route-probe.py，约4.3 KB，检查目标主机及8081容器，备份后热加载精确检测路由，返回独有标识与 identity_verified=false；日志只记录时间和状态。仅上传该脚本到受控部署目录，未替换应用二进制、上传全量镜像或迁移数据库。补充公司SSO联调说明，标明此前飞书直连默认关闭且不等于公司Cookie适配。
- Check：脚本 Python 编译、nginx -t、配置热加载、git diff --check 通过。8081首页及后端健康200，直接检测入口200且标识正确；扫码成功后同一浏览器会话经公司域名访问检测入口仍502、无标识，目标检测日志前后均2条，域名请求未命中目标入口；既有全部容器ID、启动时间和镜像ID一致。未取得网关实际上游配置及可信员工身份接口，无法宣称公司SSO登录打通；会话截图只能证明公司会话，不能证明Code可直接解析员工信息。
- Act：云端保留临时转发检测入口及配置备份，撤除方式见部署说明。下一步需公司网关核实上游 http://192.168.24.143:8081 及网络，并提供凭证校验接口或可信身份断言契约；不盲信Cookie编号、不部署未核验的自动登录。本批本地提交，保留原有未提交改动，不推送。

## 0046 第46批－实施模块一公司飞书扫码与管理员登录（功能，2026-11-10）

- Plan：用户确认八模块改动方案并授权从模块一开始实施。默认公司飞书扫码、首次建普通账号及独立个人空间；管理员密码进入管理，管理员扫码保持普通身份。模块二至八继续按方案实施，邀请码为业务空间自动接入的已授权备选，不在本批实现业务接入。
- Do：新增公司 Passport OAuth、官方扫码 iframe、企业校验和浏览器绑定回调；新增稳定身份表及 PostgreSQL 000140、SQLite 000057 迁移，旧账号只按管理员核实映射绑定，同邮箱冲突拒绝自动合并。访问和刷新令牌记录登录方式，扫码屏蔽系统管理员及跨空间特权、限制角色，刷新及空间切换保持；公司模式关闭普通密码、自助及邀请码注册、通用 OIDC 与 Lite 自动登录。补充六语言文案、八模块本地方案及部署配置说明；功能默认关闭，未存储真实应用凭证或用户映射。
- Check：隔离测试容器内八个相关 Go 包的飞书、OIDC、认证、登录、令牌、注册、密码及 SQLite 迁移针对性测试通过；包括实际空间切换、刷新后角色保持、无成员资格的管理员空间偏好回退及绑定唯一约束。前端类型检查、19 项扫码消息来源／移动布局／多语言检查通过，Vite 生产构建通过（既有大分块提示）；最后小范围流程调整后复测类型与19项检查通过。git diff --check 通过。未做真实公司扫码、页面视觉验收、运行 PostgreSQL 迁移或部署，现有服务与数据不变。
- Act：模块一本地代码完成，尚待公司应用参数、HTTPS 回调、旧账号映射和真实联调；上线前须结合后续模块完成业务资源只读、完整隔离及停用同步验收。只提交本批文件和本条记录，保留原方案、演示及历史记录的未提交差异；仅本地提交，不推送。

## 0045 第45批－落地登录与权限 BRD 本地 Markdown（文档，2026-11-10）

- Plan：按用户要求将已确认 BRD 保存为本地 Markdown，后续逐模块讨论改动方案，不实施业务功能。
- Do：新增 docs/design/内部业务知识平台-登录与权限优化BRD.md，以飞书最新修订26为来源，保留八模块及18项验收，注明 V1.1、已确认需求和未开发状态；表格转换为 Markdown，两张历史参考图链接回原文，不下载或提交图片数据。
- Check：回读核对八个模块、AC-01～AC-18、只读及登录边界完整；表格文本转换核对、UTF-8 及 git diff --check 通过。只读查看现有登录与令牌流程供讨论，未运行应用测试，未修改代码、配置或飞书正文。
- Act：本地 BRD 可用于逐模块讨论；方案讨论不等同开发授权。仅提交新增 BRD 与本批记录，保留已有未提交差异，不推送。

## 0044 第44批－为云端新实例部署并接入 Langfuse（部署，2026-11-10）

- Plan：按用户授权通过已登录堡垒机，为 192.168.24.143 的 8081 MCP 图片版完整实例部署 Langfuse，沿用原业务数据，保护同机旧系统。
- Do：新增独立 weknora-observe 五服务栈（web、worker、ClickHouse、MinIO、Redis），在新实例 PostgreSQL 新建独立角色及数据库；控制台 3000，依赖端口不外露，镜像固定 digest，凭证随机生成且仅存服务器受控目录及本机忽略目录。仅重建 weknora-images-app 加载追踪、全量采样及 production 标签，原业务镜像不变。修复网页监听地址及健康检查，并将初始不足的 Node 堆调整为 1536 MiB、容器上限 2048 MiB；限制容器及 ClickHouse 日志。新增部署／合成验收脚本和云端部署说明。
- Check：Python 编译和 diff 检查通过；本机及服务器 Langfuse 健康 HTTP 200，版本 3.227.0；管理员登录、项目 API 认证、应用所在网络认证通过。protobuf OTLP 合成 Trace 成功写入并读回，Session 关联、两层调用树及输入／输出／总 Token 10/5/15 正确；标明合成测试、未调用付费模型。调大内存后重新登录并在约 50 秒内连续六次查询正常，五项观测服务最终重启计数 0。部署前后关键业务表完整指纹一致，除指定新实例 app 外原容器 ID、启动时间及镜像 ID 不变，新旧网页和健康检查通过。未执行真实付费问答、长期压测、服务器重启或浏览器媒体直传验收。
- Act：控制台 http://192.168.24.143:3000/，项目 WeKnora MCP Images；首登信息保存在 .standard-runtime/langfuse-20261110/first-login.txt（已验证忽略），真实凭证不入库。剩余磁盘约 4.7 GiB、可用内存约 2.5 GiB，未删除旧资源，后续需安排追踪数据增长的容量和保留周期；旧 8787 MCP 未接入。仅提交本批脚本、说明及新增记录，保留原有方案、演示和历史记录差异，不推送。

## 0043 第43批－确认飞书登录及业务资源只读 BRD（需求，2026-11-10）

- Plan：用户逐项确认八个模块后，更新原飞书 BRD；仅沉淀需求，不开发或部署系统。
- Do：原文档更新为 V1.1，明确指定企业及应用范围飞书扫码、首次自动建普通账号、管理员账号密码管理与扫码普通使用；业务资源固定只读、个人资源隔离维护、业务模型固定与个人开放模型选择、入口限制、飞书资料同步、存量绑定及停用失效。替换旧版业务库可写和普通用户修改密码规则，保留两张原参考图并标明历史参考。文档：https://zhuanspirit.feishu.cn/docx/XDRBdm5uQoq5Bhx7uhJckRiNnhe 。
- Check：两次局部写入成功且 warnings 为空；回读修订25，核对八个模块、AC-01～AC-18 和两张图片完整，旧版可写验收已移除；git diff --check 通过。未运行应用测试，未修改业务代码、运行配置或知识数据，需求验收未执行。
- Act：八模块已确认并写回原 BRD；实施前仍需盘点账号绑定、资源归属、空间映射及停用同步方式，不视为系统已实现。草稿与回读保存在忽略目录 .standard-runtime/brd/20261110-rbac；仅本地提交本批记录，原有工作区差异保留，不推送。

## 0042 第42批－创建账号权限与默认共享体验 BRD（需求，2026-11-10）

- Plan：按用户多轮确认的功能设计，创建飞书 BRD；本轮只沉淀需求，不开发或部署 RBAC。
- Do：创建《BRD｜内部业务知识平台账号权限与默认共享体验优化》V1.0，明确账号两类角色、业务空间自动接入、个人资源保留、业务知识库可编辑删除、业务智能体仅使用、开放模型选择及管理配置隐藏。保留管理员与空间资源权限边界，不扩展业务开通和审批机制。文档：https://zhuanspirit.feishu.cn/docx/XDRBdm5uQoq5Bhx7uhJckRiNnhe 。
- Check：XML 草稿检查 passed；以用户身份创建成功，回读核对七节正文、角色矩阵和 AC-01～AC-11 验收表完整。未执行应用测试，未修改代码、运行配置或业务知识数据。
- Act：BRD 已交付，后续实施需核对现有空间映射、存量账号接入与资源保护；未约定开发排期。草稿及回读结果保存在已忽略的 .standard-runtime/brd/20261110-rbac，仅本地提交本批记录，保留既有工作区差异，不推送。

## 0041 第41批－下载飞书纪要并通过 MCP 导入测试知识库（知识导入，2026-11-09）

- Plan：按用户授权下载指定飞书文档，保留原题，导入“MCP增删改测试知识库”。
- Do：读取来源修订5，导出原始 Word（376175字节），保存 Markdown 后调用 add_document 发布；新增文档 fa78ce2f-c5ee-46f3-bd5b-6dee27c8539c。导入前未发现同名文档；未改写飞书原文。下载文件与调用结果仅存于已确认忽略的 .standard-runtime/mcp-import-20261109-CXPwdd0n，不入库。
- Check：MCP 写入成功；read_document 返回6个正文分块，拼接后4339字符与导入文本逐字一致。图片资产为0，仅保留原图片链接和画板引用，不能视为完整图片迁移；最终复核 parse_status 仍为 finalizing，不宣称后台索引或 Wiki 生成完成，未执行付费问答。
- Act：正文已导入；原始 Word 留存在本机，图片与画板尚未迁移为知识库资产。仅本地提交本批记录，保留用户原有差异，不推送。

## 0040 第40批－更新本机 WeKnora MCP 成员密钥（配置，2026-11-09）

- Plan：按用户明确授权替换 weknora-mcp Skill 使用的本机成员密钥，沿用现有端点。
- Do：仅更新当前 Windows 用户的 token.dpapi，加密保存；密钥不写入仓库，不修改 Skill 和 Codex 全局配置。
- Check：使用 Windows PowerShell 读取加密配置，真实 initialize、tools/list 成功，服务 weknora 1.0.0，返回 12 个工具；未执行问答或知识写入。
- Act：新密钥已生效；仅本地提交本批记录，保留工作区已有差异，不推送。

## 0039 第39批－切换本机 MCP 默认连接至新实例（配置，2026-11-09）

- Plan：按用户提供的新实例地址和密钥更新本机 MCP 配置。
- Do：更新 Windows 当前用户 WeKnoraMcp 的 config.json 与 token.dpapi，密钥使用 DPAPI 加密；未修改 Codex 全局配置、旧服务器或仓库业务代码，不记录密钥。
- Check：通过 weknora-mcp Skill 真实 initialize、tools/list 成功，服务 weknora 1.0.0，返回 9 个原生工具；未执行付费问答或知识写入。
- Act：后续 Skill 默认连接新实例。仅本地提交本批记录，保留原有差异，不推送。

## 0038 第38批－完成云端 MCP 图片版独立完整部署（部署，2026-11-09）

- Plan：继续完成指定服务器的新实例完整部署与本机知识、配置迁移，保护既有系统。
- Do：两包终端上传及 SHA-256 校验完成；修复新 PostgreSQL 镜像默认扩展与快照冲突，确认无业务表后仅在新容器以 template0 重建空库恢复。启动独立 frontend、app、postgres、redis、docreader，保留 anydoc，前端 8081、后端回环 18081，独立网络和卷。补充恢复保护及前端就绪等待，真实凭证和包不入库。
- Check：五项服务 running，app、postgres、docreader healthy；服务器及本机前端 HTTP 200、后端 health ok；5772 个 Wiki 页面、871 份知识、24011 个分块、1018 条图片记录及旧 production 两表的行数和全行指纹与快照一致，1283 个文件 SHA-256 全部一致。新实例真实 MCP read_document 返回 1 个 image/png、Base64 118668 字符，无业务错误。原七个运行容器 ID 与启动时间、原镜像标签、前后端健康不变。部署脚本语法及 diff 检查通过；未执行付费模型问答、完整业务回归或服务器重启演练。
- Act：部署成功，可用迁移前本机账号访问新实例。服务器可用磁盘约 8 GiB、内存约 4 GiB，保留部署包和旧系统资源，后续关注容量。本批本地提交，不推送，保留用户已有方案、演示与历史日志差异。

## 0037 第37批－准备 MCP 图片版服务器独立完整部署（部署，2026-11-09）

- Plan：按用户要求将当前 MCP 图片版完整部署至指定服务器的新实例，迁移本机知识与配置；原系统不受影响。用户确认网页上传失败后恢复终端慢速上传。
- Do：已只读盘点服务器原有七个容器及端口、资源，准备独立五服务 Compose（含 anydoc、PostgreSQL、Redis、docreader）、独立镜像名称、网络、数据卷和 8081 前端；后端仅回环 18081。生成数据库与文件一致性快照，本机后端恢复健康；准备隔离恢复脚本与部署说明。传输脚本、包和凭证仅在忽略目录，未提交。
- Check：脚本 bash 语法及传输编排 Python 编译检查通过；本机启用的自动化数量为 0；断点片段校验通过并续传。原系统健康检查 ok、网页 HTTP 200。完整包校验、服务器数据恢复、启动和真实 MCP 图片验收尚未完成，不能视为已部署成功。
- Act：仅提交本次部署脚本、说明和记录，保留已有方案、演示与日志差异，不推送。终端后台流程继续上传，校验成功才执行隔离恢复；失败停止并保留日志和卷。后续必须核对业务数据、真实图片和原系统容器启动时间、镜像标签及健康状态。

## 0036 第36批－重新启动本地完整服务（运维，2026-11-09）

- Plan：按用户要求重新全量启动本地服务，沿用现有完整部署，不升级代码或镜像。
- Do：使用原 docker-compose.yml 与 .compose.standard.yaml 确认启动并重启 app、frontend、postgres、redis、docreader 五项服务；未删除容器卷或重建镜像。
- Check：五项服务均 running；app、postgres、docreader 为 healthy；后端 /health 返回 ok，前端 HTTP 200。Redis 对未认证探测返回 NOAUTH，说明服务响应且认证生效，本轮未执行带认证读写检查。未进行知识业务端到端测试。
- Act：现有完整部署恢复运行，知识数据卷及 MCP 配置沿用；本批只提交运维记录，不推送，保留用户原有差异。

## 0035 第35批－移除资料库与 Wiki 审核并保留 MCP（功能，2026-11-09）

### Plan（计划）

用户明确取消 A1～A9 资料库／知识生产模块及 B1～B3 Wiki 审核，保留 MCP 图片和配套连接、Skill；完整部署，不丢失或重新生成已有知识。官方 main 获取超时，本次只恢复本地导入的官方 v0.9.0 基线行为，不宣称完成最新 main 升级。

### Do（执行）

- 移除资料库前后端入口、导入打标、字典、导出和生产队列注册；恢复官方 Wiki 编辑、生成、历史和回滚行为，移除审核入口及服务。MCP 图片代码、连接脚本和仓库外 Skill 均保留。
- 保留旧迁移、production_* 数据表及审核字段。PostgreSQL 139／SQLite 56 归档自定义审核历史，并从活动版本历史移出未批准候选，避免误读为正式版本或与后续版本号冲突；不发布候选、不改已发布 Wiki。新增移除说明，明确后续上游迁移编号核对要求。
- 本地切换至 official-core-mcp 后端及 official-core 前端，保留 anydoc、PostgreSQL、Redis、docreader 完整模式。暂停后端后备份数据库及文件卷，验证备份目录可读，原镜像和配置保留。本地备份位于被忽略的 .standard-runtime/remove-custom-20261109，不提交。

### Check（验证）

- 前端类型检查、Vite 构建及 10 项 Wiki 前端测试通过；构建保留既有大包提示。完整 anydoc 后端构建成功。
- 首轮 MCP、service、repository、router 全包通过；扩大验证中 handler 缺少被 Docker 忽略的前端契约文件、SQLite 测试旧版本断言及无关 Excel 测试超时。补齐测试镜像文件并更新 SQLite 最新版本断言后，七个相关包的 Wiki／MCP／迁移／前端契约针对性测试全部通过；不宣称七包全量通过。
- PostgreSQL 事务预演归档 6202 条（pending 4322、superseded 1880），已发布 5772 页逐行哈希不变，预演回滚；SQLite 归档行为验证通过。实际迁移 139、dirty=false。
- 切换前后 wiki_pages、knowledges、chunks、chunk_images、production_documents、production_runs 数量及全行聚合哈希完全一致。数据库和文件备份可列目录；未执行重建索引或重新导入。
- 后端 healthy、健康接口 ok、前端 HTTP 200。真实 MCP 工具发现成功；初次读取参数误用 id，按工具 schema 改为 knowledge_id 后返回 image/png 标准内容块，Base64 118668 字符。未修改业务原文或 Skill。

### Act（总结）

两套定制已在本地实例移除，MCP 图片实测保留。资料库旧数据仍在表内但不再有应用入口；未发布候选保存在 wiki_review_retired_archive，不自动生效。最新官方 main 同步仍受网络阻碍；同步前必须核对本地 PostgreSQL 135～139、SQLite 52～56 迁移编号。只提交本任务文件，保留用户既有方案、演示稿及日志差异，不推送。

## 0034 第34批－线上后端加载模型域名白名单（运维，2026-11-05）

### Plan（计划）

用户授权权限开放后仅重新创建现有后端，加载已配置白名单，不升级镜像或修改程序及其他服务。

### Do（执行）

确认磁盘白名单已有 tokenhub.zhuanspirit.com 而运行进程缺少。核对容器标签中的两份原部署配置及镜像 ID，使用 --no-deps --no-build --pull never --force-recreate 仅重新创建 app，未修改线上文件、未创建 Lite。

### Check（验证）

重新创建成功，原镜像 ID 不变，运行白名单已包含目标域名；应用 healthy、重启计数 0，后端健康接口 ok，网页 HTTP 200。其他六个容器 ID 及运行时长不变。Compose 提示既有卷非其创建的警告，未调整卷。未执行模型保存及真实调用。

### Act（总结）

用户可重新测试模型。仅提交本批本地记录，保留已有差异、不推送。此前将目录源码能力误作线上页面能力的判断已纠正，后续以运行实例为准。

## 0033 第33批－跑通本地 WeKnora MCP 连接（集成，2026-11-05）

### Plan（计划）

用户同意落地可复用连接配置并执行只读验证，允许明文记录重要信息。按项目约束，端点及使用说明入库，真实凭证仅保存在已忽略的本地配置，不纳入 Git。

### Do（执行）

新增 scripts/mcp/weknora-local.ps1、connection.example.json 及 docs/integrations/weknora-mcp-local.md；复用 weknora-mcp 技能的协议调用流程，独立读取工作区本地配置，不覆盖线上技能凭证或全局 MCP 配置。

### Check（验证）

真实 Streamable HTTP 初始化、initialized、tools/list 成功；服务 weknora 1.0.0 返回 9 个工具。list_knowledge_bases 实际调用成功，无业务错误，返回 4 个知识库。真实令牌和原始返回位于已验证 Git 忽略的 .standard-runtime/mcp-local 内；未修改知识内容、未调用付费问答。初次脚本参数默认值在 PowerShell 下路径解析失败，已改为脚本执行后解析并完成上述真实验证。

### Act（总结）

连接已可复用，提交本批配置模板、脚本和说明。保留用户原有改动，仅本地提交，不推送；后续按用户选定知识库和能力调用。

## 0032 第32批－实现已有 Wiki 知识修订审核（功能，2026-11-05）

### Plan（计划）

按用户“沿用，并且直接实现功能”的授权，仅对已有 Wiki 知识及摘要的修订增加审核；首次创建立即生效。所属空间任意有效成员（含 Viewer）可审核，允许自审。复用原版本历史与差异抽屉，在 Wiki 侧栏“索引”下方汇总知识修订，保持现有设计语言。

### Do（执行）

- 复用 `wiki_page_revisions` 保存候选与审核决定；`wiki_pages` 保持已发布投影。PostgreSQL `000138`、SQLite `000055` 添加审核字段与候选快照，不覆盖既有正文。
- 自动生成、人工/Agent 编辑和历史恢复进入待审；连续更新以最新候选为基础，保留中间版本。审核通过切换确定候选，退回必填原因，有编辑权限者可修改重提。首次创建及系统派生索引沿用原流程。
- 审核事务绑定页面、已发布版本及候选号，拒绝重复或过期确认；发布失败保持原发布内容和待审状态。正式 Wiki 阅读、搜索、图谱及基于 Wiki 的问答使用已发布内容，候选历史按交互式成员身份隔离；API Key、组织共享及 Agent 代操作不能审核。
- 新增分页、筛选修订抽屉；原版本抽屉增加累计差异、通过/退回、审核记录与重新编辑。审核后刷新目录、统计及图谱；编辑保存校验候选号。更新知识治理方案、功能及接口文档，审核记录不参与旧版自动裁剪。

### Check（验证）

- `go test` 相关六包（service、repository、handler、router、agent/tools、database）全量通过；覆盖待审隔离、三种写入来源、连续候选、退回重提、过期/重复审核、事务失败、历史恢复、权限边界和旧版保留策略。
- 独立临时 PostgreSQL 数据库运行 Wiki 审核及反链用例通过，含真实迁移升级/撤销、并发审核只成功一次；SQLite 同类验证通过，未用业务库执行这些用例。
- 前端 23 项相关测试、Vue 类型检查及 Vite 生产构建通过；构建保留既有大包提示。真实 Vue/TDesign 页面搭配模拟接口的浏览器验证通过：累计差异、批准、必填原因退回、最新候选编辑重提、Viewer 可审不可编辑。
- 本地应用与前端已加载 `wiki-review` 镜像，保留 anydoc 解析能力；切换前完成数据库备份并验证备份可读。实际数据库迁移到 138（dirty=false），7 个新增审核字段齐全，应用健康检查与前端 HTTP 200 通过。仅本机服务更新，未发布远端环境。
- 没有修改或导入用户 PRD，也未代用户进行 A/B 功能测试。该功能约束已经产生的 Wiki 修订，不修复“仅 PRD 正文变化时生成模型未识别”的生产侧问题；源文档原文及独立 RAG 分片不在本轮审核范围。

### Act（总结）

完成本地提交并保留用户既有文档、演示及说明文件差异，不推送。测试用临时页面、开发服务和隔离 PostgreSQL 容器已清理。后续由用户在本地知识库验证增量输入与人工审核的完整业务体验；审核历史长期归档与删除审批另行讨论。

## 0031 第31批－制作不新增修订记录的 PRD v0.09（资料，2026-11-05）

### Plan（计划）

用户确认第二轮由其验证Wiki能否仅依据正文变化更新知识；创建v0.09，将频控从滚动1小时最多1条改为3条，PRD第一章更新记录保持原样。

### Do（执行）

从v0.08创建普通命名的v0.09文档，调整标题、背景、功能概要、最近三条有效Push记录的发送判定及违规统计口径；不新增0.09修订记录或测试用途说明。保留v0.07与v0.08。

### Check（验证）

完整diff仅5处预期变化，第一章更新记录逐字符一致，v0.08哈希未变；当前业务正文无旧1条频控判定，历史记录保留原文。资料按既有规则忽略，不纳入版本库；未导入知识库或执行功能测试。

### Act（总结）

v0.09已准备供用户测试，Wiki识别与自动更新结果待用户验证。仅本地提交本批记录，保留既有未提交差异，不推送。

## 0030 第30批－移除 v0.08 文档的测试用途标识（资料，2026-11-05）

### Plan（计划）

按用户要求，将v0.08作为普通新版本呈现，移除测试用途话术及文件名标识。

### Do（执行）

文件改名为报价单新增与更新通知 PRD v0.08.md；0.08修订记录备注改为“频控规则修订”，移除测试说明和Codex标识，修改人留空以破折号表示，不冒用原作者。保留规则修改内容及原有业务A/B测试、待评审和实施跟进状态。

### Check（验证）

核对修改仅限文件名及0.08记录的修改人、备注；v0.07原文件哈希不变，新文档无增量测试用途标识。未修改知识库或运行功能测试；资料沿用忽略规则。

### Act（总结）

普通v0.08文档已准备完成，仅本地提交记录，保留既有未提交差异，不推送。

## 0029 第29批－同步 PRD 测试副本文件名版本（资料，2026-11-05）

### Plan（计划）

按用户要求，将测试副本文件名版本与正文0.08保持一致。

### Do（执行）

将报价单通知测试副本文件名中的v0.07改为v0.08，保留“增量更新测试副本”标识，正文及原始PRD不变。

### Check（验证）

重命名前后SHA-256一致，目标文件无覆盖；本地资料沿用忽略规则，未操作知识库，无需应用测试。

### Act（总结）

新文件名已生效，仅本地提交本批记录，保留既有未提交差异，不推送。

## 0028 第28批－调整 PRD 测试副本频控规则（资料，2026-11-05）

### Plan（计划）

用户确认将报价单通知测试副本的滚动1小时频控从最多2条改为最多1条，更新修订记录并提供前后对照；功能测试由用户操作。

### Do（执行）

测试副本正文版本升为0.08，新增2026-11-05修订记录，明确替代0.07对应规则及仅用于测试的状态。同步背景、功能概要、最近一条有效记录的发送判定及违规发送统计口径；保持恰好1小时不发送、每日去重和失败重试规则。副本文件名保留以便定位。

### Check（验证）

核对原文与副本完整差异，仅6处预期修改；原文件SHA-256未变，当前有效正文不再残留旧频控判定，历史更新记录保留旧口径。测试副本继续按既有规则忽略，不纳入版本库；未操作知识库、运行模型或执行功能测试。

### Act（总结）

副本可交由用户进行增量更新测试，结果尚未验证。本批仅提交中文记录，保留已有未提交差异，不推送。

## 0027 第27批－准备 PRD 增量更新测试副本（资料，2026-11-05）

### Plan（计划）

用户确认原 PRD 已导入并生成，后续由用户亲自进行功能测试；先复制本地 PRD，修改内容讨论确认后再执行。

### Do（执行）

在 `test-docs/` 为报价单新增与更新通知 PRD v0.07 创建“增量更新测试副本”，正文不变。未导入知识库、未调用模型、未修改应用或原文档。

### Check（验证）

原文件与副本 SHA-256 一致；副本沿用测试资料忽略规则，不纳入版本库。仅做文件完整性检查，无需应用测试。

### Act（总结）

副本准备完成，待用户确认具体规则变更。本批仅本地提交记录，保留既有未提交差异，不推送。

## 0026 第26批－移除本地会议测试样本（资料，2026-11-04）

### Plan（计划）

按用户明确确认，删除本地 4 篇智能纪要和 4 篇会议文字记录，更新来源清单；保留清洗结果、竞品对照和飞书原文。

### Do（执行）

删除 `test-docs/会议纪要/自由市场/` 中 8 篇 Markdown，从 `_manifest.json` 移除对应条目，更新本地 README 的样本数量及导入范围。当前仅纳入 PRD 4 篇、BRD 4 篇、双周报 3 篇；历史 `_original/` 读取结果和素材保留用于追溯，不属于当前样本。未操作工作台数据库或飞书。

### Check（验证）

清单共 11 条，类型数量符合预期，全部保留文件的 SHA-256 与原清单一致；会议资料目录已无文件。仅调整本地测试资料及说明，未运行应用测试。测试资料沿用既有忽略规则，不强制入库。

### Act（总结）

完成本地样本收敛。本批仅提交不含资料正文的记录，保留此前未提交的日志、方案和演示稿差异，不推送。

## 0025 第25批－修复生产打标限流失败与提示文案（修复，2026-11-04）

### Plan（计划）

按用户确认，移除工作台“后续接入 Wiki，再审核发布”提示，改进打标失败与重试说明，并排查、修复实际失败原因；保留原文、历史记录和严格覆盖校验。

### Do（执行）

- `internal/production/worker.go`：仅针对模型明确返回 HTTP 429 的限流拒绝做最多 4 次重试，采用递增等待和随机错峰，遵守 `Retry-After` 秒数／日期及取消信号；过长冷却直接交由用户稍后重试。网络、认证、服务错误及无效输出不自动重试。
- 按模型不可用、服务繁忙、调用失败、超时／中断、格式／完整性和结果保存阶段给出受控提示，诊断日志记录处理阶段与上游状态码，不落库供应商原始错误。
- `ProductionWorkbench.vue` 与新增 `status.ts`：删除 Wiki 提示，统一当前结果与处理记录对旧报错的兼容显示，说明可以使用当前模型或另选模型重试，历史处理记录保留；不改写历史数据库记录。
- 新增 `worker_retry_test.go`，覆盖限流恢复、次数上限、拒绝无关错误重试、冷却时间和取消。

### Check（验证）

- 实际模型 8 个并发最小请求复现 5 次成功、3 次 HTTP 429，供应商明确返回 tokenhub 的 5 QPS 限流；加入重试后同一组 8 个并发请求全部成功。历史记录仅保存通用错误，无法逐条还原当时的上游状态；本次复现证实该模型存在限流触发路径。
- 截图对应资料在临时隔离数据库中完整打标成功，验证原文可被现有分批与覆盖校验处理；未覆盖真实资料成果或重跑历史生产记录。临时诊断测试与含凭证的环境文件已清理。
- `go test ./internal/production`、前端类型检查、5 项既有前端测试、Vite 生产构建通过；Vite 提示既有大体积资源警告。
- 生产／路由相关测试与迁移版本唯一性检查通过，带 anydoc 的后端完整构建通过；已更新本地 app、frontend，后端健康检查返回 `ok`，入口页面无浏览器异常。
- 浏览器通过隔离接口数据验证 Wiki 提示消失、旧失败文案在工作台／处理记录统一替换、重试说明可见且无页面异常；不写真实业务数据。

### Act（总结）

本批完成限流恢复和文案调整，保留严格原文覆盖校验；服务持续繁忙超过重试上限时仍会提示失败。仅提交本批代码、测试与记录，保留此前未提交的方案、演示稿和历史日志差异，不推送。

## 0024 第24批－改进会议清洗 Skill 的标题与表格结构（技能，2026-11-04）

### Plan（计划）

用户确认将单议题、多议题会议清洗结果改为标题清晰、表格为主的结构，提高人和 AI 的查阅效率；保留来源、条件、分歧和讨论状态，不将清洗升级为业务规则批准。

### Do（执行）

- 更新本机 `meeting-transcript-cleaner/SKILL.md` 与 `references/output-contract.md`：单议题保持一条主线，多议题先总览再按业务问题组织，统一事项表、行动表和待确认表，增加编号引用和压缩规则，区分讨论状态与核验情况。
- 明确本人认领、明确指派、转述安排的区别；保留条件性期限和口述数字，复算另注，不静默改写。转写疑点不猜补，清洗者不添加业务推论。
- 完整分段阅读两篇本地原始文字记录，在被 Git 排除的 `test-docs/清洗结果/` 各新增一份“表格版纪要”，保留所有旧稿。单议题包含 7 项事项、1 项行动；多议题按 6 个业务问题整理 34 项事项、13 项行动，补回旧稿遗漏的流程试跑等安排。

### Check（验证）

- Skill Creator `quick_validate.py` 返回 `Skill is valid!`。系统 Python 别名不可用，改用应用自带运行时；初次缺少 PyYAML，官方源超时后经镜像将校验依赖仅安装到临时目录，未改变项目或全局依赖。
- 两份试产的表格列数、唯一编号及引用、讨论状态、来源时间戳存在性检查通过；分别为 11 和 57 个事项／行动／疑点编号。逐项核查关键行动、责任与期限、数据及分歧，保留商详接入状态的修正，区分未现场认领的安排，并标明两处口算与复算差异。
- 未进行独立 Agent 评测、业务事实核验、工作台导入或飞书写入；可读性与实际 AI 消费效果待用户审阅，样本验证不代表普遍准确率。未修改原始记录或既有清洗稿。

### Act（总结）

本机 Skill 与两份试产已更新，后续按用户阅读反馈迭代。Skill 位于仓库外、会议样本按既有规则仅留本机；本批只提交不含会议正文的中文记录。仅暂存本批新增日志段，保留此前未提交的第 23 批、第 8 批记录、生产方案及演示稿变更，不推送。

## 0022 第22批－资料库用户路径与层级导航（界面，2026-11-03）

### Plan（计划）

按用户约定，路径优化与批次 0020 的视觉层分开提交；本批只处理资料库的嵌套路由、`push` 层级历史、可点击面包屑、列表/详情状态保持和页面过渡，不改动页头、卡片、工具栏、表格、弹窗、设计变量或业务接口。旧查询参数链接需保持可访问，未保存标注和导入/提交/导出期间的离开保护继续生效。

### Do（执行）

- 新增 `ProductionLayout.vue` 作为 `/platform/production` 的布局路由，承载淡入和轻微位移过渡，`prefers-reduced-motion` 下关闭动画。
- 将原 `ProductionLibraries.vue` 拆为资料库列表和 `ProductionLibraryDetail.vue` 库内资料列表；共享页头、工具栏、表格和卡片样式抽到 `libraries.less`，保留批次 0020 的模板与视觉规范。
- 路由改为 `/platform/production`、`/platform/production/libraries/:libraryId`、`/platform/production/libraries/:libraryId/documents/:documentId` 三层嵌套；工作台通过路由参数接收资料库和文档标识。
- 进入资料库、打开文档、创建后进入详情、切换文档改用 `router.push`；工作台面包屑显示“资料库 > 资料库名称 > 文档名称”，前两级和“← 资料列表”逐级返回；详情“资料库”返回列表。
- 工作台模块标签使用 `?tab=`，切换时 `replace` 当前历史记录；旧 `?library=…&document=…` 链接重定向到嵌套路由；侧栏“资料库”菜单和图标对三个层级保持激活。
- 新增模块级导航状态：按空间和资料库保存详情搜索词、状态、排序、勾选和滚动位置，列表保存滚动位置，返回时恢复；状态仅保留在当前页面会话内。保留详情轮询、空间切换清理、脏数据确认和 `beforeunload` 保护。

### Check（验证）

- 前端 `npm run type-check` 通过；5 项既有目录映射与单元操作测试通过；Vite 生产构建完成，仅保留既有大包提示。本机 Node.js 22 在构建完成后异常退出，改用 Node.js 24 运行构建并以 0 退出。
- 使用本地标准后端临时注册的验证账号、独立临时前端容器和 Edge 无头浏览器完成 29 项检查：列表/详情/工作台嵌套路由、侧栏激活、层级 `push`、浏览器后退、三段面包屑、旧链接重定向、详情搜索过滤、勾选与滚动恢复、列表返回、标签 `?tab=` 和过渡动画触发均通过；页面无脚本错误。
- 1024 像素宽截图与批次 0020 视觉层一致，未发现整体横向溢出；未调用真实模型，未验证生产任务、导入导出或真实语义效果。
- 本地前端镜像已用本批构建产物更新，`WeKnora-frontend` 容器重建后入口和新详情资源均返回 HTTP 200；后端未修改。
- 验证后先删除临时用户和租户，再按表清理该租户 30 份资料、11 个资料库、3 个标签及运行记录；复查计数均为 0。临时前端容器、临时浏览器进程和账号令牌已清理。

### Act（总结）

资料库的层级用户路径已独立落地，视觉层未改动；旧链接、状态保持和离开保护保持可用。后续可在此路径上接入真实模型或调整页面细节。本地中文提交，不推送、不改写历史。

## 0021 第21批－补充自由市场会议文字记录（资料，2026-11-03）

### Plan（计划）

用户要求为已有四篇自由市场智能纪要拉取对应的会议文字记录，新增本地测试资料，保留原先智能纪要；飞书知识库继续只读。

### Do（执行）

- 在原知识库“会议纪要沉淀 / 会议原始记录”目录确认四篇对应文字记录，读取全文，在本地 `test-docs/会议纪要/自由市场/` 新增四个 Markdown 副本，保留发言人、时间戳及完整文字。
- 扩充本地来源清单、原始读取结果及目录说明，记录每份文字记录对应的智能纪要链接；原有四篇智能纪要未改动。测试资料继续仅保存在本机，不纳入版本库。

### Check（验证）

- 全部 19 篇文件的本地和来源哈希均与清单一致，新增四篇与原有四篇智能纪要一一对应；飞书操作均为读取，未执行写入。
- 两篇新增文字记录分别约有 1198、961 个结构块，超出当前工作台 400 块导入限制；另两篇在现有大小与结构限制内。保留完整文本，未截断或合并发言；未执行真实模型或浏览器导入验证。
- 检查完整差异、暂存范围和工作区状态，保留其他未提交改动。

### Act（总结）

四篇文字记录已作为独立样本补齐，本地资料共 19 篇；本批仅提交不含会议正文的中文记录，不推送、不改动飞书。长文字记录若需直接导入，后续需按来源章节分段或调整工作台限制。

## 0020 第20批－资料库界面设计语言对齐知识库（界面，2026-11-03）

### Plan（计划）

按用户确认，路径优化与设计语言分开提交，本批只改知识生产（界面统一称“资料库”）的视觉层；允许调整模板结构、引入 TDesign 和共享组件；对齐知识库列表页与详情页的设计语言；侧栏生产图标不更换；暗色模式和 760 像素宽度不作为本批验收项；不改后端、数据、权限、导入/生产/导出逻辑和路由跳转。

### Do（执行）

- 资料库列表与详情页改用知识库共享的 `resource-list-content` / `resource-list-main` 页面壳和 `resource-card` / `resource-card-grid` 卡片规范；页头、副标题、创建入口、网格间距、卡片内边距、最小高度、圆角、悬停阴影与知识库对齐。
- 将搜索、筛选、排序、批量模型、刷新、导出、状态标签、复选框和创建弹窗改为 TDesign 组件；创建资料库弹窗改为 TDesign 对话框。
- 工作台页头改为面包屑 + 标题结构，使用 TDesign 按钮/下拉/标签；根颜色变量映射到 `--td-*`，边框、背景、字号、圆角统一为设计变量；空态和来源资料图标改用 TDesign 图标。
- 文件导入与文件夹导入入口、页脚按钮改用 TDesign 按钮，原生弹窗使用主题变量重新配色。
- 侧栏入口名称由“知识生产”改为“资料库”，内部路由名、模块名和数据表仍沿用 production；生产图标未更换。
- 更新实现说明；保留既有未提交方案、演示稿和第 8 批记录。未修改路由、`replace`/`push` 跳转方式或用户路径。

### Check（验证）

- 前端类型检查、5 项既有目录映射与单元操作测试、Vite 构建通过，仅保留既有大包提示。
- 使用独立临时 PostgreSQL 数据库、临时后端容器和 Edge 浏览器验证：资料库列表页留白为 `20px 28px 0`，与知识库列表页一致；资料库卡片内边距 12px、最小高度 132px、圆角 8px；TDesign 创建弹窗、工具栏输入/下拉/按钮、状态标签、批量栏和工作台页头正常渲染。
- 资料库详情与工作台无页面脚本错误，1024 像素宽无整体横向溢出；侧栏入口显示“资料库”。临时容器、数据库和环境文件已清理。
- 本地前端镜像已更新，前端容器健康，HTTP 200；本批未修改后端。路径优化按约定留待下一批独立实施，本批不改路由和跳转。

### Act（总结）

资料库界面的设计语言已与知识库对齐，界面名称统一为“资料库”；按用户要求分阶段提交，本批完成后继续处理用户路径优化。本地中文提交，不推送、不改写历史。

## 0019 第19批－以飞书业务介绍定义正式标签与正向示例（功能，2026-11-03）

### Plan（计划）

按用户确认，为 Concept、Rule、Experience 给出更准确的定义，并为每个标签提供 3 条结构化 GoodCase；GoodCase 仅从飞书知识库“01-业务运营 / 3）自由市场 / 业务介绍”取材，不导入或打标该知识库文档；待确认和规划中内容暂不纳入；允许真实原文写入代码种子并随仓库提交。

### Do（执行）

- 读取业务介绍下 7 篇 docx，梳理概念、规则、经验的判定边界，确定 9 条 GoodCase（Concept、Rule、Experience 各 3 条），每条包含原文片段、来源文档、章节、来源链接和判定理由；排除标注“待确认”“规划中”“口述口径”的条目。
- 新增 `GoodCase`／`GoodCases` 类型与 `production_tags.good_cases` JSON 字段；PostgreSQL `000137_production_tag_good_cases`、SQLite `000054_production_tag_good_cases` 增加列。
- 更新种子标签的名称、定义和示例；旧版本种子仅在定义、示例仍与首版完全一致且 `good_cases` 为空时回填，管理员修改过的标签不被覆盖。
- `UpdateTag` 支持 1～3 条结构化 GoodCase，校验原文、来源文档、判定理由及来源链接；候选批准时生成一条 GoodCase；标签列表、详情字典快照与导出均包含 GoodCase。
- 模型系统提示词增加 GoodCase 使用边界：示例不是待标注原文，不能因词命中直接打标；未解释含义不标 Concept，无约束/时限/禁止不标 Rule，个别做法/建议应标 Experience；保留原文中的待确认、规划中、口述口径限定。
- 前端正式标签页展示多条 GoodCase 及来源链接；维护对话框支持 1～3 条 GoodCase 的增删与编辑。更新实现说明。
- 保留既有未提交的治理方案、演示稿重命名及第 8 批记录，不改动其内容。

### Check（验证）

- 前端类型检查、5 项既有目录映射与单元操作测试、Vite 构建通过，仅保留既有大包提示。
- Go `internal/production` 全量测试通过，覆盖三项种子各 3 条 GoodCase、运行字典快照包含 GoodCase、更新与候选批准的 GoodCase 校验、旧种子回填及管理员修改保护；路由角色与迁移版本唯一性检查通过。
- PostgreSQL 迁移到 137、dirty=false；迁移前备份至 PostgreSQL 容器 `/tmp/weknora-before-goodcases.dump`。本地标准后端与前端镜像已更新，app/frontend 容器健康，前端入口 HTTP 200。
- 使用独立临时 PostgreSQL 数据库、临时后端容器和 Edge 浏览器验证：正式标签页显示 3 个标签、每个标签 3 条 GoodCase 及原文、来源、判定理由；通过维护对话框修改判定理由并保存，接口返回值一致；无页面脚本错误，760 像素宽无整体横向溢出。临时容器、数据库和环境文件已清理。
- 未验证真实模型使用 GoodCase 后的打标准确率；生产库旧种子将在首次打开工作台读取字典时按未修改条件回填，本次未使用生产账号触发，回填逻辑由 Go 测试覆盖。

### Act（总结）

三类正式标签的定义与 9 条来源可追溯的 GoodCase 已落地，后续生产任务使用新的字典快照；按要求完成本地中文提交，不推送、不改写历史。待确认和规划中内容未进入 GoodCase，后续业务确认后可再补充。

## 0018 第18批－修复知识生产资料库列表滚动（界面，2026-11-03）

### Plan（计划）

按用户确认，仅修复知识生产前端的布局与滚动问题，不改业务逻辑、接口、数据、权限、文案和其他页面；以资料库列表在当前较矮窗口被外层裁切、无法查看全部资料为起点，同类裁切按最小样式修复。

### Do（执行）

- 将 `ProductionLibraries.vue` 中 `.libraries` 的 `min-height:100%` 改为 `height:100%;min-height:0;overflow-y:auto`，建立页面内滚动容器；脚本、模板、接口、数据与权限均未改动。
- 复核工作台的 `height:100%;overflow:auto` 及单份／文件夹导入弹窗的 `max-height:90vh;overflow:auto`，未发现需要改动项；未调整全局 `.platform-route-outlet` 或其他页面。
- 重新构建前端资源，复用本地 Nginx 运行层生成前端镜像 `weknora-local-ui:libraries` 并重建 `WeKnora-frontend`；后端与其他服务未重启。

### Check（验证）

- 前端 `vue-tsc --build` 通过；5 项既有目录映射与单元操作测试通过；`vite build` 通过，仅保留既有大包提示。
- 使用临时 PostgreSQL 数据库与临时后端容器做真实浏览器验证（Edge headless）：1024×470 视口下 `.libraries` 的 `overflow-y` 为 `auto`，`clientHeight` 470、`scrollHeight` 1261，滚动到底后最后一行完整可见；760×470 视口下仍可滚动，页面无横向溢出，无页面脚本错误。
- 确认部署后的 `ProductionLibraries` CSS 包含新规则，前端入口 HTTP 200；临时 QA 容器、数据库、环境文件及 Redis 命名空间键已清理。未验证真实模型生产、导入导出等业务行为。

### Act（总结）

资料库列表在较矮窗口可完整滚动，其他知识生产页面未做多余改动；按规则创建本地中文提交，不推送、不改写历史。既有未提交的方案、演示稿及第 8 批记录继续保持未提交状态。

## 0017 第17批－整理自由市场知识生产测试资料（资料，2026-11-03）

### Plan（计划）

按用户确认的两个飞书知识库及本地 `C:/WeKnoRA/test-docs`，只读选取自由市场 PRD、BRD、双周报、会议纪要和业务沟通记录，每类尽量 3～4 篇，按资料类型与业务领域整理为测试样本；严禁编辑飞书原件。

### Do（执行）

- 读取两库相关目录与候选正文，保存 PRD 4 篇、BRD 4 篇、双周报 3 篇、会议纪要 4 篇；未确认独立的业务沟通记录，未用会议纪要充数。超过当前导入上限的一份双周报未入选。
- 本地保存 15 篇 Markdown、图片与画板预览、4 张嵌入表格的显示值快照，并提供来源清单、修订号、哈希及原始读取结果。飞书操作全部为读取或下载，未执行写入。
- 测试资料含企业内容，仅存放本机 `test-docs/`；在本地 Git exclude 中排除，不将正文或素材纳入版本库。

### Check（验证）

- 15 篇原文快照与来源哈希一致，本地文件与清单哈希一致，图片链接均指向已下载素材；正文大小、结构块数量和单块长度按当前工作台限制核对通过。嵌入表格读取结果完整。
- 飞书全文搜索缺少 `search:docs:read` 权限，因此不能断言两个知识库中完全不存在业务沟通记录；此次只报告已查看目录中的结果。未运行真实模型生产或浏览器批量导入测试。
- 检查本次记录差异、暂存内容与工作区状态，保留其他未提交改动。

### Act（总结）

本地测试资料已可供分类型导入和人工核对；本批只提交无企业正文的中文变更记录，不推送、不改动飞书。后续如需补齐业务沟通记录，可在具备搜索权限后继续查找。

## 0016 第16批－按资料库组织知识生产与完整导出（功能，2026-11-03）

### Plan（计划）

按用户确认，将知识生产入口改为独立项目资料库，再进入文档列表、导入 Markdown／TXT 或清洗后的飞书导出文件夹、识别打标并导出完整文档。资料库仅用于项目管理，与现有知识库无关联；既有资料归入默认生产资料库，保留原有个人及空间隔离。

### Do（执行）

- 新增生产资料库服务、创建与查询接口及 PostgreSQL 000136／SQLite 000053 迁移；首次访问按空间和用户幂等创建默认库并归入历史资料，原文与处理记录不变。旧导入接口未传 library_id 时仍可用，指定库时校验归属。
- 新增 ProductionLibraries 页面：资料库卡片、项目创建、文档搜索／筛选／排序、选择模型批量提交及状态刷新；库内详情沿用生产、字典、纠错和处理历史。列表不再截断为 200 份，只加载文档元数据。
- 新增 FileImport 支持单份／多份文件导入前填写必需业务属性、结果预览与失败重试；FolderImport 保留目录继承和结果窗口，关联所选库。切换空间或离开后停止继续提交，导入／导出期间提供页面离开保护。
- 新增 export.ts：单份 Markdown 包含完整原文及单元标注；整库 ZIP 保留来源目录并以文档标识防止同名覆盖，包含完整原文、最新成功任务的 JSON／Markdown，未完成资料使用来源 JSON 和状态清单。读取失败时停止导出，不静默遗漏。
- 更新知识生产工作台实现说明；保留已有生产方案、演示稿、历史批次 0008 及本地素材的未提交改动。

### Check（验证）

- 前端类型检查、5 项既有目录映射与单元操作测试、Vite 生产构建通过，保留既有大包提示。
- 全量 internal/production 测试及路由角色／迁移唯一性检查通过。新增验证覆盖默认库归档幂等及原文保留、跨用户和空间隔离、角色权限、206 份资料完整列出、列表不取正文及最新任务状态。
- 在独立 PostgreSQL 测试库和临时后端执行真实接口与 Edge 浏览器验证：创建资料库、多文件上传、原生文件夹选择及目录继承、刷新恢复、详情与返回、单份完整原文、整库 ZIP 和目录保留。已完成成果通过测试库固定标注样本验证真实导出接口，压缩包内原文逐字一致且标注完整；三份批量提交使用固定任务响应，未调用真实模型。
- 补充验证发现文件上传遗漏必需业务属性、文件夹导入后结果窗口被刷新卸载；修复后完整路径复测通过。页面无脚本错误，760 像素宽页面无整体横向溢出。
- 标准后端保留 anydoc 构建并更新到 weknora-local-app:libraries，前端更新到 weknora-local-ui:libraries；数据库迁移前备份至 PostgreSQL 容器 /tmp/weknora-before-libraries.dump，迁移后版本 136、dirty=false。五个标准服务运行，后端健康，前端与认证配置入口 HTTP 200。
- 临时 WeKnora-libraries-qa 容器、weknora_libraries_qa 数据库及临时环境文件已清理。检查完整差异和 git diff --check，仅暂存本批代码、说明及本条记录，不纳入凭据、构建产物、测试账号或已有未提交内容。

### Act（总结）

完成资料库驱动的知识生产路径并更新本地标准实例，创建中文本地提交。访问 http://localhost/platform/production 即可体验；历史资料在首次访问默认库列表时归入。真实模型语义准确率仍待真实样本验证；当前列表和 ZIP 在浏览器内处理，超大资料库分页和流式导出尚未实现。

## 0015 第15批－放行可信内网模型中转站（环境，2026-11-03）

### Plan（计划）

用户确认允许标准版访问自行搭建的内网对话模型中转站，解决保存模型时精确域名解析到私网地址触发 SSRF 拒绝；保留其他地址的安全校验。

### Do（执行）

- 检查现有源码的白名单合并逻辑及 Compose 环境注入方式，在本地被忽略的 .env 中为 SSRF_WHITELIST_EXTRA 追加 tokenhub.zhuanspirit.com，同时显式保留 Compose 原有内部服务白名单。
- 仅重新创建标准版 app 容器，使配置生效；未修改业务代码、模型凭据、数据库或其他服务，未放行整个私网网段。

### Check（验证）

- 容器环境包含精确域名及原有内部服务条目，启动日志确认额外白名单已应用，后端健康接口返回 status=ok。
- 容器解析中转站得到 10.47.195.10，HTTPS 连接和证书验证成功；未带认证请求 /v1/models 返回 HTTP 404，证明网络可达，不证明该路径正确或模型认证成功。
- 未读取或索取 API Key，未执行用户登录后的模型保存或真实对话；用户需重新保存并测试连接，如有后续错误再核对 Base URL 路径、认证和模型名称。
- 检查 git diff --check，保留已有文档及演示稿改动，仅暂存本批记录；本地配置不入库。

### Act（总结）

可信中转站的服务端精确域名白名单已应用，完成本地中文提交；真实模型保存及调用效果待用户重试，不将网络连通等同于模型调用通过。

## 0014 第14批－安装依赖并启动本地标准版（环境，2026-11-03）

### Plan（计划）

按用户确认，检查并关闭其他本地 WeKnora 实例，缺少依赖则安装配置，使用标准版启动，不切换 Lite 或以缺少依赖为由裁减标准功能；保留已有数据和未提交修改。

### Do（执行）

- 排查 Windows 进程、监听端口及 Ubuntu WSL 进程，未发现运行中的旧 WeKnora；没有误停其他程序，也未删除旧 SQLite 文件。
- 在现有 Ubuntu WSL2 安装 Docker Engine 29.1.3、Compose 2.40.3 和 Buildx，启用 Docker 服务；配置可访问的容器、Go、Debian、npm 和 Rust 下载源，解决下载超时及 Rust 连接失败。
- 启动 PostgreSQL／ParadeDB、Redis、v0.9.0 docreader；前后端采用当前工作区源码。前端利用已有锁定依赖构建，再按现有 Nginx 运行层打包；后端复用官方 v0.9.0 运行层，从源码编译 standard 及 anydoc 引擎，保留本地知识生产模块和 BrowserSkill 运行资源。
- 最终后端镜像为 weknora-local-app:standard-anydoc，前端为 weknora-local-ui:standard。标准版使用 PostgreSQL 检索和数据库、Redis／Asynq、独立 docreader，前端访问 http://localhost，容器宿主侧后端端口 8080。
- 本地 .env、.compose.standard.yaml、.standard-runtime/ 保存部署配置与构建材料，已确认被 Git 忽略；密钥随机生成，不写入提交。数据库、文件及 Redis 使用持久卷，未迁移旧 Lite 数据。

### Check（验证）

- 前端类型检查和 Vite 生产构建通过，保留既有大包提示；后端 standard 与带 anydoc 构建均完成，最终运行带 anydoc 的成果，没有停留在中途不带该引擎的镜像。
- 五个标准服务运行；app、PostgreSQL 和 docreader 健康检查通过，后端 /health 返回 status=ok，Redis 任务处理器正常启动。数据库迁移到 135，dirty=false；production_documents 表存在，生产接口未登录返回 401。
- Windows Edge 实际打开 http://localhost/login，中文登录页显示正常，无页面脚本错误；前端 HTTP 200，反向代理的 /api/v1/auth/config 正常返回。
- 没有创建测试用户或填入模型凭据；未执行登录后的真实模型问答、知识生产、文档解析效果或业务功能验收。现有 Lite 账号／资料不会自动出现在新的 PostgreSQL 中。
- 检查完整任务差异和 git diff --check，仅暂存本条记录；保留原有批次 0008、生产方案修改及演示稿重命名。

### Act（总结）

标准版已运行，按规则创建本地中文提交，不推送。后续可在仓库目录执行 wsl -d Ubuntu -u root -- docker compose ps 查看状态，执行 wsl -d Ubuntu -u root -- docker compose up -d --no-build 启动现有成果；配置由本地 .env 的 COMPOSE_FILE 指向标准部署覆盖文件。重建需使用本地 .standard-runtime/Dockerfile.anydoc 和前端构建材料，避免误用纯上游镜像覆盖定制后端。首次使用需创建账户及配置真实模型；本批不声称完成业务效果验收。

## 0013 第13批－区分知识生产侧栏图标（界面，2026-11-03）

### Plan（计划）

用户指出侧栏“知识生产”与“知识库”使用同一图标，难以区分。为知识生产新增独立图标，沿用现有菜单图标的线宽与激活态规则，不改变菜单结构和其他页面。

### Do（执行）

- 新增 `production.svg` 与 `production-green.svg`，采用“文稿 + 笔”图形，区别于知识库的书本图标。
- 菜单数据将知识生产图标标识由 `zhishiku` 改为 `production`；侧栏接入普通与绿色激活态，并补充 `knowledgeProduction` 路由的菜单激活判断。

### Check（验证）

- 两个新增 SVG 通过 XML 结构校验。
- 使用 Edge 无头渲染 96px 与 18px 预览，确认与知识库图标明显区分，侧栏尺寸下可辨识。
- 系统 PATH 及常见安装目录未找到 Node／npm，未执行前端类型检查、构建和运行实例实机验证；未修改现有运行实例。

### Act（总结）

完成侧栏图标区分，创建本地中文提交。前端类型检查、构建与真实页面验收受运行时限制未执行，图标可继续按视觉反馈调整。

## 0012 第12批－支持知识生产文件夹导入（功能，2026-11-02）

### Plan（计划）

按用户确认的“资料类型 / 业务领域 / … / 文件”结构，递归读取所选文件夹并继承既有业务组织，不使用模型猜测归属。

### Do（执行）

- 在知识生产工作台增加文件夹导入，选择资料类型目录后递归读取 UTF-8 Markdown／文本，自动提取标题、去编号的资料类型、业务领域及完整来源目录；更深目录保留，不自动推断场景。
- 新增导入前逐文件预览、大小及空正文检查、跳过原因、逐文件提交结果和失败项重试。沿用既有认证导入接口及服务端验证，不改变数据库。
- 仅读取本次选择，不监听本地目录；重复选择会重新导入，不宣称增量同步或来源身份去重。现有资料列表仍仅展示最近 200 份。

### Check（验证）

- Vue／TypeScript 类型检查、5 项目录映射及既有单元操作测试、Vite 生产构建通过；保留既有构建体积提示。
- 核对完整代码差异及 git diff --check。未执行浏览器文件夹选择、真实后端批量联调或真实模型生产验收，未更新运行中实例。
- 系统 PATH 未提供 Python／npm，改用应用提供的运行时完成检查。保留原有方案、演示稿及批次 0008 的未提交改动，记录只暂存本批新增部分。

### Act（总结）

完成文件夹批量导入及目录元数据继承，创建本地中文提交；浏览器实际选择与真实资料批量验收待后续体验确认，不代表飞书同步或 Wiki 消费适配已经实现。

## 0011 第11批－实现知识生产工作台初版（功能，2026-11-02）

### Plan（计划）

按用户确认的技术方向实现现有仓库内独立生产模块：导入清洗资料、保留上下文、模型识别内容单元并语义打标、原文对照、字典与候选管理、处理历史和通用成果导出。首版文件导入，不扩展飞书持续同步、Wiki 消费适配或知识发布治理。

### Do（执行）

- 新增 internal/production，使用原文快照、结构块字节定位、连续覆盖及标签校验保存模型成果；初始 Concept、Rule、Experience 多选平级，候选单独审核，支持正式定义维护、批准、退回和归并。
- 新增认证 API、前端“知识生产”入口及工作台：资料导入与搜索、模型选择、进度、原文与标注对照、手动拆分合并及标签纠错、修订历史、JSON／Markdown 导出；修订号比较防止旧页面覆盖。
- 新增 SQLite 000052、PostgreSQL 000135 四张生产专用表，复用模型服务及标准 Asynq／Lite 队列；同资料并发任务保护、重复投递保护、失败重提、Lite 中断状态恢复；运行超时统一 UTC 判断。
- 个人资料与任务按空间及导入人隔离；空间共用正式字典，普通成员只看自己的候选，管理员可处理扩展及查看依据；服务端同时执行角色校验，未向 API Key 主体开放。
- 新增实现说明；迁移源检查改用运行时一致的相对 URL，解决 Windows 绝对路径被解析成主机端口的问题。

### Check（验证）

- 前端 Vue／TypeScript 类型检查、3 项拆分合并测试、Vite 生产构建通过；构建仍有项目既有体积提示。
- Go 生产测试通过：原文字节完整、范围覆盖与正式标签、跨批定位、个人及空间隔离、重复任务、修订冲突、失败重试、候选批准及归并、字典快照不变、UTC／本地时区回归。
- 生产路由角色拒绝、相关队列／WorkerPool 测试和两个迁移注册表唯一性检查通过；处理器、路由、容器编译检查和带 sqlite_fts5 的 Lite 可执行构建通过。
- 独立本地 SQLite 实例实际创建迁移并启动，浏览器验证导入及持久化、字典维护、生产任务、三次纠错历史、拆分合并、JSON／Markdown 导出、候选批准与归并；无页面脚本错误，760px 视口无横向溢出。
- 完整链路使用本地固定响应模型测试接口，验证真实 HTTP、模型适配及队列流转，不作为真实语义效果验收；测试模型及临时放行已移除。未执行真实模型准确率评估、飞书同步、Wiki／RAG 消费或 PostgreSQL／Redis 实例验证。
- 初次构建因默认未启用 CGO 失败，启用现有本机编译环境后通过；初次迁移源检查因 Windows URL 失败，修正后通过。浏览器联调发现 UTC 存储与本地超时比较问题，修复并增加回归后完整链路通过。
- 保留原有生产方案、批次 0008 以及演示稿重命名的未提交改动；生产方案 SHA-256 与修改前相同。仅显式暂存本批文件和本条记录，检查完整差异及 git diff --check，不提交临时账号、模型配置、运行数据、截图或构建产物。

### Act（总结）

交付可运行生产闭环及实现说明，按规则完成本地中文提交；独立体验实例使用新端口及单独数据文件，未修改现有运行实例。真实资料、模型质量评估及后续 WeKnora 消费适配仍需分步验证；增量更新问题按此前决定留待 Demo 后讨论。

## 0010 第10批－制作知识生产全流程 HTML 演示稿（文档，2026-11-02）

### Plan（计划）

按用户提供的完整链路制作 HTML-PPT，讲清飞书清洗、独立知识生产、WeKnora Wiki 整合、知识与摘要审核发布，沿用已确认边界，不实施业务功能。

### Do（执行）

- 新增 docs/presentations/knowledge-production/index.html，共 16 页、16:9，采用静态 HTML、流程图与责任矩阵表达完整链路，内嵌翻页组件，支持离线打开、目录、键盘翻页、全屏及打印。
- 区分标签字典扩展审核与知识发布审核，覆盖通用成果、跨资料业务组织、累计差异、允许自审、退回重提及正式消费隔离；增量更新标为 Demo 后讨论，删除审核待确认。
- 新增同目录 README.md，说明使用、范围及组件来源；保留内嵌 deck-stage 组件版权和 MIT 许可。

### Check（验证）

- 修改前确认 C:/WeKnoRA、main 分支，阅读三份来源方案、现行规则与技能指引；保留已有生产方案及批次 0008 未提交改动。
- 使用本机 Edge 无界面浏览器逐页截图检查 16 页，检查文字画幅及页脚遮挡；调整深色页对比度并重新检查，无脚本错误、无外部网络请求。
- 实际检查键盘翻页、目录跳转及快捷键、全屏、打印按钮与快捷键；打印验证文件为 16 页，每页 1440×810pt（16:9），另检查移动端视口截图。
- 检查中文 UTF-8、相对文档链接、完整差异及 git diff --check；暂存仅包含新增演示稿、使用说明及本批记录，生产方案文件哈希未变。
- 未运行业务应用构建、业务测试或模型效果评估；浏览器演示验证不等于生产链路功能验收。

### Act（总结）

交付可本地离线播放的单文件演示稿，按规则创建中文本地提交，不配置远程、不推送或发布到外部平台。既有未提交文档继续保留。

## 0009 第9批－收敛 Wiki 知识与摘要审核发布方案（文档，2026-11-02）

### Plan（计划）

按用户确认的七项规则重写知识治理方案：以最小 Wiki 改动复用版本与展示，知识和摘要均允许自审，审核通过立即发布；知识库增量更新留待初版 Demo 后讨论。

### Do（执行）

- 覆盖重写 docs/design/企业知识库-知识治理方案.md，以单个 Wiki 知识页或摘要页为审核单位，明确空间一名成员审核、自审、退回原因与修改后重新提交。
- 明确首次创建和历史恢复须审核，待审核期间持续接收修订、审核最新累计差异、查看中间记录，以及审核只绑定当时确认的内容。
- 保留现有展示，正式消费范围内只使用已发布内容；删除审核待确认，来源更新和防重复不纳入本轮治理。
- 保留工作区已有生产方案和批次 0008 的未提交改动；本轮仅暂存治理重写及新增批次记录。

### Check（验证）

- 修改前确认 C:/WeKnoRA、main 分支，读取现行规则、目标文档、完整已有差异和批次记录；工作区原有三份文档改动，暂存区为空。
- 核对七项确认及连续修订规则、中文 UTF-8 编码、相对链接和完整 diff，执行 git diff --check；生产方案文件 SHA256 与修改前一致。
- 提交前检查 staged diff 和提交范围，保留既有批次 0008 为未暂存改动；仅做文档核对，未运行应用测试、构建或功能验收。

### Act（总结）

治理需求收敛为复用 Wiki 版本并审核后立即发布，具体实现待后续任务。按规则创建中文本地提交，不修改业务代码、飞书 PRD 或部署环境；既有未提交内容继续保留。

## 0007 第7批－落地知识治理与来源更新设计方案（文档，2026-11-02）

### Plan（计划）

按用户要求先形成知识治理设计，不展开现有代码改造卡点；覆盖版本管理、冲突裁决，以及飞书资料更新后修订原知识而非重复新增的目标行为。

### Do（执行）

- 新增 docs/design/企业知识库-知识治理方案.md，以 WeKnora 作为治理承载方向，保持清洗、生产、治理与消费的职责边界。
- 区分来源、生产成果、业务知识及 Wiki 页面版本，描述治理状态、差异审核、冲突裁决、生效与恢复规则。
- 明确来源与知识身份映射、重复同步、旧版本迟到、多来源贡献、单元及标签更新、权限变化和部分发布失败的处理原则，补充目标验收场景。
- 将角色、来源权威规则、自动处理范围及验收阈值等标为待确认，不将设计建议写成已实现或全部获批的规则。

### Check（验证）

- 修改前确认 C:/WeKnoRA、main 分支及工作区干净，阅读当前批次记录与知识生产方案；核对 docs 下无额外 AGENTS.md。
- 检查完整差异、文档相对链接与 UTF-8 编码，执行 git diff --check，并检查暂存范围。
- 仅新增设计文档及批次记录，不运行应用构建、业务测试或实际同步验证，不声称治理流程及更新效果已验证。

### Act（总结）

形成可评审的知识治理目标方案；后续按业务确认细化，不修改业务代码、飞书 PRD 或部署环境。本次创建中文本地提交，不配置远程或推送。

## 0006 第6批－将知识生产方案同步至飞书 PRD（文档，2026-11-02）

### Plan（计划）

按用户明确授权，将已确认的知识生产方案写入现有飞书 PRD 的知识生产及相邻职责边界、建设目标章节。

### Do（执行）

- 更新独立工作台定位、飞书业务目录继承、内容单元定义、生产流程和输入输出要求。
- 补充保留 WeKnora Wiki 生成、跨资料类型按业务领域汇集、目录与主题页及摘要关联要求、效果对照验证。
- 保留已有初始标签及扩展机制，未自行增加业务流程正式标签；明确生产与治理边界。
- 目标：https://zhuanspirit.feishu.cn/wiki/ZTmxwpxZoiVJa9kC7b4cYYoOnhg 。

### Check（验证）

- 读取最新章节和编辑规范，以版本 1224 为初始基准，执行 10 项局部更新，每项写后回读；最终版本 1234。
- 最终回读核对正文、标题结构及关键需求；原有 7 个图片和电子表格资源块 ID 与资源引用均保留。
- 未替换整篇文档，未修改知识清洗、知识治理或其他业务章节；保留原流程概览图并以正文补充完整步骤。
- 本地仅补充执行记录，检查 git diff --check，不运行应用测试或声称已验证模型效果。

### Act（总结）

飞书 PRD 已同步当前知识生产方案，具体接口、存储及验收阈值仍待设计。本地提交保存此次执行与回读结果。

## 0005 第5批－落地知识生产方案与 Wiki 业务目录组织原则（文档，2026-11-02）

### Plan（计划）

按用户确认落地知识生产文档：继承飞书已有业务目录，在原文单元上标注知识属性，保留 WeKnora Wiki 生成能力，跨资料类型按业务领域组织知识。

### Do（执行）

- 新增 docs/design/企业知识库-知识生产方案.md，记录输入结构、生产原则、成果信息、Wiki 生成要求、治理边界和后续验收方向。
- 明确来源目录、原子文档、内容单元的区别，业务领域与语义属性分别保留；业务流程是否成为独立正式标签仍待确认。
- 更新前期工作台讨论稿的状态与新文档链接，标明保留自动 Wiki 为当前方向，直接写页面不作为当前主方案。

### Check（验证）

- 修改前确认仓库 C:/WeKnoRA、main 分支、工作区干净；核对现行规则与前期讨论稿。
- 核对文档与用户确认的一致性、相对文档链接和暂未确认项；检查完整差异及 git diff --check。
- 本轮仅修改需求文档和记录，不运行应用构建、业务测试或模型效果评估，不声称功能已实现。

### Act（总结）

知识生产方案作为后续设计依据，具体接口、存储、标签扩展和验收阈值继续讨论。仅创建中文本地提交，不修改飞书文档、业务代码或部署环境。

## 0004 第4批－知识清洗理解与独立生产工作台讨论稿（文档，2026-11-02）

### Plan（计划）

按用户要求落地已对齐的清洗理解，并结合当前 PRD、早期参考和本地源码分析独立知识生产工作台如何衔接 RAG 与 Wiki。本轮不开发业务功能。

### Do（执行）

- 新增 docs/design/企业知识库-知识清洗理解.md，明确清洗完全在飞书侧完成及初步资料结构。
- 新增 docs/design/企业知识库-独立知识生产工作台讨论稿.md，区分通用标注、RAG 适配及 Wiki 自动生成或页面投影两条讨论路径。
- 纳入用户澄清：早期参考曾合并生产与治理，不能据此将差异审核、冲突裁决和有效版本发布直接扩为当前生产范围。

### Check（验证）

- 通过飞书只读接口读取指定章节和相关内嵌表格，核对本地标签、分块、Wiki 配置、页面接口及生成链路。
- 核对两份文档的边界、代码路径和差异，执行 git diff --check；仅修改文档，不运行应用构建或业务测试。
- 所有工作台结构和适配建议均标为讨论稿，未声称完成运行验证。

### Act（总结）

形成清洗理解文档和生产衔接讨论稿，供用户逐步对齐。仅创建本地文档提交，不修改飞书内容、业务代码或部署环境。

## 0003 第3批－项目根目录上移至 C:\WeKnoRA（目录调整，2026-11-01）

### Plan（计划）

按用户确认，将项目从 C:\WeKnoRA\WeKnora 整体上移至 C:\WeKnoRA，保留源码、Git 历史及仓库配置，后续以外层目录作为工作目录。

### Do（执行）

- 检查外层目录仅包含原项目目录，确认不存在目标同名文件。
- 将项目全部文件及 .git 上移一层，移除原空目录。
- 核对旧绝对路径引用，仅存在于历史批次记录，保留历史事实；业务代码及配置无需修改。

### Check（验证）

- 迁移前后 HEAD 均为 70629710b41244d2cab39d38dab554f575eed460，分支为 main；迁移后工作区干净。
- git rev-parse --show-toplevel 返回 C:/WeKnoRA；git fsck --connectivity-only 通过。
- 核对仓库级提交身份及无远程配置状态，检查本次记录差异与 git diff --check。
- 本次仅迁移目录并补充记录，未运行应用构建或业务测试。

### Act（总结）

项目根目录和后续工作目录统一为 C:\WeKnoRA。本次创建中文本地提交；目录迁移本身不产生源码差异，提交记录用于保存迁移上下文。

## 0002 第2批－适配 Codex 并精简 PDCA 协作规范（文档，2026-11-01）

### Plan（计划）

按用户确认的方向，只保留项目约束、PDCA 应达到的结果和必要的提交规则；提问方式及具体步骤交给 Agent 按任务判断，支持持续迭代。

### Do（执行）

- 重写根目录 AGENTS.md 为 Codex 项目协作入口；原文件名称已经符合约定，无需另建专有规则文件。
- 移除 grill-me 固定问卷、严格阶段关卡、重复批次索引及强制全文提交正文；明确按风险验证、真实记录未验证项。
- 按用户最新规则，检查差异和验证结果后自动创建中文本地提交，仅暂存任务相关文件。
- 更新本日志说明，保留 0001 历史正文。原 .workbuddy/memory 仅有历史工作日志，保持原位，不迁移为生效规则。

### Check（验证）

- 修改前确认仓库为 C:\WeKnoRA\WeKnora、分支 main，工作区干净。
- 核对文档引用、PDCA 与提交规则的一致性，检查完整差异及 git diff --check。
- 本次仅修改协作规则和日志，不涉及业务代码，不运行 Go 或前端测试。
- 官方 Codex 文档页面连接超时；未据此引入额外配置或声称完成官方在线验证。

### Act（总结）

当前规则以根目录 AGENTS.md 为准；本日志作为唯一批次记录入口。按当前规则完成本地提交，不推送远端。后续任务根据实际范围迭代，不要求重复审批或固定问卷。

## 0001 第1批－上游代码本地化与 Agentic git 协作规范落地（仓库初始化＋文档，2026-11-01）

### Plan（计划）

**需求**：

1. 将 `Tencent/WeKnora` 最新 `main` 分支代码拉取到本地，形成可独立管理的本地 git 仓库。
2. 仓库为**纯本地管理**：不配置远程仓库，不向上游推送。拉取过程中若因未配置账号无法直连，改用归档包下载方式。
3. 在仓库根目录落地 `AGENTS.md`，把 `PLAN → DO → CHECK → ACT` 四阶段开发流程写成强制契约。
4. 其中 **Plan 阶段参照 `grill-me` 的方法论**：Agent 反向追问用户、一次只问一个问题、每问附推荐答案、能查代码的不问用户、深度优先走完决策树。
5. Do / Check / Act 三个阶段按最小可用原则规范化，不引入额外流程负担。
6. Agentic git 记录规范：**一批需求 = 一个批次号 = 一次提交**，记录为中文，格式固定为 Plan / Do / Check / Act 四段。
7. `AGENTS.md` 只承载流程契约、格式规范与批次索引，历史正文落到 `docs/agentic-git/CHANGELOG.md`，避免单文件膨胀。
8. 提交检查点：每批需求完成后必须询问用户是否执行 git 提交；用户可延后，延后时多个小需求合并为一个大批次，只做一次提交。
9. 提交身份固定为 `huangrongzheng <huangrongzheng@zhuanzhuan.com>`。

**明确不做（Out of scope）**：

- 不改动 WeKnora 任何业务代码、配置、依赖。
- 不构建、不运行、不部署 WeKnora 服务。
- 不配置任何远程仓库，不做 GitHub fork 或 PR。

### Do（执行）

#### 1. 代码拉取

- 首次尝试 `git clone https://github.com/Tencent/WeKnora.git`，被当前网络代理拦截，返回 `fatal: unable to access ...: CONNECT tunnel failed, response 502`。
- 诊断通道后确认 `github.com`、`codeload.github.com` 均不可直连（直连与走代理均失败），`ghfast.top` 与 `cdn.jsdelivr.net` 可用。
- 改用归档包下载：

```bash
curl -L -o weknora-src.zip \
  "https://ghfast.top/https://github.com/Tencent/WeKnora/archive/refs/heads/main.zip"
```

- 下载结果：HTTP `200`，`121,328,989` 字节，耗时 `68.8` 秒。
- 解压后目录由 `WeKnora-main` 重命名为 `WeKnora`，归档包保留在 `C:\WeKnoRA\weknora-src.zip` 备查。

#### 2. 本地仓库初始化

- 在 `C:\WeKnoRA\WeKnora` 执行 `git init -b main`，仓库无任何 remote。
- 仓库级配置（不触碰全局配置）：

```bash
git config user.name  "huangrongzheng"
git config user.email "huangrongzheng@zhuanzhuan.com"
git config core.quotepath false
git config core.autocrlf false
```

#### 3. 协作规范落地

- 新增根目录 `AGENTS.md`，共 12 节：仓库性质、PLAN→DO→CHECK→ACT 主流程、Plan 的 grill-me 六原则与七类分支、Do 的五条编码纪律、Check 的三条要求与本项目真实命令、Act 的记录格式与写作要求、提交检查点与延后合并规则、批次编号规则、批次索引、上游同步方式、工具链、自检清单。
- 新增 `docs/agentic-git/CHANGELOG.md`，承载批次正文。
- 明确 `cli/AGENTS.md` 的作用域仅限 `cli/` 目录，本文件不覆盖它。
- 明确上游文件默认只读、不删除，删除需"列清单 → dry-run → 明确确认"三步。

#### 4. 检查命令改为本项目真实工具链

- 参照 `Makefile` 与 `frontend/package.json` 实际内容，Check 阶段命令确定为：`make fmt`、`make lint`、`go vet ./...`、`go test ./...`、`make test`，前端为 `npm run type-check`、`npm run test`、`npm run check-i18n`。
- 未直接套用 Java / Vue 项目的 `node tests/xxx.test.js`、`mvn package` 等命令。

#### 5. 处理 `.gitignore` 导致的上游文件漏纳入

- 提交前检查发现上游 `.gitignore` 首行为 `.*`（忽略全部隐藏文件），仅放行 `.env.example`、`.gitignore`、`.github/`。上游项目中这些文件早已是跟踪状态，故不受影响；本地重新 `git init` 后它们是未跟踪文件，会被直接挡在门外。
- 受影响的上游文件共 10 个：`.air.toml`、`.dockerignore`、`.env.lite.example`、`.gitattributes`、`.golangci.yml`、`docreader/.pylintrc`、`frontend/.dockerignore`、`helm/.helmignore`、`internal/infrastructure/docparser/anydoc/testdata/upstream/.gitattributes`、`packages/.gitkeep`。
- 处理方式：**不改 `.gitignore`**（上游文件只读原则），对上述 10 个文件逐个 `git add -f` 强制纳入。
- 该问题已回写至 `AGENTS.md` §1 约束，提示后续 Agent 新增隐藏文件时需注意同样陷阱。

### Check（验证）

1. 归档包下载返回 HTTP `200`，大小 `121,328,989` 字节，`sha256` 为 `7e6b7c4f11edfa892317bf238df770fb5daf1ddb63c51981305847c988a1a95c`。
2. 镜像完整性交叉校验：用 jsDelivr（直读 GitHub 源站 CDN）取同名文件比对 `sha256`，三个文件完全一致：

   | 文件 | 本地 sha256 | jsDelivr sha256 | 结论 |
   | --- | --- | --- | --- |
   | `VERSION` | `9d8c94f1ad3ea96b1e2ac4914fda4cb93c76b4a3e0d8cc6dd8976d6c0b227d15` | 同左 | 一致 |
   | `go.mod` | `163d3a908cfc456e42904100598fe5f97b325209686cddc41e830c1c420a3c9f` | 同左 | 一致 |
   | `README.md` | `426470c33e9f3feab35cda0852214f96366f0d1b2bb9846587566d00bcc53a28` | 同左 | 一致 |

3. `cat VERSION` 返回 `0.9.0`，与上游最新发布版本 `v0.9.0`（2026-10-29）一致。
4. 解压后上游源码文件共 `5998` 个，加入本批 2 个文档后共 `6000` 个；仓库目录体积约 `180M`。
5. 顶层目录与上游一致，包含 `internal`、`frontend`、`cli`、`docs`、`migrations`、`deploy`、`helm`、`miniprogram` 等 40 余项。
6. 根目录原本**不存在** `AGENTS.md`，仅有 `cli/AGENTS.md`，本批新增不产生覆盖冲突。
7. `git remote -v` 输出为空，确认无远程仓库，符合"纯本地管理"要求。
8. `git config --local --list` 确认 `user.name`、`user.email`、`core.quotepath`、`core.autocrlf` 四项已生效。
9. `git status --short` 显示 44 个未跟踪顶层条目（目录按顶层折叠），即全部上游代码待首次入库，无意外忽略项。
10. `git status --ignored=matching` 检出 10 个被 `.gitignore` 误排除的上游配置文件，已按 Do §5 逐个 `git add -f` 纳入；`git ls-tree -r HEAD` 统计跟踪文件数与磁盘文件数一致。
11. 本批文档全部 UTF-8 编码、中文直写，未使用 GBK、GB2312 或 `\uXXXX` 转义；`grep -nE '\\u[0-9a-fA-F]{4}'` 无真实转义命中。
12. 未安装 Go / Node 工具链，故本批未执行 `go test`、`npm run type-check`；本批无代码改动，不涉及编译与测试。

### Act（总结）

**变更摘要**：

| 文件 | 变更 |
| --- | --- |
| `AGENTS.md` | 新增。仓库级 AI 协作契约：PDCA 四阶段定义、Plan 的 grill-me 执行原则、Do/Check 纪律、Agentic git 记录格式、提交检查点与延后合并规则、批次编号、批次索引、上游同步方式。 |
| `docs/agentic-git/CHANGELOG.md` | 新增。批次记录正文载体，本批为第 0001 条。 |
| 其余 6000 余文件 | 上游 `Tencent/WeKnora` v0.9.0 源码原样导入，未做任何修改。 |

**发布边界**：

- 本批为仓库初始化，不含任何 WeKnora 功能改动、配置改动或依赖调整。
- 未构建镜像、未启动服务、未连接数据库、未访问任何线上环境。
- 仓库无 remote，不存在推送行为。
- 归档包 `C:\WeKnoRA\weknora-src.zip` 保留为基线凭据，可随时重新解压比对。

**回滚方式**：

本批为仓库首次入库，回滚等价于清空本地仓库：

```bash
# 仅回滚本批新增的两个文档
git restore --staged AGENTS.md docs/agentic-git/CHANGELOG.md 2>/dev/null
rm -f AGENTS.md docs/agentic-git/CHANGELOG.md

# 彻底重建（保留已下载的归档包）
rm -rf C:/WeKnoRA/WeKnora
```
