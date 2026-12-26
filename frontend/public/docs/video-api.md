# 视频生成接入文档

向本站 `POST /v1/videos` 提交生成请求，保存任务 ID。使用同一把本站 API Key 查询进度，成功后通过 `/content` 下载成片。

## 快速开始与模型

「视频分组参数」列出了同一分组内各模型的请求体。切换模型时请同时核对时长字段、画幅和素材格式。Gemini Omni 和 Grok 使用各自的参数章节。

站内阅读入口为 `/integration-docs?category=video`。第三方客户端或脚本可免登录读取相同的 Markdown 原文：[公开视频接入文档](/docs/video-api.md)。模型目录、报价和任务接口需要签发本站 Key 的站点地址与 Bearer 鉴权。

### 基础地址

以下示例统一使用本站地址；私有部署请替换为实际平台域名：

```text
站点根地址：https://api.zicc.cc
视频创建地址：https://api.zicc.cc/v1/videos
```

请将示例域名替换为实际平台域名。`/api/v1` 是网站管理接口前缀，**不是本文的视频生成接口前缀**。如果客户端已经设置了 `base_url=https://api.zicc.cc/v1`，后续路径不要再重复拼接 `/v1`。

### 请求头

```http
Authorization: Bearer YOUR_SUB2API_KEY
Content-Type: application/json
Accept: application/json
```

| 请求头 | 必需 | 说明 |
| --- | --- | --- |
| `Authorization` | 是，推荐方式 | `Bearer ` 后填写本平台 Key |
| `Content-Type` | 提交 JSON 时是 | `application/json` |
| `Accept` | 否 | 查询使用 `application/json`；下载可使用 `video/mp4` |
| `Idempotency-Key` | 视频分组建议使用 | 最长 256 字节。同一把本站 Key 重试同一请求时复用该值，提交新任务时换新值 |
| `x-api-key` / `x-goog-api-key` | 可替代鉴权 | 网关兼容这两种请求头；建议统一用 Bearer，不同时发送多套凭据 |

不要把 Key 写到 URL 的 `key` 或 `api_key` 查询参数；当前网关会拒绝此方式。浏览器 `<video src="…">` 无法直接携带 Bearer 请求头，前端应先用 `fetch` 下载 Blob，再创建对象 URL 播放。

### 开始前确认

- Key 已启用并绑定到正确分组，分组允许媒体生成。
- 先查询视频模型目录，确认 Key 有权使用目标模型。
- 先获取报价，确认所选模型及分辨率有价格。
- 素材 URL 必须能被上游访问；本机文件路径、`localhost`、登录后才能打开的图片链接不能直接作为上游素材。
- 查询、下载、历史请求使用**创建任务时的同一个 Key**。同一用户的其他 Key 也不能直接读取该任务。
- **请立即保存任务号。**「视频分组参数」列出的模型暂不进入 `GET /v1/videos/tasks` 历史列表，恢复时需要原任务号。

### 最小调用示例

以下命令适用于 Bash / zsh；Windows PowerShell 可使用“完整调用示例”中的 Python / Node.js 示例。

```bash
export SUB2API_BASE_URL='https://api.zicc.cc'
export SUB2API_API_KEY='YOUR_SUB2API_KEY'

curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/videos" \
  -H "Authorization: Bearer $SUB2API_API_KEY" \
  -H 'Content-Type: application/json' \
  --data '{
    "model": "seedance-2.5",
    "prompt": "镜头缓缓掠过雨后的森林，晨光照亮树叶上的水珠",
    "seconds": 5,
    "size": "1280x720"
  }'
```

返回任务 ID 后，将下方的 `VIDEO_ID` 替换成响应中的 `id`。每 10～15 秒执行一次查询，等 `status` 为 `completed` 后再下载。若为 `failed`，查看 `error` 并停止轮询。

```bash
export VIDEO_ID='替换为本站返回的任务ID'
curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/videos/$VIDEO_ID" \
  -H "Authorization: Bearer $SUB2API_API_KEY"
```

```bash
curl --fail -sS "$SUB2API_BASE_URL/v1/videos/$VIDEO_ID/content" \
  -H "Authorization: Bearer $SUB2API_API_KEY" --output result.mp4
```

### 接口清单

| 方法 | 路径 | 用途 | 模型范围 |
| --- | --- | --- | --- |
| GET | `/v1/models?video_studio=1` | 当前 Key 的视频模型目录 | 当前 Key 可见的本站视频模型，含工作台兼容标记 |
| GET | `/v1/videos/pricing?model={model}` | 当前模型报价和计价单位 | 本指南模型 |
| POST | `/v1/videos` | 创建异步生成任务 | 视频分组、Omni、Grok |
| POST | `/v1/videos/generations` | 创建生成任务的兼容入口 | 同上；Grok 原生风格 |
| POST | `/v1/videos/edits` | 编辑已有视频 | Grok 标准模型，需上游支持 |
| POST | `/v1/videos/extensions` | 延长已有视频 | Grok 标准模型，需上游支持 |
| GET | `/v1/videos/{id}` | 查询任务状态 | 创建时的原 Key |
| GET | `/v1/videos/{id}/content` | 下载视频二进制 | 创建时的原 Key |
| GET | `/v1/videos/tasks?limit=10` | 查询该 Key 的任务历史 | 暂不包含「视频分组参数」列出的模型 |
| DELETE | `/v1/videos/tasks` | 清空该 Key 的历史列表 | 仅影响历史列表中的任务，无法取消生成 |

兼容路径还包括不带 `/v1` 的 `/videos…`，以及 `/v1/videos/generations/{id}`、`/v1/videos/edits/{id}`、`/v1/videos/extensions/{id}` 及其 `/content` 后缀。新客户端统一使用上表路径。

`pricing` 和 `tasks` 是保留路径，不要作为自定义任务 ID。任务 ID 由服务端返回，作为路径参数时应进行 URL 编码。

### 查询可用模型与价格

#### 视频模型目录

```bash
curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/models?video_studio=1" \
  -H "Authorization: Bearer $SUB2API_API_KEY"
```

示例响应（不同 Key 返回的列表不同）：

```json
{
  "object": "list",
  "data": [
    {"id": "seedance-2.5", "object": "model", "studio_compatible": true},
    {"id": "minimax-h3", "object": "model", "studio_compatible": true}
  ]
}
```

视频专用目录的 `data[].id` 是调用时填写的模型名。`studio_compatible` 只描述本站内置工作台是否有匹配的表单。值为 `false` 时仍可通过 API 调用；客户端不能据此判断模型是否接受参考图、视频或首帧。

#### 模型报价

```bash
curl --fail-with-body -sS \
  "$SUB2API_BASE_URL/v1/videos/pricing?model=happywan" \
  -H "Authorization: Bearer $SUB2API_API_KEY"
```

以 `happywan` 的 720p 档为例。以下数值只用于演示计算方式，实际价格以当前 Key 的报价为准。

```json
{
  "model": "happywan",
  "billing_model": "happywan",
  "billing_mode": "per_request",
  "pricing_source": "group",
  "rate_multiplier": 0.1,
  "tiers": {
    "720p": {"base_price": 0.5, "unit_price": 0.05, "configured": true},
    "reference-720p": {"base_price": 0.02, "unit_price": 0.002, "configured": true}
  }
}
```

按示例报价，生成一条 720p 视频的费用是 0.05 美元。若使用 3 秒参考视频，还需加 3 × 0.002 美元，合计 0.056 美元。使用 `happywan`、`seedance-2.0-fast` 或 `seedance-2.6-flash` 的参考视频前，确认对应清晰度的 `reference-` 档位也有报价。其他模型的计价方式见「计费与常见问题」。

| 字段 | 含义 |
| --- | --- |
| `billing_mode=per_request` | 清晰度档位的 `unit_price` 是单次生成价。参考视频每秒价另查 `reference-` 开头的档位 |
| `billing_mode=video` | `unit_price` 是每秒价；生成预估费用为单价 × 计费秒数 |
| `billing_mode=image` | 部分旧 Grok 价卡兼容模式；在视频报价中按次解释 |
| `billing_mode=token` | 没有可用的固定视频报价，不应在客户端自行推算成按次价格 |
| `base_price` | 价卡基础单位价格，美元 |
| `unit_price` | 已应用本次报价倍率的单位价格，美元；不要再乘一次 `rate_multiplier` |
| `pricing_source` | 可能为 `group`、`channel` 或 Grok 的 `default` |
| `configured` | 是否来自明确配置；Grok 默认价格可能为 `false`，不等于价格无效 |
| `billing_model` | 用于计费的模型标识，渠道映射后可能与请求名称不同 |

未配置的档位可能从 `tiers` 省略。明确返回 `unit_price: 0` 才是零价。

价格读取 Key 所属分组及关联渠道的实际价卡。模型广场中其他分组的价格不会自动套用到当前 Key。管理员保存价格后，可重新请求报价；无须重新创建 Key。

#### 查询单个模型的输入能力

```bash
curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/models/seedance-2.5?video_studio=1" \
  -H "Authorization: Bearer $SUB2API_API_KEY"
```

如果模型对象提供 `video_capabilities`，请先读取 `video_capabilities.request_format`、`duration_field`、`resolutions` 和 `inputs` 确定时长字段、分辨率及各类素材的字段路径。仅在明确支持文件上传时提交二进制附件。没有能力字段时请按「视频分组参数」中的模型示例提交 JSON。价格仍需单独查询。

| `request_format` | 模型与字段示例 | `file_upload` |
| --- | --- | --- |
| `reference_objects` | `happywan`、`happywan-seconds`、Seedance、PixVerse、`muse2` 使用 `reference_images[].image_url` 等对象字段 | `true` |
| `frame_urls` | Kling 4.5 Preview 使用 `image_url` 与 `last_frame_url` | `false` |
| `reference_urls` | `happywanJM`、MiniMax H3、`muse-video-2` 使用 `reference_images[]` 等字符串数组 | `false` |

以上格式的时长字段均为 `seconds`。用 `inputs` 中的 `field` 和 `max_items` 绑定每类输入，并按模型参数表校验素材总数与互斥关系。切换 Key 后请重新读取能力。若同名模型返回其他 `request_format`，请向管理员核对当前 Key 的分组和模型映射。

## 视频分组参数

以下模型使用同一个创建地址 `POST /v1/videos`。用授权的本站 Key 提交 `application/json`，由 `model` 决定字段格式。切换模型时无需填写 `group`、供应商名或上游 Key。先查 `GET /v1/models?video_studio=1` 与 `GET /v1/videos/pricing?model={model}`，确认该 Key 有目标模型和报价。

| 选择模型 | 使用的字段 | 查看参数与示例 |
| --- | --- | --- |
| `happywan`、`happywan-seconds` | `seconds`、`size` 或分辨率与比例、各类参考数组 | [HappyWan](#video-references) |
| `seedance-2.5`、`seedance-2.6` | 同上，可单独使用音频参考 | [Seedance](#video-references) |
| `seedance-2.0-fast` | 4～15 秒，可用图像或视频搭配音频，按条计费 | [Seedance 2.0 Fast](#video-sd-fast) |
| `seedance-2.6-flash` | 4～30 秒，固定 720p，可单独使用音频参考，按条计费 | [Seedance 2.6 Flash](#video-sd-flash) |
| `muse2` | 4～30 秒，支持单独指定尾帧、保留参考视频原声，参考素材为对象数组 | [Muse 2.0](#video-muse2) |
| `pixverse-v7` | 4～60 秒，固定画幅，帧模式仅支持首帧 | [PixVerse](#video-references) |
| `kling-4.5` | `image_url` 指定首帧，可加 `last_frame_url` 或单独发起预览升级 | [Kling 4.5 Preview](#video-kling) |
| `happywanJM` | `seconds`、`resolution`、`aspect_ratio`、参考链接数组 | [HappyWan JM](#video-jm) |
| `minimax-h3`、`minimax-h3-30s` | 图片和音频链接数组，可选 `with_sound` | [MiniMax H3](#video-h3) |
| `muse-video-2` | 5～30 秒，图片、视频、音频链接字符串数组，合计不超过 10 项 | [Muse Video 2](#video-muse) |

所有示例都是创建请求体。把示例中的 `https://example.com/…` 替换成可直接下载的公网文件地址，保持链接有效到任务处理结束。省略不用的字段。将环境变量 `SUB2API_API_KEY` 设为本站 Key，把请求体保存为 UTF-8 编码的 `request.json` 后运行以下命令，每次运行会提交一条新任务。

```bash
curl --fail-with-body -sS 'https://api.zicc.cc/v1/videos' \
  -H "Authorization: Bearer $SUB2API_API_KEY" \
  -H 'Content-Type: application/json' \
  --data-binary @request.json
```

### <a id="video-references"></a>HappyWan、Seedance、PixVerse 和 muse2

这组模型用对象描述每个参考素材。`muse2` 和 [`muse-video-2`](#video-muse) 是两个独立的模型 ID，参考素材格式、最低时长和计费规则各不相同。

要先试文生视频，可复制「快速开始与模型」里的最小请求，只把 `model` 改为 `muse2`、`seedance-2.0-fast` 或 `seedance-2.6-flash`。这三款都接受 5 秒、`1280x720`、仅带提示词的请求。提交前请按实际模型查价。

#### 时长与清晰度

| `model` | `seconds` 范围 | `resolution` 可选值 | 首尾帧与画幅 |
| --- | --- | --- | --- |
| `happywan` | 4～45 秒 | `480p`、`720p`、`1080p` | 首帧或首尾帧，支持 `adaptive` |
| `happywan-seconds` | 4～45 秒 | `480p`、`720p`、`1080p` | 与 `happywan` 相同 |
| `seedance-2.5` | 4～30 秒 | `480p`、`720p`、`1080p` | 首帧或首尾帧，支持 `adaptive` |
| `seedance-2.6` | 4～30 秒 | `720p`、`1080p`、`4k` | 首帧或首尾帧，支持 `adaptive` |
| `seedance-2.0-fast` | 4～15 秒 | `480p`、`720p` | 不支持首帧和尾帧，支持 `adaptive` |
| `seedance-2.6-flash` | 4～30 秒 | `720p` | 不支持首帧和尾帧，支持 `adaptive` |
| `muse2` | 4～30 秒，JSON 省略时为 10 秒 | `720p` | 纯首帧、纯尾帧或首尾帧，使用固定画幅 |
| `pixverse-v7` | 4～60 秒 | `480p`、`720p`、`1080p`、`2k` | 仅支持首帧，使用固定画幅 |

#### 创建字段

| 字段 | 类型与要求 | 填写方式 |
| --- | --- | --- |
| `model` | 必填，字符串 | 复制上表中的完整 ID |
| `prompt` | 字符串 | 文生必填。仅 `muse2` 提供图片、视频、首帧或尾帧时可省略。字符数见下方「素材上限」 |
| `seconds` | 整数 | JSON 中除 `muse2` 可省略外均必填。可写 `5` 或 `"5"`。兼容 `duration`，两者择一 |
| `size` | 字符串 | 填下表的完整尺寸，如 `"1280x720"`。也可改用下一行的一对字段 |
| `resolution` 和 `aspect_ratio` | 字符串 | 一起填写，如 `"720p"` 和 `"16:9"`。与 `size` 同时指定时须一致 |
| `reference_images` | 对象数组 | 每项为 `{"image_url":"https://example.com/scene.jpg"}`。也可单独使用 `reference_image_urls` 字符串数组 |
| `reference_videos` | 对象数组 | 每项为 `{"video_url":"https://example.com/move.mp4"}` |
| `reference_audios` | 对象数组 | 每项为 `{"audio_url":"https://example.com/beat.mp3"}`。`muse2` 不接受此字段 |
| `extra_parameters.keep_clip_sound` | 布尔值 | 仅 `muse2` 支持。传入参考视频时用 `"extra_parameters":{"keep_clip_sound":true}` 保留原声 |
| `first_frame` | 对象 | 首帧图片使用 `{"image_url":"https://example.com/start.jpg"}`。别名 `input_reference`、`image`，三者只选一个。Fast 和 Flash 均不支持 |
| `last_frame` | 对象 | 同首帧格式。`muse2` 可单独传尾帧。HappyWan、Seedance 2.5 和 2.6 须同时指定首帧。Fast、Flash 和 PixVerse 不支持尾帧 |
| `enable_audio` | 布尔值 | 默认合成声音，可省略或填 `true`，不接受 `false` |
| `mode` | 字符串 | 建议省略。显式指定时，`t2v` 用于无素材文生，`reference` 必须携带参考素材。帧模式下省略 |
| `metadata` | 对象 | 仅支持 `{"client_request_id":"order-0001"}`。业务号长 1～200 字符，不能包含斜线或换行。未传 `Idempotency-Key` 请求头时，本站用该业务号识别重复提交 |

- **文生视频**只传模型、提示词、时长和尺寸。
- **参考素材**用于引导角色、场景、动作或节奏，按类型分别放入数组。HappyWan 和 `seedance-2.0-fast` 需要至少一张图片或一段视频才能传音频。
- **帧模式**用于固定开头或结尾画面。首帧、尾帧均不可与三个参考数组、`reference_image_urls` 同时使用。
- 仅传表内字段。不要添加 `images`、顶层 `image_url`、`width`、`height`、`seed`、`n` 或 `watermark`。

#### 尺寸与画幅对照

先确认模型支持该列清晰度，再选择 `size`。例如 `seedance-2.6` 的竖屏 4K 可以写 `"size":"2160x3840"`，也可写 `"resolution":"4k","aspect_ratio":"9:16"`。

| `aspect_ratio` | 480p | 720p | 1080p | 2K | 4K |
| --- | --- | --- | --- | --- | --- |
| `16:9` | 854x480 | 1280x720 | 1920x1080 | 2560x1440 | 3840x2160 |
| `9:16` | 480x854 | 720x1280 | 1080x1920 | 1440x2560 | 2160x3840 |
| `4:3` | 640x480 | 960x720 | 1440x1080 | 1920x1440 | 2880x2160 |
| `3:4` | 480x640 | 720x960 | 1080x1440 | 1440x1920 | 2160x2880 |
| `1:1` | 480x480 | 720x720 | 1080x1080 | 1440x1440 | 2160x2160 |
| `21:9` | 1120x480 | 1680x720 | 2520x1080 | 3360x1440 | 5040x2160 |
| `adaptive` | adaptive-480p | adaptive-720p | adaptive-1080p | 不支持 | adaptive-4k |

`adaptive` 由参考素材决定画幅，实际尺寸以成片为准。显式传入 `mode` 和 `resolution` 时，若未指定尺寸或画幅，有参考图或视频会使用 `adaptive`，其他情况使用 `16:9`。PixVerse 和 `muse2` 不支持 `adaptive`，请明确指定上表六种固定比例之一或相应像素尺寸。

#### 素材上限

| 模型 | 提示词上限 | 图片 / 视频 / 音频上限 | 合计上限 | 每段时长 | 视频、音频各自的总时长上限 |
| --- | --- | --- | --- | --- | --- |
| `happywan`、`happywan-seconds` | 15,000 字符 | 50 / 10 / 10 | 70 | 1.8～45.2 秒 | 45.2 秒 |
| `seedance-2.5`、`seedance-2.6` | 10,000 字符 | 30 / 10 / 10 | 50 | 1.8～30.2 秒 | 30.2 秒 |
| `seedance-2.0-fast` | 5,000 字符 | 9 / 3 / 3 | 12 | 2～15 秒 | 15 秒 |
| `seedance-2.6-flash` | 5,000 字符 | 10 / 5 / 5 | 20 | 视频 1.8～30 秒，音频 2～30 秒 | 30 秒 |
| `pixverse-v7` | 10,000 字符 | 30 / 5 / 5 | 40 | 3～30 秒 | 30 秒 |
| `muse2` | 8,000 字符 | 16 / 3 / 0 | 19 | 视频 4～30 秒 | 视频 30 秒 |

HappyWan 的提示词超过 5,000 字符时，参考图片最多 45 张。帧模式下 `muse2` 最多 8,000 字符，其他支持帧模式的模型最多 5,000 字符。仅传参考音频适用于 `seedance-2.5`、`seedance-2.6`、`seedance-2.6-flash` 和 `pixverse-v7`。

除 `muse2` 外，图片或视频单边不超过 16,384 像素，总像素不超过 4,000 万。视频不超过 240 帧。所有素材合计不超过 512 MB。`muse2` 的图片和视频单边为 16～8,192 像素，总像素不超过 3,200 万，按单个文件限制大小。多素材请优先使用无需登录的 HTTPS 直链。

| 素材 | 链接格式 | 单个文件上限 | 内嵌 Base64 格式 |
| --- | --- | --- | --- |
| 图片 | PNG、JPEG、GIF、静态 WebP、8 位 RGB TIFF | `muse2` 25 MB，其他 200 MB | PNG、JPEG、GIF |
| 视频 | MP4、MOV | `muse2` 100 MB，其他 200 MB | MP4 |
| 音频 | MP3、WAV | 15 MB，`muse2` 不支持 | MP3、WAV |

内嵌时将 URL 替换为完整的 Data URI，如 `data:image/png;base64,…`。单个内嵌文件最多 32 MB，其中 `muse2` 图片最多 25 MB，音频最多 15 MB。整个 JSON 编码后最多 64 MiB，同时受本站网关的请求体上限约束。勿使用内网地址、分享页或含账号密码的链接。

#### HappyWan 参考图

```json
{
  "model": "happywan",
  "prompt": "参考图中的湖面映出晨光，画面缓慢拉远，水鸟起飞。",
  "seconds": 15,
  "resolution": "720p",
  "aspect_ratio": "16:9",
  "reference_images": [{"image_url": "https://example.com/lake.jpg"}]
}
```

#### HappyWan Seconds 首尾帧

```json
{
  "model": "happywan-seconds",
  "prompt": "从木门前推镜进入院落，最后对焦花坛。",
  "seconds": 6,
  "size": "720x1280",
  "first_frame": {"image_url": "https://example.com/door.jpg"},
  "last_frame": {"image_url": "https://example.com/garden.jpg"}
}
```

#### Seedance 2.5 图片、动作和声音参考

```json
{
  "model": "seedance-2.5",
  "prompt": "沿用图中角色，参考视频中的步伐，按音乐节奏向前走。",
  "seconds": 10,
  "size": "1280x720",
  "reference_images": [{"image_url": "https://example.com/actor.jpg"}],
  "reference_videos": [{"video_url": "https://example.com/walk.mp4"}],
  "reference_audios": [{"audio_url": "https://example.com/beat.mp3"}]
}
```

#### Seedance 2.6 竖屏 4K

```json
{
  "model": "seedance-2.6",
  "prompt": "从树根沿树干向上摇镜，穿过树冠看到蓝天。",
  "seconds": 8,
  "resolution": "4k",
  "aspect_ratio": "9:16"
}
```

#### <a id="video-sd-fast"></a>Seedance 2.0 Fast · 图片和音频参考

用 `reference_images` 传普通参考图，不传 `first_frame`、`last_frame` 及其别名。参考音频须搭配图片或视频。图、视频、音频分别最多 9、3、3 项，且合计最多 12 项。例如，已有 9 张图和 2 段视频时，最多还能加 1 段音频。

```json
{
  "model": "seedance-2.0-fast",
  "prompt": "沿用图中的纸船造型，纸船随鼓点在水面轻轻起伏。",
  "seconds": 8,
  "resolution": "480p",
  "aspect_ratio": "adaptive",
  "reference_images": [{"image_url": "https://example.com/boat.png"}],
  "reference_audios": [{"audio_url": "https://example.com/drums.wav"}]
}
```

本例按 480p 收一条生成费。如果再加 3 秒参考视频，还会加收 3 × `reference-480p` 每秒价。使用 720p 时改查 `720p` 和 `reference-720p`。

#### <a id="video-sd-flash"></a>Seedance 2.6 Flash · 仅音频参考

固定使用 `720p`，支持六种固定比例和 `adaptive`。可单独传参考音频，也可组合图片、视频和音频。图片用 `reference_images`，不支持首帧或尾帧。下例按 720p 收一条生成费，只有传入 `reference_videos` 才会另计 `reference-720p` 参考秒费。

```json
{
  "model": "seedance-2.6-flash",
  "prompt": "跟随雨滴落下的节奏，镜头从树叶上的水珠慢慢移向屋檐。",
  "seconds": 12,
  "resolution": "720p",
  "aspect_ratio": "9:16",
  "reference_audios": [{"audio_url": "https://example.com/rain.mp3"}]
}
```

#### <a id="video-muse2"></a>Muse 2.0 · 参考视频原声与纯尾帧

`muse2` 固定输出 720p 有声视频。选用 `16:9`、`9:16`、`4:3`、`3:4`、`1:1` 或 `21:9`。普通参考模式允许最多 16 张图片和 3 段视频。每段视频须满 4 秒，总时长不超过 30 秒。短于 4 秒的参考视频会被拒绝，不计生成费。

**保留参考视频原声。** 传 `reference_videos` 和布尔值 `extra_parameters.keep_clip_sound`。不要传独立的 `reference_audios`。若下例的参考视频长 6 秒，成片长 8 秒，合计按 14 秒收取 720p 费用。

```json
{
  "model": "muse2",
  "prompt": "沿用照片中摊位的布局，镜头跟随人群穿过早市，保留现场叫卖声。",
  "seconds": 8,
  "resolution": "720p",
  "aspect_ratio": "16:9",
  "reference_images": [{"image_url": "https://example.com/stall.jpg"}],
  "reference_videos": [{"video_url": "https://example.com/market.mp4"}],
  "extra_parameters": {"keep_clip_sound": true}
}
```

**只指定尾帧。** 下例有视觉素材，可以省略 `prompt`。JSON 省略 `seconds` 时生成 10 秒。只指定首帧时将 `last_frame` 换成 `first_frame`，也可以同时传两个帧对象。帧模式下请移除所有参考数组。

```json
{
  "model": "muse2",
  "size": "720x1280",
  "last_frame": {"image_url": "https://example.com/sunset.jpg"}
}
```

#### PixVerse V7 纯首帧

```json
{
  "model": "pixverse-v7",
  "prompt": "从这张街景开始，路灯依次亮起，镜头平稳向前。",
  "seconds": 5,
  "size": "2560x1440",
  "first_frame": {"image_url": "https://example.com/street.jpg"}
}
```

#### 本地文件上传

本小节使用 `reference_objects` 的模型也接受 `multipart/form-data`。使用 `curl -F` 时由客户端生成 `Content-Type` 和表单边界。以下示例从本地读取首帧文件。

```bash
curl --fail-with-body -sS 'https://api.zicc.cc/v1/videos' \
  -H "Authorization: Bearer $SUB2API_API_KEY" \
  -F 'model=seedance-2.5' \
  -F 'prompt=镜头平稳推进，湖面出现细小的涟漪。' \
  -F 'seconds=5' \
  -F 'size=1280x720' \
  -F 'input_reference=@./first.jpg'
```

- `model` 必填。仅 `muse2` 带视觉素材时可省略 `prompt`。表单省略时长时默认 4 秒，包括 `muse2`。省略尺寸和比例时默认 `720x1280`。可用 `size` 或 `resolution` 和 `aspect_ratio`，`ratio=keep_ratio` 表示 `adaptive`，不适用于 `muse2` 和 PixVerse。
- 声音开关 `enable_audio` 或 `generate_audio` 只接受 `true`。`muse2` 需要保留原声时，请使用上方 JSON 示例。
- 支持帧模式的模型可用 `input_reference`、`first_frame` 或 `image` 指定首帧，用 `last_frame` 指定尾帧。多个 `image` 文件会作为参考图片处理。`seedance-2.0-fast` 和 `seedance-2.6-flash` 请直接使用 `reference_images` 传参考图。
- 参考素材使用可重复的 `reference_images`、`reference_videos`、`reference_audios` 表单项，也可分别用 `images`、`videos`、`audios`。支持带 `[]` 的字段名，每项写一个文件或一个链接。
- 文件只接受 PNG、JPEG、GIF、MP4、MP3、WAV，大小限制与内嵌 Base64 相同。原始表单和转为 JSON 的请求均不得超过 64 MiB，网关限制更小时以网关为准。

### <a id="video-kling"></a>Kling 4.5 Preview

`model` 使用 `kling-4.5`。新建任务需要 `prompt`，升级预览需要 `draft_task_id`。两种请求分开发送。

| 字段 | 新建任务的取值和限制 |
| --- | --- |
| `prompt` | 必填，最多 16,000 个字符且不超过 16,000 tokens |
| `seconds` | 3～45 的整数，默认 5 |
| `resolution` | `480p` 预览或 `1080p` 高清，默认 `480p` |
| `aspect_ratio` | `16:9`、`9:16`、`1:1`、`3:4`、`4:3`、`21:9`、`auto`。文生默认 `16:9`，带首帧默认 `auto` |
| `image_url` | 首帧图片的 HTTPS 链接字符串，JPG 或 PNG，最多 30 MB |
| `last_frame_url` | 尾帧图片的 HTTPS 链接字符串，格式与大小限制同首帧，需同时传 `image_url` |

文生视频时省略两个图片字段，单首帧时只传 `image_url`。不支持 WebP、参考数组、视频或音频输入。成片默认带声音，不能关闭。

#### 首尾帧预览

```json
{
  "model": "kling-4.5",
  "prompt": "纸船从河岸缓缓漂向石桥，镜头跟随纸船。",
  "resolution": "480p",
  "seconds": 5,
  "aspect_ratio": "auto",
  "image_url": "https://example.com/river.jpg",
  "last_frame_url": "https://example.com/bridge.png"
}
```

#### 升级到 1080p

保留已完成的 480p 预览的**本站任务 ID**。在 14 天内使用原 Key 再发一次 `POST /v1/videos`，将原 ID 填入 `draft_task_id`。按下面的三个字段提交，省略提示词和素材。如果需要补充 `seconds`，请使用原预览的时长。升级沿用预览时长，返回一个新任务 ID，单独查询和下载。5 秒预览升级后，分别按 5 秒的 480p 和 5 秒的 1080p 计费。

```json
{
  "model": "kling-4.5",
  "draft_task_id": "video_job_00000000-0000-4000-8000-000000000001",
  "resolution": "1080p"
}
```

### <a id="video-jm"></a>HappyWan JM

`model` 使用 `happywanJM`，末尾 `JM` 大写。下面三类素材都使用**链接字符串数组**，例如 `["https://example.com/scene.jpg"]`。与 `happywan` 和 `happywan-seconds` 的图片对象写法不同。文生视频时直接省略三个参考数组。

| 字段 | 内容 |
| --- | --- |
| `prompt` | 必填，最多 5,000 个字符 |
| `seconds` | 4～45 的整数，默认 5 |
| `resolution` | `480p`、`720p`、`1080p`，默认 `720p` |
| `aspect_ratio` | `16:9`、`9:16`、`1:1`、`3:4`、`4:3`、`21:9`，默认 `16:9` |
| `reference_images` | 最多 50 张图片 |
| `reference_videos` | 最多 10 段视频 |
| `reference_audios` | 最多 10 段音频 |

三类合计最多 50 项。使用公开 HTTPS 链接，省略首尾帧与声音开关。例如 40 张图、6 段视频、4 段音频正好达到上限。

带参考视频时，本站会在提交前读取每个视频的时长，先求和再向上取整，按结果预留参考费用。如果无法测量任意一段视频的时长，本站不会向上游提交。请检查链接是否可直接下载、视频容器是否完整，再重试。

```json
{
  "model": "happywanJM",
  "prompt": "参考照片中的河道，沿用视频的运镜速度，配合背景音乐移动。",
  "seconds": 12,
  "resolution": "720p",
  "aspect_ratio": "16:9",
  "reference_images": ["https://example.com/river.jpg"],
  "reference_videos": ["https://example.com/pan.mp4"],
  "reference_audios": ["https://example.com/music.mp3"]
}
```

### <a id="video-h3"></a>MiniMax H3

`minimax-h3` 与 `minimax-h3-30s` 使用相同字段。需要超过 15 秒的成片时选择后者。以 `30s` 结尾的模型允许自选时长，生成 30 秒时仍需显式填写 `"seconds":30`。

| 字段 | 内容 |
| --- | --- |
| `prompt` | 必填，最多 5,000 个字符 |
| `seconds` | 整数，默认 5。`minimax-h3` 支持 3～15 秒，`minimax-h3-30s` 支持 3～30 秒 |
| `resolution` | `480p`、`768p`、`1088p`、`1440p`、`1536p`，默认 `768p`。注意高清档是 `1088p` |
| `aspect_ratio` | `16:9` 或 `9:16`，默认 `16:9` |
| `with_sound` | 布尔值，默认 `true`。关闭声音用 `false` |
| `reference_images` | 最多 9 个图片链接组成的字符串数组 |
| `reference_audios` | 最多 3 个音频链接组成的字符串数组 |

这两款均不支持参考视频、首帧或尾帧字段。推荐使用公开 HTTPS 直链，也可在数组中传完整的 Base64 Data URI，图片支持 JPEG、PNG、WebP，音频支持 MP3、WAV。纯文生省略图片和音频数组。

#### H3 图像和音频参考

```json
{
  "model": "minimax-h3",
  "prompt": "沿用图中木屋的外观，镜头随音乐节拍切换远景和近景。",
  "seconds": 8,
  "resolution": "768p",
  "aspect_ratio": "9:16",
  "with_sound": true,
  "reference_images": ["https://example.com/cabin.jpg"],
  "reference_audios": ["https://example.com/beat.wav"]
}
```

#### H3 30s 静音文生视频

```json
{
  "model": "minimax-h3-30s",
  "prompt": "固定机位记录一座小城从清晨到傍晚的光影变化。",
  "seconds": 30,
  "resolution": "1088p",
  "aspect_ratio": "16:9",
  "with_sound": false
}
```

### <a id="video-muse"></a>Muse Video 2

`model` 使用 `muse-video-2`。素材均使用公开 HTTPS 链接的字符串数组，纯文生可省略全部数组。请勿传首尾帧字段和声音开关。需要单独锁定尾帧或保留参考视频原声时，请查阅 [`muse2`](#video-muse2) 的对象数组示例。

| 字段 | 内容 |
| --- | --- |
| `prompt` | 必填，最多 4,000 个字符 |
| `seconds` | 5～30 的整数，默认 5 |
| `resolution` | 固定 `720p` |
| `aspect_ratio` | `16:9` 或 `9:16`，默认 `16:9` |
| `reference_images` | 最多 10 张图片 |
| `reference_videos` | 最多 5 段 MP4 视频 |
| `reference_audios` | 最多 5 段 MP3 或 WAV 音频 |

图片、视频和音频**合计最多 10 项**。例如 8 张图片、1 段视频和 1 段音频可以一起提交，再加一项就会超限。

```json
{
  "model": "muse-video-2",
  "prompt": "帆船横穿海湾，按照参考视频的方式移动镜头，配合音乐节奏。",
  "seconds": 10,
  "resolution": "720p",
  "aspect_ratio": "16:9",
  "reference_images": ["https://example.com/bay.jpg"],
  "reference_videos": ["https://example.com/movement.mp4"],
  "reference_audios": ["https://example.com/music.mp3"]
}
```

## 无限画布接入

在[无限画布](https://canvas.best/)的自定义渠道中选择视频用途及「Videos 协议视频」。服务地址填写签发本站 Key 的站点基址，例如 `https://api.zicc.cc/v1`。创建请求的完整地址应为 `https://api.zicc.cc/v1/videos`。

1. 填入本站 Key，拉取可用模型，选择 `seedance-2.5`。手动添加时请保持模型 ID 完整。
2. 建立一个视频节点，选择 5 秒、16:9、720p，输入提示词。以下 JSON 可在支持自定义请求的客户端中复现同一组参数。
3. 提交一次，记录返回的 `id`。若已有任务号，恢复查询即可，重新生成会创建另一笔任务。

```json
{
  "model": "seedance-2.5",
  "prompt": "晨光下，一艘小船缓缓驶过平静的湖面。",
  "seconds": 5,
  "size": "1280x720"
}
```

### 绑定素材

| 模型 | 图像输入 | 视频和音频 |
| --- | --- | --- |
| HappyWan、Seedance 2.5 和 2.6、PixVerse | 普通图片用 `reference_images[].image_url`。首帧用 `first_frame.image_url`，与参考素材互斥 | `reference_videos[].video_url`、`reference_audios[].audio_url` |
| `seedance-2.0-fast`、`seedance-2.6-flash` | 仅 `reference_images[].image_url`，不绑定首尾帧 | `reference_videos[].video_url`、`reference_audios[].audio_url`。Fast 传音频时须带图或视频 |
| `muse2` | `reference_images[].image_url`。帧模式单独绑定 `first_frame.image_url`、`last_frame.image_url` 中的一项或两项 | `reference_videos[].video_url`，可用 `extra_parameters.keep_clip_sound` 保留原声，不支持独立音频 |
| Kling 4.5 Preview | `image_url` 首帧，可加 `last_frame_url` 尾帧 | 不支持 |
| `happywanJM`、`muse-video-2` | `reference_images[]` 链接字符串 | `reference_videos[]`、`reference_audios[]` 链接字符串 |
| 两款 MiniMax H3 | `reference_images[]` 链接字符串 | 仅 `reference_audios[]` 链接字符串 |

画布显示「未确认，尚未提交」时，先检查是否已发出 `POST /v1/videos`。若模板固定使用了不同的素材字段、分辨率或文件上传方式，请选择支持自定义请求体的模式，或复制「视频分组参数」中的对应 JSON 直接调用。图片参考与首帧有不同含义，不能用图片 URL 自动推断。

- 如果浏览器报 CORS 预检失败，让站点管理员在 `cors.video_allowed_origins` 添加画布来源 `https://canvas.best` 并使配置生效。专用许可覆盖 `POST /v1/videos`、`GET /v1/models`、`GET /v1/videos/…` 及相应 `OPTIONS`，包括报价、状态和下载。
- 浏览器自建播放器先带 Bearer 请求头用 `fetch` 获取成片 Blob，再用对象 URL 播放。画布已经取得 ID 时，刷新或恢复查询只需原 ID 和原 Key。

## Gemini Omni 参数

### 模型选择

“已有适配”表示本平台明确处理该模型参数和任务生命周期；“依赖上游”表示网关可以保留相关 JSON 字段，但实际能力取决于所选上游。

| 项目 | `gemini-omni-1.2-flash` | `grok-imagine-video` | `grok-imagine-video-1.5` |
| --- | --- | --- | --- |
| 本平台账户协议 | Gemini API Key | Grok | Grok |
| 文生视频 | 已有适配 | 支持 | 最新官方支持；现工作台文生选项与上游版本可能有差异，API 见“Grok 生成与编辑”栏目 |
| 单图生视频 | 首帧 | `image` | `image` |
| 首尾帧 | 已有适配 | 官方不支持 | 官方支持，依赖上游透传 |
| 参考图片 | 最多 10 张 | 官方最多 7 张 | 官方最多 14 张 |
| 参考视频 | 最多 3 段，用于动作/镜头参考 | 使用独立编辑/延长接口 | 不等同于 Omni 的 `video_references` |
| 声音参考 | 无已适配字段 | 官方不支持 | 官方最多 3 个声音参考，权限限制见“Grok 生成与编辑”栏目 |
| 中间关键帧 | 无已适配字段 | 官方不支持 | 官方最多 4 个，依赖上游透传 |
| 新生成时长 | 3–15 秒，默认 5 | 1–15 秒，默认 8；参考图模式最多 10 秒 | 1–15 秒，默认 8 |
| 分辨率 | 360p / 720p / 1080p / 4K | 480p / 720p | 文/单图最高原生 1080p；参考模式最高 720p |
| 视频编辑/延长 | 不支持独立端点 | 官方支持，本平台有路由 | 官方不支持 |
| 随机种子 | 已有适配 | 当前官方生成参数未列出 | 当前官方生成参数未列出 |
| 价格 | 当前分组/渠道价卡，按次或按秒 | 原分组视频价及明确模型价卡 | 原分组视频价及明确模型价卡 |

别名说明：

- Omni 也支持 `gemini-omni-flash`、`gemini-omni-1.2`、`omni-1.2` 和 `omni-featured`。提交时填写当前 Key 的模型目录返回的名称。
- `svggrok-imagine-video-1.5` 是站点兼容的已配置名称，不是 xAI 官方标准模型名。需由管理员配置上游映射；本平台按 1.5 家族提供工作台选项与默认计费规则。
- xAI 官方还列出 `grok-imagine-video-1.5-lite`。本指南不把它列为当前工作台默认支持模型；仅在管理员另行配置并验证后使用，不能从官方存在该名称推断当前 Key 可用。

### 创建字段

使用 `POST /v1/videos`，请求体为 JSON 对象。

| 参数 | 类型 | 默认值 | 可用值与限制 |
| --- | --- | --- | --- |
| `model` | string，必填 | 无 | 本站识别 `gemini-omni-1.2-flash`、`gemini-omni-flash`、`gemini-omni-1.2`、`omni-1.2`、`omni-featured`。选择当前 Key 目录返回的名称 |
| `prompt` | string，必填 | 无 | 非空；描述画面、动作、镜头、对白、环境声 |
| `duration` | integer | `5` | 3–15；推荐字段 |
| `seconds` | integer 或数字字符串 | 不单独设置 | `duration` 的兼容别名，如 `15` 或 `"15"`；同时传入时必须一致 |
| `resolution` | string | `720P` | `360P`、`720P`、`1080P`、`4K`，大小写均可 |
| `aspect_ratio` | string | `16:9` | `16:9`、`9:16`、`auto`；不支持 `1:1` 等其他比例 |
| `image_size` | string / `[width,height]` / object | 由分辨率、画幅推导 | 档位字符串或精确尺寸；详见下一节 |
| `size` | 同 `image_size` | 不单独设置 | 兼容别名；同时提供时不能冲突 |
| `first_frame` | string，兼容 URL 对象 | 无 | 首帧图片 URL 或 base64 data URI |
| `last_frame` | string，兼容 URL 对象 | 无 | 尾帧；必须同时提供首帧 |
| `image` | string / URL object | 无 | 单首帧别名 |
| `input_reference` | string / URL object | 无 | 单首帧兼容别名；不是 multipart 文件参数 |
| `image_references` | array | 无 | 最多 10 张参考图，元素推荐使用 URL/data URI 字符串 |
| `image_urls` | array | 无 | `image_references` 的别名 |
| `reference_images` / `images` | array | 无 | 平台兼容的参考图别名，计入同一个 10 张上限 |
| `video_references` | array | 无 | 最多 3 段视频参考，用于动作/镜头；元素推荐 URL/data URI 字符串 |
| `video_urls` | array | 无 | 视频参考数组别名，计入同一个上限 |
| `video_url` | string / URL object | 无 | 单条视频参考别名，计入 3 段上限 |
| `seed` | integer | 不传即由上游决定 | −9223372036854775808 至 9223372036854775807，`0` 有效；JavaScript 建议限定在 ±9007199254740991 内 |
| `n` | integer | `1` | 仅允许 `1`；多条视频请创建多个任务 |

`seed` 是随机种子：相同提示词、参数、种子有助于得到相近结果，但不保证完全一致。通常省略即可。`null` 或省略 seed 表示未指定；不要用 `0` 表示“随机”。

整数请使用普通 JSON 整数字面量，例如 `5`、`42`。Omni 不接受用 `5.0` 或科学计数文本表示 `duration` / `seed`；`seed` 也不能是字符串。

### 分辨率与精确尺寸

| 分辨率 | `16:9` 横屏 | `9:16` 竖屏 |
| --- | --- | --- |
| 360P | `640x360` | `360x640` |
| 720P | `1280x720` | `720x1280` |
| 1080P | `1920x1080` | `1080x1920` |
| 4K | `3840x2160` | `2160x3840` |

同一精确尺寸的三种写法：

```json
{"image_size": "1920x1080"}
```

```json
{"image_size": [1920, 1080]}
```

```json
{"image_size": {"width": 1920, "height": 1080}}
```

- 也可写 `"image_size": "1080P"`，只指定分辨率档位。
- 精确尺寸会推导未显式提供的分辨率与画幅。若显式参数冲突，例如 `resolution=720p` 配 `1920x1080`，返回 400。
- `aspect_ratio=auto` 时建议省略 `size` 和 `image_size`；如果又指定精确尺寸，该尺寸会确定画幅。
- 只支持表中的固定尺寸，不支持任意宽高或正方形。

### 素材限制和互斥

1. **首尾帧模式**：`first_frame` 可单独使用；`last_frame` 需要 `first_frame`。
2. **参考模式**：接口可接收参考图、参考视频，或同时传最多 10 张参考图与 3 段参考视频。仅传一段视频的实测中，源片约 2 秒、申请输出 3 秒，任务因编辑时长不符被拒绝。遇到同类错误，先核对源片实际时长，再选与其匹配且模型支持的输出时长；这个 2 秒样本不能证明所有 Omni 模式都要求时长相同。
3. 首尾帧模式与参考模式互斥，不能同时提交。
4. `first_frame`、`image`、`input_reference` 同时出现时必须指向同一素材；推荐只传其中一个。
5. 各数组别名合并并按相同字符串去重；合并后仍不得超限，单个数组也不得超限。
6. 单个内嵌素材解码后最大 **20 MiB（20 × 1024 × 1024 字节）**。远程 URL 的真实文件大小由上游拉取时检查。
7. 图片 data URI 使用 `data:image/...;base64,...`；视频使用 `data:video/...;base64,...`。不能只传一段没有 MIME 前缀的 base64。
8. 使用可访问的 HTTP(S) 素材地址，地址中禁止包含用户名或密码。帧字段、两类参考数组的元素和单条 `video_url` 均可直接写字符串，也兼容 `{"url":"…"}`、`{"image_url":"…"}`、`{"image_url":{"url":"…"}}`。对象同时提供多个地址时优先读取 `url`。

### 完整请求示例

文生视频，15 秒、1080p、横屏：

```json
{
  "model": "gemini-omni-1.2-flash",
  "prompt": "雨后城市夜景，镜头平稳跟随一辆红色电车，地面反射霓虹灯，伴随轻微雨声",
  "duration": 15,
  "resolution": "1080P",
  "aspect_ratio": "16:9",
  "image_size": "1920x1080",
  "seed": 42
}
```

首尾帧图生视频：

```json
{
  "model": "gemini-omni-1.2-flash",
  "prompt": "镜头缓缓推进，人物自然转身，从首帧过渡到尾帧",
  "duration": 10,
  "resolution": "720p",
  "aspect_ratio": "9:16",
  "first_frame": "https://assets.example.com/start.jpg",
  "last_frame": "https://assets.example.com/end.jpg"
}
```

多参考图与视频：

```json
{
  "model": "gemini-omni-1.2-flash",
  "prompt": "保持参考图中的人物和服装，参考视频的运镜方式，在海边缓缓行走",
  "duration": 15,
  "resolution": "4K",
  "aspect_ratio": "auto",
  "image_references": [
    "https://assets.example.com/person.jpg",
    "https://assets.example.com/clothes.png"
  ],
  "video_references": ["https://assets.example.com/camera.mp4"]
}
```

以上素材域名是占位符，需要替换成真实可访问的文件。

## Grok 生成与编辑

向 `POST /v1/videos` 或 `POST /v1/videos/generations` 提交 JSON。使用当前 Key 目录中的 `grok-imagine-video`、`grok-imagine-video-1.5`，或平台为 1.5 配置的 `svggrok-imagine-video-1.5`。标准模型支持生成、编辑和延长，1.5 使用生成接口。参考声音、尾帧与关键帧等高级字段由所选上游接收并校验。

### 基础参数

| 参数 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `model` | string，本平台必填 | 无 | 目录返回的 Grok 视频模型 |
| `prompt` | string | 文生必填 | xAI 1.5 支持通过 `image`、`reference_images`、`last_frame` 或 `keyframes` 提供画面，在这些模式下可省略提示词。仅提供参考声音时建议显式描述画面。自定义上游可能要求所有请求都提供提示词 |
| `duration` | integer / 数字字符串 | 官方 `8` | 1–15 秒；标准模型参考图模式最多 10 秒；推荐 JSON 整数 |
| `seconds` | integer / 数字字符串 | 兼容字段 | 官方接受 `duration` 别名；本网关计费解析同时提供时优先 `seconds`，建议只传 `duration` |
| `resolution` | string | `480p` | 标准模型 `480p` / `720p`；1.5 文/单图额外支持 `1080p`；参考模式最高 `720p` |
| `aspect_ratio` | string | 文生通常 `16:9` | `1:1`、`16:9`、`9:16`、`4:3`、`3:4`、`3:2`、`2:3`、`21:9`、`5:2`；官方单图模式按输入图比例，忽略此字段 |
| `image` | object | 无 | `{"url":"https://…"}` 或 `{"url":"data:image/png;base64,…"}`；图片作为首帧 |
| `reference_images` | array of objects | 无 | 每项与 `image` 同形；作为人物/风格/内容参考，不固定为首帧 |
| `input_reference` | object | 无 | 官方 `image` 兼容名；本平台没有为它单独提取素材元数据，推荐使用 `image` |
| `generate_audio` | boolean | 官方默认 `true` | `false` 请求静音；官方生成指南有此字段，所核对 OpenAPI 版本尚未列出；需上游支持 |
| `user` | string | 无 | 官方支持的终端用户标识，建议使用不含直接个人信息的内部编号 |

Grok 官方素材图片格式为 JPEG、PNG、WebP。推荐使用 `image.url`；网关兼容部分 `image_url` 写法，但不要把 Omni 的字符串数组直接用于 Grok 的 `reference_images`。

Grok 本平台已识别的计费时长为 1–15 秒。即使某个代理接受更大的值，也不要用超限值调用本接口。标准模型没有正式的 1080p 生成能力；价卡里出现 1080p 价格不代表模型本身支持该分辨率。

### 参考图片

| 模型 | 图片上限 | 时长上限 | 分辨率上限 |
| --- | --- | --- | --- |
| `grok-imagine-video` | 7 张 | 10 秒 | 720p |
| `grok-imagine-video-1.5` | 14 张 | 15 秒 | 720p |

标准模型不要将 `image` 和 `reference_images` 混合；1.5 官方允许首帧、参考图、声音、尾帧与关键帧按其规则组合。不要套用 Omni 的“首尾帧与参考素材互斥”规则。

```json
{
  "model": "grok-imagine-video",
  "prompt": "保持第一张图中的人物和第二张图中的场景，拍摄自然行走的中景镜头",
  "reference_images": [
    {"url": "https://assets.example.com/character.jpg"},
    {"url": "https://assets.example.com/location.jpg"}
  ],
  "duration": 10,
  "resolution": "720p",
  "aspect_ratio": "16:9"
}
```

### 1.5 声音参考、首尾帧与关键帧

这些字段属于**官方能力、本网关 JSON 透传**。工作台目前未为每个字段提供控件；自定义 Grok 上游若尚未升级，可能拒绝请求。

| 参数 | JSON 形状 | 限制 |
| --- | --- | --- |
| `reference_audios` | `[{"voice_id":"eve"}]` | 最多 3 项；使用官方预设声音 ID；可不传参考图片而仅使用声音参考 |
| `reference_audios[].url` | `{"url":"https://…"}` 或音频 data URI | 与 `voice_id` 互斥；自定义音频最长 15 秒，官方目前需要特定合作权限，不能默认认为可用 |
| `image` | `{"url":"…"}` | 固定首帧；与尾帧/关键帧/参考素材组合时以官方上游规则为准 |
| `last_frame` | `{"url":"…"}` | 固定尾帧；**Grok 官方允许只传尾帧**，与 Omni 必须有首帧的规则不同 |
| `keyframes` | `[{"image":{"url":"…"},"timestamp_s":2.0}]` | 最多 4 个中间关键帧；`0 < timestamp_s < duration` |
| `keyframes[].timestamp_s` | number | 官方按 1/3 秒网格对齐，不能落在同一网格槽；建议按时间升序、间隔至少 1/3 秒 |

参考提示词可用 `<IMAGE_0>`、`<IMAGE_1>` 与 `<AUDIO_0>`、`<AUDIO_1>` 关联对应素材；同时提供固定首帧 `image` 时，它占用 `<IMAGE_0>`，参考图从 `<IMAGE_1>` 起。这里的 3 是同时使用的声音参考数量，不是预设声音总数。

预设声音的 `voice_id` 可填写以下名称，大小写不敏感。

```text
carina, zagan, helix, orion, luna, iris, altair, zenith,
perseus, helios, lux, kepler, rigel, cosmo, celeste, ursa,
sirius, lumen, castor, naksh, atlas, aurora, liora,
ara, eve, leo, rex, sal
```

实际可用于视频的集合受模型、上游版本与权限控制；官方遇到无效 ID 时会返回 400 并列出可用声音。未传 `reference_audios` 表示由模型生成音频，不代表默认指定了某个预设声音。

首尾帧与中间关键帧示例：

```json
{
  "model": "grok-imagine-video-1.5",
  "prompt": "镜头在三个构图之间平滑过渡，保持人物与环境一致",
  "image": {"url": "https://assets.example.com/start.jpg"},
  "keyframes": [
    {"image": {"url": "https://assets.example.com/middle.jpg"}, "timestamp_s": 4.0}
  ],
  "last_frame": {"url": "https://assets.example.com/end.jpg"},
  "duration": 8,
  "resolution": "720p",
  "aspect_ratio": "16:9"
}
```

参考图与预设声音示例：

```json
{
  "model": "grok-imagine-video-1.5",
  "prompt": "<IMAGE_0>中的人物面对镜头，用<AUDIO_0>的声音说：欢迎来到我们的工作室。",
  "reference_images": [{"url": "https://assets.example.com/person.jpg"}],
  "reference_audios": [{"voice_id": "eve"}],
  "duration": 8,
  "resolution": "720p",
  "aspect_ratio": "9:16"
}
```

Grok 默认可依据提示词生成声音和对白；需要静音可在支持该能力的上游使用 `"generate_audio": false`。没有核实到通用 `audio`、`fps`、`seed`、`negative_prompt`、`watermark` 控制项；不要假定其他视频服务的同名参数适用。

### 官方文件与输出存储参数：仅作进阶参考

| 字段 | 官方含义 | 本平台使用限制 |
| --- | --- | --- |
| `image.file_id` / 参考图 `file_id` | 使用 xAI Files API 的已上传图片；与 `url` 互斥 | 当前视频调用文档不提供稳定的跨账户 Files 工作流。文件必须属于实际被调度的上游账户；推荐使用 URL/data URI |
| `video.file_id` | 编辑/延长使用 xAI Files API 的已上传视频；与 `video.url` 互斥 | 与图片 `file_id` 有相同的账户归属限制，常规示例使用 `video.url` |
| `output.upload_url` | 上游将结果 HTTP PUT 到签名 URL | 可能改变上游返回与存储方式；本平台下载/保存路径依赖可取回的视频结果，未经站点验证不要用于常规任务 |
| `storage_options.filename` | 官方 Files 存储文件名，提供该对象时必填 | 同上，不等于本平台下载文件名 |
| `storage_options.expires_after` | 官方文件自动过期秒数，最大 2592000（30 天）；省略不自动过期 | 不控制本平台任务历史保留期 |
| `storage_options.public_url` | `true` 生成公开 URL，`false`/省略不生成；也可为 `{"expires_after":3600}` | 对象有效期 3600–2592000 秒；省略有效期时继承官方文件 TTL 或永久。不是本平台公开下载开关 |

这些字段可被视频 JSON 转发路径保留，但当前平台没有把它们作为经过端到端验证的存储功能提供。无需使用它们即可通过 `/content` 完成下载。

### 自定义代理的兼容字段

如当前通道使用 2KEN 兼容接口，创建视频时按以下规则转发。使用标准 xAI 通道时按前面的模型参数表提交即可。

| 字段 | 2KEN 通道的行为 |
| --- | --- |
| `seconds`、`duration` | 优先读取 `seconds`，其次读取 `duration`，向上游发送数字字符串 `seconds`。两者均省略时该通道发送 `"4"`。建议显式填写整数秒数 |
| `image_url`、`image`、`images`、`reference_images` | 依次取顶层 `image_url`、`image`、`images[0]`、`reference_images[0]` 中第一个有效地址，以单个 `image_url` 发送。需要多参考图时应选支持该能力的通道 |
| `aspect_ratio` | 转发 `1:1`、`16:9`、`9:16`、`4:3`、`3:4`、`3:2`、`2:3`。其他比例会从请求中移除 |
| `resolution`、`size` | 转发识别出的 `480p`、`720p`、`1080p` 档位。兼容 `480`/`sd`、`720`/`hd`、`1080`/`full_hd`/`full-hd`/`fhd`。未知档位和顶层 `size` 会从请求中移除，实际输出仍受模型限制 |

### Grok 视频编辑与延长

这两个接口使用 `grok-imagine-video`，需要 Grok 分组或实际路由到 Grok 的配置以及上游支持。视频分组和 Omni 通过各自的参考视频字段传入素材。

#### 编辑：`POST /v1/videos/edits`

| 参数 | 类型 | 要求 |
| --- | --- | --- |
| `model` | string | `grok-imagine-video` |
| `prompt` | string | 编辑要求；说明需要改变和保留的内容 |
| `video` | object | 推荐 `{"url":"https://…/source.mp4"}`；官方也支持视频 data URI |
| `user` | string | 可选用户标识 |
| `output` / `storage_options` | object | 官方输出存储扩展，嵌套参数与“官方文件与输出存储参数”小节相同；本平台常规调用不建议使用 |

官方输入最长 **8.7 秒**，MP4，支持 H.264/H.265/AV1 等编码。输出继承输入时长、画幅与分辨率，最高 720p。官方编辑接口**不支持**指定 `duration`、`aspect_ratio`、`resolution`；不要套用生成参数。

```bash
curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/videos/edits" \
  -H "Authorization: Bearer $SUB2API_API_KEY" \
  -H 'Content-Type: application/json' \
  --data '{
    "model": "grok-imagine-video",
    "prompt": "把背景改成雪山，保留人物、动作和镜头运动",
    "video": {"url": "https://assets.example.com/source.mp4"}
  }'
```

#### 延长：`POST /v1/videos/extensions`

| 参数 | 类型 | 要求 |
| --- | --- | --- |
| `model` | string | `grok-imagine-video` |
| `prompt` | string | 描述接下来发生什么 |
| `video` | object | 推荐 `{"url":"https://…/source.mp4"}`；输入长度 2–15 秒 |
| `duration` | integer | 延长部分 2–10 秒，官方默认 6；建议明确传入 |
| `output` / `storage_options` | object | 官方输出存储扩展，见“官方文件与输出存储参数”小节 |

输出保留原视频并拼接延长部分；例如输入 10 秒、`duration=5`，总输出为 15 秒。画幅与分辨率继承输入，最高 720p，不能指定 `aspect_ratio` 或 `resolution`。所核对的官方延长 schema 未列 `user`，不要直接复用编辑请求的全部字段。

```json
{
  "model": "grok-imagine-video",
  "prompt": "人物走出画面，镜头继续向上移动，展示远处的山峰",
  "video": {"url": "https://assets.example.com/source.mp4"},
  "duration": 5
}
```

**当前计费限制**：编辑和延长虽有透传路由，但共用的报价接口只接受模型名，没有“编辑/延长”、源视频长度或源分辨率参数。持久化任务计费主要保留提交时的生成参数，不能据此保证报价与官方编辑/延长的输入时长、总输出时长口径一致。按秒使用这两个操作前，应由站点确认计费规则；不要自行补官方不支持的参数来调整账单。常规文生/图生按“计费与常见问题”栏目计价。

## 任务查询与下载

### 完整调用顺序

1. 查询模型目录和报价。
2. 创建视频任务，保存 `id` / `request_id`。
3. 每 10～15 秒查询状态。
4. 成功后调用同一任务的 `/content` 下载。

视频分组返回 OpenAI 风格的视频对象。轮询 `status`，在 `completed` 时下载，在 `failed` 时读取 `error`。任务可凭创建响应中的 `id` 恢复，即使客户端已经退出，后台仍会跟踪该任务。

视频分组的创建响应示例（仅列出常用字段）

```json
{"id":"video_job_00000000-0000-4000-8000-000000000002","object":"video","status":"queued","model":"seedance-2.5"}
```

Grok 原生创建常见形状：

```json
{"request_id":"task_example"}
```

### 查询状态

```bash
export VIDEO_ID='这里填创建返回的任务ID'
curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/videos/$VIDEO_ID" \
  -H "Authorization: Bearer $SUB2API_API_KEY"
```

建议每 10～15 秒查询一次，并设整体等待上限，例如 10–20 分钟。达到客户端等待上限不代表任务已失败或取消，可稍后用同一 ID 恢复查询。

| 类别 | 客户端应兼容的状态 | 下一步 |
| --- | --- | --- |
| 处理中 | `pending`、`queued`、`processing`、`in_progress`、`running` | 继续查询 |
| 生成完成 | `done`、`completed`、`succeeded`、`success` | 调用 `/content` 下载 |
| 终止失败 | `failed`、`expired`、`cancelled`、`canceled`、`error` | 读取 `error`，停止轮询 |

Omni 的适配响应通常归一为 `pending/done/failed`，本地持久化结果和历史使用 `processing/completed/failed`。Grok 原生可能返回 `pending/done/expired/failed`。不要只判断单一的 `completed`。

视频分组完成后可读取以下字段。请保留本站任务号，即使响应中没有直链也可用 `/content` 下载。

```json
{
  "id": "video_job_00000000-0000-4000-8000-000000000002",
  "object": "video",
  "model": "seedance-2.5",
  "status": "completed",
  "progress": 100,
  "seconds": "5",
  "size": "1280x720",
  "resolution": "720p",
  "output_seconds": 5,
  "usage": {"state": "final", "seconds": 5, "reference_video_seconds": 0}
}
```

Omni 完成示例

```json
{
  "id": "task_example",
  "request_id": "task_example",
  "status": "done",
  "video": {"url": "/v1/videos/task_example/content"}
}
```

`progress`、`created_at`、`completed_at`、`model` 等字段取决于上游，不保证每次都有。时间戳为 Unix 秒。任务 ID 与响应头中的 `X-Request-Id` 不同：前者用于视频查询，后者用于单次 HTTP 请求排错。

| 查询响应字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` / `request_id` | string | 同一任务的标识；Grok 原生响应可能只返回 `request_id` |
| `status` | string | 按上述状态表处理 |
| `seconds` / `size` | string | 视频分组返回请求的秒数和尺寸。使用自适应画幅等情况时，`size` 可能为空 |
| `output_seconds` | number，可选 | 本次计费使用的生成秒数，可含小数。与创建时请求的 `seconds` 分开读取 |
| `resolution` | string | 视频分组的清晰度档，例如 `720p` |
| `usage` | object，可选 | `state` 为 `final` 时，可用 `seconds` 与 `reference_video_seconds` 核对生成秒数和计费参考秒数。缺失的值请勿视为 0 |
| `progress` | number，可选 | 上游提供的进度，不保证持续更新 |
| `video.url` | string，可选 | 完成后的地址，可能是本平台相对路径，也可能是上游地址；统一下载方式仍是 `/content` |
| `video.duration` | integer，可选 | Grok 上游可能提供的输出时长；视频分组和 Omni 不保证返回 |
| `video.respect_moderation` | boolean，可选 | Grok 上游内容审核结果字段；不是可由客户端关闭审核的请求参数 |
| `error` | object 或 string，可选 | 失败原因；对象常含 `code`、`message` |
| `created_at` / `completed_at` | integer，可选 | Unix 秒，字段是否出现取决于响应路径 |

不得把没有 `video.url` 的未知成功结构当成已下载；应调用内容接口并核对成功状态及视频内容。

### 下载视频

```bash
curl --fail -sS \
  "$SUB2API_BASE_URL/v1/videos/$VIDEO_ID/content" \
  -H "Authorization: Bearer $SUB2API_API_KEY" \
  -H 'Accept: video/mp4' \
  --output result.mp4
```

下载完整文件时确认 HTTP 200。响应的 `Content-Type` 可以是 `video/mp4`，也可以是 `application/octet-stream`。保存前请检查文件头，有 `Content-Length` 时还需核对字节数。下方 Python 和 Node.js 示例均在检查通过后才替换输出文件。

- 统一调用固定的本网关 `/content` 路径，不要把本平台 Key 发送到上游返回的其他域名。
- 首次下载可能同时拉取、保存或转换视频，因此会比普通文件下载耗时更长。一般按 MP4 接收，最终格式以 `Content-Type` 为准。
- `Range` 断点读取依赖已保存内容；首次下载可能返回完整 200，后续可能返回 206，不保证第一次就按范围返回。
- Omni 和 Grok 使用本站保存流程时，视频结果上限为 512 MiB。视频分组通过任务的 `/content` 接口读取上游媒体。
- `done` 表示生成完成；`content_available` 表示已保存可供访问的内容。两者不必同时出现，生成完成后仍应调用 `/content`。

### 历史记录

**本节的历史列表暂不收录「视频分组参数」中的模型。** 请在创建成功后立即保存本站 `id`，用原站点和原 Key 调用 `GET /v1/videos/{id}` 恢复查询。历史列表为空时也请先查原任务，避免重复生成。

```bash
curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/videos/tasks?limit=10" \
  -H "Authorization: Bearer $SUB2API_API_KEY"
```

`limit` 默认 10，最大 50；小于等于 0 时按 10。当前没有基于游标的翻页参数。

```json
{
  "object": "list",
  "data": [{
    "id": "task_example",
    "request_id": "task_example",
    "object": "video.generation.task",
    "status": "completed",
    "created_at": 1794000000,
    "completed_at": 1794000060,
    "expires_at": 1794604800,
    "metadata": {
      "operation": "text",
      "model": "gemini-omni-1.2-flash",
      "prompt": "雨后的森林",
      "resolution": "720p",
      "aspect_ratio": "16:9",
      "duration": 5,
      "seed": 0
    },
    "content_available": true,
    "content_type": "video/mp4",
    "byte_size": 1234567,
    "browser_playable": true,
    "billing_status": "charged"
  }],
  "retention_days": 7,
  "persistent_history": true
}
```

以上日期和文件大小仅为示例。保留期读取实际 `retention_days`，默认配置为 7 天；`persistent_history=true` 表示持久化历史可用，不代表上游 URL 或视频文件永久有效。历史只保留基本生成参数及 Omni seed，不保存可复用的全部参考素材。

`billing_status` 可能为 `pending`、`charged`、`not_charged`、`billing_failed`。列表读取本地记录，不等于主动向上游轮询所有任务；处理中任务应继续请求其状态端点。

### 清空历史

```http
DELETE /v1/videos/tasks
Authorization: Bearer YOUR_SUB2API_KEY
```

成功返回 `204 No Content`。这会清空当前 Key 的历史列表；持久化模式下主要是隐藏记录，非持久化模式会清理缓存记录。**它不是取消生成、退款或删除上游视频的接口。** 当前统一视频 API 未提供 `DELETE /v1/videos/{id}` 取消任务协议。

## 完整调用示例

以下示例使用 `seedance-2.5`，请求 5 秒的 720p 视频。示例先检查本 Key 的 `720p` 每秒报价。第一次运行会生成视频并产生费用。请保存任务 ID，后续用 `VIDEO_TASK_ID` 恢复。

切换模型时，请同时替换创建请求和报价查询中的模型 ID。`seedance-2.0-fast` 和 `seedance-2.6-flash` 应检查 `billing_mode=per_request`，单条生成价直接读取清晰度档位的 `unit_price`。传参考视频时再加对应的参考秒费。`muse2` 仍用按秒报价，计费秒数包括参考视频时长。

### 完整 Python 示例

使用 Python 3.10+，安装 `requests`。首次运行将创建一条生成任务；设置环境变量 `VIDEO_TASK_ID` 后只恢复该任务，不再次创建。环境变量 `SUB2API_BASE_URL` 只填站点根地址，示例会自动拼接 `/v1`。

```bash
python -m pip install requests
export SUB2API_BASE_URL="https://api.zicc.cc"
export SUB2API_API_KEY="YOUR_SUB2API_KEY"
# 可选的本地参考图，省略时使用文生视频
# export VIDEO_IMAGE_PATH="reference.png"
# 可选：恢复已有任务时设置，优先于创建
# export VIDEO_TASK_ID="video_job_00000000-0000-4000-8000-000000000002"
python video_example.py
```

保存下面代码为 `video_example.py`：

```python
import base64
import mimetypes
import os
import time
from datetime import datetime, timezone
from email.utils import parsedate_to_datetime
from pathlib import Path
from tempfile import NamedTemporaryFile
from urllib.parse import quote

import requests

BASE = os.getenv("SUB2API_BASE_URL", "https://api.zicc.cc").rstrip("/") + "/v1"
KEY = os.environ["SUB2API_API_KEY"]
SUCCESS = {"done", "completed", "succeeded", "success"}
FAILED = {"failed", "cancelled", "canceled", "expired", "error"}
TRANSIENT = {408, 409, 425, 429}
session = requests.Session()
session.headers.update({"Authorization": f"Bearer {KEY}"})

def check(response):
    if not response.ok:
        raise RuntimeError(f"HTTP {response.status_code}: {response.text[:1000]}")
    return response

def retry_delay(response, fallback):
    value = response.headers.get("Retry-After", "").strip()
    if not value:
        return fallback
    try:
        seconds = float(value)
    except ValueError:
        try:
            seconds = (parsedate_to_datetime(value) - datetime.now(timezone.utc)).total_seconds()
        except (ValueError, TypeError, OverflowError):
            return fallback
    return max(fallback, seconds)

def main():
    task_id = os.getenv("VIDEO_TASK_ID", "").strip()
    if not task_id:
        payload = {
            "model": "seedance-2.5",
            "prompt": "海边日落，浪花轻拍礁石，镜头平稳缓慢横移。",
            "seconds": 5,
            "aspect_ratio": "16:9",
            "resolution": "720p",
        }
        image_path = os.getenv("VIDEO_IMAGE_PATH", "").strip()
        if image_path:
            path = Path(image_path)
            mime = mimetypes.guess_type(path.name)[0]
            if mime not in {"image/png", "image/jpeg", "image/gif"}:
                raise ValueError("参考图请使用 PNG、JPEG 或 GIF")
            if path.stat().st_size > 20 * 1024 * 1024:
                raise ValueError("示例限制参考图不超过 20 MiB")
            encoded = base64.b64encode(path.read_bytes()).decode("ascii")
            payload["reference_images"] = [{"image_url": f"data:{mime};base64,{encoded}"}]

        price = check(session.get(
            f"{BASE}/videos/pricing", params={"model": "seedance-2.5"}, timeout=30
        )).json()
        tier = payload["resolution"]
        if price["billing_mode"] != "video" or tier not in price["tiers"]:
            raise RuntimeError(f"当前 Key 未提供 {tier} 按秒报价")
        print("预估费用 USD:", price["tiers"][tier]["unit_price"] * payload["seconds"], flush=True)

        # 创建 POST 只发一次。
        task = check(session.post(
            f"{BASE}/videos", json=payload, timeout=(15, 120)
        )).json()
        task_id = task.get("request_id") or task.get("id")
        if not task_id:
            raise RuntimeError(f"创建响应缺少任务 ID: {task}")
        print("请保存任务 ID:", task_id, flush=True)

    path_id = quote(task_id, safe="")
    started = time.monotonic()
    deadline = started + 30 * 60  # 客户端等待上限，可自行调整。
    while time.monotonic() < deadline:
        delay = 15 if time.monotonic() - started >= 300 else 10
        try:
            response = session.get(f"{BASE}/videos/{path_id}", timeout=(15, 60))
        except requests.RequestException as exc:
            print("查询暂时失败，将重试:", type(exc).__name__)
            time.sleep(delay)
            continue
        if response.status_code in TRANSIENT or response.status_code >= 500:
            print("查询暂时不可用:", response.status_code)
            wait = retry_delay(response, delay)
            response.close()
            time.sleep(min(wait, max(0, deadline - time.monotonic())))
            continue
        task = check(response).json()
        status = str(task.get("status", "")).lower()
        print("任务状态:", status, "进度:", task.get("progress", "未知"))
        if status in FAILED:
            raise RuntimeError(f"任务失败: {task.get('error', task)}")
        if status in SUCCESS:
            break
        time.sleep(delay)
    else:
        raise TimeoutError(f"停止等待；任务未取消。设置 VIDEO_TASK_ID={task_id} 可继续查询")

    # 构造本站下载地址，避免向外部 URL 发送本站 Key。
    output = Path("video.mp4")
    headers = {"Accept": "video/mp4, application/octet-stream", "Accept-Encoding": "identity"}
    partial = None
    try:
        with session.get(f"{BASE}/videos/{path_id}/content", headers=headers, stream=True,
                         timeout=(15, 600), allow_redirects=False) as response:
            mime = response.headers.get("Content-Type", "").split(";")[0].strip().lower()
            if response.status_code != 200 or mime not in {"video/mp4", "application/octet-stream"}:
                raise RuntimeError(f"未取得完整视频，HTTP {response.status_code}，类型 {mime}")
            expected = response.headers.get("Content-Length")
            with NamedTemporaryFile(dir=output.parent, suffix=".part", delete=False) as target:
                partial = Path(target.name)
                for chunk in response.iter_content(1024 * 1024):
                    target.write(chunk)
                if expected and target.tell() != int(expected):
                    raise RuntimeError("视频下载不完整，请用原任务号重试")
                target.seek(0)
                header = target.read(12)
                if len(header) < 12 or header[4:8] != b"ftyp":
                    raise RuntimeError("下载内容缺少 MP4 文件头")
        partial.replace(output)
    finally:
        if partial is not None:
            partial.unlink(missing_ok=True)
    print("已保存:", output.resolve())

if __name__ == "__main__":
    main()
```

本例只对查询做有限时间内的重试。下载中断时可以用 `VIDEO_TASK_ID` 重新运行；会查询和下载原任务，不会创建第二条视频。

### 完整 Node.js 示例

使用 Node.js 20+，不需要 OpenAI SDK。按 Python 示例设置站点地址和 Key，保存为 `video-example.mjs`，运行 `node video-example.mjs`。本例为文生视频。使用参考图时，在 `payload` 中添加 `reference_images` 图片对象数组。

```javascript
import { randomUUID } from 'node:crypto';
import { open, rename, rm } from 'node:fs/promises';

const base = (process.env.SUB2API_BASE_URL || 'https://api.zicc.cc').replace(/\/$/, '') + '/v1';
const key = process.env.SUB2API_API_KEY;
if (!key) throw new Error('请设置 SUB2API_API_KEY');
const headers = { Authorization: `Bearer ${key}` };
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
const success = new Set(['done', 'completed', 'succeeded', 'success']);
const failed = new Set(['failed', 'cancelled', 'canceled', 'expired', 'error']);

async function readJSON(response) {
  if (!response.ok) throw new Error(`HTTP ${response.status}: ${(await response.text()).slice(0, 1000)}`);
  return response.json();
}

function retryDelay(response, fallback) {
  const value = response.headers.get('Retry-After');
  if (!value) return fallback;
  const seconds = Number(value);
  const millis = Number.isFinite(seconds) ? seconds * 1000 : Date.parse(value) - Date.now();
  return Number.isFinite(millis) ? Math.max(fallback, millis) : fallback;
}

let taskId = (process.env.VIDEO_TASK_ID || '').trim();
if (!taskId) {
  const payload = {
    model: 'seedance-2.5', prompt: '海边日落，镜头缓慢平移。',
    seconds: 5, aspect_ratio: '16:9', resolution: '720p',
  };
  const price = await readJSON(await fetch(`${base}/videos/pricing?model=seedance-2.5`, {
    headers, signal: AbortSignal.timeout(30000),
  }));
  const tier = payload.resolution;
  if (price.billing_mode !== 'video' || !price.tiers?.[tier]) {
    throw new Error(`当前 Key 未提供 ${tier} 按秒报价`);
  }
  console.log('预估费用 USD:', price.tiers[tier].unit_price * payload.seconds);

  // 创建请求不自动重试。
  const task = await readJSON(await fetch(`${base}/videos`, {
    method: 'POST', headers: { ...headers, 'Content-Type': 'application/json' },
    body: JSON.stringify(payload), signal: AbortSignal.timeout(120000),
  }));
  taskId = task.request_id || task.id;
  if (!taskId) throw new Error('创建响应没有任务 ID');
  console.log('请保存任务 ID:', taskId);
}

const pathId = encodeURIComponent(taskId);
const started = Date.now();
let completed = false;
while (Date.now() - started < 30 * 60 * 1000) {
  const delay = Date.now() - started >= 300000 ? 15000 : 10000;
  let response;
  try {
    response = await fetch(`${base}/videos/${pathId}`, { headers, signal: AbortSignal.timeout(60000) });
  } catch {
    console.log('查询网络暂时不可用，稍后重试');
    await sleep(delay);
    continue;
  }
  if ([408, 409, 425, 429].includes(response.status) || response.status >= 500) {
    const wait = retryDelay(response, delay);
    await response.body?.cancel();
    await sleep(Math.min(wait, Math.max(0, 30 * 60 * 1000 - (Date.now() - started))));
    continue;
  }
  const task = await readJSON(response);
  const status = String(task.status || '').toLowerCase();
  console.log('状态:', status, '进度:', task.progress ?? '未知');
  if (failed.has(status)) throw new Error(`任务失败: ${JSON.stringify(task.error)}`);
  if (success.has(status)) { completed = true; break; }
  await sleep(delay);
}
if (!completed) throw new Error(`停止等待，任务未取消。设置 VIDEO_TASK_ID=${taskId} 可恢复`);

const response = await fetch(`${base}/videos/${pathId}/content`, {
  headers: { ...headers, Accept: 'video/mp4, application/octet-stream', 'Accept-Encoding': 'identity' },
  signal: AbortSignal.timeout(600000), redirect: 'error',
});
const mime = (response.headers.get('Content-Type') || '').split(';')[0].trim().toLowerCase();
if (response.status !== 200 || !response.body || !['video/mp4', 'application/octet-stream'].includes(mime)) {
  await response.body?.cancel();
  throw new Error(`未取得完整视频，HTTP ${response.status}，类型 ${mime}`);
}
const partial = `video.${randomUUID()}.part`;
const target = await open(partial, 'wx+');
try {
  for await (const chunk of response.body) await target.writeFile(chunk);
  const expected = response.headers.get('Content-Length');
  if (expected && (await target.stat()).size !== Number(expected)) {
    throw new Error('视频下载不完整，请用原任务号重试');
  }
  const header = Buffer.alloc(12);
  const { bytesRead } = await target.read(header, 0, 12, 0);
  if (bytesRead < 12 || header.toString('ascii', 4, 8) !== 'ftyp') {
    throw new Error('下载内容缺少 MP4 文件头');
  }
  await target.close();
  await rename(partial, 'video.mp4');
} finally {
  await target.close();
  await rm(partial, { force: true });
}
console.log('已保存 video.mp4');
```

Windows PowerShell 设置环境变量时使用 `$env:SUB2API_API_KEY="…"`、`$env:SUB2API_BASE_URL="…"`；Bash 示例中的 `export` 不能直接照搬到 PowerShell。使用 curl 时可明确调用 `curl.exe`。

### 通用 HTTP 与 SDK 注意事项

Omni 和 Grok 共用创建、查询、下载路径。切换模型时，按对应参数表修改请求体，并同步调整报价查询的模型和计费档位。

对照「视频分组参数」填写各模型请求体，只有明确列出文件上传的模型才可发送二进制附件。调用方可通过 HTTP JSON 直接发送扩展字段。

- 本文推荐 JSON HTTP 客户端，避免 SDK 模型类型限制。
- Omni 的 `seconds` 接受数字字符串。切换模型时请核对时长字段的名称和类型。
- xAI SDK 的 `image_url`、`last_frame_url`、`video_url` 或 Vercel SDK 的 `aspectRatio`、`frameImages`、`providerOptions` 属于 SDK 封装参数，**不是本文 HTTP JSON 的字段名称**。
- 使用 SDK 时须确认其 `base_url` 指向本平台、请求实际发往 `/v1/videos` 或对应路径、字段完整保留，并兼容本文任务状态。
- `pollTimeoutMs`、`poll_interval` 等通常属于客户端轮询设置，不应当作模型请求参数发送。

## 计费与常见问题

### 计费规则

使用同一把 Key 查 `GET /v1/videos/pricing?model={model}`，按清晰度读取 `tiers` 里的 `unit_price`。返回的单价已包含本站倍率。下表中的秒数由服务器核实，无需在请求中另填参考时长。

| 模型 | 生成费用 | 参考视频费用 |
| --- | --- | --- |
| `happywan` | 按成功任务收取对应分辨率的一次费用 | 另加参考视频总秒数 × 对应的参考秒价，查询 `reference-480p`、`reference-720p` 或 `reference-1080p` |
| `seedance-2.0-fast` | 按成功任务收一次 480p 或 720p 生成费 | 参考视频总秒数 × `reference-480p` 或 `reference-720p` 单价 |
| `seedance-2.6-flash` | 按成功任务收一次 720p 生成费 | 参考视频总秒数 × `reference-720p` 单价 |
| `muse2` | 生成秒数 × 720p 每秒单价 | 参考视频总秒数也按 720p 每秒单价结算 |
| `happywan-seconds`、`seedance-2.5`、`seedance-2.6`、`pixverse-v7` | 生成秒数 × 所选分辨率的每秒单价 | 参考视频总秒数也按同一秒价结算 |
| `happywanJM` | 生成秒数 × 每秒单价 | 将参考视频时长先求和，再向上取整到整秒，按同一秒价结算 |
| `kling-4.5`、两款 MiniMax H3 和 `muse-video-2` | 生成秒数 × 每秒单价 | 无额外参考秒费。Kling 预览与升级按两个任务分别结算 |

例如，生成 5 秒视频并使用 7.3 秒参考视频，`happywanJM` 按 5 + 8 = 13 秒结算。使用 `happywan` 时按一次生成费加 7.3 秒的参考费结算。视频分组的参考图片、首尾帧和音频不另计秒费。

Kling 4.5 Preview、`happywanJM`、两款 MiniMax H3 和 `muse-video-2` 的完成响应如果没有提供生成时长，本站按提交的整数秒数结算生成部分。这个规则只用于生成费用。

余额计费时，`happywanJM` 按本站提交前测得的参考视频总时长向上取整后预留参考费用，测量失败不会提交上游。`happywan`、`happywan-seconds`、Seedance、PixVerse 和 `muse2` 带参考视频时，按模型允许的最大参考时长预留参考费用，完成后按核实结果结算。若成片完成后仍无法核实用量，账单会进入核对流程。查询进度、重复下载同一任务不会生成新费用。

- 普通生成失败通常不收生成费；**Grok 明确的内容政策拒绝有单独规则**：当前代码对相应上游拒绝收取固定 `$0.10`，即使没有视频输出也可能产生费用，最终以使用记录为准。不要把所有失败一概理解成免费。
- 报价用于提交前预估，不是锁价凭证。服务端任务保留计费模型等元数据，实际费用查看用量记录；编辑/延长的特殊口径见“Grok 视频编辑与延长”小节。

### 错误码与排查

不同中间件或上游可能采用不同错误外层结构，客户端应至少兼容：

```json
{"error":{"type":"pricing_not_configured","message":"Configure a per-request or per-second price for this video model before generating"}}
```

```json
{"code":"API_KEY_REQUIRED","message":"API key is required"}
```

| HTTP / 类型 | 常见原因 | 处理 |
| --- | --- | --- |
| 400 `invalid_request_error` | 时长越界、缺 prompt、尺寸冲突、首尾帧与参考模式混用 | 按对应模型参数表修正 |
| 400 `api_key_in_query_deprecated` | 把 Key 放在查询参数中 | 改为 Bearer 请求头 |
| 401 | Key 缺失、无效或被停用 | 检查请求头和 Key 状态 |
| 403 `permission_error` | 分组无媒体权限、模型不在允许列表 | 检查 Key 所属分组及模型权限 |
| 403 `API_KEY_EXPIRED` 等 | Key 已过期或额度限制 | 检查 Key 有效期、额度和账户状态 |
| 404 `not_found_error` | 任务不存在、不属于当前 Key、路由/平台不支持 | 检查任务 ID、原 Key 及后台版本 |
| 404，报价路径返回 `Video request not found` / `Videos API is not supported…` | 前端已更新、后端仍为不包含报价接口的旧版本 | 更新后端；不是未配置价格 |
| 409 `video_not_ready` | 内容尚不能下载 | 继续查询原任务 |
| 409 `idempotency_error` | 视频分组重复使用幂等键，却修改了请求参数 | 恢复原请求时复用原参数。确需新建时使用新的幂等键 |
| 413 | JSON/base64 总请求体超过站点限制 | 减少素材体积或改用公开 URL |
| 429 | 并发/速率或上游限流 | 遵循 `Retry-After`，降低并发；GET 可稍后重试 |
| 503 `pricing_not_configured` / `video_pricing_unavailable` | 当前分组的模型或选定档位未配置价格 | 在对应模型广场价卡配置后重新报价 |
| 503 `video_no_eligible_account` 且 `error.submitted: false` | 创建请求尚未提交，当前缺少可调度资源 | 核对当前 Key 和模型，稍后重试或联系平台 |
| 502 / 5xx | 上游异常、内容拉取、存储或转码失败 | 保留任务 ID、HTTP `X-Request-Id` 和错误信息；先查已有任务 |

### 创建失败、提交待核对和恢复原任务

| 用户看到的结果 | 下一步 |
| --- | --- |
| 创建返回 HTTP 400 或 422，提示参数无效 | 检查模型、时长、尺寸、素材角色和 URL。例如 H3 不接受 `1280x720`。如果修改了请求参数，再次创建时使用新的幂等键 |
| 创建返回 HTTP 503，`error.code` 为 `video_no_eligible_account` 且 `error.submitted` 为 `false` | 本次创建尚未提交。核对模型权限，稍后重试，持续出现时联系平台检查可用账号 |
| 创建时超时或断线，尚未取得 ID | 如原请求使用了 `Idempotency-Key` 且该线路支持重放，用**原 Key、原幂等键、原参数**重试。没有幂等键或无法确认是否受理时，保留时间、模型和 HTTP 请求 ID，先联系平台核对 |
| 已有任务 ID，轮询超时、刷新页面或下载中断 | 用同一站点和 Key 查询 `GET /v1/videos/{id}`；完成后重新下载 `/content`。HTTP 409 `video_not_ready` 时先查任务状态 |
| 查询返回 `status: "failed"` 和 `error.code: "submission_unknown"` | 平台已记录任务，但提交结果待核对。保存本站任务 ID 并交给客服核查，等待核对结果再决定是否创建新任务 |
| 查询返回 HTTP 200，`status: "failed"`，`error.code: "video_submission_rejected"` | HTTP 200 表示本站成功查到记录。远端在生成前已明确拒绝本次提交，不会产生视频，也不扣生成费。请检查模型、素材组合及参数；无需继续轮询 |
| 已受理后返回 `status: "failed"`，`error.code: "video_generation_failed"` | 任务已开始处理但未成功生成视频。保留任务 ID 向平台查询失败原因，不要根据这个通用码猜测是素材、安全或计价问题 |

例如下面的 HTTP 503 响应明确表示本次请求还未提交。客户端可以用 `error.submitted === false` 判断这种情况：

```json
{
  "error": {
    "type": "video_no_eligible_account",
    "code": "video_no_eligible_account",
    "message": "Video generation capacity is temporarily unavailable.",
    "submitted": false
  }
}
```

持久化视频任务支持最长 256 字节的 `Idempotency-Key`。创建前生成这个值并随请求一起保存，成功返回后再记录 `id`。重放原请求时网关沿用原任务线路；同一幂等键搭配不同参数会返回 HTTP 409 `idempotency_error`。若要另建任务，换一个幂等键。

调用程序应分别读取 HTTP 状态、`error.type`、可选的 `error.code` 和显式的 `error.submitted`。状态查询本身可以返回 HTTP 200，同时任务的 `status` 是 `failed`。常见公开任务错误包括 `video_submission_rejected`、`content_policy_violation`、`video_generation_failed` 和 `submission_unknown`。联系平台时提供本站任务 ID、模型名、时间及 `X-Request-Id`；查询和下载使用本站公开响应中的 ID。

### 兼容性与未支持能力

| 能力 | 当前支持情况 |
| --- | --- |
| 异步创建、状态轮询、二进制下载 | 已支持 |
| 文生、图生、Omni 首尾帧/多素材 | 按模型参数表支持 |
| 多个并行任务 | 可多次创建，受用户/账户并发与余额限制；每条单独计费 |
| Omni 上游 `include_result=1` | 当前适配未接入，使用显式轮询 |
| Omni 上游 `/stream` / SSE | 未提供统一视频流式状态接口 |
| `X-Fal-Webhook` / 回调 URL | Omni 当前适配不透传此回调协议 |
| `Idempotency-Key` 防重复创建 | 视频分组支持按本站 Key 重放相同创建请求。Omni 没有该项创建保证 |
| 一次请求 `n>1` | Omni 拒绝批量请求，Grok 官方生成 schema 未列批量 n，统一使用多任务 |
| `stream`、`fps`、`negative_prompt`、`watermark` | 请按具体模型参数表判断支持范围 |
| `POST /chat/completions` 输出视频 | 本指南不提供此工作流，视频任务走 `/v1/videos` |
| 取消单个统一视频任务 | 未提供；清空历史不是取消 |
| 模型扩展字段 | 视频分组请严格使用对应参数表中的字段，Grok 通常也会透传，具体效果由对应模型决定。Omni 根据支持的字段构造请求 |
| 任意模型名 | 不支持；使用当前 Key 的目录和管理员已配置的映射 |

部署在特定第三方 Grok 代理上时，平台可能转换 `duration → seconds`、`image → image_url`，并缩减该代理不支持的比例/分辨率。用户优先发送本文标准字段；上游能力不完整时，以站点确认的能力为准。

`gemini-omni-1.2-flash` 是本次对接上游的模型名称，不能据此套用 Google Veo 或 Gemini 原生 `generateContent` API。
