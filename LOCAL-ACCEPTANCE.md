# 源语 Studio 本地验收记录

目标域名：`https://yuanyuvideos.cyanyuu.com`。本轮只在本机运行，没有部署或修改线上源语 API。

## 技术与交付范围

- 前端：基于 basketikun/infinite-canvas，React 19、TypeScript、Vite、Tailwind、Zustand；复用原画布、生成器、素材、导出和配置组件。
- 后端：Go 1.26、Gin、GORM；默认部署 PostgreSQL，支持 SQLite 和 MySQL 驱动。
- 模式：用户自备源语 API Key，无积分、充值或平台代扣。固定上游 `https://yuanyuapi.cyanyuu.com`，Key 由 Go 后端 AES-256-GCM 加密后按本站用户保存在数据库，登录后跨设备读取；调用时经 HTTPS 临时转发。
- 本地项目不设产品数量上限；云端默认每人 5 项目、50 MiB，全站 30 GiB，磁盘保留 20 GiB。未选择同步的项目不上传，已启用项目保存后自动同步。
- 设计：灰绿外框、白色工作区、深绿操作按钮；适配桌面、平板、手机与深色模式。

## 已实际执行

| 检查 | 命令或操作 | 结果 |
| --- | --- | --- |
| 前端类型 | `bun run --cwd apps/web typecheck` | 通过 |
| 锁文件 | `pnpm install --frozen-lockfile` | 通过，1137 个安装项无变更 |
| 生产构建 | `bun run build:web` | 通过；保留上游 Mermaid 等大分包警告 |
| Go 回归 | 在 `backend/` 执行 `go test -count=1 ./...` | 5 个顶层测试通过 |
| Go 构建、静态检查 | `go build ./...`、`go vet ./...` | 通过 |
| 真实数据库 | SQLite 3.41.2、PostgreSQL 17.6、MySQL 8.4.7 | 三者各 5 个顶层测试通过；命令和限制见 `DB-VALIDATION.md` |
| 浏览器本地保存 | 新建画布、添加文字节点、重新打开 | 内容保存成功 |
| 浏览器账号 | 一次性本地测试账号登录 | 显示已登录及配额 |
| 浏览器云同步 | 手动保存到云端、刷新 | 显示 1/5 项目及实际容量 |
| 浏览器暂停同步 | 点击暂停 | 显示云端副本已保存，本地停止同步 |
| 浏览器恢复 | 下载新的云端副本 | 新建本地项目，原文字节点保留 |
| 生产页面设计检查 | 1440、768、390 px，检查截图与溢出 | 0 失败、0 警告；结果保存在 `.taste-skill/production/` |

Go 测试覆盖邮箱验证单次使用、未验证拒绝登录、恢复链接过期和重放、恢复后旧会话失效、会话版本、跨源写入拒绝、登录限流、跨用户项目访问拒绝、陈旧账号请求拒绝、项目数量和容量限制、版本冲突、删除容量回收、重复迁移保留作品，以及固定上游、非法代理路径和生成参数边界。

另有预注册接管回归：攻击者预注册邮箱后，邮箱所有者再次注册并验证，最终只接受所有者此次设置的密码，旧验证链接和重复使用均失败。

## 本机使用

在仓库根目录运行前端：

```powershell
pnpm install --frozen-lockfile
pnpm run dev:web
```

另一个终端运行后端：

```powershell
cd backend
$env:DEVELOPMENT='true'
$env:APP_ORIGIN='http://localhost:3000'
$env:API_KEY_ENCRYPTION_KEY=(Get-Content data/api-key-encryption-key -Raw).Trim()
go run .
```

首次本地启动前生成一次服务器密钥并保存在被 Git 忽略的 `backend/data/api-key-encryption-key`：`node --input-type=module -e "import fs from 'node:fs';import crypto from 'node:crypto';fs.writeFileSync('backend/data/api-key-encryption-key',crypto.randomBytes(32).toString('base64'))"`。此开发密钥仅用于本地；生产使用服务器密钥管理/环境变量。数据库备份恢复时必须保留对应密钥。

打开 `http://localhost:3000`。API 在 8080，前端开发代理统一转发 `/api`。SQLite 和归档默认写入 `backend/data/`（Git 忽略）。正常注册与找回密码仍须配置真实 SMTP；测试套件通过内存邮件队列验证令牌流程，不会发送邮件。浏览器验收使用的是预先建立的本机合成账号，未新增生产后门或公开测试账号。

## 安全引用与未验证项

实现参考 OWASP [Authentication](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html)、[Session Management](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)、[Password Storage](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)、[Forgot Password](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html) 和 [CSRF](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html)。审查引用 [ASVS 5.0.0](https://github.com/OWASP/ASVS/tree/v5.0.0)：`6.2.1`、`6.2.4`、`6.2.5`、`6.2.8`、`6.2.9`、`6.3.1`、`6.4.1`、`6.4.3`、`7.2.1–7.2.4`、`7.3.1–7.3.2`、`7.4.1`、`7.4.3`，不构成完整合规声明。

- 未提供真实 Key：没有验证上游模型的真实图片、视频、参考素材访问和付费生成。代理测试使用可控传输替身；不代表所有上游模型都可用。
- 未提供 SMTP：没有验证真实邮件送达、SPF/DKIM 或邮件服务商配置。
- 没有 Docker：未验证镜像构建、Compose 启动、Caddy 自动证书和生产代理链。部署包已提供，不能据此声称已上线。
- 密码阻止列表内置常见 1 万条基础数据，支持外部扩展；没有验证完整泄露库或 ASVS `6.2.4` 所需覆盖。没有登录后修改密码入口（`6.2.2`、`6.2.3`），本版使用邮件恢复。
- 新工作台提供 7 种语言资源；中文与英文为主要完成语言，其余部分文案仍使用英文回退，未宣称完整人工翻译。原画布的既有中文文案保留。
- 云端采用完整 ZIP，非增量上传、跨项目去重或多人实时协作。API 必须单副本；浏览器本地数据仍应定期导出备份。

上线操作、配额口径和备份恢复见 [部署与使用文档](YUANYU-DEPLOYMENT.md)。

## 多 Key 与模型配置调整

主页已增加多个命名 Key 的输入与管理，每个 Key 独立读取源语模型；独立模型设置页已取消，四类默认模型选择统一保留在偏好设置中，不再提供通用渠道、赞助商及高级协议编辑配置。画布沿用按分组 ID 绑定密钥的模型调用链。类型检查和生产构建通过，浏览器确认主页表单、模型设置和返回主页操作。尚无有效测试 Key，多 Key 真实模型加载和生成仍待联调。


## Key 与 Seedance 联调补充

用户提供的 Key 经源语 `/v1/models`、本地代理及浏览器表单均成功读取 1 个模型，未复现配置失败。未将该 Key 写入代码、配置文件或数据库；该历史测试当时只存于标签页会话。现实现已调整为服务端加密和账号绑定，尚未使用真实 Key 验证跨设备恢复。新增成功提示、可省略的 Key 名称和明确失败原因；失败时向服务端报告固定错误码，并显示记录是否成功。服务端也记录模型列表失败的 HTTP 状态。

对照用户提供的 new-api Doubao 插件，画布的 OpenAI Videos 脚本识别 Seedance 模型后改用 JSON，将公网参考素材放入 metadata.content，并传递分辨率、比例、音频和水印参数。9 个匹配 Seedance 的协议测试通过，前端类型检查与生产构建通过。没有付费生成；本地素材仍需要可公开访问的对象存储链接。插件支持的 duration=-1 自动时长在 Studio 代理中仍未开放，当前选择正数时长。

## 当前源语账号接入

本机前端通过 `pnpm --dir apps/web dev` 启动，后端通过 `go run .` 启动；`/api/health` 返回 200，未登录的 `/api/auth/me` 与 `/api/relay/1/v1/models` 返回 401。浏览器已核对源语用户名、密码登录页正常显示，未登录不初始化工作台存储。此前表格中的本地测试账号和邮件流程是前轮实现记录，当前不再开放本地注册、密码登录或恢复入口。

认证协议使用测试传输替身，真实数据库使用 SQLite 3.41.2、PostgreSQL 17.6 和 MySQL 8.4.7；各 5 个顶层用例通过。包含登录失败、上游会话撤销、2FA 完成前拒绝、过期和重放、跨源退出拒绝、账号切换、云端越权、账号配额及旧错误记录表升级后重复迁移保留数据。具体命令与结果见 DB-VALIDATION.md。未运行前端类型检查或生产构建。

尚未用真实源语账号成功登录，因此上游真实 2FA、刷新、退出和双账号浏览器数据隔离仍待人工联调，也没有发起付费生成。

## 本站注册与用户管理补充

当前重新开放本站邮箱注册、验证、登录和邮件恢复，与源语账号并存；前文“当前不再开放”仅代表前一阶段。两种身份不自动合并。浏览器已核对本站注册、忘记密码与源语登录切换，独立测试标签页无控制台错误；未填写真实注册凭据。新增表单未重新跑完整响应式验收，未运行前端类型检查或构建。

用户确认 SMTP 稍后通过服务器环境变量配置；没有发送真实邮件。新增全新数据库的一次性初始化页创建管理员，不依赖 SMTP；测试覆盖无需 SMTP、管理员直接登录、错误密码确认、跨源请求拒绝和重复初始化阻止。SQLite、PostgreSQL、MySQL 矩阵通过。真实浏览器初始化页面验收仍待执行。

API Key 已改为服务器 AES-256-GCM 加密保存，主密钥通过 `API_KEY_ENCRYPTION_KEY` 环境变量提供；本地开发密钥位于 Git 忽略的数据目录。没有记录测试密钥或访问用户密钥值。真实上游账号密钥跨设备恢复尚未在浏览器实测。

本机已观察源语账号登录工作台。此次 Key 失败日志为源语模型接口 HTTP 401，专用提示及不回显敏感上游正文的协议检查通过；无法从该状态进一步判定过期或撤销，当前失败 Key 并未验证成功。后端重启后，源语账号需重新登录。

## yuanyuapi 账号强绑定

登录页说明已改为“已有 yuanyuapi 账号可直接登录本项目”，仅表达 API 服务可用于本项目，不表示两个产品隶属。账户页本站账号可绑定源语身份；要求重新输入本站密码和源语账号密码，源语开启 2FA 时需完成验证。绑定成功后轮换并撤销本站旧会话；源语登录与本站登录使用同一个本站用户 ID。一个源语身份和一个本站账号之间均唯一绑定。绑定旧源语身份不会迁移旧账号的云端数据，邮箱相同也不会自动合并。真实源语凭据尚未进行浏览器绑定验收。


首次管理员初始化页面已改为用户名登录，不要求邮箱；本站邮箱注册和找回功能保持独立。管理员和本站密码统一至少 8 位，且服务端要求包含字母、数字、符号；该组合规则偏离 ASVS 5.0.0 的 6.2.5，应在后续安全决策中复核。
