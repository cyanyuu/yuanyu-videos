# Studio Go 后端目录重构

- 目标与验收：Studio 的账号、项目归档、临时媒体和模型转发可按包定位，保留原启动命令、路由、表结构和数据目录。
- 已完成：业务分到 `internal/account`、`internal/projects`、`internal/media`、`internal/relay`，`internal/studio` 保留启动、装配、公共中间件、路由和集成测试。
- 验证：`git diff --check` 和 `go test ./internal/studio -run '^Test(AuthenticationSecurity|CloudOwnershipQuotaAndRevision|RelayFixedOriginAndNoOpenProxy|ConfigurationErrorsExcludeCredentials)$' -count=1` 通过。
- 未完成项与下一步：未执行真实对象存储或上游模型的端到端联调。本次回归使用本地测试数据库和模拟上游。
- 已排除：拆包无需调整启动脚本或 Dockerfile。现有定向用例未发现账号、云归档及转发回归。
- 涉及路径：`backend/main.go`、`backend/internal/{config,database,account,projects,media,relay,studio,httpx,common}/`、`backend/THIRD_PARTY_NOTICES.txt`。
- 基线提交：`0438b16`。
