# Miaowu Videos

喵呜 API 官方兼容视频生成协议插件，对应 `POST /v1/videos` 与轮询 `GET /v1/videos/{id}`。

支持文生视频、图生视频、多图参考、参考视频与参考音频；所有媒体输入仅支持公网 HTTPS/HTTP URL，请求体使用 `model`、`prompt`、`seconds`、`ratio`、`resolution`、`image_urls`、`video_urls`、`audio_urls`（及可选 `auto_upscale`），不发送 `size`、`input_reference` 等未知字段。启用了 `detachedPolling` 分离式回查与 `Idempotency-Key` 幂等提交。

完整接口与字段说明见 [docs/interface.md](docs/interface.md)。
