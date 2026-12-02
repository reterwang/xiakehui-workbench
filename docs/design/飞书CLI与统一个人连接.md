# 飞书 CLI 与统一个人连接

第 0200 批。工具箱提供“我的飞书连接”，智能体的工具配置提供“飞书 CLI”。复用平台原有企业应用及个人 OAuth 授权，不需要为 CLI 新建应用，也不要求用户填写应用密钥。

## 用户使用

1. 打开“工具箱 → 我的飞书连接”，扫码并在飞书确认授权。页面显示当前账号、授权状态和 CLI 运行状态。
2. 在智能体“工具配置 → 飞书”中勾选“飞书 CLI”并保存。工具默认不勾选；尚未连接时可以先保存，实际操作前需完成授权。
3. 对话中直接提出文档、消息、日历、表格等需求。智能体先发现官方命令及参数，再调用对应能力。
4. 应用新增权限后，在连接页“补充授权 / 重新连接”。CLI 生成的文件可从“我的飞书工作文件”下载。

同一工作空间、平台用户和应用共用 `feishu_wiki_oauth_grants` 中的一份授权。已有数据源授权继续有效；旧授权未包含新业务权限时需要补充授权。数据源仍负责设置同步目录、知识库及同步策略，连接页不改变同步范围。数据源编辑页保留原授权入口，并提供统一连接入口。

共享智能体使用实际发起对话用户的授权，不使用创建者的授权。仅支持已登录的 Web 用户在本人会话中操作；API Key、无人值守任务和其他人的会话不会获得这项个人工具。

“断开连接”清除平台保存的可用令牌，数据源与智能体均停止使用该授权，已导入资料和个人工作文件保留。它不会撤销飞书侧应用授权；如需撤销，还需在飞书管理授权。原验证账号身份保留，重新授权须使用原账号，避免静默替换既有数据源的拥有者。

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
- 发起授权时，只读取当前统一应用的权限元数据，筛选 `token_types` 包含 `user` 的 scope。应用凭证和临时应用令牌只用于这一步元数据查询，不用于用户业务操作。
- 飞书开放平台需发布相关用户身份权限，并允许查询应用权限元数据。应用详情接口为 `/open-apis/application/v6/applications/{app_id}`；读取失败会明确报错，不退回应用身份执行业务。
- 业务进程仅收到 App ID 和当前调用者的短期 `user_access_token`，强制 `--as user` 与 `LARKSUITE_CLI_STRICT_MODE=user`。不传 App Secret、refresh token 或 tenant token，不共享本机 CLI 登录状态。
- 每次执行（包括等待确认后）重新校验用户、工作空间成员、会话拥有者和授权状态。失效授权提示回连接页处理，写入结果不明确时不自动重试。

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
