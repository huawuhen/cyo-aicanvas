# Miaowu Images 接口字段

## 协议身份

- 插件 ID：`miaowu-images`
- Provider ID：`miaowu-images`
- 能力：`image`
- 默认 Base URL：`https://api.miaowuai.store`
- 鉴权驱动：`bearer`
- 创建：`POST /v1/images`
- 查询：`GET /v1/images/{{taskId}}`
- 结果下载：`GET /v1/images/{{taskId}}/content`

## 配置字段

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | 喵呜 API Key，由宿主写入 `Authorization: Bearer` 请求头。 |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 图片模型 ID（支持含空格的模型名，如 `GPT Image 2.6 Flare`）。 |
| `prompt` | string | 是 | `prompt` | 图片生成或编辑提示词。 |
| `images` | media[] | 否 | `image_urls` | 按 `order` 排序后的公网图片 URL 数组；传入即按图生图处理，不支持本地文件或蒙版。 |
| `aspectRatio` | string | 否 | `ratio` | 画面比例（如 `16:9`、`1:1`、`21:9`）；`auto` 或空值省略。 |
| `resolution` | string | 否 | `resolution` | 输出分辨率档位（如 `1080p`）；`auto` 或空值省略。 |
| `imageCount` | integer | 否 | 不发送（固定 1） | 喵呜 `/v1/images` 单次只生成 1 张图片，不发送 `n`。 |

## 请求头与幂等

- `Authorization: Bearer <apiKey>`
- `Idempotency-Key: <request.extra.idempotencyKey>`：宿主自动注入幂等键，网络异常重试不会重复建单或扣费。

## 响应映射与错误处理

- `taskId`：优先读取 `id`，回退 `task_id`、`data.id` 或当前 `taskId`。
- `status`：读取 `status`（`queued`、`in_progress`、`completed`、`failed`），缺省按 `queued` 处理。
- `images`：任务完成后优先读取 `url`（以及 `image_url`、`data.url`、`output.url`）；若已完成但 `url` 缺省，宿主调用 `GET /v1/images/{{taskId}}/content` 携带同一 API Key 下载图片二进制并转存本地，标记 `resultEphemeral: true`。
- `error` / `message`：识别 `error.code` 与字符串型 `error`，读取 `error.message`、`message`、`fail_reason`、`error` 作为失败提示。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "miaowu-images",
  "name": "Miaowu Images",
  "version": "1.0.0",
  "author": "Miaowu / 爱创优",
  "description": "喵呜 API 图片生成兼容协议插件（POST /v1/images）。",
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
        "id": "miaowu-images",
        "label": "Miaowu Images (/v1/images)",
        "capabilities": [
          "image"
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
        "idempotentCreate": true,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "imageParameters": [
          {
            "name": "size",
            "label": "画幅比例",
            "type": "string",
            "binding": "aspectRatio",
            "encoding": "ratio",
            "pricing": true
          },
          {
            "name": "imageResolution",
            "label": "分辨率",
            "type": "string",
            "binding": "resolution",
            "pricing": true
          },
          {
            "name": "count",
            "label": "生成数量",
            "type": "integer",
            "binding": "imageCount",
            "min": 1,
            "max": 1,
            "step": 1,
            "default": 1
          }
        ],
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "图片模型 ID。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "prompt",
            "description": "图片生成提示词。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "image_urls",
            "description": "按 order 排序的公网参考图 URL 数组。"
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
            "description": "输出分辨率档位，auto 或空值省略。"
          },
          {
            "name": "imageCount",
            "type": "integer",
            "required": false,
            "mapping": "固定 1（不发送 n）",
            "description": "单次任务固定生成 1 张图片。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.images"
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$ref": "media.role"
                          },
                          "mask"
                        ]
                      }
                    }
                  }
                },
                0
              ]
            },
            "message": "Miaowu Images 不支持蒙版（mask）局部编辑，请改用提示词描述修改区域"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$ref": "request.imageCount"
                    },
                    null
                  ]
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.imageCount"
                    },
                    0
                  ]
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.imageCount"
                    },
                    1
                  ]
                }
              ]
            },
            "message": "Miaowu Images 单次任务固定生成 1 张图片"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/images",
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
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v1/images/{{taskId}}"
        },
        "result": {
          "method": "GET",
          "path": "/v1/images/{{taskId}}/content"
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
          "images": {
            "$coalesce": [
              {
                "$ref": "response.url"
              },
              {
                "$ref": "response.image_url"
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
