# 飞书 CLI 与统一个人连接

第 0200、0203、0205、0207、0209 批。工具箱提供“我的飞书连接”，智能体的工具配置提供“飞书 CLI”。复用平台原有企业应用及个人 OAuth 授权，不需要为 CLI 新建应用，也不要求用户填写应用密钥。连接页支持全部或按勾选授权；对话中的按需补授权仍仅限文档。

## 用户使用

1. 打开“工具箱 → 我的飞书连接”。页面分为账号、全部权限和工作文件；展开权限分组后可查看每项权限状态。账号卡片提供“刷新状态”和“断开连接”。
2. 在智能体“工具配置 → 飞书”中勾选“飞书 CLI”并保存。工具默认不勾选；尚未连接时可以先保存，实际操作前需完成授权。
3. 对话中直接提出文档、云空间、知识库、表格等需求。智能体先发现官方命令及参数，再调用对应能力。
4. 对话中若出现“补充授权”，打开站内链接核对本次权限，点击后到飞书确认。成功后权限列表刷新；回到原对话明确请智能体继续。
5. 连接页可点“授权全部权限”，也可勾选需要的“待你授权”项后点“授权勾选权限”。两种方式都需本人在飞书确认。CLI 生成的文件可从“我的飞书工作文件”下载。

同一工作空间、平台用户和应用共用 `feishu_wiki_oauth_grants` 中的一份授权。已有数据源授权继续有效；旧授权未包含新业务权限时需要补充授权。数据源仍负责设置同步目录、知识库及同步策略，连接页不改变同步范围。数据源编辑页保留原授权入口，并提供统一连接入口。

共享智能体使用实际发起对话用户的授权，不使用创建者的授权。仅支持已登录的 Web 用户在本人会话中操作；API Key、无人值守任务和其他人的会话不会获得这项个人工具。

“断开连接”解除平台保存的账号绑定。之后可从连接页或飞书数据源扫码绑定另一个账号，两处共用新授权。使用原连接的数据源显示待重新验证，由原配置者使用当前账号测试连接并保存后恢复既有同步安排。已导入资料和个人工作文件保留。飞书侧应用授权可在飞书管理。

## 身份和权限

```mermaid
flowchart LR
    A[当前平台用户与工作空间] --> B[我的飞书连接扫码]
    B --> C[加密保存个人 OAuth 授权]
    C --> D[飞书数据源]
    C --> E[智能体飞书 CLI]
    E --> F[飞书按用户权限执行]
```

- 统一应用配置继续使用 `FEISHU_WIKI_APP_ID`、`FEISHU_WIKI_APP_SECRET_FILE` 或 `FEISHU_WIKI_APP_SECRET`。沿用稳定的 `SYSTEM_AES_KEY`，不在前端、工具参数或仓库保存真实密钥。
- 应用开通的用户身份 scope、扫码授予的 scope、用户对目标资源的实际权限共同决定可执行操作。应用权限多不代表用户可以访问所有文档。
- 发起连接页授权时，读取当前统一应用的权限元数据，只接受 `token_types` 包含 `user` 的权限，并申请 `offline_access`。应用凭证和临时应用令牌只用于元数据查询，不用于用户业务操作。
- 飞书开放平台需发布相关用户身份权限，并允许查询应用权限元数据。应用详情接口为 `/open-apis/application/v6/applications/{app_id}`；读取失败会明确报错，不退回应用身份执行业务。
- 业务进程仅收到 App ID 和当前调用者的短期 `user_access_token`，强制 `--as user` 与 `LARKSUITE_CLI_STRICT_MODE=user`。不传 App Secret、refresh token 或 tenant token，不共享本机 CLI 登录状态。
- 每次执行（包括等待确认后）重新校验用户、工作空间成员、会话拥有者和授权状态。失效授权提示回连接页处理，写入结果不明确时不自动重试。

## 连接页个人授权

“授权全部权限”的范围是当前应用开放的用户身份权限，包含文档、消息、日历、审批等；“授权勾选权限”只申请实际勾选的未授权项，空选时不能发起。服务端再次校验权限选项，不接受仅应用身份、尚未开放或已授予的选项。旧客户端的空 JSON 请求仍只申请文档权限，不会扩大授权范围。数据源原有授权流程、绑定身份及同步范围保留。

设备扫码一次发起。使用浏览器授权时，每次最多申请 49 项业务权限和 `offline_access`，有剩余项时在列表刷新后提示再次确认。只在同一账号返回可续期授权、含本次全部申请及原有效记录中的权限时才更新连接；拒绝、部分同意或原有权限丢失不覆盖原授权。

- `available_user_scopes` 为权限列表提供应用已开放的用户权限；个人状态以有效授权记录的 `scopes` 为准。
- `authorized` 仅表示账号已绑定且令牌可用。旧记录未保存 scope 时保留绑定，显示「待核验」；先使用「授权全部权限」核验，不提供勾选。
- `application_missing_scopes` 表示应用尚未开放的文档用户权限；个人扫码无法补齐。
- `missing_scopes` 表示应用已开放、但个人尚未确认的文档权限。与应用缺项分开计数。
- `authorization_complete` 仍表示文档基线完整，不表示全业务授权完成。应用元数据查询失败时显示明确提示，不发起个人授权。

所需权限基线来自[飞书官方CLI权限目录](https://open.feishu.cn/lark-cli/apis/scopes.json)的2026-12-03快照，选取 `docs`、`drive`、`wiki`、`sheets`、`base`、`slides`、`markdown`、`mindnotes` 八个域的111项用户scope，并合并应用已开放的额外文档用户scope。公开模板保存在 `internal/datasource/connector/feishu/userauth/document_scopes.json`；`GET /api/v1/me/feishu/permissions` 允许已登录成员下载，无应用密钥或令牌。

连接页不再显示配置下载按钮，仍保留上述下载 API 和文档基线缺项提示。应用管理员可下载配置后在飞书开放平台“权限管理 → 批量导入”中导入 `scopes.user`，按后台要求开通和发布，再由本人补充授权。企业审批或接口开放资格不能通过代码绕过。[官方权限配置说明](https://open.feishu.cn/document/server-docs/application-scope/introduction)

2026-12-03在测试环境只读核验：当前应用有158项用户scope，文档基线缺 `mindnote:node:create`、`mindnote:node:read`、`slides:presentation:screenshot` 三项。此前创建文档的99991679错误来自个人授权缺少创建权限，应用已开放 `docx:document:create` 用户权限；重新扫码可以补充。单个API错误的 `missing_scopes` 通常列出任选其一的替代权限，不能解释为必须同时拥有所有列出的scope；完整文档授权基线则按各能力覆盖清单计算。

个人授权不会突破文档本身的访问、编辑和分享权限，也不会获得只支持应用身份的接口。只有本人扫码后，才能验收真实账号对具体文档的业务操作。

## 对话中按需补授权

- `call_feishu_cli` 只处理文档调用的结构化权限错误。从飞书返回的可选 scope 中选择一项应用已开通、用户尚未授予的权限；不会根据模型文本、文档内容或 URL 发起授权。应用缺权限时提示联系应用管理员；资源拒绝时提示向文件所有者申请访问。这两种情况均不发个人授权链接。
- 对话卡片的链接由前端根据工具返回的请求 ID 构造，打开“我的飞书连接”只预览申请项。请求绑定平台用户、工作空间、应用，10 分钟有效，仅能发起一次授权；他人或其他工作空间不能用该链接。请求短期保存在后端内存，后端重启后须重新申请。
- 本人点击后复用现有扫码或浏览器授权，向飞书申请新增权限及 `offline_access`。只有返回同一个飞书账号、可续期授权，且实际包含新增项与原有权限时才更新原授权。旧记录未核验、授权取消、返回权限不完整或账号不符时不替换原令牌。
- OAuth 完成不重试原工具，不把授权确认视为操作确认。后续工具调用仍服从原写入及删除确认策略。本功能不扩大到消息、日历、审批等其他业务域。

## 工具与能力范围

接入固定版本的[官方 larksuite/cli v1.0.98](https://github.com/larksuite/cli/releases/tag/v1.0.98)，不修改官方二进制。使用项目原生工具注册机制，无需用户另外配置 MCP 服务。

| 工具 | 用途 |
| --- | --- |
| `discover_feishu_cli` | 查看业务域、命令帮助、官方内嵌 Skill 与 API schema |
| `call_feishu_cli` | 按结构化命令路径及 flag 参数执行业务操作，支持复制本会话文件及生成文件 |

覆盖云文档、云空间、Wiki、消息、日历、Sheets、Base、Slides、任务、审批、邮箱、通讯录、会议、妙记、画板、Markdown、思维笔记、OKR、考勤、事件与妙搭等 CLI 业务域；无封装接口时可调用飞书原生 `/open-apis/` API。只有支持用户身份且该用户有权执行的能力可实际调用；仅支持机器人身份的接口不会因此获得执行权限。

工具不开放 `auth`、`config`、profile 管理或 CLI 自更新，不允许模型覆盖身份、输出模式和 `--yes`。参数使用长 flag 名（不含 `--`），对象和数组序列化为 JSON；重复 flag 可使用 `{"repeat":["值1","值2"]}`。

读取可直接执行；普通写入遵循现有“只读 / 确认后写入 / 自动写入”策略；CLI 标记的高风险写入及原生 API 必须进入既有确认流程。只有高风险命令得到平台批准后才附加 CLI `--yes`；普通写入和原生 API 不附加该 flag。

单次业务进程最长 110 秒，平台请求最长 120 秒，标准输出和错误输出各最多 2 MiB。持续事件监听等长期驻留能力不在本轮执行模式内，超时会停止；返回会提示先核对操作结果。平台没有替用户创建定时或后台事件任务。

## 运行与部署

后端通过本机 Docker Engine 的 Unix socket 创建短期 CLI 容器，需支持 Engine API v1.47。CLI 镜像独立于应用镜像；只安装本机 Windows CLI 不足以启用服务器工具。

```bash
docker build -f deploy/feishu-cli/Dockerfile -t weknora/feishu-cli:1.0.98 .
```

Dockerfile 按 CPU 架构下载官方 Linux 归档并核对 `scripts/feishu-cli-release.json` 中固定的 SHA-256。内网可用 `--build-arg FEISHU_CLI_ARCHIVE_URL=<受控归档URL>` 指定已缓存归档，校验仍强制执行，不可用不匹配版本替代。保留归档内官方许可证。

后端服务需挂载 `/var/run/docker.sock:/var/run/docker.sock`，并有 socket 访问权限。仓库 `docker-compose.yml` 已保留可启用的 socket 挂载项；本轮增加统一应用与 `FEISHU_CLI_IMAGE` 的环境变量透传。部署者需按实际环境启用挂载并重建后端容器。Docker socket 具有宿主机控制权限，只应授予受控后端；CLI 业务容器不会挂载 socket。

`FEISHU_CLI_IMAGE` 默认 `weknora/feishu-cli:1.0.98`，就绪检查要求镜像版本标签一致。缺少镜像或 socket 时连接页显示“运行环境未就绪”；扫码授权和数据源仍可独立使用。

每次调用以 UID 10001 运行，根文件系统只读、移除全部 capabilities、禁止提升权限，设置 1 GiB 内存 / 1 CPU / 128 进程上限。工作文件使用按工作空间与用户计算的独立命名卷；令牌只在临时进程环境中，临时请求卷和容器执行结束即清理。不会自动删除个人持久文件卷。

`workspace_files` 仅从当前会话允许的沙箱目录复制普通文件，每次最多 32 个、总计 8 MiB。文件浏览和下载校验相对路径及符号链接；列表最多 100 项，单次下载最多 64 MiB。命令文件参数应使用相对工作路径。

## 数据迁移与验证

PG 新增迁移 158、SQLite 新增迁移 75，仅在现有授权表增加 `granted_scopes` 字段，保留原加密令牌和账号绑定。旧记录初始 scope 为空，续期不强行缩减已有授权；重新授权后保存实际返回的 scope。本迁移与已撤销的 MCP 文档资源改造无关。

本地专项验证命令：

```bash
go test ./internal/feishucli ./internal/datasource/connector/feishu/userauth ./internal/agent/tools
go test ./internal/handler ./internal/application/service -run Feishu
go test ./internal/router ./internal/container ./internal/database ./internal/modelcontext
FEISHU_CLI_INTEGRATION=1 go test -v ./internal/feishucli -run TestIsolatedOfficialCLIContainer
python3 -m unittest discover -s deploy/feishu-cli -p test_runner.py
```

容器集成测试使用合成账号与令牌，验证真实官方 CLI 帮助、用户身份 dry-run、工作文件及跨用户隔离，不调用真实飞书业务。前端组件测试及浏览器验收使用合成授权接口；真实扫码、应用 scope 配置和用户权限下的文档操作仍需在部署环境联调，不以本地模拟替代线上验收。
