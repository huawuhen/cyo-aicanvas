# Miaowu Videos 接口字段

## 协议身份

- 插件 ID：`miaowu-videos`
- Provider ID：`miaowu-videos`
- 能力：`video`
- 默认 Base URL：`https://api.miaowuai.store`
- 鉴权驱动：`bearer`
- 创建：`POST /v1/videos`
- 查询：`GET /v1/videos/{{taskId}}`
- 分离式回查：`detachedPolling: true`（支持 `queue_position` 自适应轮询间隔）

## 配置字段

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | 喵呜 API Key，由宿主写入 `Authorization: Bearer` 请求头。 |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 视频模型 ID。 |
| `prompt` | string | 是 | `prompt` | 视频生成提示词。 |
| `duration` | integer | 否 | `seconds` | 生成时长（正整数秒），未指定或 `<= 0` 时省略。 |
| `aspectRatio` | string | 否 | `ratio` | 画面比例；`auto` 或空值省略。 |
| `resolution` | string | 否 | `resolution` | 输出分辨率（保持原始大小写，如 `480p`、`720p`、`1080p`、`4K`）；`auto` 或空值省略。 |
| `images` | media[] | 否 | `image_urls` | 按 `order` 排序的公网图片 URL 数组；支持参考图编号 `参考图{n}`。 |
| `videos` | media[] | 否 | `video_urls` | 按 `order` 排序的公网参考视频 URL 数组。 |
| `audios` | media[] | 否 | `audio_urls` | 按 `order` 排序的公网参考音频 URL 数组。 |
| `providerOptions` | object | 否 | `auto_upscale` | 可选 `providerOptions.miaowu-videos.auto_upscale`（如 `{"model":"enhance-video","size":"2K"}`）。 |

## 请求头与幂等

- `Authorization: Bearer <apiKey>`
- `Idempotency-Key: <request.extra.idempotencyKey>`：宿主自动注入幂等键，网络异常重试不会重复建单或扣费。

## 响应映射与错误处理

- `taskId`：优先读取 `id`，回退 `task_id`、`data.id` 或当前 `taskId`。
- `status`：读取 `status`（`queued`、`in_progress`、`completed`、`failed`），缺省按 `queued` 处理。
- `queueAhead`：读取 `queue_position`，用于动态调整分离式回查延迟。
- `videos`：任务完成后读取 `url`（以及 `video_url`、`data.url`、`output.url`），标记 `resultEphemeral: true`，由宿主立即下载转存本地。
- `error` / `message`：识别 `error.code` 与字符串型 `error`，读取 `error.message`、`message`、`fail_reason`、`error` 作为失败提示。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "miaowu-videos",
  "name": "Miaowu Videos",
  "version": "1.0.0",
  "author": "Miaowu / 爱创优",
  "description": "喵呜 API 视频生成兼容协议插件（POST /v1/videos）。",
  "permissions": [
    "generation.run",
    "media.read"
  ],
  "configuration": {
    "fields": [
      {
        "name": "apiKey",
        "type": "secret",
        "label": "API Key",
        "required": true
      }
    ]
  },
  "contributes": {
    "providers": [
      {
        "id": "miaowu-videos",
        "label": "Miaowu Videos (/v1/videos)",
        "capabilities": [
          "video"
        ],
        "scopes": [
          "admin.system-channel",
          "user.custom-channel",
          "canvas",
          "creation",
          "agent"
        ],
        "baseUrl": "https://api.miaowuai.store",
        "requiresPublicMediaUrls": true,
        "detachedPolling": true,
        "idempotentCreate": true,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "videoReferences": {
          "layout": "image-urls",
          "token": "参考图{n}"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "视频模型 ID。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "prompt",
            "description": "视频生成提示词。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "seconds",
            "description": "请求时长（秒），正整数。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "ratio",
            "description": "画面比例，auto 或空值省略。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "resolution",
            "description": "输出分辨率档位，如 480p、720p、1080p、4K。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "image_urls",
            "description": "按 order 排序的公网图片 URL 数组。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "video_urls",
            "description": "按 order 排序的公网参考视频 URL 数组。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "audio_urls",
            "description": "按 order 排序的公网参考音频 URL 数组。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "required": false,
            "mapping": "auto_upscale",
            "description": "支持 providerOptions.miaowu-videos.auto_upscale 自动超分配置。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/videos",
          "contentType": "application/json",
          "headers": {
            "Idempotency-Key": {
              "$ref": "request.extra.idempotencyKey"
            }
          },
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "prompt": {
              "$ref": "request.prompt"
            },
            "seconds": {
              "$omitEmpty": {
                "$if": {
                  "condition": {
                    "$gt": [
                      {
                        "$ref": "request.duration"
                      },
                      0
                    ]
                  },
                  "then": {
                    "$ref": "request.duration"
                  },
                  "else": null
                }
              }
            },
            "ratio": {
              "$omitEmpty": {
                "$if": {
                  "condition": {
                    "$in": [
                      {
                        "$lower": {
                          "$trim": {
                            "$ref": "request.aspectRatio"
                          }
                        }
                      },
                      [
                        "",
                        "auto"
                      ]
                    ]
                  },
                  "then": null,
                  "else": {
                    "$trim": {
                      "$ref": "request.aspectRatio"
                    }
                  }
                }
              }
            },
            "resolution": {
              "$omitEmpty": {
                "$if": {
                  "condition": {
                    "$in": [
                      {
                        "$lower": {
                          "$trim": {
                            "$ref": "request.resolution"
                          }
                        }
                      },
                      [
                        "",
                        "auto"
                      ]
                    ]
                  },
                  "then": null,
                  "else": {
                    "$trim": {
                      "$ref": "request.resolution"
                    }
                  }
                }
              }
            },
            "image_urls": {
              "$omitEmpty": {
                "$map": {
                  "from": {
                    "$sortByOrder": {
                      "$ref": "request.images"
                    }
                  },
                  "as": "media",
                  "in": {
                    "$ref": "media.value"
                  }
                }
              }
            },
            "video_urls": {
              "$omitEmpty": {
                "$map": {
                  "from": {
                    "$sortByOrder": {
                      "$ref": "request.videos"
                    }
                  },
                  "as": "media",
                  "in": {
                    "$ref": "media.value"
                  }
                }
              }
            },
            "audio_urls": {
              "$omitEmpty": {
                "$map": {
                  "from": {
                    "$sortByOrder": {
                      "$ref": "request.audios"
                    }
                  },
                  "as": "media",
                  "in": {
                    "$ref": "media.value"
                  }
                }
              }
            },
            "auto_upscale": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.miaowu-videos.auto_upscale"
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v1/videos/{{taskId}}"
        },
        "response": {
          "taskId": {
            "$coalesce": [
              {
                "$ref": "response.id"
              },
              {
                "$ref": "response.task_id"
              },
              {
                "$ref": "response.data.id"
              },
              {
                "$ref": "taskId"
              }
            ]
          },
          "status": {
            "$coalesce": [
              {
                "$ref": "response.status"
              },
              {
                "$ref": "response.state"
              },
              {
                "$ref": "response.data.status"
              },
              "queued"
            ]
          },
          "message": {
            "$coalesce": [
              {
                "$ref": "response.error.message"
              },
              {
                "$ref": "response.message"
              },
              {
                "$ref": "response.fail_reason"
              }
            ]
          },
          "stage": {
            "$ref": "response.stage"
          },
          "queueAhead": {
            "$ref": "response.queue_position"
          },
          "videos": {
            "$coalesce": [
              {
                "$ref": "response.url"
              },
              {
                "$ref": "response.video_url"
              },
              {
                "$ref": "response.data.url"
              },
              {
                "$ref": "response.output.url"
              }
            ]
          },
          "errorPaths": [
            "error.code",
            "error"
          ],
          "messagePaths": [
            "error.message",
            "message",
            "fail_reason",
            "error"
          ],
          "resultEphemeral": true
        }
      }
    ]
  },
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>"
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
