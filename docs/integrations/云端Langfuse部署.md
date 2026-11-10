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
| ClickHouse | 1024 MiB，服务内额度 768 MiB | 1 |
| MinIO | 256 MiB | 0.5 |
| Redis | 128 MiB，数据额度 80 MiB，noeviction | 0.25 |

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

不要输出完整 Compose 配置或凭证 JSON。准备与连接脚本见 `scripts/deploy/langfuse-isolated.py`，仅针对本次服务器；`prepare` 和 `connect` 是带防重复保护的单次阶段，不能当作日常重启命令。`scripts/deploy/langfuse-smoke.py` 可重新验证登录及写入链路，但每次会生成新的合成测试记录。

接入前的新实例配置备份为部署目录下的 `compose.app.before.json`，当前接入配置位于 `/home/work/apps/weknora-mcp-images-20261109/compose.json`。如需停用追踪，先核对当前配置是否出现后续变更，仅恢复或调整 app 的 `LANGFUSE_*` 配置并重建该 app；不要直接覆盖后续业务配置。观测服务可单独停止并保留卷，不操作旧系统、业务数据库表或 Docker 全局服务。
