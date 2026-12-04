# 源语 Studio 部署与使用

正式目标域名为 `https://yuanyuvideos.cyanyuu.com`。本轮按要求先完成本地验收，未操作线上服务器。环境变量示例已预填该域名。

源语 Studio 基于 [basketikun/infinite-canvas](https://github.com/basketikun/infinite-canvas) 的 Web 工作台开发，保留原项目及 MIT 许可证署名。生成服务固定使用 `https://yuanyuapi.cyanyuu.com`；源语 API 是独立的 new-api 服务，不要用画布部署覆盖它。

## 功能与数据位置

前端沿用 React、TypeScript、Vite 和无限画布；后端使用 Go、Gin、GORM；部署默认使用 PostgreSQL 17。第一阶段云端文件保存在服务器持久化卷内，不需要购买对象存储，也不包含积分、充值或平台代扣。

| 数据 | 保存位置 | 上传时机 |
| --- | --- | --- |
| 本地项目、素材与草稿 | 当前浏览器按账号隔离的 IndexedDB | 默认不上传 |
| 源语账号映射、画布会话、项目元数据与容量记录 | PostgreSQL | 账号操作或云端保存时 |
| 云端项目及其素材 | API 容器 `/data/archives` 持久化卷 | 用户首次明确开启同步，随后保存已启用同步的项目 |
| API Key | 主数据库以 AES-256-GCM 加密保存，按本站用户隔离 | 登录后发给当前设备；调用时经 HTTPS 交给 Go 后端转发 |

本地项目数量没有产品上限，但浏览器和设备空间仍有限。清理站点数据、换浏览器或换设备可能失去本地项目，请使用画布导出将 ZIP 作品包保存到电脑；导出的普通作品包不包含渠道凭据。登录不会把浏览器中的所有项目自动上传。

关闭项目同步只停止后续上传，已有云端副本仍占容量；删除云端副本才释放云端容量，本地副本保留。云端同步不是多人实时协作，多设备编辑发生版本冲突时暂停上传，先下载云端副本核对，避免静默覆盖。

生成请求即使未开启同步，也会经过后端和上游 API。仅转发不会长期保存生成素材，但会产生服务器带宽和上游调用费用。临时素材公网托管不在本版范围；必须使用公网参考素材链接的模型，需要单独验证支持方式。

## 存储额度

| 配置 | 默认值 | 超出后的行为 |
| --- | --- | --- |
| 每用户云端项目 | 5 个 | 不能新建云端项目，可更新限额内的已有项目或删除旧项目 |
| 每用户云端空间 | 50 MiB | 暂停新增云端内容，保留本地草稿和已有云端下载 |
| 全站云端空间 | 30 GiB | 暂停超额上传，不自动删除用户作品 |
| 单张图片 | 20 MiB | 云端上传被拒绝，本地内容保留 |
| 单个视频 | 50 MiB | 云端上传被拒绝，较大视频可本地保存 |
| 磁盘剩余保护 | 20 GiB | 暂停上传，为数据库、系统和维护保留余量 |

额度由后端执行，修改浏览器请求不能绕过。项目采用完整 ZIP 作品包保存，计入 `max(ZIP 实际字节数, 解压后总字节数)`，包含元数据，避免压缩造成容量口径失真。多个项目引用同一素材时，当前各项目作品包各计一份；本版不提供跨项目去重和增量素材上传。更新时替换旧包并按差额调整额度，删除后释放额度；同步重传还会消耗带宽。

50 MB/30 GB 在界面上可作为易读标签，实际环境变量按二进制 MiB/GiB 计算。剩余约 100 GB 的服务器不要把 100 GB 全部分给素材。30 GiB 是应用额度，不是文件系统硬配额；数据库、暂存上传、Docker 镜像、日志和备份仍占额外空间，必须同时监控系统磁盘。

## Linux 服务器部署

需要 Docker Engine 与 Docker Compose v2.20.0 或更新版本（根入口使用 Compose include）。为画布准备独立子域名，例如 `studio.example.com`，DNS 指向服务器。保留现有 `yuanyuapi.cyanyuu.com` 服务。以下命令在仓库根目录运行。

```sh
cp deploy/studio.env.example deploy/studio.env
chmod 600 deploy/studio.env
openssl rand -hex 32
openssl rand -base64 32
```

把两个生成值分别填到 `POSTGRES_PASSWORD` 和 `API_KEY_ENCRYPTION_KEY`，并编辑其余配置：

```dotenv
STUDIO_DOMAIN=yuanyuvideos.cyanyuu.com
APP_ORIGIN=https://yuanyuvideos.cyanyuu.com
POSTGRES_PASSWORD=填入随机十六进制值
SMTP_HOST=smtp.example.com
SMTP_PORT=587
SMTP_USER=studio@example.com
SMTP_PASSWORD=邮箱服务提供的SMTP凭据
SMTP_FROM=studio@example.com
API_KEY_ENCRYPTION_KEY=从 openssl rand -base64 32 生成并妥善备份的值
TEMPORARY_MEDIA_SERVICE_KEY=跨环境临时素材上传服务密钥（测试与线上后端使用同一值）
```

`APP_ORIGIN` 必须是浏览器实际访问的 HTTPS 源，不能有尾部斜杠、路径或查询参数。`STUDIO_DOMAIN` 只填域名。SMTP 使用 STARTTLS，默认 587；当前不支持隐式 TLS 的 465 端口。发件地址必须获得邮件服务商授权，并按其说明配置 SPF/DKIM。SMTP 用于本站注册邮箱验证与密码恢复，按用户安排稍后通过服务器环境变量配置。未配置时这些操作返回邮件服务不可用，不跳过邮箱验证；源语账号登录不依赖本站 SMTP。`API_KEY_ENCRYPTION_KEY` 必须为 `openssl rand -base64 32` 生成的 32 字节密钥，并在重启和迁移后保持稳定；丢失会导致已保存 Key 无法恢复，切勿提交 Git 或写入前端。

测试环境需要把参考素材上传到线上本站时，在测试和线上 API 的 `studio.env` 中设置同一个 `TEMPORARY_MEDIA_SERVICE_KEY`，然后分别重启 API。测试环境管理员在「系统设置 → 参考素材托管」选择「远程本站 API」，填写线上 API 地址 `https://yuanyuvideos.cyanyuu.com`；线上管理员保持「本站服务器」模式并填写线上自己的公网 HTTPS 地址。远程上传使用服务间密钥，模型读取线上返回的公开 URL；任务进入终态时测试 API 请求线上删除，线上到期清理作为兜底。若线上未配置该密钥，线上本地模式仍可使用，但测试环境不能选择远程模式。

使用自带 Caddy 自动申请 HTTPS 证书，需要开放 TCP 80、443；UDP 443 为可选 HTTP/3：

```sh
docker compose --env-file deploy/studio.env config --quiet
docker compose --env-file deploy/studio.env --profile https up -d --build
docker compose --env-file deploy/studio.env ps
curl --fail https://yuanyuvideos.cyanyuu.com/api/health
```

根目录 `docker-compose.yml` 引用 `deploy/compose.yml`，通过 `--env-file deploy/studio.env` 传入服务器配置；不再拉取原项目的预构建镜像。下文显式指定 `--env-file deploy/studio.env -f deploy/compose.yml` 的维护命令使用同一组服务与持久化卷，可以继续使用。根目录旧 `Dockerfile` 和 `docker-compose.local.yml` 仅保留原静态前端打包入口，不用于 Studio 完整部署。

更新服务器代码后，重新执行 `docker compose --env-file deploy/studio.env --profile https up -d --build`；使用现有反向代理时省略 profile。重建容器保留数据卷。部署前先完成下文的备份，并保留原版本代码与对应配置以便回滚。

首次构建会下载 Go 模块与前端依赖，镜像构建使用 pnpm 锁文件。`/api/health` 返回 `{"status":"ok"}` 表示 API 进程可响应。首次启动会显示一次性管理员初始化页；先限制站点访问，仅由部署者创建管理员，再开放给用户。初始化无需 SMTP；SMTP 稍后配置后才能启用本站邮箱注册与恢复。服务单副本运行，不要对 API 使用 `--scale`。

若服务器已有 Nginx、宝塔或其他 HTTPS 反向代理，省略 `--profile https`，将独立画布域名反向代理到 `http://127.0.0.1:8088`。代理必须保留原始 `Origin`，关闭生成流式响应缓冲，并支持长请求。`WEB_PORT` 可调整回环监听端口；PostgreSQL 和 API 没有映射公网端口。不要把画布 API 单独暴露到公网。

Compose 使用私有子网 `172.29.241.0/24`：Web 为 `.10`，Caddy 为 `.11`。后端只信任 Web 地址传入的 `X-Real-IP`；Web 覆盖该头，仅从 Caddy 或宿主网关 `.1` 解析转发来源，避免用户伪造限流 IP。若现有反向代理接入回环端口，它必须覆盖客户端传入的转发头，并写入真实来源 IP。上线前按实际代理链验证登录限流和来源，不能无条件信任公网的 `X-Forwarded-For`。如子网与现有网络冲突，需同时修改 Compose 的子网、固定地址、`TRUSTED_PROXIES` 和 Nginx 的 `set_real_ip_from`。

## 环境变量

| 变量 | 说明 |
| --- | --- |
| `APP_ORIGIN` | 唯一允许的公开 HTTPS 源；写请求来源校验依赖它 |
| `PORT` | API 内部监听端口，Compose 固定为 8080 |
| `DEVELOPMENT` | 生产固定 `false`；仅本机开发可使用 `true` 和 HTTP localhost |
| `DATABASE_DRIVER` | `postgres`、`mysql` 或 `sqlite`；Compose 采用 `postgres` |
| `DATABASE_DSN` | 数据库连接；Compose 使用内部 PostgreSQL，不写入前端构建产物 |
| `DATA_DIR` | 文件存储目录，Compose 为 `/data` 持久化卷 |
| `TRUSTED_PROXIES` | 逗号分隔的可信直接代理 IP/CIDR；Compose 只信任 Web 的 `172.29.241.10` |
| `PASSWORD_BLOCKLIST_FILE` | 可选密码阻止列表，UTF-8 每行一个；应挂载到 API 容器并设置容器内路径，不能将密码列表或配置传给前端 |
| `SMTP_HOST/PORT/USER/PASSWORD/FROM` | 邮件发送配置 |
| `API_KEY_ENCRYPTION_KEY` | 必需的 Base64 32 字节 AES-256-GCM 主密钥；`openssl rand -base64 32` 生成，加密用户 API Key，必须备份并保持稳定 |
| `TEMPORARY_MEDIA_SERVICE_KEY` | 跨环境临时素材上传的后端服务密钥；测试与线上后端必须使用同一随机值，不能传给前端 |
| `MAX_CLOUD_PROJECTS` | 每用户云端项目上限，默认 5 |
| `USER_STORAGE_MB` | 每用户云端 MiB 数，默认 50 |
| `TOTAL_STORAGE_GB` | 全站云端 GiB 数，默认 30 |
| `IMAGE_MAX_MB` / `VIDEO_MAX_MB` | 单文件 MiB 限额，默认 20 / 50 |
| `MIN_FREE_DISK_GB` | 上传所需最小剩余磁盘 GiB，默认 20 |

部署后调整额度需要重建 API 容器，使环境变量生效；无需重新构建前端：

```sh
docker compose --env-file deploy/studio.env -f deploy/compose.yml up -d api
```

降低额度不会自动删除已有内容。PostgreSQL 密码初始化后，不要只修改 env 值就重启：已有数据卷中的数据库密码不会自动改变，需要先有计划地修改数据库角色密码，再同步连接配置。

## 用户使用流程

1. 在主页添加一个或多个源语 API Key，并为每个 Key 命名，验证后读取各自可用模型；在偏好设置中选择默认模型，画布按密钥名称选择模型后调用。Key 权限、账户余额和模型协议由源语 API 决定。
2. 登录本站或源语账号后新建本地画布，生成、拖拽和编辑素材；未开启同步的作品留在当前浏览器。
3. 首次访问初始化页创建本站管理员，然后本站用户可注册并验证邮箱；源语账号的注册、验证与恢复在源语站点完成。两种身份独立，不按相同邮箱合并。
4. 在云端页面选择需要同步的本地项目，确认容量后上传。只有已启用同步的项目随后自动保存到云端。
5. 换设备时登录并打开云端项目，下载到本地后继续创作；退出账号停止云端自动同步。
6. 本站忘记密码使用画布邮件恢复；源语账号前往源语 API 恢复，完成后重新登录画布。

图片编辑使用 `/v1/images/edits`，图片生成使用 `/v1/images/generations`。视频采用 `/v1/videos` 创建任务，按任务 ID 查询和下载；还支持已允许的聊天、Responses 与语音接口。模型能否使用取决于 Key 能读取的模型以及上游实际协议，不能仅凭模型名称保证生成可用。当前未提供有效源语 Key，因此真实付费生成仍需部署者联调。

## 备份、恢复与磁盘管理

数据卷为 `yuanyu-studio_postgres-data` 和 `yuanyu-studio_api-data`。必须将数据库和归档文件作为同一批次备份；单独复制其中一方可能造成项目记录和文件不一致。优先把备份放到另一台机器或对象存储，不要在仅剩约 100 GB 的系统盘长期保留多份完整备份。

以下是停写备份示例，执行期间云端与生成代理暂时不可用；本地已有画布仍留在浏览器。先确认目标备份磁盘空间足够，再运行：

```sh
mkdir -p /mnt/offhost-backup/yuanyu
docker compose --env-file deploy/studio.env -f deploy/compose.yml stop api
docker compose --env-file deploy/studio.env -f deploy/compose.yml exec -T postgres pg_dump -U studio -d studio -Fc > /mnt/offhost-backup/yuanyu/database.dump
docker run --rm -v yuanyu-studio_api-data:/data:ro -v /mnt/offhost-backup/yuanyu:/backup alpine:3.23 tar -czf /backup/api-data.tar.gz -C /data .
docker compose --env-file deploy/studio.env -f deploy/compose.yml up -d api
```

检查两份备份命令均成功后再认定备份可用，并在独立环境演练恢复。`API_KEY_ENCRYPTION_KEY` 是恢复已加密 API Key 所必需的密钥，需与数据库备份一并安全保管且不能丢失；SMTP 配置及 `deploy/studio.env` 也需要加密备份。Caddy 证书卷可备份，亦可通过重新申请证书重建。

恢复时先停止 API，在同一版本应用的新数据库/新数据卷上操作。通过 `pg_restore --clean --if-exists --no-owner -U studio -d studio` 导入 `database.dump`，将同批次 `api-data.tar.gz` 解压到 API 数据卷，并确保目录属主为 UID/GID `10001:10001`。恢复文件前确认目标卷无需要保留的数据，不要直接清空生产卷。随后启动 API，检查健康、项目数量、容量及随机项目下载，再开放访问。

```sh
df -h
docker system df
docker compose --env-file deploy/studio.env -f deploy/compose.yml logs --tail 100 api
docker compose --env-file deploy/studio.env -f deploy/compose.yml ps
```

Compose 为每个服务的容器日志设置每份 10 MB、最多 3 份。Docker 镜像、构建缓存、数据库和系统日志仍需维护。不要执行 `docker compose down -v`，该命令会删除数据库与作品卷。删除旧镜像时先确认回滚版本和实际容器引用，不要用自动清理代替备份。

## 验收与已知限制

请在正式开放注册前验证：有效/无效邮箱注册、验证链接过期和重复使用、登录失败限流、退出后旧会话失效、密码恢复后旧会话失效、跨账号不能读取项目、5 项目和 50 MiB 限额、取消同步不上传、云端删除保留本地、版本冲突保留草稿、磁盘保护、SSE 输出以及真实图片/视频任务。

认证实现参考 [OWASP Authentication](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html)、[Session Management](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)、[Password Storage](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)、[Forgot Password](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html) 与 [CSRF](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html) 指南。安全审查使用 [ASVS 5.0.0](https://github.com/OWASP/ASVS/tree/v5.0.0)，对应密码与恢复要求 `6.2.1`、`6.2.4`、`6.2.5`、`6.2.8`、`6.2.9`、`6.3.1`、`6.4.1`、`6.4.3`，以及会话要求 `7.2.1–7.2.4`、`7.3.1`、`7.3.2`、`7.4.1`、`7.4.3`。这些是审查引用，并非所有级别逐项验证或合规声明。完整的密码泄露库未内置，`6.2.4` 需要部署者配置和验证；当前密码为 8–128 个字符，并按用户要求强制包含字母、数字和符号；ASVS 5.0.0 `6.2.5` 要求不限制字符组成，因此该项未满足。当前没有登录后修改密码入口（`6.2.2`、`6.2.3`），仅提供邮件恢复。实际代理链、SMTP 和生产安全验证仍须记录验收结果。

当前开发环境没有 Docker，未运行容器构建、Compose 启动、自动证书或生产服务器部署。实际数据库验证以 [数据库验证记录](DB-VALIDATION.md) 为准，本地页面与功能验证见 [本地验收记录](LOCAL-ACCEPTANCE.md)。正式域名已确定为 `yuanyuvideos.cyanyuu.com`，本轮按用户要求只进行本地验收；没有使用线上服务器、发送真实邮件或发起付费生成。

### 模型设置入口

取消独立模型配置页面、设置中的模型模块和协议编辑入口。默认生图、视频、文本、音频模型统一保留在「偏好设置」中配置。主页继续管理多个源语 Key，默认模型按原有分组绑定到对应 Key。

### 配置错误查询

配置失败记录在主数据库的 `configuration_errors` 表：`id`、`user_id`、`code`、`http_status`、`created_at`。可在服务器数据库中按时间查询，客户端本地保存失败的 HTTP 状态为 0。字段只接受服务端白名单错误码，排除 Key、请求头、素材和上游原始正文；当前没有后台日志页面和自动清理，按实际磁盘情况归档记录。浏览器无法连接服务器时会明确提示错误未能入库。

### 内置调用能力

Studio 自动启用基础模型调用脚本，用户无需在画布安装 Seedance 插件。用户提供的 Doubao 任务插件应部署在源语 new-api 上游，画布只通过兼容 API 调用。Key 必须包含对应模型权限；只有 DeepSeek 文本模型时无法生成图片或视频。

## 源语统一账号

画布同时接受本站邮箱账号和源语 API 账号。本站账号须验证邮箱，密码通过 Argon2id 哈希保存。浏览器将用户名和密码提交给画布后端，后端仅向固定 HTTPS 源语地址验证，不存储密码。上游 MFA 未完成时不创建画布会话；支持身份验证器 2FA，不支持的 Passkey 等验证方式会拒绝登录，不能跳过。源语日后启用 Turnstile 或密码加密要求时，需要继续适配，不能绕过原站校验。

源语映射用户的 `email` 列存储保留身份键 `yuanyu:<源语数字用户 ID>`，用于关联本地 ID、云端项目和配额，不按用户名或邮箱自动合并账号。界面邮箱与名称从源语已认证的个人资料取得。配置错误记录新增 `user_id`；原先未绑定账号的记录不推断归属。

所有云端操作、模型代理和配置错误上报均要求画布会话。代理路径包含发起账号 ID，后台拒绝账号切换后的陈旧请求。工作台在确认账号后才初始化浏览器存储；画布、作品、素材、聊天、生成记录、工作区配置及插件数据使用账号分库，模型偏好和提示词来源按账号保存。API Key 使用服务端主密钥 AES-256-GCM 加密后进入主数据库，登录后可跨设备读取。主题、语言和菜单折叠属于设备偏好。浏览器分库防止应用混用账号数据，不是针对本机浏览器访问者的加密保护。

画布会话继续使用 HttpOnly Cookie、生产 Secure、SameSite Strict 和原有会话有效期。源语账号的受保护请求验证源语个人资料，账号禁用、身份不符或会话撤销时拒绝访问；源语 access token 失效时通过服务端 Cookie 尝试刷新。上游会话凭据只在当前进程内存中，重启 API 后必须重新登录，不会删除作品。退出销毁画布会话，并尝试撤销这次登录创建的源语会话。源语不可达时不切换登录身份；本站会话独立验证。

旧公共 IndexedDB 和之前本地账号的云端记录保留，不自动迁移或合并到源语账号。升级后首次登录会将当前标签页中原有的会话 Key 迁入账号绑定的加密存储。需要保留的旧画布应使用原有作品导出／导入能力处理；不要清理站点数据。

本机启动命令为 `pnpm run dev:web`，并设置 `DEVELOPMENT=true`、`APP_ORIGIN=http://localhost:3000` 和 `API_KEY_ENCRYPTION_KEY` 后，在 `backend/` 执行 `go run .`。当前已核对两种登录入口、本站注册和恢复表单；真实 SMTP、管理页面操作、生产容器或线上部署仍待验收。

## 本站用户管理

全新数据库启动后，访问画布站点会进入一次性管理员初始化页。填写管理员用户名、密码和确认密码即可创建管理员并直接登录；管理员不必提供邮箱，本站注册账号仍使用邮箱，不需要先配置 SMTP。初始化状态与管理员一起写入数据库，只能完成一次。首次初始化前应通过防火墙或反向代理限制站点访问；确认管理员创建后再对用户开放。已有管理员的数据库保持已初始化；数据库已有普通用户但还没有管理员时，仍会显示初始化页，以保留普通账号并创建首位管理员。

如后续需要增加管理员，可先注册并完成邮箱验证，再由服务器操作员授予指定本站账号管理员权限；此恢复/管理命令要求使用与服务相同的数据库环境变量：

```sh
go run . --grant-admin admin@example.com
```

容器部署时执行：

```sh
docker compose --env-file deploy/studio.env -f deploy/compose.yml exec api /usr/local/bin/studio-api --grant-admin admin@example.com
```

命令会撤销该账号现有会话，重新登录后侧栏出现「用户管理」。支持精确身份搜索、分页、启用、禁用和撤销会话；每次变更要求当前管理员密码，禁止在页面操作管理员账号或自身。禁用源语映射账号只限制画布访问，不修改源语账号。普通用户不能访问管理接口。

模型列表返回源语 401 时，页面明确提示模型 API Key 被拒绝；使用源语令牌管理创建的有效完整 Key，账号登录密码和个人访问令牌不能替代它。错误记录保留状态码，不保存 Key 或上游原始错误正文。
