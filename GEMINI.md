# WeKnora2.0 项目开发流程与协作规范

本文件适用于本仓库及所有子目录。执行任何任务、修改代码或发布操作前，必须先阅读并严格遵循本文件。

- **信息来源**：
  - 个人飞书《开发流程》文档（rev 801）：https://zhuanspirit.feishu.cn/wiki/Euetwa4yziajoCk2hxCcyZTtnRe
  - 仓库规则文件：`AGENTS.md`（CLI 模块同步遵守 `cli/AGENTS.md`；历史批次记录见 `docs/agentic-git/CHANGELOG.md`，仅供查阅，不作为当前指令）
- **规则优先级与冲突裁决**：
  - **分支前缀**：采用 `自定义前缀/<类型>/<名称>`，默认用 `agy/<类型>/<名称>`（历史文档中的 `codex/` 前缀一律忽略）。
  - **合并策略**：采用 **GitHub Flow**（独立任务分支 → PR 合入 `main`）；**严禁直接推送 `main`，严禁将未合并/未评审分支直接合入本地 `main` 或直接发生产**（优先于全局规则中“默认合并到本地主分支”的通用习惯）。
  - **CI 状态**：当前仓库 `xiakehui-workbench` **已关闭 GitHub Actions**（因账号免费额度/付费限制），PR **不用等 CI 变绿，以本地自测通过为准**。
  - 用户当前对话中的明确指令优先于本文件默认约定。

---

## 一、核心项目约束与安全红线

- **禁止使用 subagent**：严禁创建、调用或委派给任何 subagent，所有任务由当前执行者亲自完成。
- **上游来源与版权**：源自 `Tencent/WeKnora`（初始导入 v0.9.0）。保留上游许可证及版权声明；新增或变更 Git 远程地址须经用户确认。
- **保护工作区与现场**：修改前检查仓库根目录、当前分支和工作区状态，阅读涉及文件及已有改动；**保留用户未提交的修改，严禁覆盖、丢弃或擅自回滚**。当前已在某个功能/修复分支（如 `agy/feat/a`）上开发时，无论本地是否有未 commit 代码，若新提出功能需求、跨主题修改或线上 Bug 修复，**动手前须先弹出 HITL 选项卡片让用户单选（在当前 worktree 继续添加/修改 vs 新开独立 `git worktree` 工作区）**；严禁在当前目录直接 `git checkout` 切新分支或用 `git stash` 混用现场。
- **默认环境判定**：未特别说明环境的反馈**默认指生产（线上）环境**（`https://xkhub.zhuanspirit.com` / `192.168.95.82`）。排查优先核对线上现象，区分线上实测与本地验证；默认环境**不等于**授权写入线上数据、修改配置或发布。
- **改动范围与风格**：仅在需求范围内修改，遵循既有架构与代码风格；可改所需上游源码，避免无关重构、依赖升级或格式变动。
- **上游同步原则**：同步上游时辨识版本、来源及本地差异，保护本地定制；少量文件哈希一致不能证明整个归档包可信。
- **网络连接与直连规则**：访问网站或 IP 出现连接超时、代理连接失败等网络问题时，先尝试绕过代理直连测试。若直连成功，识别本机实际使用的 VPN/代理客户端及生效配置，备份配置后，将该目标的精确域名或 IP 加入持久化直连规则并验证生效（保留已有规则，不扩大到无关域名或网段；登录失效、权限拒绝不按网络故障处理；无法确认配置方式时说明具体阻碍）。
- **编码、敏感信息与隐藏文件**：文档用 UTF-8 和中文，命令/路径/技术标识保留原文。**严禁提交密码、令牌、密钥、个人凭证、本机私有数据或无关生成物**。新增隐藏文件前先查 `.gitignore`，确认应入库后再显式强制暂存。
- **Git 危险操作禁令**：未经用户明确要求，严禁改写历史、强制推送、删除分支或丢弃工作区内容；**严禁使用 `git add -A` 或 `git add .`**。
- **严禁主动 commit 与提前写 CHANGELOG**：无论出完 PRD、改完代码还是改完文档，**严禁主动 `git commit`，也不要提前写 `CHANGELOG.md`**。须先汇报改动与自测结果并询问是否提交，待用户亲自实测确认没问题并明确同意后，再统一补写 `CHANGELOG.md` 并创建本地 commit。

---

## 二、PDCA 协作总原则

PDCA 确保需求、实现、验证和记录相互对应，可交替回访，不要求固定提问顺序、阶段口令或每阶段单独审批。

| 阶段                | 应达到的结果                                                                                                                                                                                                                                                                                            |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Plan：需求对齐**  | 理解业务目标、上下游、范围和验收标准；先查仓库已有信息，仅就影响目标/范围/验收/重大风险的缺失项提问。复杂需求先用 `/plan` 或 `/grill-me` 对齐方案；涉及改表先查 `migrations/versioned/` 最新编号往后顺延，**PostgreSQL 和 SQLite 两套迁移一起补**。讨论/评审/询问时不擅自修改；实质范围变化先重新对齐。 |
| **Do：代码实现**    | 完成需求范围内的代码、配置或文档改动，与既有实现兼容；未实测通过前不提前 commit 或写 `CHANGELOG.md`。                                                                                                                                                                                                   |
| **Check：验证自测** | 按风险选择测试、构建、静态检查或文档核对，优先复用已有验证（低风险文档不强制写测试）；入口以 `Makefile`、`frontend/package.json` 和模块文档为准。失败继续定位修复；受环境限制无法验证时如实记录，**不把构建、进程启动或提交等同于功能验收或发布成功**。                                                 |
| **Act：沉淀与提交** | **须先由用户实测验收并明确同意提交**：再将需求、关键改动、验证结论及后续事项写入 `docs/agentic-git/CHANGELOG.md` 顶部（递增批次号），统一完成本地 commit。                                                                                                                                              |

- **迁移编号撞车处理**：合流别人代码后若 `migrations/versioned/` 编号被占（如 `000159`），将自己的 SQL 顺延一位（如 `000160`），并同步更新 **SQLite 迁移文件** 和 `internal/database/` 里写死版本号的测试断言。

---

## 三、标准开发全流程

### 步骤 1：检查现场 & 切出规范分支

在本地 Mac 终端（`weknora2.0/` 目录）执行：

```bash
git branch --show-current
git status --short
git fetch origin
git checkout -b agy/feat/功能简述 origin/main
```

- **并行开发 / 新增改动 / 线上插单前先弹 HITL 卡片确认（Worktree 隔离规则）**：
  - 当前工作区已处于某个功能/修复分支（例如 `agy/feat/a`，**无论本地是否存在未 commit 的代码**）时，若新提出了功能需求、跨主题修改或线上 Bug 修复，**在新建分支或修改代码前，必须先弹出 HITL 选项卡片（优先使用交互式问答卡片工具，不支持时以文字选项确认）让用户单选**：
    - 选项 A：在当前 worktree（`zhuanzhuan/weknora2.0` 或当前 worktree 相对路径，分支 `<当前分支>`）继续添加/修改 `<本次任务简述>`
    - 选项 B：基于 `origin/main` 新开独立 worktree（`../weknora2.0-<任务简述>`，分支 `agy/<类型>/<任务简述>`）来做 `<本次任务简述>`
  - **推荐项提示**：若新任务与当前分支主题无关或为线上插单修复，推荐选项 B；若属于当前分支的补充延伸，推荐选项 A。同一任务内的连续微调，或用户已明确指定目录/方式时，不重复弹窗。
  - **现场保护红线不变**：无论选择哪项，**禁止在当前目录直接 `git checkout` 切到新分支或靠 `git stash` 混用现场**（选 A 则直接在当前分支上继续改；选 B 则新建独立 `git worktree` 隔离开发）。
  - 选 B 时推荐在仓库外新建隔离目录并基于 `origin/main` 检出：
    ```bash
    git fetch origin
    # 场景 1：并行开发新功能 feat/b
    git worktree add -b agy/feat/b ../weknora2.0-feat-b origin/main
    # 场景 2：线上插单修复 fix/c
    git worktree add -b agy/fix/c ../weknora2.0-fix-c origin/main
    # 查看当前所有 worktree
    git worktree list
    ```
  - 该独立任务合入 `main` 后，先移除对应 `worktree` 再删本地分支：`git worktree remove ../weknora2.0-fix-c && git branch -d agy/fix/c`。
- **仓库改名地址对不上**（`weknora2.0` → `xiakehui-workbench`）：经用户确认后执行：
  ```bash
  git remote set-url origin https://github.com/reterwang/xiakehui-workbench.git
  git remote -v
  ```
- **远端历史分支混乱**（含以前直接上线未合回 `main` 的分支）：勿逐条盲合，开临时目录把需保留的历史分支统一合流、自测后提一个总合流 PR 合回 `main`（排除已弃用分支）。

### 步骤 2：Plan & Do

按第二节原则推进实现，只改本次需求范围内的文件，不提前 `git commit` 或写 `CHANGELOG.md`。

### 步骤 3：Check（本地代码级验证与常见坑点）

挑改动涉及的模块跑，不必每次全仓跑。

**1）Go 后端**（目录：`weknora2.0/`）：

```bash
go test ./internal/你改动的包/...
# 下载慢可换源：go env -w GOPROXY=https://goproxy.cn,direct
make build && make clean
make lint   # 底层 golangci-lint；未安装则改跑 go vet ./...
```

**2）CLI 模块**（目录：`weknora2.0/cli/`，遵守 `cli/AGENTS.md`）：

```bash
go test -count=1 ./...
go vet ./...
```

**3）Vue 前端**（目录：`weknora2.0/frontend/`，**Node.js 24**，`package.json` 脚本）：

```bash
cd frontend
nvm use 24
# 首次拉取或依赖变动：npm ci
npm run type-check
npx tsx --test src/你改动的测试文件.test.ts   # 或全量 npm run test
npm run build
```

**常见验证坑点**：

- `make lint` 报找不到 `golangci-lint`：改跑 `go vet ./...`，并在提交说明里如实注明。
- 新增数据库迁移文件：必跑 `go test -count=1 ./internal/database/...`。
- Apifox 调 `127.0.0.1:8080` 连不上（本机 `nginx` 占用了 IPv4 `8080`）：改用 `http://localhost:8080/...` 或 `http://localhost:5173/...`。
- **MCP 边界必测**：除正常纯文字提问外，顺手测 `"images": null`、带图片字段请求，并查 `tools/list` 确认未暴露当前智能体不支持的功能。

### 步骤 4：本地启动与首次环境初始化（联调时使用）

**日常三终端启动**（目录均为 `/Users/chenlv/Project/zhuanzhuan/weknora2.0`）：

```bash
# 终端 1：基础设施（首次需 chmod +x scripts/dev.sh scripts/get_version.sh）
# docker-compose.dev.yml 拉起 PostgreSQL(5432)、Redis(6379)、DocReader(50051)、Langfuse(3000)
make dev-start
# 终端 2：Go 后端
make dev-app
# 终端 3：Vue 前端（http://localhost:5173）
make dev-frontend
```

停服务：关前后端终端，再执行 `make dev-stop`。

**首次一次性初始化清单**（仅空库首次配置）：

1. **管理员邀请码与注册**：
   ```bash
   docker exec -i WeKnora-postgres-dev psql -U postgres -d WeKnora -c "select username, email, is_system_admin, is_active from users;"
   CODE=$(openssl rand -hex 24); echo "$CODE"
   docker exec -i WeKnora-postgres-dev psql -U postgres -d WeKnora -c "insert into admin_invitations (id, code, updated_by) values (1, '$CODE', 'local-bootstrap');"
   ```
   打开 `http://localhost:5173/adminlogin` 切到「注册」：用户名 ≥2 字符（如 `root`）、合法邮箱、密码 8–32 位含字母数字，粘贴 `$CODE`。
2. **SSRF 防护白名单**：「全部设置 → 系统设置 → 网络安全 → SSRF 防护白名单」添加 `tokenhub.zhuanspirit.com`、`algoagent.zhuaninc.com`。
3. **模型配置（密钥已脱敏，严禁写入仓库或规则文件）**：
   - LLM：`deepseek-v4-flash`，显示名 `deepseek-v4-flash（tokenhub）`，Base URL `https://tokenhub.zhuanspirit.com/codex/v1`（Key 见飞书文档 4.4 节）。
   - Embedding：`bge-m3`，`http://algoagent.zhuaninc.com/algo/embeddings`（填 Base URL 用 `http://algoagent.zhuaninc.com/algo`，**不加 `/v1`**；Key 见 4.5 节）。
   - Rerank：`bge-reranker-base`，`http://algoagent.zhuaninc.com/algo/rerank`（Key 见 4.5 节）。
4. **飞书企业自建应用**（`https://open.feishu.cn/app`，选公司企业）：取 App ID（`cli_` 开头）与 App Secret，在「权限管理 → 开通权限 → 用户身份（User）」开通 10 项：`offline_access`、`wiki:node:read`、`wiki:node:retrieve`、`docs:permission.member:auth`、`docs:document:export`、`docs:document:content:read`、`docx:document:readonly`、`docs:document.media:download`、`board:whiteboard:node:read`、`drive:file:download`。

### 步骤 5：Act（经用户实测确认后，统一写 CHANGELOG & 本地 `git commit`）

> **前置红线（严禁跳过）**：出完 PRD 或改完代码并完成自测后，**不允许主动 commit，也不要提前写 `CHANGELOG.md`**。待用户实测验收确认没问题并明确同意后，再按以下步骤执行。

1. **更新批次记录**：在 `docs/agentic-git/CHANGELOG.md` **顶部**新增递增批次（如 `## 0194 第194批－标题（类别，YYYY-MM-DD）`），写明 `- **Plan**`、`- **Do**`、`- **Check**`、`- **Act**`。不在 `AGENTS.md`/`GEMINI.md` 维护重复索引。
2. **显式暂存与核对**（禁止 `git add .` / `git add -A`）：
   ```bash
   git status --short
   git add 文件A 文件B 文件C
   git diff --staged --stat
   git diff --staged
   ```
3. **中文 Commit**：标题用 `类别：内容`（`功能：`、`修复：`、`运维：`、`文档：`、`测试：`）；正文简述原因、改动、验证结论与关联批次号（不复制整段 CHANGELOG）。
   ```bash
   git commit -m "修复：修正知识库页面提示文案" -m "调整空状态提示并补充接口说明。验证：go test ./internal/handler/... 通过，前端测试通过。关联第0194批，仅本地提交，尚未发布。"
   ```
   提交身份未配置或钩子阻止时如实说明，**不伪造作者、不改全局 Git 配置**。

### 步骤 6：推送分支、提 PR 与合入 `main`

1. **同步并核对差异**：
   ```bash
   git fetch origin
   git log --oneline origin/main..HEAD
   git diff --stat origin/main...HEAD
   ```
   若 `origin/main` 有新提交：先 `git merge origin/main` 解冲突（`CHANGELOG.md` 批次号双方保留、自己的往后顺延），解完**重跑相关单测与类型检查**。
2. **经用户确认后推送**（不直推 `main`、不强推）：`git push -u origin agy/<任务名>`。
3. **创建 PR 并合入 `main`**：
   - GitHub 点 `New pull request`：base 选 `main`，compare 选任务分支，确认 `✓ Able to merge`。
   - 填标题、正文和评审人后点 `Create pull request`。
   - **当前 `xiakehui-workbench` 已关闭 GitHub Actions，不用等 CI 变绿，以本地自测通过为准**（若远端 Actions 跑红卡合并，联系仓库管理员在 `Settings → Actions` 关闭）。
   - 确认没问题（需评审时 @导师 Review）后点 `Merge pull request` 合入 `main`。
   - **合完顺手点 `Delete branch`** 删除远端临时分支（提交历史完整留在 `main`）。

---

## 四、测试环境与生产发布规范

### 1）专属测试环境（`192.168.24.143`，已下线）

`192.168.24.143` 测试环境**已下线，不再使用**；后续发布统一走下方正式服（`192.168.95.82`）流程，**严禁跳过 PR / 未经用户确认直接发正式服**。

### 2）生产服上线与收尾（`192.168.95.82`，域名 `https://xkhub.zhuanspirit.com`）

遵循 `docs/deployment/侠客汇生产源码与发布核验.md`：**从同一 Git 提交构建，核对本地提交、GitHub `main` 与线上实际产物；严禁拿未合并分支上线。**

1. **拉回最新 `main`**：
   ```bash
   cd /Users/chenlv/Project/zhuanzhuan/weknora2.0
   git checkout main && git pull --ff-only && git rev-parse HEAD
   ```
2. **本机准备上线包**（放仓库外新文件夹，不弄脏 `weknora2.0/`）：
   - **前端**：Node 24（`nvm use 24`）打包，**必带 `VITE_MCP_BASE_URL=http://192.168.95.82:8081`**；校验清单**排除 `config.js`**（线上启动时重写）。
   - **后端**：Mac Apple Silicon vs 生产 Linux `x86_64`，必须用 Docker 按 `linux/amd64` 编且带 **`WITH_ANYDOC=1`**（约 3–7 分钟；严禁传 Mac `make build` 二进制）。
   - **打包排障**：
     - Docker 拉 `golang:1.26-bookworm` 超时/`EOF`：
       ```bash
       docker pull --platform linux/amd64 docker.m.daocloud.io/library/golang:1.26-bookworm
       docker tag docker.m.daocloud.io/library/golang:1.26-bookworm golang:1.26-bookworm
       ```
     - 报 `build-anydoc-lib.sh: Permission denied`：导出源码目录补 `chmod +x scripts/*.sh`。
3. **连服务器并上传上线包**（连接见飞书《交接》第九部分及 `docs/deployment/服务器SSH共享连接说明.md`）：
   - 在已通过堡垒机连上 `work@192.168.95.82` 的终端建目录（保持窗口不关）：
     ```bash
     mkdir -p -m 700 /home/work/apps/weknora-official-xxxx
     ```
   - 在本地 Mac **新开终端**建临时共享通道（自行输密码，看到 `INPUT:` 后保持开启，让 Agent 复用通道传包且不暴露密码）：
     ```bash
     ssh -M -S /tmp/rig-share.sock -o ControlPersist=30m -tt chenlv@rig.zhuanos.com
     ```
   - **生产库名**：不是 `WeKnora`，而是 `weknora_copy82_migration_0166_r2`（业务账号 `weknora_app`）；不确定时用 `docker inspect` 查 `weknora-core82-zloop-app` 的 `DB_NAME` / `DB_USER`。
4. **跑发布脚本（先备份、再换容器）**（参考 `scripts/deploy/official-release.py`，不动数据库与 Redis）：

   ```bash
   python3 /home/work/apps/weknora-official-xxxx/release-xxxx.py
   ```

   - **三大坑点**：
     - `pg_dump` 报 `permission denied for schema tiger`：改用超级用户 `-U postgres`（约 640MB，需等 1–2 分钟）。
     - 线上 **`AUTO_MIGRATE=false`**：有新增 SQL 须在脚本中显式升级并改版本号；未改表则把脚本期望版本对齐线上当前版本。
     - 体检报 `Connection refused` 误回滚：后端先起但前端 `nginx` 晚半秒监听 `8081`，脚本需等待重试，离线前端镜像须保留原启动脚本并加 `chmod -R a+rX /usr/share/nginx/html`。

5. **线上验收 & 应急排查/回滚**：
   - 打开 `https://xkhub.zhuanspirit.com`，`Cmd + Shift + R` 强制刷新清缓存，点测新功能（含实际 MCP 请求）与老功能，把结果补记到 `docs/agentic-git/CHANGELOG.md`。
   - **一键回滚**（不丢上线期间新数据）：
     ```bash
     python3 /home/work/apps/weknora-official-xxxx/release-xxxx.py --restore
     ```
   - **秒报错应急**（先留日志再回滚 → 查库排查 → 新切分支修复重发）：
     ```bash
     docker logs --tail 150 weknora-core82-zloop-app > /home/work/apps/weknora-official-xxxx/failure-app.log 2>&1; python3 /home/work/apps/weknora-official-xxxx/release-xxxx.py --restore
     ```
     日志被轮询刷掉时查数据库 `messages`、`mcp_endpoints`、`custom_agents` 表。
6. **本地收尾清理**：
   ```bash
   ssh -S /tmp/rig-share.sock -O exit chenlv@rig.zhuanos.com
   cd /Users/chenlv/Project/zhuanzhuan/weknora2.0
   git checkout main && git pull --ff-only
   # 若在独立 worktree 开发，先清理 worktree 再删分支
   # git worktree remove <worktree路径>
   git branch -d agy/你的任务名
   ```
   不用本地服务时关前后端终端，运行 `make dev-stop`，按需清理仓库外临时打包文件夹与临时镜像。

---

## 五、附录：192.168.95.82 生产服磁盘与关键目录速查

宿主机 `tjtx168-95-82.zhuanos.com`：系统盘 `/`（50G，已用约 29G / `/home/work/apps/` 占约 22G），数据盘 `/opt`（301G，已用约 32G）。

- **版本机制**：`/home/work/apps/<批次>/` 与 `/opt/docker/` 镜像**并列留存**（便于一键回滚）；`/opt/services/weknora-core82-zloop-20261126/compose.json` 与变动容器**原地覆盖切换**；数据库/Redis/知识库文件持久化复用。
- **发版归档区** `/home/work/apps/weknora-official-xxxx/`：含 `backend.tar.gz`、`app-resources.tar.gz`、`frontend.tar.gz`、`manifest.json`、`release-xxxx.py`、`compose.before.json`、`deployment.before.env`、`database.before.dump`、`protected.before.json`、`images.json`、`operations.log`、`verified.json`。
- **线上运行底座** `/opt/services/weknora-core82-zloop-20261126/`（`root:root 700`，普通 `work` 账号无权直接 `ls`）：含 `compose.json`、`deployment.env`、`files/`（`app:/data/files`）、`app-zloop/`（`app:/etc/weknora-zloop`）、`adapter/`（`zloop-adapter:/etc/zloop`）、`releases/<rev>/nginx.runtime.template`。独立监控在 `/opt/services/grafana/`（`:3000`）。
- **持久化卷** `/opt/docker/volumes/`：`weknora-core82-zloop_{pgdata,redisdata,docreader,zloop_state}`、`weknora-feishu-<hash>`（×7）、`grafana_data`（历史停用副本卷 `weknora-copy82_*`）。
- **⚠️ 防误删红线**：系统盘 `/` 仅 50G，清理 `/home/work/apps/` 历史目录腾空间时，**切勿删除 `/home/work/apps/weknora-official-0218/feishu-wiki.secret`**（当前线上 `app` 容器仍直接挂载该文件）。
