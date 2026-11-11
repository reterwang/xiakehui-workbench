# 云端 Langfuse 部署

2026-11-10 为 `192.168.24.143` 上的 MCP 图片版完整实例部署 Langfuse，版本 `3.227.0`。本次接入的是 `8081` 新实例，未接入 `80/8080/8787` 的旧系统。

## 访问与使用

- 控制台：<http://192.168.24.143:3000/>。
- 项目：`WeKnora MCP Images`，项目 ID 为 `weknora-mcp-images`。
- 管理员邮箱：`admin@weknora.local`。随机首登密码保存在服务器部署目录的 `first-login.txt`；本机受控副本在 Git 忽略目录 `.standard-runtime/langfuse-20261110/first-login.txt`，不入库，不在日志中输出。
- WeKnora：<http://192.168.24.143:8081/>。追踪配置已加载，采样率为 `1.0`，环境标签为 `production`。

登录项目后，在 Sessions 中按 WeKnora 的 Session ID 查看多轮请求，再展开各条 Trace 的执行步骤与 Generation。模型返回用量时可看到输入、输出及缓存 Token；金额依赖 Langfuse 匹配的模型价格，自定义模型或代理价格需要另行配置。历史会话不会补录追踪，外部 MCP 内部的模型调用不会因本次部署自动接入。

本次保留了一条标明「合成数据，无模型调用」的验收 Trace，Session 为 `deployment-check-20261110-170324`，输入／输出／总 Token 为 `10/5/15`。该数字仅用于验证传输与展示，不是实际模型消耗，不应用于业务费用核算。

## 部署结构与资源

- 服务器目录：`/home/work/apps/weknora-langfuse-20261110`。
- Compose 项目：`weknora-observe`，配置文件 `compose.json`，容器前缀 `weknora-observe-`。
- 新增 web、worker、ClickHouse、MinIO、Redis 五项服务和独立数据卷，均使用 `unless-stopped`。
- PostgreSQL 复用新实例的数据库服务，但新建独立角色及数据库 `weknora_langfuse`；业务表和原 Redis 配置未修改。
- 新建观测网络；web、worker 另接新实例已有网络，访问数据库并供 WeKnora 导出追踪。数据库、Redis、ClickHouse 和 MinIO 不发布宿主机端口。
- 仅在 `192.168.24.143:3000` 发布控制台，未修改防火墙或 Docker 全局镜像源。MinIO 使用内部地址，本次未开放浏览器直传媒体功能。
- Docker Hub 直连超时后使用腾讯云镜像通道，四项新增镜像均按实际下载的 digest 固定；Redis 复用本次新实例已有镜像。

| 服务 | 内存上限 | CPU 上限 |
| --- | --- | --- |
| web | 2048 MiB，Node 堆 1536 MiB | 1 |
| worker | 768 MiB，Node 堆 512 MiB | 1 |
| ClickHouse | 2048 MiB，服务内额度 1536 MiB（2026-11-11 调整） | 1 |
| MinIO | 256 MiB | 0.5 |
| Redis | 128 MiB，数据额度 80 MiB，noeviction | 0.25 |
| language-proxy | 128 MiB，Node 堆 64 MiB（2026-11-11 新增） | 0.25 |

Docker 日志每个文件 10 MiB、保留 3 份；ClickHouse 文件日志为 warning、每份 10 MiB、保留 3 份。首次 web 堆额度 768 MiB 曾导致进程退出，调整后重新验证登录和既有 Trace 查询，最终五项服务重启计数均为 0。部署后剩余磁盘约 4.7 GiB、可用内存约 2.5 GiB；本次未删除旧镜像、部署包、构建缓存或数据卷。后续导入和追踪数据增长前需安排磁盘容量；本次未配置业务追踪数据的自动清理周期。

## 验收结果

1. 本机与服务器健康接口返回 HTTP 200；管理员登录、项目 API 认证通过。
2. 使用与 WeKnora exporter 一致的 protobuf OTLP 路径写入合成 Trace，经 worker、MinIO、ClickHouse 后可由公共 API 查询，两层调用树、Session 关联及 `10/5/15` 用量正确读回。
3. 新实例 app 已加载 `LANGFUSE_ENABLED=true`、内部主机地址、项目密钥与全量采样；同一应用网络内的项目认证通过。只重建此 app，镜像 ID 不变。
4. 核对原十二个业务容器：除上述新实例 app 外，其余容器 ID、启动时间和镜像 ID 不变；所有原业务容器运行中。原系统及新实例网页、健康接口通过。
5. 新实例关键业务表完整指纹与部署前一致，五项新增观测服务正常，最终未见容器 OOM。

未执行付费模型问答，因此本次验证不等同于真实问答的模型 Token／费用验收；未执行服务器重启演练、长期负载测试或旧系统追踪改造。

## 运维与恢复

当前可重复运行的只读／核对入口（在服务器上）：

```bash
docker compose --progress plain -p weknora-observe -f /home/work/apps/weknora-langfuse-20261110/compose.json ps
python3 /home/work/apps/weknora-langfuse-20261110/deploy-final.py verify
```

上述原始部署核对脚本不适用于语言代理切换后的容器基线；最新只读核对入口为 `python3 /home/work/apps/weknora-langfuse-20261110/language-20261111/deploy-v3.py verify`。

不要输出完整 Compose 配置或凭证 JSON。准备与连接脚本见 `scripts/deploy/langfuse-isolated.py`，仅针对本次服务器；`prepare` 和 `connect` 是带防重复保护的单次阶段，不能当作日常重启命令。`scripts/deploy/langfuse-smoke.py` 可重新验证登录及写入链路，但每次会生成新的合成测试记录。

接入前的新实例配置备份为部署目录下的 `compose.app.before.json`，当前接入配置位于 `/home/work/apps/weknora-mcp-images-20261109/compose.json`。如需停用追踪，先核对当前配置是否出现后续变更，仅恢复或调整 app 的 `LANGFUSE_*` 配置并重建该 app；不要直接覆盖后续业务配置。观测服务可单独停止并保留卷，不操作旧系统、业务数据库表或 Docker 全局服务。

## 2026-11-11：中文界面与语言切换

原项目入口不变：<http://192.168.24.143:3000/project/weknora-mcp-images>。登录页右上方、项目页顶部均有 `Language / 语言`，可选择 `简体中文` 或 `English`。默认中文，选择保存在当前浏览器、当前站点的 localStorage，同源标签页同步；更换浏览器或清除该站点存储后恢复默认。

GitHub 按 stars 排序搜索 `langfuse 中文`、`langfuse chinese`、`langfuse zh`：匹配的专用汉化项目中，`leon30083/langfuse-zh` 为 3 stars，`zleo-ai/langfuse-zh-ui` 为 1 star，均为浏览器扩展；`a306217762-spec/langfuse-zh-kit` 为 0 star，支持服务器翻译代理。以上为本次检索快照，非全 GitHub 穷尽排名。用户批准服务器代理及语言切换后，选用后者 MIT 许可的 441 项精确词典，固定来源提交 `8c3e8595c7c4b376e623e3d00761299e834f4393`，针对当前版本实现代理和双向切换。来源及完整许可见 `scripts/deploy/langfuse-ui/vendor/`，不将实际部署方案称为最高 star 项目。

仅汉化已匹配的导航、按钮、筛选控件、列头等界面文字，部分说明、图表标题和动态文案仍为英文。表格数据、Trace／Session 名称、模型输入输出、代码、JSON 及编辑器原文均不参与翻译；未调用外部翻译服务。后续 Langfuse 升级需重新验收 DOM 兼容和覆盖范围。

新增容器 `weknora-observe-language-proxy`，复用已有 worker 镜像内的 Node 运行时，只读挂载 `language-20261111/ui`；宿主机 3000 由代理占用，原 web 取消宿主机端口发布，临时验收端口 3001 已移除。代理仅在 HTML 注入同源脚本，API、认证 Cookie、protobuf 和其他响应原样转发；复用 CSP nonce，不放宽原 CSP。WeKnora exporter 仍直连内部 `http://weknora-observe-web:3000`。未升级 Langfuse 或重新构建业务镜像。

准备阶段原版 3000 的 Trace API 已出现 422／ClickHouse 查询超时，后台合并日志报总内存超限。备份 `compose.before-clickhouse.json` 和 `clickhouse.before.xml` 后，将 ClickHouse 容器上限调至 2 GiB、服务额度 1.5 GiB、线程池上限 512、后台合并池 2，并调整对应空闲阈值为 2；仅重建 ClickHouse，保留卷及镜像。修复过程见 `scripts/deploy/langfuse-ui/repair-clickhouse.py`，有防重复执行保护，不应当作日常运维入口。原 Trace 查询及新合成写入已恢复；不代表长期负载验收。

验证包括本地真实 HTTP 代理测试（API 原字节、认证头、Cookie、压缩 HTML、nonce、资源及 502）、浏览器登录／双向切换／刷新记忆／SPA 会话导航／动态控件／原文保护、会话列表实际数据和公共 API Trace 用量读回。经正式代理新增合成 Session `deployment-check-20261111-114556`，两层调用树、输入／输出／总 Token `10/5/15` 正确；无付费模型调用，费用准确性仍取决于真实用量上报及模型价格配置。

业务表完整指纹与切换前一致，旧系统及新实例健康接口通过。观测 web 和 ClickHouse 为本次主动重建；准备期间另发现 `weknora-images-frontend` 于 `2026-11-11T03:22:46Z` 被同镜像重建，本任务未执行该操作，不能宣称全部业务容器完全未变。原始运行快照保留，单独记录已核对的精确 ID／启动时间于 `runtime.reviewed.json`，再次变化仍触发核对失败。其余原容器 ID、镜像和启动时间一致。

最后采样可用内存约 2.5 GiB，磁盘剩余约 4.6 GiB，无 swap；proxy 实际约 16 MiB。未执行长期压测或服务器重启演练。

停用汉化可直接选择 English。若需撤除代理，应先保存并核对最新 Compose，仅恢复 web 的 `192.168.24.143:3000:3000` 端口并停止代理，避免同时绑定；不要直接用语言部署前备份覆盖现配置，以免撤销 ClickHouse 修复或后续变更。切换脚本失败恢复使用 `compose.before-cutover.json`，仅限当次切换，不能当作通用恢复命令。
