import { readdirSync, readFileSync, mkdirSync, writeFileSync } from 'node:fs';
const dir = 'apps/web/src/studio';
const keys = new Set();
for (const file of readdirSync(dir).filter(name => /\.(ts|tsx)$/.test(name))) {
    for (const match of readFileSync(`${dir}/${file}`, 'utf8').matchAll(/\bt\("([^"\n]+)"\)/g)) keys.add(match[1]);
}
const chinese = {
"Workspace":"工作空间","Your next idea starts here.":"让下一个灵感，从这里开始。","Creative workspace":"创作工作台","Main navigation":"主导航","Yuanyu Studio":"源语 Studio","Local projects":"本地项目","Cloud projects":"云端项目","Generate":"生成创作","API connection":"API 连接","Cloud storage":"云端空间","Not signed in":"未登录","Local creation. Cloud when you choose.":"本地自由创作，云端按需同步。","Sign in to sync":"登录以同步作品","Built on basketikun / infinite-canvas":"基于 basketikun / infinite-canvas","Close navigation":"关闭导航","Open navigation":"打开导航","Toggle theme":"切换主题","Account":"账号","Sign in":"登录","Keep the idea moving. Give every version a place.":"接住每一次灵感，留住每一种可能。","New canvas":"新建画布","A space for your ideas":"给灵感一个空间","From a thought to a whole picture.":"从一个念头，到一整幅画面。","Generate images and videos, connect references, and explore every direction on an infinite canvas.":"生成图片与视频，连接参考素材，在无限画布上探索更多创作方向。","Connect your API key":"连接你的 API Key","Canvas preview":"画布预览","A prompt connected to two creative directions":"一个提示词连接两个创作方向","The starting point":"灵感起点","A quieter kind of future":"一个更宁静的未来","Another direction":"另一个方向","Light, space, possibility.":"光线，空间，可能性。","Your canvas. Your key. Your pace.":"你的画布，你的密钥，你的节奏。","Recent projects":"最近项目","View all":"查看全部","nodes":"个节点","On this device":"保存在此设备","Make room for your first idea.":"从第一个灵感开始。","Create a canvas or import a project. Everything stays on this device until you enable cloud sync.":"新建画布或导入项目。开启云端同步前，作品仅保存在此设备。","Import a project":"导入项目","Local by default":"默认本地保存","No project count limit. Export a backup to keep your work safe.":"项目数量不限，定期导出备份，让作品稳妥留存。","Cloud by choice":"按需云端同步","cloud projects":"个云端项目","5 projects, 50 MB. Only what you choose to sync.":"5 个项目，50 MB 空间。只同步你选中的作品。","Manage cloud projects":"管理云端项目","One key connects your canvas to Yuanyu API.":"用一个密钥，连接画布与源语 API。","Open Yuanyu API":"打开源语 API","Your generation key":"你的生成密钥","Generation is billed by Yuanyu API to your own account. Studio has no credits or recharge system.":"生成费用由源语 API 从你的账户扣除，Studio 不另设积分或充值。","The key stays in this browser session and is never included in project sync. Closing the tab clears the session.":"密钥仅保留在当前标签页会话中，不随项目同步；关闭标签页后清除。","Yuanyu API":"源语 API","Configured":"已配置","API address":"API 地址","Paste a dedicated API key from your Yuanyu API account. Do not use your account password.":"粘贴源语 API 中创建的专用密钥，请勿填写账号密码。","Connected. Available models have been loaded.":"连接成功，已加载可用模型。","Test and load models":"测试连接并加载模型","Clear key":"清除密钥","Available models":"可用模型","Model names suggest a default protocol. Confirm the capability and protocol supported by your channel before generating.":"根据模型名称预选协议，生成前请确认渠道实际支持的能力与协议。","Open a new canvas":"打开新画布","Filter models":"搜索模型","Protocol for":"调用协议：","Image · Images API":"图片 · Images 协议","Image · Chat API":"图片 · Chat 协议","Image · Responses API":"图片 · Responses 协议","Video · Videos API":"视频 · Videos 协议","Text · Chat API":"文本 · Chat 协议","Text · Responses API":"文本 · Responses 协议","Audio · Speech API":"音频 · Speech 协议","Connect your key to load the models available to you.":"连接密钥后，加载该密钥可用的模型。","Connection failed. Check your API key, network, and model access.":"连接失败，请检查密钥、网络和模型访问权限。","Could not save model settings. Please retry.":"模型设置未能保存，请重试。",
"Create an account":"注册账号","Verify your email":"验证邮箱","Forgot password":"忘记密码","Reset password":"重置密码","If registration is available for this address, a verification email will arrive shortly.":"如果此邮箱可以注册，你将收到验证邮件。","If this address has an account, a password reset email will arrive shortly.":"如果此邮箱已注册，你将收到密码重置邮件。","Email verified. You can now sign in.":"邮箱验证成功，现在可以登录。","Password reset. Sign in with your new password.":"密码已重置，请使用新密码登录。","Request failed":"请求失败，请稍后重试","Loading account…":"正在加载账号…","Your creations stay local until you choose to sync.":"你选择同步之前，作品始终保存在本地。","Your workspace":"你的工作空间","Cloud projects belong to your account. Local drafts stay on this device.":"云端项目归属你的账号，本地草稿留在当前设备。","Signed in":"已登录","Sign out":"退出登录","Use your email to save selected projects across devices. Your API key is configured separately and is never included in cloud projects.":"通过邮箱登录，在不同设备打开选中的作品。API 密钥单独配置，不包含在云端项目中。","Unlimited local projects":"本地项目数量不限","5 cloud projects · 50 MB storage":"5 个云端项目 · 50 MB 空间","Email address":"邮箱地址","Code from your email":"邮件中的验证令牌","New password":"新密码","Password":"密码","Use 15–128 characters. Spaces and password managers are welcome.":"使用 15–128 个字符，支持空格与密码管理器。","Back to sign in":"返回登录","I have a verification code":"我已有验证令牌","I have a reset code":"我已有重置令牌","Keep your favorites within reach. Everything else stays on your device.":"把喜欢的作品带在身边，其余留在本地。","Refresh":"刷新","A home for selected projects":"给选中的作品，一个云端空间","Sign in to save up to 5 projects and 50 MB in the cloud. Local projects remain available without an account.":"登录即可保存最多 5 个云端项目，共 50 MB。本地项目无需登录即可使用。","Cloud storage usage":"云端空间使用量","Saved projects":"已保存项目","Delete a cloud copy to free its space. Your local draft is kept.":"删除云端副本即可释放空间，本地草稿保留。","In the cloud":"已存云端","Open a project on this device, then enable sync when you are ready to edit.":"先在此设备打开项目，需要同步编辑时再启用同步。","Syncing…":"正在同步…","Sync paused":"同步已暂停","Automatic sync on":"自动同步已开启","Cloud copy saved":"云端副本已保存","Open":"打开","Pause sync":"暂停同步","Enable sync":"启用同步","Delete cloud copy":"删除云端副本","No cloud projects yet. Choose a local project below to upload your first copy.":"还没有云端项目。从下方选择本地项目，上传第一份副本。","Only projects you explicitly select are uploaded. API keys and channel settings are excluded.":"仅上传你主动选择的项目，不包含 API 密钥与渠道设置。","Loading projects…":"正在加载项目…","Saved on this device":"已保存在此设备","Save to cloud":"保存到云端","Create a canvas first. Local projects do not count toward your cloud limit.":"先创建一张画布。本地项目不占用云端项目额度。","Create a canvas":"创建画布","Delete cloud copy?":"删除云端副本？","This removes the project and its uploaded media from the cloud. Local copies on your devices are kept. This cannot be undone.":"将删除云端项目及其已上传素材，设备上的本地副本保留。此操作不可撤销。","Cancel":"取消","Sign in to save projects to the cloud":"请登录后保存云端项目","Session changed":"登录状态已变化，请重试","Invalid project archive":"项目文件无效","Cloud sync failed":"云端同步失败","Invalid credentials":"邮箱或密码不正确","Unauthorized":"请先登录","Cloud storage limit reached":"云端空间不足，请删除部分云端项目后重试","Project limit reached":"已达到云端项目数量上限","Revision conflict":"云端已有更新版本，同步已暂停，请先下载云端副本","Origin rejected":"请求来源无效，请刷新页面重试"
};
Object.assign(chinese, {
  "Email settings": "邮件设置",
  "Configure email delivery for Studio registration and password recovery.": "配置本站注册验证和密码恢复使用的邮件服务。",
  "SMTP delivery": "SMTP 邮件发送",
  "SMTP host": "SMTP 主机",
  "SMTP port": "SMTP 端口",
  "SMTP encryption": "SMTP 加密方式",
  "SMTP username": "SMTP 用户名",
  "Sender address": "发件地址",
  "SMTP password or authorization code": "SMTP 密码或授权码",
  "SSL/TLS commonly uses port 465; STARTTLS commonly uses port 587.": "SSL/TLS 通常使用 465 端口；STARTTLS 通常使用 587 端口。",
  "SMTP connections verify certificates and require encrypted transport.": "SMTP 连接使用加密传输，并验证服务器证书。",
  "Configured; leave blank to keep the saved credential": "已配置，留空保留现有凭据",
  "Enter the authorization code from your email provider": "填写邮箱服务商提供的 SMTP 授权码",
  "Credentials are encrypted on the server and never returned. Enter a new credential when changing the host or username.": "凭据在服务器加密保存，不会返回页面。更换主机或用户名时需重新填写。",
  "Test recipient": "测试收件邮箱",
  "Test the current form without saving. A successful test means the SMTP server accepted the email; check the recipient inbox and spam folder.": "测试当前表单中的配置，不会保存。测试成功表示 SMTP 服务器已接收邮件，请检查收件箱及垃圾邮件。",
  "Send test email": "发送测试邮件",
  "Sending…": "正在发送…",
  "Saving…": "正在保存…",
  "Retry": "重试",
  "Mail settings saved and applied": "邮件设置已保存并立即生效",
  "Test email accepted by the SMTP server": "SMTP 服务器已接收测试邮件，请检查收件邮箱",
  "Mail settings unavailable": "邮件配置暂时不可用，请检查服务器配置文件与加密密钥",
  "Invalid SMTP host, port, username, or sender address": "SMTP 主机、端口、用户名或发件地址格式不正确",
  "Choose SSL/TLS or STARTTLS": "请选择 SSL/TLS 或 STARTTLS 加密方式",
  "Enter a new SMTP password when changing the host or username": "更换 SMTP 主机或用户名时，请重新填写密码或授权码",
  "SMTP username and password must be configured together": "SMTP 用户名和密码或授权码需同时填写",
  "Enter a valid test email address": "请填写有效的测试收件邮箱",
  "Test email failed; check the SMTP host, port, encryption, credentials, and sender permissions": "测试邮件发送失败，请检查 SMTP 主机、端口、加密方式、授权码和发件权限"
});
mkdirSync('apps/web/src/i18n/locales', {recursive:true});
for (const lang of ['en','zh','zh-TW','fr','ru','ja','vi']) {
    let existing = {};
    try { existing = JSON.parse(readFileSync(`apps/web/src/i18n/locales/${lang}.json`, 'utf8')); } catch {}
    const data = Object.fromEntries([...new Set([...keys,...Object.keys(chinese)])].sort().map(key => [key,lang === 'zh' ? chinese[key] ?? existing[key] ?? key : existing[key] ?? key]));
    writeFileSync(`apps/web/src/i18n/locales/${lang}.json`,JSON.stringify(data,null,2)+'\n');
}
console.log(`Synced ${keys.size} UI keys; non-Chinese locales use English fallback text.`);
