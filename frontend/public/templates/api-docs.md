# API 接入文档

请将本模板中的地址、模型和说明替换为你站点实际提供的内容，再导入后台。

## 获取 API Key

登录控制台，在“API 密钥”页面创建密钥。请妥善保管密钥，不要公开在网页或代码仓库中。

## 配置接入信息

| 配置项 | 说明 |
| --- | --- |
| BASE_URL | 本站 API 基础地址，不重复添加 /v1 |
| API_KEY | 你在控制台创建的密钥 |
| YOUR_MODEL | 该密钥可调用的实际模型 ID |

## 发送第一个请求

下面是 Responses API 示例。请确认模型和分组支持该协议。

```bash
curl "$BASE_URL/v1/responses" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"YOUR_MODEL","input":"Hello!"}'
```

## 查看用量

在控制台“使用记录”中查看请求、Token 用量与消耗。

## 常见错误

- 认证失败：检查密钥是否正确、是否已启用。
- 模型不可用：检查模型 ID 和密钥所属分组的权限。
- 余额不足：前往充值页面补充使用额度。
