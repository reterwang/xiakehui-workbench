# 本地 WeKnora MCP 连接

验证日期：2026-11-05。使用 Streamable HTTP + Bearer 认证。

## 连接配置

端点：`http://localhost/mcp/8fb0e751-7f47-4705-86da-828f854c9e3e`。

服务标识：`weknora`，服务版本：`1.0.0`。

- 真实连接配置（含明文令牌）：`.standard-runtime/mcp-local/connection.json`，已确认被 Git 忽略，不提交凭证。
- 可入库模板：`scripts/mcp/connection.example.json`。
- 调用入口：`scripts/mcp/weknora-local.ps1`，默认读取本工作区配置，不覆盖已有公司线上 MCP 或 Codex 全局配置。可通过 `-ConfigFile` 指定其他本地配置。
- 客户端无需单独安装依赖，使用 Windows PowerShell。脚本处理初始化、会话头、协议版本、initialized 通知、JSON/SSE 返回及工具错误；不输出令牌。

## 调用

在仓库根目录执行：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/mcp/weknora-local.ps1 -Action tools
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/mcp/weknora-local.ps1 -Action call -Tool list_knowledge_bases
```

带参调用先写 UTF-8 JSON，例如 `{"query":"报价","limit":5}`，再传 `-ArgumentsFile <文件路径>`；先以 `-Action tools` 的实时 inputSchema 为准。未知/写入工具还需要显式 `-AllowMutation`，该开关不能代替业务授权。超时不自动重试写入。

## 本次验证结果

- initialize 成功，完成 notifications/initialized。
- tools/list 成功，当前 9 个工具：`ask`、`grep_chunks`、`list_documents`、`list_knowledge_bases`、`read_document`、`search_knowledge`、`wiki_index`、`wiki_read_page`、`wiki_search`。
- tools/call 调用 `list_knowledge_bases` 成功，无业务错误，返回 4 个可见知识库，工具调用耗时约 0.02 秒。
- 工具清单与原始验证结果仅保存在本地 `.standard-runtime/mcp-local/tools.json`、`read-check.json`，不提交知识库私有数据。
- 未执行问答、知识写入或审核操作。后续查询指定知识库时沿用本连接，再按用户选择查询。

`localhost` 指客户端运行的机器；容器内或远程客户端须使用实际可访问地址。令牌失效时更新本地 connection.json；不要把真实令牌复制进模板或提交。
