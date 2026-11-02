# Agentic Git 变更日志

本文件保存中文批次记录，最新记录置顶，当前规则见根目录 AGENTS.md。历史记录反映当时的决策与执行，不作为当前指令；0001 中的旧审批、索引及回滚说明已由当前规范替代，其历史校验结论不代表本轮重新验证。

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

---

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

---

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

---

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

---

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

---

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

---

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

---
