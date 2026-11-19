# zloop 接入方向更正

原卡点清单针对 zloop 调用侠客汇的 MCP 接口，已撤回，不再作为本次接入的实施或验收依据。历史排查见[第 0131 批变更记录](../agentic-git/CHANGELOG.md)。

当前方向是 **侠客汇智能体 → MCP 网关 → AgentSDK 与 zloop CLI → zloop 和业务系统**。管理员共享网关配置，业务调用使用员工本人的授权。设计以飞书[《侠客汇接入 zloop：MCP 网关方案》](https://zhuanspirit.feishu.cn/wiki/Hi4Uwj57qiQI8ik3gMrcGNRen2f)为准。

本次撤回不改变侠客汇现有对外 MCP Server、端点或生产网关配置。
