# 文档、图片、附件关联与 MCP 文档输出

日期：2026-12-02，第0195批。目标是让检索命中的图片和附件回到可追溯的主文档，原图可读性不依赖 OCR 成功。PDF、Word、Excel 等附件正文允许检索，输出注明具体附件与命中片段。

## 输入与归属

已清洗的目录采用一目录一主文档，资源置于该目录的“图片和附件”子树。上传确认页勾选“按已清洗目录建立文档归属”，展示识别的资料单元、资源和存在歧义的目录数量。未勾选时只使用精确正文引用；多主文档不会按目录自动归并。未清洗的来源优先使用连接器提供的双向身份及当前附件清单、文档内嵌关系、精确相对路径引用。名称相似和目录相邻不能自动确认归属；知识库的“文档关联”入口可预览候选、搜索未关联文件并由有写权限的用户确认。

飞书个人导出新增裸 token 和 HTML img src 适配；仅修改完整图片目标，不替换普通正文或代码示例。图片单独下载入库时保留来源身份，同字节跨父文档不再被内容去重吞掉；目录导入同批不同路径同样保留不同文档身份。底层资源可继续按内容复用。导入页保留上传批次标识，以免把本次相对路径误匹配到其他批次。

现有父文档 attachment_ids 与子项 parent_doc_id、datasource_id、external_id 一致时可构建来源关系。当前清单之外的历史子项不自动补成现行附图。已声明但缺失的附件报告 source_attachment_missing；正文资源引用缺失或多义分别报告 reference_unresolved、reference_ambiguous。原始文件无法读取时保留之前关系，不把网络或权限失败当作资源删除。

## 存储与生命周期

新增 PostgreSQL158／SQLite75 的 document_assets 表，记录主文档、资源、可选附件知识、图片／附件类型、关系依据、原引用及双方来源指纹；同一资源可属于多篇文档。文件仍由既有 resources、resource_bindings 及具体存储后端管理，不复制出第二套文件系统。document_asset 关系作为独立绑定，解除关联只解除该绑定，不删除原文件或其他文档的所有权。

来源文档或附件替换、删除、版本变化后，旧指纹关系不参与返回与检索。正常同步、文档解析和手工内容处理后按确定证据更新关系；同批目录最后一个文件完成也会触发批次核对，覆盖主文档先于图片完成的情况。图片模型和附件解析是可重试增强步骤，原图资源关联先建立。模型403或无OCR不会阻止MCP枚举已有原图。

预览与应用接口沿用知识库 owner／管理员及写权限守卫，限定同一知识库、每页最多50篇；默认20篇。预览令牌包含关系与版本证据；应用前重新计算，并在事务中锁定主文档、复核文件所有权与附件版本。预览过期返回409，要求重新预览。人工关系会保留，循环归属被拒绝。单库扫描上限为20000条，超限明确报错，不静默截断。

接口：

- `POST /api/v1/knowledge-bases/:id/knowledge/assets/preview`
- `POST /api/v1/knowledge-bases/:id/knowledge/assets/apply`

请求可指定 document_ids、cursor、limit、upload_batch_id、clean_structure、assignments、asset_keyword。应用另需前次预览的 token。响应列出 links、issues、unassigned、names、next_cursor；未关联文件候选每次最多100项，可按名称搜索。缺文件、身份冲突或未确认关系留在待处理清单，不猜测、不删除。

## MCP 输出及兼容

端点增加 document_result_format。旧端点迁移默认 legacy，既有输出保持兼容；管理界面可选择“按文档返回图片和附件”，值为 document-assets.v1。单次调用也可通过 output_format 显式选择 legacy 或 document-assets.v1，非法值拒绝。本次先在测试服“智能客服Ai”端点启用，其他端点不批量切换。

文档格式下，search_knowledge／grep_chunks 在召回与截断前限定主文档及其当前有效附件知识，未关联图片和历史来源子项不进入候选。read_document、ask 最终输出按主文档归并并保留 evidence，包含附件或图片OCR命中的知识身份、片段及可用定位。命中附件时主文档 content 提供有限正文上下文，附件原文保留在 evidence，不将附件内容冒充主文档原文。扫描PDF仍是文档，不会因OCR类型而排除。

ask 的底层检索范围由服务端构建并通过请求上下文约束，不影响普通网页或IM问答。Wiki使用工具构造的结构化来源知识身份补充 image 和 attachments，避免从可编辑正文猜授权；无可靠来源时不补图。新关联不会重新生成历史Wiki内容。

返回协议保持MCP外层，在 structuredContent 与text JSON内提供 schema_version、documents。每篇文档包含 knowledge_id、knowledge_base_id、title、content、evidence、image、attachments。image、attachments始终为数组，默认返回URL和状态，不默认附加Base64。每篇最多20项资源，通过asset_offset、next_asset_offset分页；正文仍沿用read_document原分页。原图不可用时状态为unavailable，正文继续返回。URL生成继续校验端点范围、共享权限、资源空间和实际文件绑定，不返回磁盘路径、凭据或裸私有存储作为下载链接。

## 存量补齐及操作边界

服务端支持 `WeKnora document-assets` 运维子命令，使用应用已有数据库和存储环境，不启动队列、同步或模型。先预览，再根据文件内原请求与令牌复核应用；报告以0600新文件写入，拒绝覆盖。正常工作优先使用界面，子命令仅供已有服务器操作权限的维护人员分批补齐。

```bash
./WeKnora document-assets --tenant-id 10006 --kb-id <知识库ID> --limit 20 --out /受限目录/preview-01.json
./WeKnora document-assets --apply /受限目录/preview-01.json --out /受限目录/applied-01.json
```

按返回 next_cursor 继续预览。定向某篇可使用 document-ids；不默认开启clean-structure。没有可靠证据的项目只报告，不自动生效。补齐前备份数据库、受影响关系和配置；保留现有知识ID、正文、文件、历史消息及个人授权。删除历史资源、重新同步取源、付费图片模型重跑、其他连接器适配和生产发布均不包含在自动补齐中。

代码与迁移通过PR交付，测试服从同一功能提交构建。部署后先读取真实预览报告，核对候选均来自当前清单／精确引用／既有绑定，再应用确认的确定项。恢复应用优先切换旧镜像，新增关系表和配置字段保留；需要撤销关系变更时在核对无后续修改后按备份定向处理，不自动覆盖在线数据库。实际PR、构建、迁移、补齐数量及验收证据写入发布记录。
