# GanglAPI 号池监控

Chrome / Edge 桌面扩展，无需构建。仅支持已有受限管理员密钥接口的 GanglAPI 站点。

1. 从 GanglAPI Release 下载并解压 `gangl-pool-monitor.zip`，或直接使用源码中的 `extensions/pool-monitor` 目录。
2. 打开 `chrome://extensions` 或 `edge://extensions`，开启开发者模式，选择「加载已解压的扩展程序」，选中包含 `manifest.json` 的目录。
3. 按[受限管理员密钥文档](../docs/admin-api-keys.md)在「系统设置 → 安全」创建专用密钥。按需选择分组、平台和账户类型，只授予 `accounts.read`。不要启用全权访问或复用其他管理密钥。插件不能从密钥前缀确认实际授权范围。
4. 在插件中填写自己的 HTTPS 站点根地址和受限密钥，确认域名后允许站点访问。密钥与摘要只放在浏览器会话存储中，重启浏览器需重新连接。断开连接会清除数据并撤回该站点权限。

插件每 5 分钟分页读取 `GET /api/v1/admin/accounts`，不检测上游、不修改账号。统计以最后成功同步为准。「正常」只表示未发现状态异常，不保证上游连通或配额充足。恢复时间是已记录的限制截止时间，多项重叠时取最晚时间。到期指账户配置的到期时间，不代表 OAuth 令牌过期。

工具栏数字为异常和受限账号总数，不含停用或关闭调度的账号；`!` 表示同步失败。浏览器未运行时不监控。

在仓库根目录运行 `node --test extensions/pool.test.mjs` 验证状态和分页逻辑。
