# zhuanzhuan / WeKnora2.0 项目开发流程与协作规范

本文件是 `/Users/chenlv/Project/zhuanzhuan/`（核心仓库 `weknora2.0/`）的协作入口与开发流程总规范，适用于本目录及所有子目录。以后在本项目执行任何任务、修改代码或进行发布操作前，必须先阅读并严格遵循本文件。

- **信息来源**：
  - 个人飞书《开发流程》文档：https://zhuanspirit.feishu.cn/wiki/Euetwa4yziajoCk2hxCcyZTtnRe
  - 仓库规则文件：`weknora2.0/AGENTS.md`
- **子目录补充与历史记录**：
  - 涉及 CLI 模块时，同步遵守 `weknora2.0/cli/AGENTS.md`。
  - 历史批次记录位于 `weknora2.0/docs/agentic-git/CHANGELOG.md`，仅按任务需要查阅；历史记录反映当时决策与执行，不作为当前指令。
- **规则优先级与冲突裁决**：
  - **分支前缀**：采用 `自定义前缀/<类型>/<名称>`，默认用 `agy/<类型>/<名称>`（历史文档中的 `codex/` 前缀约定一律忽略）。
  - **合并策略**：本项目采用 **GitHub Flow**。本地在独立任务分支提交，经推送、PR、CI 门禁和评审后合入 `main`；**严禁直接推送 `main`，也严禁将未合并/未评审的任务分支直接合入本地 `main` 或直接发生产**（优先于全局规则中“默认合并到本地主分支”的通用习惯）。
  - 用户当前对话中的明确指令优先于本文件默认约定。

---

## 一、核心项目约束与安全红线

- **禁止使用 subagent**：严禁创建、调用或委派给任何 subagent，所有任务必须由当前执行者亲自完成。
- **上游来源与版权**：项目源自 `Tencent/WeKnora`（初始导入版本 v0.9.0）。保留上游许可证及版权声明；新增或变更 Git 远程地址须经用户确认。
- **保护工作区与现场**：修改前必须检查仓库根目录、当前分支和工作区状态，阅读涉及文件及已有改动；**保留用户未提交的修改，严禁覆盖、丢弃或擅自回滚**。
- **默认环境判定**：用户反馈项目问题时，未特别说明环境的**默认指生产（线上）环境**（`https://xkhub.zhuanspirit.com` / `192.168.95.82`）。排查优先核对线上现象，明确区分线上实测与本地验证；默认环境**不等于**授权写入线上数据、修改配置或发布。
- **改动范围与风格**：仅在需求范围内修改，遵循既有架构与代码风格。可以修改实现需求所需的上游源码，避免无关重构、依赖升级或格式变动。
- **上游同步原则**：同步上游时须辨识版本、来源及本地差异，保护本地定制；下载方式按实际环境选择。少量文件的哈希一致不能证明整个归档包可信。
- **编码、敏感信息与隐藏文件**：文档使用 UTF-8 和中文，命令、路径及技术标识保留原文。**严禁提交密码、令牌、密钥、个人凭证、本机私有数据或无关生成物**。新增隐藏文件前先检查 `.gitignore` 的实际规则；确认应入库后再显式强制暂存。
- **Git 危险操作禁令**：未经用户明确要求，严禁改写历史、强制推送、删除分支，严禁运行丢弃工作区内容的命令；**严禁使用 `git add -A` 或 `git add .`**。
- **严禁主动 commit 与提前写 CHANGELOG**：无论出完 PRD、改完代码还是改完文档，**严禁主动执行 `git commit`，也不要提前写入 `CHANGELOG.md`**。必须先向用户汇报改动与自测结果并询问是否需要提交，待用户亲自实测效果确认没问题、明确同意后，再统一补写 `CHANGELOG.md` 并创建本地 commit。

---

## 二、PDCA 协作总原则

PDCA 用于确保需求、实现、验证和记录相互对应，可以交替和回访；不要求固定提问顺序、阶段口令或每阶段单独审批。

| 阶段 | 应达到的结果 |
| --- | --- |
| **Plan：需求对齐** | 理解业务目标、相关上下游、范围和验收标准；先查仓库已有信息，仅就影响目标、范围、验收或重大风险的缺失项提问。用户已明确要求执行且范围清楚时直接推进；讨论、评审或仅询问时不擅自修改。遇实质范围变化，先重新对齐。 |
| **Do：代码实现** | 完成需求范围内的代码、配置或文档改动，与既有实现兼容。 |
| **Check：验证自测** | 按改动风险选择测试、构建、静态检查或文档核对，优先复用已有验证（不为低风险文档修改强制编写测试）。检查入口以当前 `Makefile`、`frontend/package.json` 和模块文档为准；失败继续定位修复；受环境限制无法验证时如实记录，**不能写成通过，也不能把构建、进程启动或提交等同于功能验收或发布成功**。 |
| **Act：沉淀与提交** | **须先由用户实测验收并明确同意提交**：再将本次需求、关键改动、验证结论和必要后续事项写入 `weknora2.0/docs/agentic-git/CHANGELOG.md` 顶部（递增批次号），并统一完成规范的本地 Git commit。 |

---

## 三、标准开发全流程

### 步骤 1：检查现场 & 切出规范分支

在仓库目录 `/Users/chenlv/Project/zhuanzhuan/weknora2.0` 执行：

```bash
# 1) 查看当前分支与工作区改动清单
git branch --show-current
git status --short

# 2) 拉取远端最新状态，并基于 origin/main 切出独立任务分支（统一使用 agy/ 前缀）
git fetch origin
git checkout -b agy/<类型>/<名称> origin/main
# 若不带类型，也可使用：agy/<功能简述>
```

### 步骤 2：Plan（需求对齐）& Do（代码实现）

按第二节 PDCA 原则与第一节红线推进实现，不越界修改无关文件或配置。

### 步骤 3：Check（本地代码级验证与自测）

挑本次改动涉及的模块运行验证，不必每次全仓跑。

**1）改动 Go 后端**（目录：`weknora2.0/`）：

```bash
# 仅跑改动所在包的单元测试（Go 自带命令）
go test ./internal/<你改动的包>/...
# 若依赖下载慢，可配置国内镜像源：
# go env -w GOPROXY=https://goproxy.cn,direct

# 验证编译（定义在 Makefile）
make build
# 测完可清理 WeKnora 二进制：make clean

# 静态检查（定义在 Makefile，底层调用 golangci-lint）
make lint
```

**2）改动 CLI 模块**（目录：`weknora2.0/cli/`，遵循 `cli/AGENTS.md`）：

```bash
# 提交前以下两项必须同时通过
go test -count=1 ./...
go vet ./...
```

**3）改动 Vue 前端**（目录：`weknora2.0/frontend/`，注意使用 **Node.js 24**，命令定义在 `package.json`）：

```bash
cd frontend
nvm use 24
# 如需安装依赖：
# npm ci

# TypeScript 类型检查（底层 vue-tsc --build）
npm run type-check

# 单测（可指定单个改动测试文件，或全量运行 npm run test）
npx tsx --test src/<你改动的测试文件>.test.ts
# 或：npm run test

# 确认生产打包正常（底层 vite build）
npm run build
```

### 步骤 4：本地启动与首次环境初始化（联调时使用）

**日常启动（3 个终端，工作目录均为 `/Users/chenlv/Project/zhuanzhuan/weknora2.0`）**：

```bash
# 终端 1：启动依赖基础设施
# 通过 docker-compose.dev.yml 后台拉起 PostgreSQL(ParadeDB:5432)、Redis(6379)、DocReader(50051)、Langfuse(3000)
# 首次执行前赋予脚本执行权限（一次性）：
chmod +x scripts/dev.sh scripts/get_version.sh
make dev-start

# 终端 2：启动 Go 后端
make dev-app

# 终端 3：启动 Vue 前端（访问 http://localhost:5173）
make dev-frontend
```

不用本地服务时，关闭前后端终端，再执行 `make dev-stop` 停掉 Docker 容器。

**首次一次性初始化清单（仅空库首次配置，后续不用重复）**：

1. **创建管理员邀请码并注册账号**（在 `weknora2.0/` 目录执行）：

   ```bash
   # 先查看用户表与邀请码表
   docker exec -i WeKnora-postgres-dev psql -U postgres -d WeKnora \
     -c "select username, email, is_system_admin, is_active from users;"
   docker exec -i WeKnora-postgres-dev psql -U postgres -d WeKnora \
     -c "select code from admin_invitations;"

   # 生成 48 位十六进制邀请码并写入数据库（成功应输出 INSERT 0 1）
   CODE=$(openssl rand -hex 24)
   echo "$CODE"
   docker exec -i WeKnora-postgres-dev psql -U postgres -d WeKnora \
     -c "insert into admin_invitations (id, code, updated_by) values (1, '$CODE', 'local-bootstrap');"

   # 确认入库
   docker exec -i WeKnora-postgres-dev psql -U postgres -d WeKnora \
     -c "select id, code from admin_invitations;"
   ```

   打开 `http://localhost:5173/adminlogin`，切到「注册」页签：用户名至少 2 个字符（如 `root`）、合法邮箱（如 `root@weknora.local`）、密码 8–32 位至少含字母和数字，管理员邀请码粘贴 `$CODE`。

2. **SSRF 防护白名单**：在「全部设置 → 系统设置 → 网络安全 → SSRF 防护白名单」提前添加 `tokenhub.zhuanspirit.com` 和 `algoagent.zhuaninc.com`。

3. **模型配置（密钥已脱敏，严禁写入仓库或规则文件）**：
   - **LLM（语言模型）**：模型名 `deepseek-v4-flash`（响应较快），显示名 `deepseek-v4-flash（tokenhub）`，Base URL `https://tokenhub.zhuanspirit.com/codex/v1`；API Key 请查阅飞书原文档 4.4 节。
   - **Embedding（向量模型）**：模型名 `bge-m3`，地址 `http://algoagent.zhuaninc.com/algo/embeddings`（若配置项要求填 Base URL，填 `http://algoagent.zhuaninc.com/algo`，**不要额外加 `/v1`**）；Key 请查阅飞书原文档 4.5 节。
   - **Rerank（重排模型）**：模型名 `bge-reranker-base`，地址 `http://algoagent.zhuaninc.com/algo/rerank`；Key 请查阅飞书原文档 4.5 节。

4. **创建飞书企业自建应用并开通权限**：
   - 打开 `https://open.feishu.cn/app`（用公司飞书账号登录，右上角确保选中**公司企业**）→「创建企业自建应用」（如 `weknora-local-test`）。
   - 在「凭证与基础信息」复制 **App ID**（`cli_` 开头）和 **App Secret**。
   - 在「权限管理 → 开通权限」选择 **「用户身份（User）」**，开通以下 10 项权限：
     - `offline_access`
     - `wiki:node:read`
     - `wiki:node:retrieve`
     - `docs:permission.member:auth`
     - `docs:document:export`
     - `docs:document:content:read`
     - `docx:document:readonly`
     - `docs:document.media:download`
     - `board:whiteboard:node:read`
     - `drive:file:download`

### 步骤 5：Act（经用户实测确认后，统一写 CHANGELOG & 本地 `git commit`）

> **前置红线（严禁跳过）**：出完 PRD 或改完代码并完成自测后，**不允许主动 commit，也不要提前写 `CHANGELOG.md`**。先向用户汇报改动、验证结论并询问是否需要提交；待用户实测验收确认没问题并明确同意后，再按以下步骤统一执行。

1. **更新唯一批次记录入口**：
   - 在 `weknora2.0/docs/agentic-git/CHANGELOG.md` **顶部**新增一条记录，沿用递增批次号（格式如 `## 0194 第194批－标题（类别，YYYY-MM-DD）`）。
   - 每条写明 `- **Plan**`、`- **Do**`、`- **Check**`、`- **Act**`；详略与任务复杂度相称，足以恢复上下文；发布、数据迁移或回滚安排仅在相关时说明。
   - 不在 `AGENTS.md` 或 `GEMINI.md` 中维护重复批次索引。

2. **显式暂存并核对 staged diff（禁止 `git add .` / `git add -A`）**：

   ```bash
   git status --short
   git add 文件A 文件B 文件C
   git diff --staged --stat
   git diff --staged
   ```

   确认无调试代码、密钥、本机私有数据或无关改动。

3. **按中文规范创建本地 Commit**：
   - **仅在用户实测通过并明确同意提交后执行**；提交前必须复核累计完整 diff 和相关验证结果，确认无遗漏或无关改动后再执行 commit。
   - **标题**：必须采用 `类别：内容`（如 `功能：`、`修复：`、`运维：`、`文档：`、`测试：`）。
   - **正文**：简述原因、主要改动、验证结论和关联批次号（不复制整段 `CHANGELOG.md`）。
   - 示例：
     ```bash
     git commit -m "修复：修正知识库页面提示文案" -m "调整知识库空状态提示并补充接口说明。验证：go test ./internal/handler/... 通过，前端测试通过。关联第0194批，仅本地提交，尚未发布。"
     ```
   - 若提交身份未配置或钩子阻止提交，如实说明阻碍和已完成状态，**不伪造作者、不修改全局 Git 配置**。

### 步骤 6：推送分支、提 PR 与合入 `main`

1. **推送前同步并核对完整差异**：

   ```bash
   git fetch origin
   git log --oneline origin/main..HEAD
   git diff --stat origin/main...HEAD
   ```

   若期间 `origin/main` 有新提交：先 `git merge origin/main` 解决冲突（最常见是 `CHANGELOG.md` 顶部批次号冲突——**双方记录都要保留，把自己的批次号往后顺延**），解冲突后**必须重跑相关单测和类型检查**。

2. **经用户确认后再推送**：
   - 准备推送 GitHub 前，先向用户汇报本批改动、验证结果和 PR 建议。
   - 用户确认后再推送任务分支（**不要直接推 `main`，也不强推**）：
     ```bash
     git push -u origin agy/<任务名>
     ```

3. **创建 Pull Request（PR）并过 CI 门禁**：
   - 在 GitHub 点击 `New pull request`：左侧 base 目标分支选 `main`，右侧 compare 选 `agy/<任务名>`，确认出现 `✓ Able to merge`。
   - 填写标题、正文和评审人后创建 PR。
   - 等待 GitHub Actions CI 全部变绿（Go 单测、Go Lint、前端测试、TS 类型检查、构建等必需检查）；若失败，在本地任务分支修复后 `commit` + `push`，PR 会自动重跑。
   - CI 全绿后，@导师或另一位同事 Review，评审通过并满足必需检查后合入 `main`。

---

## 四、测试环境与生产发布规范

### 1）专属测试环境（`192.168.24.143`，已下线）

- `192.168.24.143` 测试环境**已下线，不再使用**；后续发布统一直接走下方正式服（`192.168.95.82`）发布流程，**严禁跳过 PR / 未经用户确认直接发正式服**。

### 2）生产服上线与收尾（`192.168.95.82`，域名 `https://xkhub.zhuanspirit.com`）

严格遵循 `weknora2.0/docs/deployment/侠客汇生产源码与发布核验.md`：**必须从同一 Git 提交构建，核对本地提交、GitHub `main` 和线上实际产物后才算发布完成；严禁拿未合并的开发分支上线。**

1. **拉回合并后的最新 `main`**：

   ```bash
   cd /Users/chenlv/Project/zhuanzhuan/weknora2.0
   git checkout main
   git pull --ff-only
   ```

2. **准备上线包（注意 Mac 与 Linux 架构差异）**：
   - 只打本次改到的服务（通常是后端 `app`、前端 `frontend`，改了 Zloop 才加 `zloop-adapter`）。
   - **前端**：纯静态网页文件，本机打包即可。
   - **后端**：Mac 为 Apple Silicon，生产机为 Linux（`x86_64`），**必须使用 Docker 按 `linux/amd64` 打包，严禁直接上传 Mac 本地 `make build` 的二进制**。

3. **连接 `192.168.95.82`，先备份、再换容器**：
   - 登录与连接方式见飞书《交接》文档第九部分及 `weknora2.0/docs/deployment/服务器SSH共享连接说明.md`。
   - 通过公司堡垒机 `rig.zhuanos.com` 登录 `work@192.168.95.82`，参考仓库 `weknora2.0/scripts/deploy/official-release.py` 执行发布，核心保证三件事：
     1. **先备份**：备份数据库和旧配置，留好回退材料。
     2. **只换改过的容器**：仅重启 `app` / `frontend` 等变动服务，**不碰**数据库和 Redis。
     3. **自动体检**：检查容器健康与接口正常；体检不通过自动切回旧版。

4. **线上验收与一键回滚**：
   - 打开 `https://xkhub.zhuanspirit.com`，用自己账号点测新功能并确认老功能正常，再将上线结果补记到 `docs/agentic-git/CHANGELOG.md`。
   - 若发现严重 Bug，在服务器本次发布目录执行以下命令切回上一版（不丢上线期间新数据）：

     ```bash
     python3 official-release.py --restore
     ```

5. **本地收尾清理**：

   ```bash
   cd /Users/chenlv/Project/zhuanzhuan/weknora2.0
   git checkout main
   git pull --ff-only
   git branch -d agy/<任务名>
   ```

   不用本地服务时，关闭前后端终端并运行 `make dev-stop`。
