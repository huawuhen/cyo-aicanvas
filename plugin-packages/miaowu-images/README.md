# Miaowu Images

喵呜 API 官方兼容图片生成协议插件，对应 `POST /v1/images`、轮询 `GET /v1/images/{id}` 与兜底结果下载 `GET /v1/images/{id}/content`。

参考图仅支持公网 HTTPS/HTTP URL，请求体中仅发送 `model`、`prompt`、`ratio`、`resolution`、`image_urls`，不发送 `n`、`size`、`seconds` 等未知字段。每次请求固定生成 1 张图片，并自动附带 `Idempotency-Key` 幂等请求头。

完整接口与字段说明见 [docs/interface.md](docs/interface.md)。
