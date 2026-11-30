# 数据库验证记录

使用当前 `backend/` 代码，在 Windows x64、Go 1.26.10 上运行真实数据库实例。没有使用 mock、Docker 或已有用户数据库；数据库工具和原始测试日志保存在工作区外的 `D:/project/yuanyu-db-tools/`。

| 引擎 | 实际版本 | 连接 | 结果 |
| --- | --- | --- | --- |
| SQLite | 3.41.2，glebarez/sqlite 的 pure-Go 引擎 | 每个测试独立临时数据库 | 5 个顶层测试通过，包耗时 1.366s |
| PostgreSQL | 17.6，Windows x64，msvc-19.44.35213 | `127.0.0.1:15432/studio_test` | 5 个顶层测试通过，包耗时 1.496s |
| MySQL | Community Server 8.4.7，Windows x64 | `127.0.0.1:13306/studio_test` | 5 个顶层测试通过，包耗时 1.893s |

版本分别通过 `SELECT sqlite_version()`、`SELECT version()`、`SELECT VERSION()` 实际查询。PostgreSQL 与 MySQL 从官方二进制压缩包启动，未安装系统服务或修改系统 PATH：

- PostgreSQL：`https://get.enterprisedb.com/postgresql/postgresql-17.6-1-windows-x64-binaries.zip`
- MySQL：`https://dev.mysql.com/get/Downloads/MySQL-8.4/mysql-8.4.7-winx64.zip`，重定向到官方 CDN 归档。

在 `backend/` 目录运行的 PowerShell 命令：

```powershell
# SQLite：不设置 DATABASE_TEST_DRIVER / DATABASE_TEST_DSN
go test -count=1 -v ./...

$env:DATABASE_TEST_DRIVER='postgres'
$env:DATABASE_TEST_DSN='host=127.0.0.1 port=15432 user=studio dbname=studio_test sslmode=disable'
go test -count=1 -v ./...

$env:DATABASE_TEST_DRIVER='mysql'
$env:DATABASE_TEST_DSN='root@tcp(127.0.0.1:13306)/studio_test?charset=utf8mb4&parseTime=True&loc=UTC'
go test -count=1 -v ./...
```

测试服务器仅监听回环地址，临时实例使用本地测试认证，不能沿用该认证配置部署生产。每个非 SQLite 测试使用独立随机表前缀并清理测试表。

通过的顶层测试为 `TestAuthenticationSecurity`、`TestCloudOwnershipQuotaAndRevision`、`TestRelayFixedOriginAndNoOpenProxy`、`TestRelayBillingBoundariesAndExactPassthrough` 和 `TestRegistrationVerificationBindsChosenPassword`。它们覆盖邮箱验证、恢复令牌过期与重放、会话失效、CSRF、账号隔离、项目数与容量限制、版本冲突、删除释放额度、固定上游限制、计费乘数字段验证、显式零值保留，以及未验证账号的密码绑定回归。

云端测试在有代表性项目及容量数据时关闭连接，重新运行迁移，再验证项目记录仍保留。各引擎都覆盖新建数据库和重复迁移。该后端为新增模块，没有此前发布的后端数据库版本，因此未执行历史已发布版本升级；这也不是 MySQL 5.7.8 或 PostgreSQL 9.6 的最低版本验证。未涉及单独日志数据库。

原始日志为 `sqlite-tests.log`、`postgres-tests.log`、`mysql-tests.log`。测试后使用 `mysqladmin shutdown` 和 `pg_ctl -m fast -w stop` 关闭本次启动的实例，已确认对应进程消失、13306 和 15432 无监听；未操作其他数据库服务。数据库矩阵通过不等于容器部署、SMTP、HTTPS 或真实上游生成已验证，这些验证需要部署环境与有效凭据。

## 配置错误记录变更验证

新增 `configuration_errors` 表，仅保存 ID、固定错误码、HTTP 状态和时间，不保存 Key、客户端自由文本或上游正文。重新启动上述同版本真实实例，按上述命令运行当前代码：SQLite 6 个顶层测试通过（1.421s）、PostgreSQL 6 个通过（2.175s）、MySQL 6 个通过（2.270s）。新增用例验证白名单错误码、拒绝任意文本、敏感字段不入库及带已有错误数据重复迁移后保留记录。Go build/vet 通过；临时 MySQL 和 PostgreSQL 已正常停止。

## 源语账号绑定回归

当前配置错误记录增加 `user_id` 和索引，账号映射使用现有用户表的保留身份键，不修改原表结构。使用真实 SQLite 3.41.2、PostgreSQL 17.6 和 MySQL Community Server 8.4.7，认证上游使用固定协议的传输替身，不调用真实账号。

| 引擎 | 实际命令（backend 目录） | 结果 |
| --- | --- | --- |
| SQLite 3.41.2 | 不设置数据库测试变量，`go test -count=1 ./...` | 5 个顶层用例通过，1.082s |
| PostgreSQL 17.6 | `DATABASE_TEST_DRIVER=postgres`、`DATABASE_TEST_DSN=host=127.0.0.1 port=15432 user=studio dbname=studio_test sslmode=disable`，执行相同测试命令 | 5 个顶层用例通过，1.491s |
| MySQL 8.4.7 | `DATABASE_TEST_DRIVER=mysql`、`DATABASE_TEST_DSN=root@tcp(127.0.0.1:13306)/studio_test?charset=utf8mb4&parseTime=True&loc=UTC`，执行相同测试命令 | 5 个顶层用例通过，1.840s |

每种引擎覆盖新建表、已有项目和配额保留、模拟前轮没有用户字段的错误记录表升级，以及再次启动迁移后保留旧记录与新绑定记录。未涉及单独日志数据库，未依赖最低版本特有行为，未测试 MySQL 5.7.8／PostgreSQL 9.6。

认证验证参照 OWASP Authentication、Session Management、OAuth2 Cheat Sheet 与 ASVS 5.0.0 的 `6.3.1`（抵抗自动化尝试）、`7.2.1–7.2.4`（会话基本安全）、`7.3.1`／`7.3.2`（空闲与绝对有效期）、`7.4.1`（退出和过期后失效），需求 ID 已对照 ASVS 5.0.0 原文，另核对 `6.3.4`（多登录路径强度一致）和 `6.5.1`（验证码单次使用）；不构成全面合规声明。当前桥接走原站密码登录与 2FA，不使用 OAuth 授权流程。真实源语账号、浏览器双账号隔离、生产 TLS 和原站刷新／退出仍未验收。

安全参考：[Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html)、[Session Management Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)、[ASVS 5.0.0 V6](https://github.com/OWASP/ASVS/blob/v5.0.0/5.0/en/0x15-V6-Authentication.md)、[ASVS 5.0.0 V7](https://github.com/OWASP/ASVS/blob/v5.0.0/5.0/en/0x16-V7-Session-Management.md)。本轮临时 MySQL 和 PostgreSQL 已正常停止，13306、15432 无监听，前后端保留运行。

## 本站账号与管理员管理验证

新增 User.Admin、User.Disabled，认证回归合并在现有测试文件。上述同版本真实实例再次执行：

| 引擎 | backend 目录命令 | 结果 |
| --- | --- | --- |
| SQLite 3.41.2 | 不设置数据库测试变量，`go test -count=1 -v ./...` | 5 个顶层测试通过，1.437s |
| PostgreSQL 17.6 | `DATABASE_TEST_DRIVER=postgres`，`DATABASE_TEST_DSN=host=127.0.0.1 port=15432 user=studio dbname=studio_test sslmode=disable`；`go test -count=1 ./...` | 5 个通过，1.624s |
| MySQL 8.4.7 | `DATABASE_TEST_DRIVER=mysql`，`DATABASE_TEST_DSN=root@tcp(127.0.0.1:13306)/studio_test?charset=utf8mb4&parseTime=True&loc=UTC`；`go test -count=1 ./...` | 5 个通过，2.342s |

PowerShell 环境变量赋值方式沿用上文。覆盖注册不能自行设置管理员、未验证拒绝登录、验证与恢复单次使用、非管理员拒绝、授予权限撤销旧会话、管理员密码错误拒绝、自我管理拒绝、禁用后新旧会话拒绝、启用不恢复旧会话、撤销会话及源语映射账号禁用。模型代理回归验证上游 401 安全映射专用错误。各引擎模拟缺少 Admin／Disabled 的上一轮表结构后重复迁移两次并保留项目和错误记录；无已发布后端历史库可供升级，最低数据库版本仍未验证。

认证控制继续参照上述 OWASP 指南及 ASVS 5.0.0 的 6.3.1、6.3.4、6.5.1、7.2.1–7.2.4、7.3.1–7.3.2、7.4.1；测试结果不代表完整合规。真实邮件、管理页面、生产代理链仍待验收。

## Yuanyu 身份强绑定验证

新增 `yuanyu_accounts` 表，通过唯一索引保证一个源语身份只能绑定一个本站账号，反向也限制每个本站账号只能绑定一个源语身份。本站密码重新认证、源语密码验证、会话撤销与轮换、同一用户 ID 的源语后续登录以及重复身份拒绝加入现有认证集成测试。绑定仅关联身份，不移动旧源语用户的数据。

使用 SQLite 3.41.2、PostgreSQL 17.6、MySQL Community 8.4.7 各运行 `go test -count=1 ./...`，均通过（分别约 1.848s、2.553s、3.171s）。PostgreSQL 连接 `127.0.0.1:15432/studio_test`，MySQL 连接 `127.0.0.1:13306/studio_test`，均为本次临时本机实例。测试验证新表迁移、唯一绑定与账号流程；未覆盖数据库最低支持版本。

## 首次初始化、用户名管理员与密码规则

数据库增加 SystemSetup 一次性初始化状态和 nullable、唯一索引的 LoginName。首次初始化在事务内锁定状态、确保没有管理员、创建用户名式已验证管理员和登录会话后关闭入口。数据库存在普通用户但尚无管理员时仍允许初始化，不覆盖现有用户；已有管理员时入口保持关闭。密码要求 8–128 字符且包含字母、数字和符号，服务端注册、密码重置、初始化共用验证规则；测试覆盖 8 字符恰好通过、缺符号拒绝、短于 8 拒绝。用户名登录大小写归一化。

密码长度 8 符合 ASVS 5.0.0 6.2.1 最低要求。字符组成强制要求与 ASVS 5.0.0 6.2.5 不一致；按用户明确要求保留，不能据此声称符合该项。完整组合、过期、重放和认证审计要求仍以此前记录为准。

LoginName、8 位密码和字符类型策略更改后，在真实 SQLite 3.41.2、PostgreSQL 17.6、MySQL Community 8.4.7 分别运行 backend 目录的 go test -count=1 ./...，均通过，耗时约 2.103s、2.769s、3.561s。PostgreSQL 与 MySQL 使用本机回环临时实例，测试后关闭。没有覆盖最低支持版本。

## API Key 服务端加密存储

新增每用户唯一的 EncryptedAPIKeys 记录。渠道配置整体以 AES-256-GCM 加密，随机 nonce 与认证标签一并保存为带版本前缀的 Base64 字符串；用户 ID 作为附加认证数据，密文不能移到另一账号下解密。主密钥由必需的 API_KEY_ENCRYPTION_KEY 环境变量提供，使用 Base64 编码的随机 32 字节值。其丢失会使密文不可恢复，轮换需先实现受控的重新加密流程。明文 Key 仅在已认证的读写请求和当前浏览器工作内存中出现，不写日志。

现有浏览器会话中的账号作用域 Key 在新版首次登录时迁入服务端加密记录；后续登录从服务端读取。加密存储 API 集成测试验证数据库内无明文、同账号可读、其他账号不可读、跨账号搬移密文解密失败，以及缺少加密密钥时拒绝写入。当前代码在 SQLite 3.41.2、PostgreSQL 17.6 和 MySQL Community 8.4.7 的真实实例运行 backend 目录 `go test -count=1 ./...` 均通过，耗时约 2.014s、2.849s 和 3.832s。PostgreSQL 与 MySQL 使用本机回环临时实例，测试后关闭。未覆盖最低支持数据库版本。
