# 视频生成接入文档

通过本站 `POST /v1/videos` 调用 Magi、Seedance、Kling、MiniMax、Gemini Omni、Muse 和 Grok。先用本站 API Key 创建任务，保存返回的 ID，再用同一把 Key 查询状态、下载成片。

以下示例使用本站地址 `https://api.zicc.cc`；私有部署请替换成实际平台地址。参数按模型分别说明，不能混用。

## 快速开始与模型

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
| `Idempotency-Key` | 可选，Seedance 队列、按秒视频接口及混合视频分组创建任务时使用 | 最长 256 字节。同一把本站 Key 重试同一请求时复用该值，提交新任务时换新值 |
| `x-api-key` / `x-goog-api-key` | 可替代鉴权 | 网关兼容这两种请求头；建议统一用 Bearer，不同时发送多套凭据 |

不要把 Key 写到 URL 的 `key` 或 `api_key` 查询参数；当前网关会拒绝此方式。浏览器 `<video src="…">` 无法直接携带 Bearer 请求头，前端应先用 `fetch` 下载 Blob，再创建对象 URL 播放。

### 开始前确认

- Key 已启用并绑定到正确分组，分组允许媒体生成。
- 先查询视频模型目录，确认 Key 有权使用目标模型。
- 先获取报价，确认所选模型及分辨率有价格。
- 素材 URL 必须能被上游访问；本机文件路径、`localhost`、登录后才能打开的图片链接不能直接作为上游素材。
- 查询、下载、历史请求使用**创建任务时的同一个 Key**。同一用户的其他 Key 也不能直接读取该任务。

### 最小调用示例

以下命令适用于 Bash / zsh；Windows PowerShell 可使用“完整调用示例”中的 Python / Node.js 示例。

```bash
export SUB2API_BASE_URL='https://api.zicc.cc'
export SUB2API_API_KEY='YOUR_SUB2API_KEY'

curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/videos" \
  -H "Authorization: Bearer $SUB2API_API_KEY" \
  -H 'Content-Type: application/json' \
  --data '{
    "model": "gemini-omni-1.2-flash",
    "prompt": "镜头缓缓掠过雨后的森林，晨光照亮树叶上的水珠",
    "duration": 5,
    "resolution": "720p",
    "aspect_ratio": "16:9"
  }'
```

创建返回的是任务信息，**不是视频二进制文件**。保存返回的 `id` 或 `request_id`，之后轮询、下载。

### 模型与功能一览

使用**将用于创建任务的同一把本站 Key**，先查 `GET /v1/models?video_studio=1`，再查 `GET /v1/videos/pricing?model=模型ID`。模型目录用于确认可用名称，报价中的 `billing_mode` 和 `tiers` 用于选择下列参数章节。

本站从当前 Key 可用的账号中，根据账号基础地址、模型映射和匹配的价卡自动选择视频协议。客户端继续向本站 `POST /v1/videos` 提交任务，分组权限和模型白名单仍然生效。

| 分组或模型系列 | 可调用的模型 ID | 选择哪套参数 |
| --- | --- | --- |
| 按秒视频接口 | `kling-v4.0`、`minimax-h3`、`seedance-2.0`、`seedance-2.0-fast`、`seedance-2.5`、`seedance-2.5-flash` | 见「按秒视频参数」。原生字段包括 `duration_seconds`、`media_inputs`、`options` |
| Seedance 队列，按成功任务 | `seedance-2.5`、`seedance-2.5-pro` | 使用「Seedance 2.5 与 Pro 参数」。图片、视频和音频分别放入 `images`、`videos`、`audios` 数组，仅支持 720p |
| 混合视频分组，按成功任务 | `muse-video`、`muse-video-60s`、`magi-2` | 见「混合视频分组」。Magi 可混合参考图、视频和音频；Muse 可传多张参考图，按请求时长选档 |
| Gemini Omni、Muse、Grok | 见下表及各自的参数章节 | 按对应模型填写首帧、参考素材、画幅与分辨率。Grok 的编辑和延长使用独立端点 |

“已有适配”表示本平台明确处理该模型参数和任务生命周期；“依赖上游”表示网关可以保留相关 JSON 字段，但实际能力取决于所选上游。

| 项目 | `gemini-omni-1.2-flash` | `muse-video` | `grok-imagine-video` | `grok-imagine-video-1.5` |
| --- | --- | --- | --- | --- |
| 本平台账户协议 | Gemini API Key | OpenAI API Key | Grok | Grok |
| 文生视频 | 已有适配 | 已有适配 | 支持 | 最新官方支持；现工作台文生选项与上游版本可能有差异，API 见“Grok 生成与编辑”栏目 |
| 单图生视频 | 首帧 | 单张首帧 | `image` | `image` |
| 首尾帧 | 已有适配 | 不支持 | 官方不支持 | 官方支持，依赖上游透传 |
| 参考图片 | 最多 10 张 | 不支持多参考 | 官方最多 7 张 | 官方最多 14 张 |
| 参考视频 | 最多 3 段，用于动作/镜头参考 | 不支持 | 使用独立编辑/延长接口 | 不等同于 Omni 的 `video_references` |
| 声音参考 | 无已适配字段 | 无已适配字段 | 官方不支持 | 官方最多 3 个声音参考，权限限制见“Grok 生成与编辑”栏目 |
| 中间关键帧 | 无已适配字段 | 不支持 | 官方不支持 | 官方最多 4 个，依赖上游透传 |
| 新生成时长 | 3–15 秒，默认 5 | 期望时长 1–10 秒，默认 5 | 1–15 秒，默认 8；参考图模式最多 10 秒 | 1–15 秒，默认 8 |
| 分辨率 | 360p / 720p / 1080p / 4K | 自动 / 720p / 1080p | 480p / 720p | 文/单图最高原生 1080p；参考模式最高 720p |
| 视频编辑/延长 | 不支持独立端点 | 不支持 | 官方支持，本平台有路由 | 官方不支持 |
| 随机种子 | 已有适配 | 不支持 | 当前官方生成参数未列出 | 当前官方生成参数未列出 |
| 价格 | 当前分组/渠道价卡，按次或按秒 | 当前分组/渠道价卡，按次或按秒 | 原分组视频价及明确模型价卡 | 原分组视频价及明确模型价卡 |

别名说明：

- Omni 也支持 `gemini-omni-flash`、`gemini-omni-1.2`、`omni-1.2` 和 `omni-featured`。提交时填写当前 Key 的模型目录返回的名称。
- `svggrok-imagine-video-1.5` 是站点兼容的已配置名称，不是 xAI 官方标准模型名。需由管理员配置上游映射；本平台按 1.5 家族提供工作台选项与默认计费规则。
- xAI 官方还列出 `grok-imagine-video-1.5-lite`。本指南不把它列为当前工作台默认支持模型；仅在管理员另行配置并验证后使用，不能从官方存在该名称推断当前 Key 可用。

### 接口清单

| 方法 | 路径 | 用途 | 模型范围 |
| --- | --- | --- | --- |
| GET | `/v1/models?video_studio=1` | 当前 Key 的视频模型目录 | 当前 Key 可见的本站视频模型，含工作台兼容标记 |
| GET | `/v1/videos/pricing?model={model}` | 当前模型报价和计价单位 | 本指南模型 |
| POST | `/v1/videos` | 创建异步生成任务 | 混合视频分组、Seedance 队列、按秒视频接口、Omni、原生 Muse、Grok |
| POST | `/v1/videos/generations` | 创建生成任务的兼容入口 | 同上；Grok 原生风格 |
| POST | `/v1/videos/edits` | 编辑已有视频 | Grok 标准模型，需上游支持 |
| POST | `/v1/videos/extensions` | 延长已有视频 | Grok 标准模型，需上游支持 |
| GET | `/v1/videos/{id}` | 查询任务状态 | 创建时的原 Key |
| GET | `/v1/videos/{id}/content` | 下载视频二进制 | 创建时的原 Key |
| GET | `/v1/videos/tasks?limit=10` | 查询该 Key 的任务历史 | 当前 Key |
| DELETE | `/v1/videos/tasks` | 清空该 Key 的历史列表 | 不等于取消上游任务 |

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
    {"id": "gemini-omni-1.2-flash", "object": "model", "studio_compatible": true},
    {"id": "minimax-h3", "object": "model", "studio_compatible": false}
  ]
}
```

视频专用目录的 `data[].id` 是调用时填写的模型名。`studio_compatible` 只描述本站内置工作台是否有匹配的表单。值为 `false` 时仍可通过 API 调用；客户端不能据此判断模型是否接受参考图、视频或首帧。

#### 模型报价

```bash
curl --fail-with-body -sS \
  "$SUB2API_BASE_URL/v1/videos/pricing?model=gemini-omni-1.2-flash" \
  -H "Authorization: Bearer $SUB2API_API_KEY"
```

按次报价示例，以下数值仅用于说明：

```json
{
  "model": "gemini-omni-1.2-flash",
  "billing_model": "gemini-omni-1.2-flash",
  "billing_mode": "per_request",
  "pricing_source": "group",
  "rate_multiplier": 0.1,
  "tiers": {
    "360p": {"base_price": 0.5, "unit_price": 0.05, "configured": true},
    "720p": {"base_price": 0.5, "unit_price": 0.05, "configured": true},
    "1080p": {"base_price": 0.5, "unit_price": 0.05, "configured": true},
    "4k": {"base_price": 0.5, "unit_price": 0.05, "configured": true}
  }
}
```

| 字段 | 含义 |
| --- | --- |
| `billing_mode=per_request` | `unit_price` 是单次生成价；5 秒、15 秒不会额外乘秒数 |
| `billing_mode=video` | `unit_price` 是每秒价；生成预估费用为单价 × 计费秒数 |
| `billing_mode=image` | 部分旧 Grok 价卡兼容模式；在视频报价中按次解释 |
| `billing_mode=token` | 没有可用的固定视频报价，不应在客户端自行推算成按次价格 |
| `base_price` | 价卡基础单位价格，美元 |
| `unit_price` | 已应用本次报价倍率的单位价格，美元；不要再乘一次 `rate_multiplier` |
| `pricing_source` | 可能为 `group`、`channel` 或 Grok 的 `default` |
| `configured` | 是否来自明确配置；Grok 默认价格可能为 `false`，不等于价格无效 |
| `billing_model` | 用于计费的模型标识，渠道映射后可能与请求名称不同 |

#### 同名模型怎样选择请求格式

| 当前模型 | 用当前 Key 查到的报价 | 使用的参数章节 |
| --- | --- | --- |
| `seedance-2.5` | `billing_mode: "video"`，有已配置的分辨率档，例如 `720p` | 「按秒视频参数」，使用 `video.v1`、`duration_seconds` 和 `media_inputs` |
| `seedance-2.5` | `billing_mode: "per_request"`，使用 `720p` 档 | 「Seedance 2.5 与 Pro 参数」，使用 `duration` 及 `images`、`videos`、`audios` |
| `muse-video` | `per_request`，返回已配置的 `5s` 或 `10s` 档 | 「混合视频分组」，可传最多 4 张参考图，固定 720p，时长只选 5 或 10 秒 |
| `muse-video` | 报价使用 `tiers.auto`，按次或按秒 | 「Muse 视频参数」，可传一张首帧，时长可选 1–10 秒，输出可选 `auto`、`720p`、`1080p` |

先核对 `billing_mode` 再看档位，特别是两种 `seedance-2.5` 都可能返回 `720p`。对同一个模型更换 Key 或站点后，应重新查询报价。新建任务按当前可用配置处理；恢复已有任务时继续使用原站点、原 Key 和原任务 ID。

原生 Muse 线路的三种输出分辨率共用 `tiers.auto` 的报价。Omni 只配置部分分辨率时，未配置档位会从 `tiers` 省略；不要把缺失档位解释为免费。明确返回 `unit_price: 0` 才是零价。

价格读取 Key 所属分组及关联渠道的实际价卡。模型广场中其他分组的价格不会自动套用到当前 Key。管理员保存价格后，可重新请求报价；无须重新创建 Key。

## 视频操作与参考素材绑定

在需要手动选择「文本生成」「图片参考」「视频参考」的客户端，先确认模型与请求形状，再把以下 JSON 作为 `POST /v1/videos` 的请求体。参考图用于引导内容或风格；首帧用于指定起始画面。两种输入的 `kind` 都为 `image`，用 `role` 区分。一个普通图片 URL 本身无法判断用户想使用哪种输入。

### 给外部客户端读取本站视频能力

公开指南的固定地址为 `GET /docs/video-api.md`，不含密钥，也不要求登录。具体模型支持哪些输入随该 Key 的分组授权、可用账号和模型映射而变。使用将实际创建任务的**同一把本站 Key**，只读查询：

```bash
curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/models/seedance-2.5-flash?video_studio=1" \
  -H "Authorization: Bearer $SUB2API_API_KEY"
curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/videos/pricing?model=seedance-2.5-flash" \
  -H "Authorization: Bearer $SUB2API_API_KEY"
```

使用 `GET /v1/models?video_studio=1` 列举视频模型。在支持逐模型能力的站点版本中，读取目标模型对象的 `video_capabilities`（列表的 `data[]` 或上述单模型响应）。该字段只描述请求格式；要判断是否可用和计费，仍需使用同一 Key 查询报价。旧站点或协议无法确定时可能没有这个字段。缺失表示应查本指南或联系站点管理员确认，不能解释成不支持图生视频。

| 返回字段 | 用法 |
| --- | --- |
| `video_capabilities.request_format` | `video.v1` 使用 `media_inputs` 和 `operation`；`reference_arrays` 使用按类型的 URL 数组；`single_image` 使用原生 Muse 单张首帧格式 |
| `duration_field`、`resolutions` | 实际请求协议使用的时长字段名与可接受的分辨率。报价中的已配置档位决定本 Key 能购买哪些档 |
| `inputs` | 支持的输入按 `text`、`reference_image`、`reference_video`、`reference_audio` 和 `first_frame` 返回，含字段路径 `field` 以及适用的 `operation`、`kind`、`role` 和 `max_items`。若某项有 `omit_operation_when_used_alone: true`，仅传此类素材时省略顶层 `operation`；其 `verified_resolutions` 只列该组合已验证出片的档位，不替代模型价卡。|
| `file_upload` | `false` 时不提交二进制附件，按对应输入要求填写素材地址 |
| `studio_compatible`（模型对象上的独立字段） | 只表示本站内置工作台是否有表单，不能替代 `video_capabilities.inputs` |

例如按秒协议的 `seedance-2.5-flash` 可以返回以下**能力描述片段**。它描述如何构造普通参考图输入；真正创建任务的 JSON 格式见下方示例。第三方画布是否读这个字段由该客户端决定，也可人工绑定。

```json
{
  "field": "media_inputs[].url",
  "operation": "image_to_video",
  "kind": "image",
  "role": "reference",
  "max_items": 10
}
```

### 按模型绑定操作与素材

下表列出 `video.v1` 请求的 `operation`。斜线两边分别是 `media_inputs[]` 对象中的 `kind` 和 `role`，例如 `image/reference` 应写为 `{"kind":"image","role":"reference","url":"https://assets.example.com/ref.jpg"}`。这些 `video.v1` 模型均不支持 `last_frame`。若使用按条 Seedance 队列或原生 Muse 的同名模型，请看表后的单独说明。

| 模型和协议 | 无素材 | 普通参考图 / 首帧 | 带参考视频 | 参考音频 |
| --- | --- | --- | --- | --- |
| `seedance-2.0`、`seedance-2.0-fast`，按秒 | `text_to_video` | `image_to_video`，选 `image/reference` 或单张 `image/first_frame`，两者互斥 | `video_to_video`，`video/reference` | `audio/audio_reference` |
| `seedance-2.5`，按秒 | `text_to_video` | `image_to_video`，`image/reference`；可用一张 `image/first_frame`，计入图片上限 | `video_to_video`，`video/reference` | `audio/audio_reference` |
| `seedance-2.5-flash`，按秒 | `text_to_video` | `image_to_video`，`image/reference`；可用一张 `image/first_frame`，计入图片上限 | 契约角色为 `video/reference`；仅一段参考视频的四种实测组合均被拒绝，详见下文 | **仅音频时省略 `operation`**，用 `audio/audio_reference` 并明确传 `resolution: "720p"` |
| `kling-v4.0` | `text_to_video` | `image_to_video`，选 `image/reference` 或一张 `image/first_frame`，两者互斥 | `video_to_video`，`video/reference` | `audio/audio_reference` |
| `minimax-h3` | `text_to_video` | `image_to_video`，仅 `image/reference`，不支持首帧 | `video_to_video`，`video/reference` | `audio/audio_reference` |
| `muse-video`，多参考图按条接口 | `text_to_video` | `image_to_video`，仅 `image/reference`，最多 4 张 | 不支持 | 不支持 |
| `muse-video-60s` | `text_to_video` | `image_to_video`，仅 `image/reference`，最多 8 张 | `video_to_video`，最多一段 `video/reference` | 最多一段 `audio/audio_reference` |
| `magi-2` | `text_to_video` | `image_to_video`，仅 `image/reference`，不支持首帧 | **`image_to_video`**，条目为 `video/reference`；单独视频参考也使用这个 operation | `audio/reference`；仅音频参考也使用 `image_to_video` |

按秒模型及长时 Muse 同时有图和视频时，使用 `video_to_video`。按秒 Flash 仅音频参考时保留 `operation` 缺省，不自动填 `text_to_video`。Magi 只要有任意参考素材即使用 `image_to_video`。各模型的时长、画幅、数量及 URL 限制见对应章节。

**同名模型的其他协议。** 按次队列的 `seedance-2.5`、`seedance-2.5-pro` 使用 `duration` 与 `images`、`videos`、`audios` URL 数组，省略 `version`、`operation` 和 `media_inputs`；纯文生时可省略三个数组。原生 Muse 使用 `prompt`、`seconds` 和一张可选首帧 `input_reference`，具体见「Muse 视频参数」。Gemini Omni 和 Grok 的多参考、首尾帧及编辑等独立字段分别见其专章，请按当前 Key 的目录与报价选用协议。

### Seedance Flash 普通参考图、首帧、视频与纯音频参考

以下例子使用按秒的 `seedance-2.5-flash`。示例素材域名为占位符，提交时换成服务可读取的真实 HTTPS 文件直链。

**普通参考图。** 请求使用 `image_to_video`，图片角色为 `reference`。如需首帧，把本例唯一图片的 `role` 改为 `first_frame`，其余字段不变。

```json
{
  "version": "video.v1",
  "model": "seedance-2.5-flash",
  "operation": "image_to_video",
  "prompt": "借用参考图的海岸色调，镜头从船上的罗盘缓慢移向灯塔。",
  "duration_seconds": 5,
  "resolution": "480p",
  "aspect_ratio": "16:9",
  "media_inputs": [
    {"kind": "image", "role": "reference", "url": "https://assets.example.com/coast.jpg"}
  ]
}
```

**参考视频的契约写法和实测限制。** 视频条目使用 `kind: "video"`、`role: "reference"`。仅使用一段参考视频时，测试在 `480p` 和 `720p` 分别尝试了显式 `operation: "video_to_video"` 和省略 `operation`，四种组合均被拒绝。下面的混合素材示例用于说明字段位置，不能作为该组合已经出片的证据。如需要使用参考视频，可主动选择已开放的 `kling-v4.0` 或 `minimax-h3`，查看相应模型报价后再决定是否提交新任务。

```json
{
  "version": "video.v1",
  "model": "seedance-2.5-flash",
  "operation": "video_to_video",
  "prompt": "参考视频中的横移动作，保持参考图的海岸配色。",
  "duration_seconds": 6,
  "resolution": "720p",
  "aspect_ratio": "16:9",
  "media_inputs": [
    {"kind": "image", "role": "reference", "url": "https://assets.example.com/coast.jpg"},
    {"kind": "video", "role": "reference", "url": "https://assets.example.com/pan.mp4"},
    {"kind": "audio", "role": "audio_reference", "url": "https://assets.example.com/sea.mp3"}
  ]
}
```

**仅音频参考（已验证 720p）。** 只传一段公开可读的 HTTPS 音频，不传图片、视频或顶层 `operation`。下列请求形状已取得可下载 MP4：申请 4 秒、明确指定 720p。对同一音频显式设置 `text_to_video` 的请求被拒绝。若客户端原先带了操作名，需要主动移除；网关保留显式值。Flash 省略分辨率时的默认档仍是 480p，纯音频的 480p 出片未获验证。把示例素材替换为可访问的真实音频，使用该 Key 已配置的 720p 价档。

```json
{
  "version": "video.v1",
  "model": "seedance-2.5-flash",
  "prompt": "让海岸镜头跟随参考音乐的节奏移动。",
  "duration_seconds": 4,
  "resolution": "720p",
  "media_inputs": [
    {"kind": "audio", "role": "audio_reference", "url": "https://assets.example.com/beat.mp3"}
  ]
}
```

### Magi 文生和混合参考

**纯文生。** 不设置 `media_inputs`。

```json
{
  "version": "video.v1",
  "model": "magi-2",
  "operation": "text_to_video",
  "prompt": "一只蓝色纸船沿河顺流而下。",
  "duration_seconds": 5,
  "resolution": "1080p",
  "aspect_ratio": "16:9"
}
```

**图、视频和音频参考。** Magi 使用 `image_to_video`，每个素材保留自己的 `kind`。仅图生时保留图片条目；仅视频参考时保留视频条目，`operation` 均无须改动。

```json
{
  "version": "video.v1",
  "model": "magi-2",
  "operation": "image_to_video",
  "prompt": "借用参考视频的运镜节奏与参考图的光线，将画面转向远处的灯塔。",
  "duration_seconds": 5,
  "resolution": "1080p",
  "aspect_ratio": "16:9",
  "media_inputs": [
    {"kind": "image", "role": "reference", "url": "https://assets.example.com/coast.jpg"},
    {"kind": "video", "role": "reference", "url": "https://assets.example.com/pan.mp4"},
    {"kind": "audio", "role": "reference", "url": "https://assets.example.com/sea.mp3"}
  ]
}
```

### H3 普通参考图与 Kling 首帧

**H3 图生视频。** 单图参考的角色为 `reference`。加入参考视频时，再改为 `video_to_video` 并增加 `video/reference` 条目。

```json
{
  "version": "video.v1",
  "model": "minimax-h3",
  "operation": "image_to_video",
  "prompt": "参考图片中的光照和纹理，让晨雾逐渐散去。",
  "duration_seconds": 4,
  "resolution": "768p",
  "aspect_ratio": "16:9",
  "media_inputs": [
    {"kind": "image", "role": "reference", "url": "https://assets.example.com/scene.jpg"}
  ]
}
```

**Kling 首帧。** 使用 `image/first_frame` 指定起始画面，仅引导风格时改用 `image/reference`。

```json
{
  "version": "video.v1",
  "model": "kling-v4.0",
  "operation": "image_to_video",
  "prompt": "从首帧中的灯塔开始，缓慢推近到窗口。",
  "duration_seconds": 4,
  "resolution": "720p",
  "media_inputs": [
    {"kind": "image", "role": "first_frame", "url": "https://assets.example.com/start.jpg"}
  ]
}
```

### 客户端提示「未确认，尚未提交」

先看客户端的网络记录。有 `POST /v1/videos` 时检查 HTTP 状态、`error.code` 和创建响应的 `id`。收到任务 ID，即用**同一把 Key**查询 `GET /v1/videos/{id}`；不要为了验证参数再次提交。若只看到查询模型和报价的 GET，视频创建请求还没有到达本站，可据上表配置客户端的操作和素材字段，或在支持原始 JSON 的客户端使用对应示例。截图中的提示本身不能确定是否发出 POST。

## 无限画布接入

打开[无限画布](https://canvas.best/)，使用自定义渠道将视频节点接到本站。以下步骤以 `minimax-h3` 文生视频为例。准备一把在目标站点已开放 H3、且有可用视频价档的本站 API Key。

### 配置自定义渠道

| 画布设置 | 填写内容 |
| --- | --- |
| 服务地址 | 填签发这把 Key 的站点的 HTTPS API 基址，例如 `https://api.zicc.cc/v1`。最终创建地址应为 `https://api.zicc.cc/v1/videos` |
| API Key | 填该站点的用户 Key |
| 模型 | 拉取模型列表后选 `minimax-h3`，也可手动填写这个完整 ID。能否创建任务取决于当前 Key 的权限和报价 |
| 用途和调用方式 | 用途选「视频」，调用方式选 **「Videos 协议视频」** |

### 第一条 H3 文生视频

1. 在画布中创建视频节点，选刚配置的渠道和 `minimax-h3`。
2. 将比例选为 **「自动」**，秒数填 **4**，输入提示词，例如“晨光下，一艘小船缓缓驶过平静的湖面”。纯文生无需添加素材或填写其他 API 参数。
3. 点击生成一次。画布向本站创建任务，随后用返回的任务 ID 自动轮询。完成后，画布下载视频并播放。
4. 需要核对费用时，查看本站使用记录。按秒模型以已核实的成片秒数结算。例如此前测试站的一条 H3 任务请求 4 秒，成片为 **1344 × 768、4.48 秒**。该次每秒单价为 0.06，共计 **0.2688**。当前调用以本次报价及实际成片为准。

| H3 尺寸设置 | 请求含义 |
| --- | --- |
| 「自动」 | 画布省略 `size`。如果也省略 `resolution` 和 `aspect_ratio`，本站采用 H3 默认的 `768p` 和 `16:9`。通过 API 手写请求时同样省略这些字段 |
| 手动 2K 横屏 | SDK 或表单填 `size="2560x1440"`；原生 JSON 可填 `"resolution":"2k","aspect_ratio":"16:9"`。先确认报价中有 `2k` 档 |
| 画布预填 `1280x720` | 该尺寸映射到 720p，超出 H3 支持的 768p 和 2K 档位。改选「自动」或选择支持的尺寸 |

### 用 HTTP 复现同一请求

以下 Bash 示例使用画布模板对应的 multipart 文本字段。先将 `SUB2API_API_KEY` 设为本站 Key，`SUB2API_BASE_URL` 设为站点根地址，例如 `https://api.zicc.cc`。**运行创建命令会生成一条新任务**。已有画布任务 ID 时，直接执行下方的查询和下载命令即可。

```bash
curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/videos" \
  -H "Authorization: Bearer $SUB2API_API_KEY" \
  --form-string 'model=minimax-h3' \
  --form-string 'prompt=晨光下，一艘小船缓缓驶过平静的湖面。' \
  --form-string 'seconds=4'
```

通过 JSON 接入时，等价的最小请求体为：

```json
{
  "model": "minimax-h3",
  "prompt": "晨光下，一艘小船缓缓驶过平静的湖面。",
  "duration_seconds": 4
}
```

将本站返回的 `id` 填入 `VIDEO_ID`，继续使用创建时的站点和 Key：

```bash
VIDEO_ID='替换为本站返回的任务ID'
curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/videos/$VIDEO_ID" \
  -H "Authorization: Bearer $SUB2API_API_KEY"
```

`queued` 和 `in_progress` 表示任务仍在运行，可以约每 5 秒查询一次。`completed` 后下载 MP4；`failed` 时查看 `error.code` 和 `error.message`。

```bash
curl --fail -sS "$SUB2API_BASE_URL/v1/videos/$VIDEO_ID/content" \
  -H "Authorization: Bearer $SUB2API_API_KEY" \
  -H 'Accept: video/mp4' --output h3.mp4
```

### 参考素材和浏览器访问

画布如果显示「未确认，尚未提交」，查看是否发出了 `POST /v1/videos`。需要手动绑定时，按「视频操作与参考素材绑定」中的模型行选择素材角色。例如 Flash 的普通参考图使用 `image/reference`；Flash 仅音频参考时省略 `operation` 并明确选 `720p`。Flash 仅一段参考视频未通过实测，Magi 带参考视频使用 `image_to_video`。如果第三方只支持其内置模板而不接受自定义 JSON，可直接使用本指南的 JSON 请求体在 API 客户端调用。本站的文档链接不会自动替第三方保存这些绑定。

- 已实测的画布流程是 **H3 文生视频**。H3 图像、视频及音频参考按「按秒视频请求字段与示例」传公开可读取的 HTTPS URL。画布模板若把本地文件作为二进制 `input_reference` 上传，本站会拒绝该请求；此时使用支持素材 URL 的模式或直接发 JSON。
- 如果浏览器报 CORS 预检失败，让站点管理员在 `cors.video_allowed_origins` 添加画布来源 `https://canvas.best` 并使配置生效。专用许可覆盖 `POST /v1/videos`、`GET /v1/models`、`GET /v1/videos/…` 及相应 `OPTIONS`，包括报价、状态和下载。
- 浏览器自建播放器先带 Bearer 请求头用 `fetch` 获取成片 Blob，再用对象 URL 播放。画布已经取得 ID 时，刷新或恢复查询只需原 ID 和原 Key。

## 混合视频分组

使用**本站 API Key** 向 `POST /v1/videos` 提交 `video.v1` 请求。纯文生视频只需 `model` 和 `prompt`。本节介绍 `magi-2` 和 `muse-video`，每个成功任务按提交时命中的档位结算一次。

### 模型参数速查

| 参数 | `magi-2` | `muse-video`（混合视频分组） |
| --- | --- | --- |
| `prompt` | 必填，非空，最多 20,000 个 Unicode 字符 | 必填，非空。本站没有为此型号单列字符数上限 |
| `duration_seconds` | 4–25 的整数，默认 **5 秒** | 仅 **5 或 10 秒**，默认 **10 秒** |
| `resolution` | 固定 `1080p`，可省略 | 固定 `720p`，可省略 |
| `aspect_ratio` | `16:9`（默认）、`9:16`、`1:1`、`4:3`、`3:4`、`21:9` | `16:9`（默认）、`9:16`、`1:1`、`4:3`、`3:4`、`3:2`、`2:3`、`21:9`、`5:2` |
| 参考素材上限 | 图片 10 张、视频 5 段、音频 5 段，可混用，也可只传视频或音频 | 最多 4 张参考图，仅支持图片 |
| 素材地址 | 公开 HTTP(S) 直链。使用 HTTP 素材会命中 `premium` | 公开 HTTP(S) 图片直链或有效的 `data:image/…;base64,…` |
| `operation` | 无素材用 `text_to_video`。只要有素材就用 `image_to_video`，包括纯视频参考或纯音频参考 | 无素材用 `text_to_video`。有参考图用 `image_to_video` |
| 按次计费档位 | `standard`、`premium`，取决于请求秒数和素材 | `5s`、`10s`，由**请求秒数**决定 |

**同名 Muse 分为两种接口。** 多参考图接口接受多张普通参考图，使用上表的 5/10 秒和 720p。原生 Muse 线路接受一张首帧图、1–10 秒整数（默认 5 秒），输出分辨率可选 `auto`、`720p`、`1080p`。

### 创建字段与兼容写法

使用 `Authorization: Bearer YOUR_SUB2API_KEY` 鉴权。HTTP 请求推荐 `Content-Type: application/json`，OpenAI Videos SDK 也可发送 multipart 文本表单。

| 字段 | 类型 | 填写规则 |
| --- | --- | --- |
| `model` | string，必填 | 填完整小写 ID：`magi-2` 或 `muse-video` |
| `prompt` | string，必填 | 填画面描述或参考素材的用途，不能只含空格 |
| `version` | string，可选 | 固定为 `video.v1`，省略时由本站补齐 |
| `operation` | string，可选 | 省略时根据素材自动选择。显式填写时须与上表一致，这两款均不接受 `video_to_video` |
| `duration_seconds` / `duration` / `seconds` | 整数，可选 | 原生字段为 `duration_seconds`。`seconds` 还接受整数字符串，如 `"5"`。同时提交多个时长字段时，数值必须相等 |
| `resolution` | string，可选 | 按模型选择上表的固定档位。本站去除两端空格并统一转为小写 |
| `aspect_ratio` | string，可选 | 默认 `16:9`。传上表列出的比例字符串 |
| `size` | string，可选 | SDK 可填 `宽x高`，两边均为正整数且不超过 8192。本站用短边确定档位，并约分宽高得到画幅。例如 Magi 的 `1080x1920` 对应 `1080p`、`9:16`，Muse 的 `1280x720` 对应 `720p`、`16:9`。若同时传 `resolution` 或 `aspect_ratio`，取值须与换算结果一致 |
| `media_inputs` | array of objects，可选 | 按顺序提供参考素材，纯文生可省略或填 `[]`。每一项填写 `kind`、`role`、`url` |
| `options` | object，可选 | 模型扩展选项放在此对象内。对这两款模型，已核实的参数无需填写 `options`。本站保留扩展字段及其 JSON 类型，具体选项由模型支持情况决定 |

### 参考素材、别名与组合限制

| `media_inputs[].kind` | `media_inputs[].role` | `media_inputs[].url` |
| --- | --- | --- |
| `image` | `reference` | 两款模型均接受公开图片 URL。混合组 Muse 还可传完整图片 data URL，如 `data:image/png;base64,` 后接有效的 Base64 图片数据 |
| `video` | `reference` | 仅 Magi 接受公开视频 URL |
| `audio` | Magi 推荐 `reference`，也接受 `audio_reference` | 仅 Magi 接受公开音频 URL |

两款模型都不接受首尾帧控制字段 `first_frame`、`last_frame` 或同名素材角色。URL 应可公开访问且不含用户名和密码。Magi 不接受 Base64 或 data URL。混合组 Muse 的 Base64 图片须带 MIME 类型和 `;base64,` 前缀。multipart 中传素材地址或 data URL 文本，不上传二进制文件。

| 兼容字段 | 类型与用途 |
| --- | --- |
| `input_reference` | 单张参考图地址字符串，转换为一个 `image/reference` 项 |
| `image` | 单张参考图地址字符串，或只含 `url` 的对象，如 `{"url":"https://assets.example.com/scene.jpg"}` |
| `images` / `image_urls` / `image_references` / `reference_images` | 有序图片地址字符串数组，两款模型均支持 |
| `videos` / `video_urls` / `video_references` | 有序视频地址字符串数组，仅 Magi 支持 |
| `audios` / `audio_urls` / `audio_references` | 有序音频地址字符串数组，仅 Magi 支持 |

优先使用原生 `media_inputs`。兼容写法中可以组合不同类型的素材数组，例如 `image_urls` 和 `audio_urls`。同一类型同时提供两个别名时，地址和顺序须完全一致。`media_inputs`、`input_reference`、素材数组别名是三种替代写法，不能交叉使用，否则返回 HTTP 400。使用 SDK 时将 `media_inputs` 或素材数组放入 `extra_body`，直接发送 HTTP JSON 时放在请求顶层。

### Magi 示例：图像、视频与音频参考

向 `POST /v1/videos` 发送下面的 JSON，将三个示例地址换成自己的公开素材。这条请求使用 8 秒、HTTPS 素材、1 段视频和 1 段音频，命中 `standard`。

```json
{
  "model": "magi-2",
  "version": "video.v1",
  "operation": "image_to_video",
  "prompt": "沿用参考图中的灯塔和色调，参考视频里的横移镜头，让切换配合音频节奏。",
  "duration_seconds": 8,
  "resolution": "1080p",
  "aspect_ratio": "16:9",
  "media_inputs": [
    {"kind": "image", "role": "reference", "url": "https://assets.example.com/lighthouse.jpg"},
    {"kind": "video", "role": "reference", "url": "https://assets.example.com/camera.mp4"},
    {"kind": "audio", "role": "reference", "url": "https://assets.example.com/beat.mp3"}
  ]
}
```

### Muse 示例：两张参考图生成 5 秒竖屏视频

这里两张图片均作为画面参考，按 `5s` 档计费。

```json
{
  "model": "muse-video",
  "version": "video.v1",
  "operation": "image_to_video",
  "prompt": "保留第一张照片里的白色灯塔，用第二张照片的晚霞色调，让海面微微起伏。",
  "duration_seconds": 5,
  "resolution": "720p",
  "aspect_ratio": "9:16",
  "media_inputs": [
    {"kind": "image", "role": "reference", "url": "https://assets.example.com/tower.jpg"},
    {"kind": "image", "role": "reference", "url": "https://assets.example.com/sunset.jpg"}
  ]
}
```

### 提交、查询、下载与计费

将任一示例保存为 UTF-8 的 `request.json`。以下 Bash 命令使用环境变量中的本站 Key 创建任务：

```bash
curl --fail-with-body -sS 'https://api.zicc.cc/v1/videos' \
  -H "Authorization: Bearer ${SUB2API_API_KEY}" \
  -H 'Content-Type: application/json' \
  --data-binary @request.json
```

保存创建响应的 `id`，用同一把 Key 调用 `GET /v1/videos/{id}`。状态为 `queued` 或 `in_progress` 时继续查询，`completed` 后通过 `GET /v1/videos/{id}/content` 下载成片，`failed` 时读取 `error`。重试同一创建请求可复用 `Idempotency-Key` 和相同的请求参数。

通过 `GET /v1/videos/pricing?model=magi-2` 或 `GET /v1/videos/pricing?model=muse-video` 获取当前 Key 的报价。用下面的条件选档，在 `tiers[档位].unit_price` 读取每条成功任务的单价。

| 模型 | 档位 | 选档条件 |
| --- | --- | --- |
| `magi-2` | `standard` | 4–12 秒，纯文生或所有素材均使用 HTTPS，且参考视频与音频合计不超过 3 段 |
| `magi-2` | `premium` | 满足任一条件：请求 13–25 秒、任一素材使用 HTTP、参考视频与音频合计超过 3 段。例如 2 段视频加 2 段音频会命中此档 |
| `muse-video` | `5s` / `10s` | 按**请求时长**选档。请求 5 秒，即使实际成片 10 秒，也只按 `5s` 单价收取一次 |

失败任务不收生成费。重复查询和下载不增加生成费用。

### 已有长时型号 `muse-video-60s`

若当前 Key 另行开放此型号，可请求 5、10、15、20、30、40、50 或 60 秒，默认 5 秒，按请求时长选择对应的 `5s` 至 `60s` 档。分辨率为 720p，画幅为 16:9 或 9:16。支持最多 8 张参考图、1 段视频和 1 段音频，素材使用公开 HTTPS 地址。图片和视频角色为 `reference`，音频角色为 `audio_reference`。带参考视频时操作类型为 `video_to_video`，参考视频最长 120 秒；指定 `options.referenceVideoDurations` 时，按视频顺序填写实际秒数。以下为 20 秒示例。

```json
{
  "version": "video.v1",
  "model": "muse-video-60s",
  "operation": "image_to_video",
  "prompt": "以参考图中的灯塔为起点，镜头缓慢横移，露出右侧海湾。",
  "duration_seconds": 20,
  "resolution": "720p",
  "aspect_ratio": "16:9",
  "media_inputs": [
    {"kind": "image", "role": "reference", "url": "https://assets.example.com/lighthouse.jpg"}
  ]
}
```

## 按秒视频参数


使用可调用目标模型的**本站 API Key**，向 `POST /v1/videos` 提交任务。本节列出六款模型的文生、图生与参考素材请求格式。其中 Flash 仅一段参考视频的实测组合均被拒绝；如需此输入可主动选择 Kling 或 H3。每个模型的时长均取整数，默认画幅均为 `16:9`。

### 时长、分辨率与素材数量

每行的默认值是本站在请求中省略对应字段时实际发送的值。「图片」数量包含作为首帧提交的图片。

| `model` | `duration_seconds` 范围（默认） | `resolution` 可选值（默认） | 图片上限 | 视频上限 | 音频上限 |
| --- | --- | --- | ---: | ---: | ---: |
| `kling-v4.0` | 4–30 秒（4） | `720p`、`1080p`（`720p`） | 10 | 5 | 3 |
| `minimax-h3` | 4–15 秒（4） | `768p`、`2k`（`768p`） | 9 | 3 | 3 |
| `seedance-2.0` | 5–15 秒（5） | `480p`、`720p`（`720p`） | 9 | 3 | 3 |
| `seedance-2.0-fast` | 5–15 秒（5） | `480p`、`720p`（`720p`） | 9 | 3 | 3 |
| `seedance-2.5` | 4–30 秒（4） | `480p`、`720p`、`1080p`（`720p`） | 30 | 10 | 10 |
| `seedance-2.5-flash` | 4–30 秒（4） | `480p`、`720p`（`480p`） | 10 | 5 | 5 |

### 画幅、首帧和声音

下表列出六款按秒视频模型的画幅与素材要求。所有模型都不支持 `last_frame`。使用首帧时，整个请求最多传一项 `image/first_frame`。

| 模型 | `aspect_ratio` | 首帧及声音 |
| --- | --- | --- |
| `kling-v4.0` | `16:9`、`9:16`、`1:1`、`21:9`。带素材可用 `adaptive` | 首帧与普通参考图二选一。成片始终带声音，`options.generate_audio: false` 会被拒绝 |
| `minimax-h3` | `1:1`、`2:3`、`3:2`、`3:4`、`4:3`、`9:16`、`16:9`、`21:9`。带素材可用 `adaptive` | 图片使用普通参考图角色。默认带声音，可用 `options.generate_audio: false` 关闭。参考音频总长最多 15 秒 |
| `seedance-2.0` | `16:9`、`9:16`、`1:1`、`4:3`、`21:9` | 首帧与普通参考图二选一。首帧按第一张参考图处理，成片带音轨 |
| `seedance-2.0-fast` | `16:9`、`9:16`、`1:1`、`4:3`、`21:9` | 首帧与普通参考图二选一。首帧按第一张参考图处理，成片带音轨 |
| `seedance-2.5` | `16:9`、`9:16`、`1:1`、`4:3`、`21:9`。带素材可用 `adaptive` | 首帧按第一张参考图处理，计入 30 张图片总量。成片带音轨 |
| `seedance-2.5-flash` | `16:9`、`9:16`、`1:1`、`4:3`、`21:9` | 首帧按第一张参考图处理，计入 10 张图片总量。成片带音轨 |

使用 `adaptive` 时，让模型根据素材决定画幅，省略像素尺寸 `size`。本站校验已开放的分辨率与素材数量，上游进一步核对素材可达性、角色组合和模型画幅。

## 按秒视频请求字段与示例

### 原生 JSON 请求体

使用 `Content-Type: application/json` 和 `Authorization: Bearer YOUR_SUB2API_KEY`。最小请求仅需要 `model` 和 `prompt`。

| 字段 | 类型 / 必填 | 取值、默认值与处理方式 |
| --- | --- | --- |
| `version` | string，可选 | 固定为 `video.v1`，省略时本站补入 |
| `model` | string，必填 | 使用「按秒视频参数」列出的完整小写模型 ID，并确认分组已开放该模型及所选档位 |
| `prompt` | string，必填 | 非空文本。描述主体、动作、镜头或参考素材的用途，仅有空白字符会被拒绝 |
| `operation` | string，可选 | 普通请求省略时按参考视频、参考图/首帧、无视觉素材分别选择 `video_to_video`、`image_to_video`、`text_to_video`。**例外：`seedance-2.5-flash` 仅音频参考时应省略此字段并显式选 `720p`**；若传了 `operation`，本站保留客户端原值。 |
| `duration_seconds` | integer，可选 | 请求的输出秒数。省略时使用模型默认值，范围见「按秒视频参数」的模型表 |
| `resolution` | string，可选 | 模型支持的档位。本站去除前后空格并转为小写，例如 `"2K"` 对应 MiniMax 的 `"2k"`。省略时使用模型默认档位 |
| `aspect_ratio` | string，可选 | 传模型支持的比例，默认 `"16:9"`。可用 `adaptive` 的模型及条件见「按秒视频参数」 |
| `media_inputs` | array of objects，可选 | 按素材顺序传递一个数组。纯文生视频可省略或传 `[]`。每项的 `kind`、`role`、`url` 见下表 |
| `options` | object，可选 | 模型专用选项对象。传布尔值、数组等原生 JSON 类型；需要哪些选项见下表 |

### 素材项和模型选项

| 字段或组合 | 类型 / 取值 | 使用说明 |
| --- | --- | --- |
| `media_inputs[].kind` | `image`、`video`、`audio` | 必填，按类型分别计数，数量上限见「按秒视频参数」 |
| `media_inputs[].role` | `reference`、`first_frame`、`audio_reference` | 参考图片或视频用 `reference`，首帧图用 `first_frame`，音频用 `audio_reference` |
| `media_inputs[].url` | HTTPS URL 字符串 | 素材必须能在整个任务期间由上游读取。本站拒绝 HTTP、带用户名密码的 URL，以及用本地文件、二进制上传或 data URL 作为输入 |
| `image/reference` | 参考图片 | 多条图片对象按数组顺序提交，用于主体、构图和风格参考 |
| `image/first_frame` | 起始帧图片 | 使用首帧且没有参考视频时选 `image_to_video`。Kling、Seedance 2.0 和 2.0 Fast 同时出现首帧和其他参考图时本站会报错。MiniMax H3 拒绝首帧。Seedance 2.5 和 Flash 对每次请求仅接受一个首帧角色，实际按第一张参考图处理 |
| `video/reference` | 参考视频 | 选择 `video_to_video`。MiniMax H3 推荐使用上游托管的 HTTPS `/reference-media/<sha256>.mp4` 素材地址，并保持链接在整个任务期间有效 |
| `audio/audio_reference` | 参考音频 | 可与主画面素材一起提交。MiniMax H3 最多 3 段、总长 15 秒 |
| `options.generate_audio` | boolean | MiniMax H3 默认为有声，`false` 生成静音视频。Kling 总是有声。Seedance 四款模型按带音轨输出 |
| `options.referenceVideoDurations` | array of numbers | 上游要求参考视频时长时，按 `media_inputs` 中视频项的顺序填写每段素材的实际秒数，例如 `[2.25, 4]`。数组长度应等于参考视频数，字段名区分大小写。成片时长通过顶层 `duration_seconds` 设置 |

适配器保留 `options` 中的嵌套字段、`media_inputs` 项内的扩展字段及额外顶层字段。只有目标模型和分组明确提供的扩展项才有对应效果，未知字段的处理由上游决定。

### SDK 兼容写法与冲突规则

| 字段 | 类型 | 映射与约束 |
| --- | --- | --- |
| `seconds` | integer 或整数字符串 | `duration_seconds` 的兼容别名，如 `"8"` |
| `duration` | integer | `duration_seconds` 的另一别名。多个时长字段同时传入时必须相等 |
| `size` | string | 用正整数 `宽x高` 指定像素尺寸，单边最多 8192。短边 480、720、768、1080、1440 分别映射到 `480p`、`720p`、`768p`、`1080p`、`2k`，目标模型须支持该档。宽高按最大公约数约分为画幅，例如 `1280x720` 对应 `720p`、`16:9`。同时传入 `resolution`、`aspect_ratio` 时须与换算结果一致 |
| `input_reference` | string | 单张公开 HTTPS 图片地址，自动转为 `media_inputs` 的一个 `image/reference` 项。与显式 `media_inputs` 互斥。首帧、多图、视频和音频请用原生 `media_inputs` |

使用 OpenAI SDK 时，可用 `client.videos.create()` 的 `seconds`、`size` 和 `extra_body`。例如将 `media_inputs`、`options` 放入 `extra_body`，SDK 会将它们合并到请求顶层。本站同时接受 SDK 发送的 multipart 文本表单及嵌套字段，如 `media_inputs[0][url]`、`options[generate_audio]`。素材使用 HTTPS 地址。

### 示例一：Kling 1080p 文生视频

先在终端设置 `SUB2API_API_KEY` 为可调用该模型的本站 Key：

```bash
curl --fail-with-body -sS 'https://api.zicc.cc/v1/videos' \
  -H "Authorization: Bearer ${SUB2API_API_KEY}" \
  -H 'Content-Type: application/json' \
  --data-binary '{
    "version": "video.v1",
    "model": "kling-v4.0",
    "operation": "text_to_video",
    "prompt": "白色帆船驶入港湾，镜头缓慢跟拍。",
    "duration_seconds": 10,
    "resolution": "1080p",
    "aspect_ratio": "16:9"
  }'
```

### 示例二：MiniMax H3 多模态参考

将下面的 JSON 保存为 `request.json`。把图片、视频和音频占位符替换成当前可用的 HTTPS 素材直链，将 `referenceVideoDurations` 改为参考视频的实际秒数。

```json
{
  "version": "video.v1",
  "model": "minimax-h3",
  "operation": "video_to_video",
  "prompt": "保留参考图中的海岸轮廓，让镜头按参考视频的轨迹移动，并按音乐节拍变换晨光。",
  "duration_seconds": 8,
  "resolution": "2k",
  "aspect_ratio": "adaptive",
  "media_inputs": [
    {"kind": "image", "role": "reference", "url": "https://assets.example.com/coast.jpg"},
    {"kind": "video", "role": "reference", "url": "https://media.example.com/reference-media/REPLACE_WITH_SHA256.mp4"},
    {"kind": "audio", "role": "audio_reference", "url": "https://assets.example.com/beat.mp3"}
  ],
  "options": {"referenceVideoDurations": [4.5], "generate_audio": true}
}
```

```bash
curl --fail-with-body -sS 'https://api.zicc.cc/v1/videos' \
  -H "Authorization: Bearer ${SUB2API_API_KEY}" \
  -H 'Content-Type: application/json' \
  --data-binary @request.json
```

### 按秒计费的 Seedance 请求示例

以下四段 JSON 均可提交到 `POST /v1/videos`。任选其中一段作为请求体。含素材的示例请替换为可访问的 HTTPS 直链。

**Seedance 2.0 · 5 秒文生视频**

```json
{
  "model": "seedance-2.0",
  "prompt": "海面升起薄雾，镜头向远方的灯塔推进。",
  "duration_seconds": 5,
  "resolution": "480p",
  "aspect_ratio": "16:9"
}
```

**Seedance 2.0 Fast · 从竖屏首帧开始**

```json
{
  "model": "seedance-2.0-fast",
  "prompt": "从这张照片开始，镜头缓慢推向花瓣上的露珠。",
  "operation": "image_to_video",
  "duration_seconds": 8,
  "resolution": "720p",
  "aspect_ratio": "9:16",
  "media_inputs": [
    {"kind": "image", "role": "first_frame", "url": "https://assets.example.com/flower.jpg"}
  ]
}
```

**Seedance 2.5 · 1080p 图像与视频参考**

```json
{
  "model": "seedance-2.5",
  "prompt": "保留参考图的蓝白配色，采用参考视频的环绕运镜。",
  "operation": "video_to_video",
  "duration_seconds": 12,
  "resolution": "1080p",
  "aspect_ratio": "16:9",
  "media_inputs": [
    {"kind": "image", "role": "reference", "url": "https://assets.example.com/harbour.jpg"},
    {"kind": "video", "role": "reference", "url": "https://assets.example.com/orbit.mp4"}
  ]
}
```

**Seedance 2.5 Flash · 720p 方形文生视频**

```json
{
  "model": "seedance-2.5-flash",
  "prompt": "晨光落在一朵绽放的花上，镜头保持静止。",
  "duration_seconds": 4,
  "resolution": "720p",
  "aspect_ratio": "1:1"
}
```

### 使用 OpenAI Python SDK 调用按秒视频模型

```python
import os
from openai import OpenAI

client = OpenAI(base_url="https://api.zicc.cc/v1", api_key=os.environ["SUB2API_API_KEY"], max_retries=0)
task = client.videos.create(
    model="kling-v4.0", prompt="从参考首帧开始，镜头沿海岸向前移动。",
    seconds="6", size="1280x720",
    extra_body={
        "operation": "image_to_video",
        "media_inputs": [
            {"kind": "image", "role": "first_frame", "url": "https://assets.example.com/coast.jpg"}
        ],
    },
)
print(task.id, task.status)
```

### 查询、下载与计费

创建后保存本站响应中的 `id`，用同一把 Key 调用 `GET /v1/videos/{id}`。状态变为 `completed` 后调用 `GET /v1/videos/{id}/content` 下载 MP4；`failed` 表示终止。重试同一次创建时可复用相同的 `Idempotency-Key` 和请求体。若返回 `submission_unknown`，保留任务 ID 供平台核对。

查询 `GET /v1/videos/pricing?model=模型ID`，在 `tiers[resolution].unit_price` 读取该分组、该档位的每秒售价。提交时按请求秒数预估，成功后按实际成片秒数结算，实际秒数可带小数。失败任务不计费。无法确认成片时长时，视频仍可下载，账单进入人工核对。

## Seedance 2.5 与 Pro 参数


使用本站 API Key 向 `POST /v1/videos` 提交任务。按条结算的 `seedance-2.5` 和 `seedance-2.5-pro` 使用 `duration` 和素材 URL 数组，支持 720p。按秒结算的同名 `seedance-2.5` 使用 `video.v1` / `media_inputs`，其他分辨率及计费规则见「按秒视频参数」。

### 创建任务的完整字段

纯文生视频只需 `model` 和 `prompt`。有参考素材时，将 URL 放入对应数组，并按数组顺序在提示词中引用。

| 字段 | 类型与要求 | 默认值、范围和用法 |
| --- | --- | --- |
| `model` | 字符串，必填 | 精确填写 `seedance-2.5` 或 `seedance-2.5-pro`。两个名称均为小写 |
| `prompt` | 非空字符串，必填 | 最多 20,000 个 Unicode 字符。可用 `@image1`、`@video1`、`@audio1` 分别引用每个数组的第一项，同一类型的后续素材依次编号 |
| `duration` | JSON 整数，可选 | 输出秒数为 4–30，默认 4。Pro 在下表所列的多素材场景中为 5–30，默认 5 |
| `seconds` | 整数或整数字符串，可选 | `duration` 的 OpenAI 兼容别名，例如 `"6"`。原生 `duration` 只接受整数 |
| `aspect_ratio` / `ratio` | 字符串，可选 | 六种可用画幅见尺寸表。指定具体尺寸时可推导画幅，两者都省略时为 `16:9` |
| `resolution` | 字符串，可选 | 唯一档位为 `720p`，也是默认档位。接受 `720P` |
| `image_size` / `size` | 字符串或宽高对象，可选 | 可传 `"720P"`、尺寸表中的像素字符串，或含正整数 `width` 和 `height` 的对象，如 `{"width":720,"height":1280}`。OpenAI SDK 使用 `size` 字符串 |
| `images` / `image_urls` | URL 字符串数组，可选 | 参考图片，最多 30 张，顺序对应 `@image1`、`@image2` 等 |
| `input_reference` | URL 字符串，可选 | 单张参考图的兼容写法，相当于 `images` 里放入这一条 URL |
| `videos` / `video_urls` | URL 字符串数组，可选 | 参考视频，最多 10 段，顺序对应 `@video1`、`@video2` 等 |
| `audios` / `audio_urls` | URL 字符串数组，可选 | 参考音频，最多 10 段，顺序对应 `@audio1`、`@audio2` 等。Pro 需要搭配参考图片 |
| `sync_mode` | 布尔值，可选 | 省略或填写 `false`，创建后返回异步任务 ID |

同一参数选择一种写法即可。两种写法同时出现时，时长与画幅须一致，素材数组的 URL 和顺序也须一致。例如 `"duration":6` 可以与 `"seconds":"6"` 共存，但与 `"seconds":"8"` 共存会返回 HTTP 400。分辨率档位可与具体尺寸一起提交，例如 `"image_size":"720P","size":"960x960"`。多个具体尺寸或画幅须指向同一行。额外 JSON 字段会保留原类型转交上游，具体功能须由对应模型支持。

### 两个模型的素材与时长限制

图片、视频、音频的数量**合计最多 30 项**，同时满足各类型的上限。素材地址支持 `http://` 和 `https://`，须可由上游读取。地址中不能包含用户名或密码，本地路径、Base64、data URL 和直接上传的二进制文件均不适用。

| 模型与素材组合 | 可请求的输出时长 | 省略时长 | 补充要求 |
| --- | --- | --- | --- |
| `seedance-2.5` | 4–30 秒 | 4 秒 | 支持纯文本及图、视频、音频参考；没有 Pro 的音频配图要求 |
| `seedance-2.5-pro`，纯文本或最多 9 张图，且无视频、音频 | 4–30 秒 | 4 秒 | 第 9 张图仍可请求 4 秒 |
| `seedance-2.5-pro`，10 张及以上图片，或含任意视频或音频 | 5–30 秒 | 5 秒 | 有参考音频时至少配 1 张图。有视频或音频时，两类参考素材的时长合计最多 30 秒 |

两个模型的参考素材规格均列有 20 MiB 的大小上限和长边 1920、短边 1080 像素的尺寸上限。本站在创建时校验 URL、数量、输出时长及 Pro 的配图要求。远程文件的实际字节数、尺寸和音视频素材时长由上游读取后校验。Pro 的 30 秒素材总时长与 `duration` 指定的成片时长分别计算。

### 输出画幅和像素尺寸

| `aspect_ratio` 或 `ratio` | `image_size` 或 `size` |
| --- | --- |
| `16:9`（默认） | `1280x720` |
| `9:16` | `720x1280` |
| `1:1` | `960x960` |
| `4:3` | `1112x834` |
| `3:4` | `834x1112` |
| `21:9` | `1470x630` |

### JSON 请求示例

使用自己的本站 Key。以下 Bash 示例会创建一条标准版任务，省略时长、分辨率和尺寸时使用 4 秒、720p、16:9。

```bash
curl --fail-with-body -sS "https://api.zicc.cc/v1/videos" \
  -H "Authorization: Bearer ${SUB2API_API_KEY}" \
  -H "Content-Type: application/json" \
  -d '{"model":"seedance-2.5","prompt":"清晨的海浪缓慢退去，露出湿润的沙滩。"}'
```

把下列 JSON 发到同一接口，可用 Pro 生成 8 秒竖屏视频。先把三个示例地址替换为真实的图片、视频、音频 URL。

```json
{
  "model": "seedance-2.5-pro",
  "prompt": "让 @image1 中的海岸出现在画面里，参考 @video1 的运镜，按 @audio1 的节奏剪辑。",
  "duration": 8,
  "resolution": "720p",
  "aspect_ratio": "9:16",
  "image_size": {"width": 720, "height": 1280},
  "images": ["https://assets.example.com/coast.jpg"],
  "videos": ["https://assets.example.com/camera.mp4"],
  "audios": ["https://assets.example.com/beat.mp3"]
}
```

### SDK 与 multipart 写法

使用带 `client.videos` 的 OpenAI Python SDK，Base URL 填本站的 `/v1` 地址。SDK 的 `extra_body` 会把扩展字段合并到请求顶层。直接发送 JSON 时，同样的 `images`、`videos`、`audios` 等字段直接放在顶层。

```python
import os
import time
from openai import OpenAI

client = OpenAI(
    base_url="https://api.zicc.cc/v1",
    api_key=os.environ["SUB2API_API_KEY"],
    max_retries=0,
)
task = client.videos.create(
    model="seedance-2.5-pro",
    prompt="以 @image1 的色调生成海岸日出，镜头缓慢向前移动。",
    seconds="6",
    size="1280x720",
    extra_body={"images": ["https://assets.example.com/coast.jpg"]},
)
print(task.id)
while task.status in ("queued", "in_progress"):
    time.sleep(5)
    task = client.videos.retrieve(task.id)
if task.status != "completed":
    raise RuntimeError(task.error or task.status)
client.videos.download_content(task.id).write_to_file("seedance.mp4")
```

也支持 `multipart/form-data` 文本表单。素材列表可用 JSON 数组文本、重复的同名字段（如 `images` 或 `images[]`），也可用从 0 开始且连续的 `images[0]`、`images[1]`。同一列表只选一种索引方式。宽高对象可分别用 `image_size[width]` 和 `image_size[height]` 两个文本字段提交。所有素材均填 URL。

### 查询、下载与重试

保存创建响应的 `id`，使用**创建任务时的同一把本站 Key** 调用 `GET /v1/videos/{id}`。状态为 `queued` 或 `in_progress` 时继续轮询，`completed` 后用 `GET /v1/videos/{id}/content` 下载 MP4，`failed` 时读取 `error.code` 和 `error.message`。此分组成功任务按次结算，失败或安全拦截不扣费，查询与重复下载不另计费。

创建请求可加 `Idempotency-Key` 请求头，最长 256 字节。重试同一请求时复用该值。同一本站 Key 使用相同幂等键并提交相同参数，会返回原任务；修改参数后复用旧值会返回 HTTP 409。停止轮询后，后台仍会跟踪任务。

## Gemini Omni 参数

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

## Muse 视频参数

本节适用于接收单张首帧的原生 Muse。使用多参考图的同名模型时，请按「混合视频分组」章节的 `video.v1` 格式提交。

文生视频和首帧图生视频的**期望时长最长为 10 秒**。`duration` 或 `seconds` 填写 1–10 之间的整数，两个字段都省略时默认 5 秒。实际成片时长以生成的视频文件为准。

### JSON 字段总表

文生视频与图生视频使用同一个 POST 接口。除下表外，没有其他已经接通的 Muse 视频生成参数。

| 字段 | 类型 | 必填 | 省略时行为 | 可用值、限制及作用 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | 不允许省略 | 使用 `muse-video`。本站识别时去除首尾空白、不区分大小写，建议固定小写 |
| `prompt` | string | 是 | 不允许省略 | 非空提示词；去除首尾空白后仍须有内容。文生视频、图生视频都必填。无单独公开的字符上限，仍受请求体大小和上游限制 |
| `duration` | integer | 否 | 与 `seconds` 均未提供时为 `5` | **1–10**，单位秒，表示期望时长。必须传 JSON 数字，不支持 `"10"`、`2.5`、`0`、`11` |
| `seconds` | integer | 否 | 使用 `duration` 或默认 5 秒 | `duration` 的兼容别名，范围同为 1–10，同时提供时 `duration` 优先 |
| `aspect_ratio` | string | 否 | 不发送画幅提示，由上游决定 | 本站统一字段；推荐七种常用比例。最终采用的画幅字符串最多 16 个 Unicode 字符 |
| `size` | string | 否 | 回退 `aspect_ratio` | 上游原生画幅提示字段，优先于 `aspect_ratio`。建议填写宽高比 |
| `resolution` | string | 否 | `"auto"` | 下载文件的输出分辨率。使用小写 `"auto"`、`"720p"`、`"1080p"`，可与 `aspect_ratio` 同时使用。三个选项共用该模型的 `tiers.auto` 报价 |
| `image` | string 或 object | 图生视频时提供一个图片字段 | 无图片则文生视频 | 单张首帧；支持图片 data URL、公开 HTTP(S) URL、纯 base64，或下文的兼容对象格式；不支持数组 |
| `input_reference` | string 或 object | 图生视频时提供一个图片字段 | 回退 `image`，都没有则文生视频 | 首帧图片别名；与 `image` 使用同样格式。实际优先采用 `image` |
| `n` | number | 否 | `1` | 只能为 `1`，一次创建一条任务；批量需求应分别 POST |

可选字段建议直接省略，不依赖 `null`。当前解析器将 `duration`、`seconds`、`size`、`aspect_ratio`、`resolution`、`image`、`input_reference` 的 `null` 视作未提供；`n: null` 不合法。`resolution: ""` 也会作为自动输出处理。

### 字段优先级和冲突规则

| 目的 | 选择顺序 | 注意事项 |
| --- | --- | --- |
| 时长 | 非 null 的 `duration` → 非 null 的 `seconds` → `5` | 两个字段都出现时，二者都必须合法；不能用合法 `duration` 掩盖非法 `seconds` |
| 画幅 | 去空白后非空 `size` → 去空白后非空 `aspect_ratio` → 不指定 | 两字段都应是字符串或 null；采用的值最多 16 字符 |
| 首帧 | 非空 `image` → 非空 `input_reference` → 不指定 | 两者都出现时仍会验证各自格式；建议只提供一种 |

例如 `duration: 10, seconds: 8` 使用 10 秒；`size: "9:16", aspect_ratio: "16:9"` 使用竖屏 `9:16`。API 省略画幅时不强制 `16:9`；工作台的界面初始值与 API 默认值是两回事。

### 输出分辨率与画幅

| 推荐画幅 | 常见用途 |
| --- | --- |
| `16:9` | 横屏视频 |
| `9:16` | 竖屏短视频 |
| `1:1` | 方形展示 |
| `4:3` | 传统横屏画幅 |
| `3:4` | 传统竖屏画幅 |
| `3:2` | 横向摄影画幅 |
| `2:3` | 纵向摄影画幅 |

工作台提供以上七种画幅。选择自动分辨率时，Muse 接收画幅提示，下载文件保留源片尺寸。自动档也可通过 API 发送其他不超过 16 字符的画幅提示，例如 `"size": "21:9"`。实际画幅由上游生成结果决定。

文生视频和首帧图生视频使用相同的 `resolution` 字段。下表为可下载视频的宽 × 高：

| 输出分辨率 | 横屏 16:9 | 竖屏 9:16 | 方形 1:1 |
| --- | --- | --- | --- |
| `auto`（默认） | 保留源片尺寸 | 保留源片尺寸 | 保留源片尺寸 |
| `720p` | 1280 × 720 | 720 × 1280 | 720 × 720 |
| `1080p` | 1920 × 1080 | 1080 × 1920 | 1080 × 1080 |

固定档将短边设为 720 或 1080 像素，长边按画幅计算并取最接近的偶数。源片会等比缩放，必要时居中补边。放大后的细节取决于源片。

固定档省略画幅或填写 `"aspect_ratio": "auto"` 时，按源片的显示比例计算长边。指定画幅时使用正整数宽高，例如 `"aspect_ratio": "9:16"` 或 `"size": "1080x1920"`。后者表示 9:16 的比例，搭配 `"resolution": "720p"` 时输出 720 × 1280。计算出的长边最多为 8192 像素。

### 首帧图片的全部兼容形式

推荐两种字符串形式：

```json
{
  "image": "https://your-public-cdn.example/first-frame.png"
}
```

```json
{
  "image": "data:image/png;base64,iVBORw0KGgo..."
}
```

省略号仅为说明，实际请求必须是完整且有效的图片编码。

本站还兼容以下对象形式；后端会提取 URL 并转成上游需要的字符串：

| 写法 | 是否支持 |
| --- | --- |
| `"image": {"url": "https://…"}` | 支持，工作台采用的格式 |
| `"image": {"image_url": "https://…"}` | 支持 |
| `"image": {"image_url": {"url": "https://…"}}` | 支持 |
| `"input_reference": "data:image/jpeg;base64,…"` | 支持 |
| `"input_reference": {"url": "https://…"}` | 支持；该对象兼容由本站提供 |
| `"image": "完整纯base64"` | 上游支持，默认按 PNG 解码；更推荐带正确 MIME 的 data URL |
| 顶层 `"image_url": "https://…"` | 不支持，不会被当成首帧 |
| `"image": ["https://…"]` | 不支持，单张也不能用数组 |
| `"images": […]` / `"reference_images": […]` | 不支持，会被拒绝，空数组也不例外 |

图片要求及边界：

- 推荐 PNG、JPEG、WebP；工作台允许这三种格式，每张不超过 **20 MiB**。这不是 Muse API 的独立统一素材校验；API 仍受站点请求体和上游限制。
- 上游通过 HTTP(S) 下载参考图时限制 **20 MiB**，最多处理 5 次重定向，图片读取默认超时 20 秒。
- 图片 URL 必须公开可访问，不需要额外登录或 Authorization。上游会拒绝解析到内网、环回等非公开地址的 URL。
- 本地文件路径、`file://`、浏览器 `blob:` 地址不能作为图片 URL。请把本地文件转成 data URL。
- data URL/纯 base64 还受本站整体请求体大小限制。base64 会使数据体积约增加三分之一；不能把“原图 20 MiB”理解为所有部署都能接收编码后的 JSON。
- 本接口没有提供可信的最小宽高、强制像素尺寸或图片与输出画幅必须一致的官方约束表。建议使用清晰、比例接近期望视频的首帧；这是输入建议，不是硬性参数规则。

### 文生视频与图生视频示例

#### 最小文生视频

```json
{
  "model": "muse-video",
  "prompt": "枫叶在微风中缓缓飘落，镜头缓慢向前推进。"
}
```

该请求使用本站默认期望时长 5 秒，不指定画幅或固定分辨率。

#### 请求 10 秒的文生视频

```bash
curl --fail-with-body "$SUB2API_BASE_URL/v1/videos/generations" \
  -H "Authorization: Bearer $SUB2API_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "muse-video",
    "prompt": "海边日落，浪花轻拍礁石，镜头平稳缓慢横移。",
    "duration": 10,
    "aspect_ratio": "16:9",
    "resolution": "720p",
    "n": 1
  }'
```

#### 单张首帧图生视频

```bash
curl --fail-with-body "$SUB2API_BASE_URL/v1/videos/generations" \
  -H "Authorization: Bearer $SUB2API_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "muse-video",
    "prompt": "保持主体外观与构图，让头发和衣角随风轻轻摆动，镜头缓慢推近。",
    "duration": 8,
    "aspect_ratio": "9:16",
    "resolution": "1080p",
    "image": {"url": "https://your-public-cdn.example/first-frame.png"}
  }'
```

将示例图片地址替换成自己的公开图片。图生视频没有单独的 `mode` 开关：存在有效的 `image` / `input_reference` 即使用首帧图生视频。

#### 使用上游原生字段

```json
{
  "model": "muse-video",
  "prompt": "让画面中的小船缓缓前进，水面出现自然涟漪。",
  "seconds": 10,
  "size": "16:9",
  "input_reference": "https://your-public-cdn.example/boat.png"
}
```

上述 JSON 可提交到本站 `/videos` 或 `/videos/generations`。两者是兼容入口，不应为同一创作同时调用两次。

### 未支持的功能与参数

以下能力没有被当前 Muse 适配接通。某些未知 JSON 字段可能被忽略，并不一定返回错误；“请求成功”不能证明这些字段生效。

| 功能 / 字段 | 当前行为或替代方式 |
| --- | --- |
| 其他分辨率档位，如 `resolution=480p/2k/4k` | 返回参数错误 |
| `width`、`height`、`image_size` | 不作为 Muse 输出尺寸控制传给上游 |
| `fps`、`frame_rate`、`bitrate`、编码/质量档位 | 未接通，不能控制输出帧率、码率或编码质量 |
| `seed`、`negative_prompt`、`guidance_scale`、`steps` | 未接通；`seed` 不提供可重复生成保证。额外描述可写入 prompt，但不等价于原生控制 |
| `first_frame`、`last_frame`、首尾帧模式 | 这些字段未接通；首帧必须用 `image` 或 `input_reference`；尾帧不支持 |
| `image_references`、`video_references`、多参考图 | 未接通；`images` / `reference_images` 明确拒绝 |
| `video`、`video_url`、视频编辑/视频续写 | 当前 Muse 模型不支持；不要调用 `/videos/edits` 或 `/videos/extensions` |
| `audio`、`audio_url`、`generate_audio`、`audio_enabled`、配音、口型控制 | 没有独立控制参数；不承诺生成结果必然有声或无声 |
| `watermark` | 没有水印开关，不承诺无水印 |
| `response_format`、`b64_json`、缩略图、封面/分镜提取 | 视频通过受保护的 `/content` 获取，不提供这些返回形式 |
| `stream` / SSE、`async=false` | 不支持切换；本接口始终采用异步任务流程 |
| `callback_url` / webhook | 没有任务回调，客户端轮询 |
| `timeout` / `priority` | 不是可用的 Muse 请求参数；客户端超时和服务端配置分别管理 |
| `user`、`metadata` | 不作为 Muse 视频生成或历史自定义字段透传 |
| multipart 文件上传 | 当前视频适配仅支持 JSON；将图片编码为 data URL，或提供公开图片 URL |
| `Idempotency-Key` | 没有公开的创建幂等保证 |
| 取消、单任务 DELETE、重新生成/混剪端点 | 未提供；重新 POST 是新的生成任务；清空历史不等于取消 |

Grok、Gemini Omni、Sora 等模型的文档中即使存在上述参数，也不能直接套用到 `muse-video`。使用 OpenAI SDK 时，某些 `videos` 封装会强制 multipart、限定模型/seconds/size 或假定不同响应结构；建议优先使用本文展示的 HTTP JSON 调用，不能承诺所有 SDK 的 `videos.create()` 可直接兼容。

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

这两个接口使用 `grok-imagine-video`，需要 Grok 分组或实际路由到 Grok 的配置以及上游支持。Muse/Omni 的参考视频不等于这两个端点。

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
3. 每约 5 秒查询状态。
4. 成功后调用同一任务的 `/content` 下载。

Seedance 队列、按秒视频接口和混合视频分组返回 OpenAI 风格的视频对象。轮询 `status`，在 `completed` 时下载，在 `failed` 时读取 `error`。任务可凭创建响应中的 `id` 恢复，即使客户端已经退出，后台仍会跟踪该任务。

创建响应可能仅包含 ID，也可能包含状态：

```json
{"id":"task_example","request_id":"task_example","object":"video.generation.task","status":"pending"}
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

建议约 5 秒查询一次，并设整体等待上限，例如 10–20 分钟。达到客户端等待上限不代表任务已失败或取消，可稍后用同一 ID 恢复查询。

| 类别 | 客户端应兼容的状态 | 下一步 |
| --- | --- | --- |
| 处理中 | `pending`、`queued`、`processing`、`in_progress`、`running` | 继续查询 |
| 生成完成 | `done`、`completed`、`succeeded`、`success` | 调用 `/content` 下载 |
| 终止失败 | `failed`、`expired`、`cancelled`、`canceled`、`error` | 读取 `error`，停止轮询 |

Muse 与 Omni 的适配响应通常归一为 `pending/done/failed`；本地持久化结果和历史使用 `processing/completed/failed`。Grok 原生可能返回 `pending/done/expired/failed`。不要只判断单一的 `completed`。

完成示例：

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
| `seconds` / `size` | string | Seedance 队列、按秒视频接口和混合视频分组返回请求的秒数和尺寸。按秒视频接口使用自适应画幅等情况时，`size` 可能为空 |
| `output_seconds` | number，可选 | 按秒视频接口核实的成片秒数，可含小数。用于按秒结算，与创建时请求的 `seconds` 分开读取 |
| `progress` | number，可选 | 上游提供的进度，不保证持续更新 |
| `video.url` | string，可选 | 完成后的地址，可能是本平台相对路径，也可能是上游地址；统一下载方式仍是 `/content` |
| `video.duration` | integer，可选 | Grok 上游可能提供的输出时长；Muse/Omni 不保证返回 |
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

请确认 HTTP 成功状态及响应 `Content-Type`，不要把错误 JSON 当成 MP4。示例客户端已处理这一点。

- 统一调用固定的本网关 `/content` 路径，不要把本平台 Key 发送到上游返回的其他域名。
- 首次下载可能同时拉取、保存或转换视频，因此会比普通文件下载耗时更长。一般按 MP4 接收，最终格式以 `Content-Type` 为准。
- `Range` 断点读取依赖已保存内容；首次下载可能返回完整 200，后续可能返回 206，不保证第一次就按范围返回。
- 原生 Muse、Omni 和 Grok 使用本站保存流程时，视频结果上限为 512 MiB。Seedance 队列、按秒视频接口和混合视频分组通过任务的 `/content` 接口读取上游媒体。
- `done` 表示生成完成；`content_available` 表示已保存可供访问的内容。两者不必同时出现，生成完成后仍应调用 `/content`。

### 历史记录

```bash
curl --fail-with-body -sS "$SUB2API_BASE_URL/v1/videos/tasks?limit=10" \
  -H "Authorization: Bearer $SUB2API_API_KEY"
```

`limit` 默认 10，最大 50；小于等于 0 时按 10。当前没有基于游标的翻页参数。

Seedance 队列、按秒视频接口和混合视频分组的任务使用独立记录。接入这些线路时请保存创建响应的 `id`，通过 `GET /v1/videos/{id}` 恢复查询。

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

### 完整 Python 示例

使用 Python 3.10+，安装 `requests`。首次运行将创建一条生成任务；设置环境变量 `MUSE_TASK_ID` 后只恢复该任务，不再次创建。

```bash
python -m pip install requests
export SUB2API_BASE_URL="https://api.zicc.cc/v1"
export SUB2API_API_KEY="YOUR_SUB2API_KEY"
# 可选：本地首帧；不设置则文生视频
# export MUSE_IMAGE_PATH="first-frame.png"
# 可选：恢复已有任务时设置，优先于创建
# export MUSE_TASK_ID="task_0123456789abcdef"
python muse_video_example.py
```

保存下面代码为 `muse_video_example.py`：

```python
import base64
import mimetypes
import os
import time
from datetime import datetime, timezone
from email.utils import parsedate_to_datetime
from pathlib import Path
from urllib.parse import quote

import requests

BASE = os.getenv("SUB2API_BASE_URL", "https://api.zicc.cc/v1").rstrip("/")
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
    task_id = os.getenv("MUSE_TASK_ID", "").strip()
    if not task_id:
        payload = {
            "model": "muse-video",
            "prompt": "海边日落，浪花轻拍礁石，镜头平稳缓慢横移。",
            "duration": 10,
            "aspect_ratio": "16:9",
            "resolution": "auto",
        }
        image_path = os.getenv("MUSE_IMAGE_PATH", "").strip()
        if image_path:
            path = Path(image_path)
            mime = mimetypes.guess_type(path.name)[0]
            if mime not in {"image/png", "image/jpeg", "image/webp"}:
                raise ValueError("首帧请使用 PNG、JPEG 或 WebP")
            if path.stat().st_size > 20 * 1024 * 1024:
                raise ValueError("示例限制首帧不超过 20 MiB")
            encoded = base64.b64encode(path.read_bytes()).decode("ascii")
            payload["image"] = f"data:{mime};base64,{encoded}"

        price = check(session.get(
            f"{BASE}/videos/pricing", params={"model": "muse-video"}, timeout=30
        )).json()
        mode = price["billing_mode"]
        if mode not in {"per_request", "video"}:
            raise RuntimeError(f"未支持的计费方式: {mode}")
        units = 1 if mode == "per_request" else payload["duration"]
        print("预估费用 USD:", price["tiers"]["auto"]["unit_price"] * units, flush=True)

        # 不对创建 POST 自动重试；网络中断时先核查历史。
        task = check(session.post(
            f"{BASE}/videos/generations", json=payload, timeout=(15, 120)
        )).json()
        task_id = task.get("request_id") or task.get("id")
        if not task_id:
            raise RuntimeError(f"创建响应缺少任务 ID: {task}")
        print("请保存任务 ID:", task_id, flush=True)

    path_id = quote(task_id, safe="")
    started = time.monotonic()
    deadline = started + 30 * 60  # 客户端等待上限，可自行调整。
    while time.monotonic() < deadline:
        delay = 15 if time.monotonic() - started >= 300 else 5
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
        raise TimeoutError(f"停止等待；任务未取消。设置 MUSE_TASK_ID={task_id} 可继续查询")

    # 构造本站下载地址，避免向外部 URL 发送本站 Key。
    output = Path("muse-video.mp4")
    partial = output.with_suffix(".mp4.part")
    with session.get(f"{BASE}/videos/{path_id}/content", stream=True,
                     timeout=(15, 600)) as response:
        check(response)
        if not response.headers.get("Content-Type", "").lower().startswith("video/"):
            raise RuntimeError("下载响应不是视频，请检查错误信息")
        with partial.open("wb") as target:
            for chunk in response.iter_content(1024 * 1024):
                if chunk:
                    target.write(chunk)
    partial.replace(output)
    print("已保存:", output.resolve())


if __name__ == "__main__":
    main()
```

本例只对查询做有限时间内的重试。下载中断时可以用 `MUSE_TASK_ID` 重新运行；会查询和下载原任务，不会创建第二条视频。

### 完整 Node.js 示例

使用 Node.js 20+，不需要 OpenAI SDK。环境变量与 Python 示例相同；保存为 `muse-video-example.mjs`，运行 `node muse-video-example.mjs`。本例为文生视频；图生视频在 `payload` 中按“Muse 视频参数”栏目添加 `image` 即可。

```javascript
import { createWriteStream } from 'node:fs';
import { rename } from 'node:fs/promises';
import { Readable } from 'node:stream';
import { pipeline } from 'node:stream/promises';

const base = (process.env.SUB2API_BASE_URL || 'https://api.zicc.cc/v1').replace(/\/$/, '');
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

let taskId = (process.env.MUSE_TASK_ID || '').trim();
if (!taskId) {
  const payload = {
    model: 'muse-video', prompt: '海边日落，镜头缓慢平移。',
    duration: 10, aspect_ratio: '16:9', resolution: 'auto',
  };
  const price = await readJSON(await fetch(`${base}/videos/pricing?model=muse-video`, {
    headers, signal: AbortSignal.timeout(30000),
  }));
  if (!['per_request', 'video'].includes(price.billing_mode)) throw new Error('未知计费方式');
  console.log('预估费用 USD:', price.tiers.auto.unit_price * (price.billing_mode === 'video' ? payload.duration : 1));

  // 创建请求不自动重试。
  const task = await readJSON(await fetch(`${base}/videos/generations`, {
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
  const delay = Date.now() - started >= 300000 ? 15000 : 5000;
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
if (!completed) throw new Error(`停止等待，任务未取消。设置 MUSE_TASK_ID=${taskId} 可恢复`);

const response = await fetch(`${base}/videos/${pathId}/content`, {
  headers, signal: AbortSignal.timeout(600000),
});
if (!response.ok) throw new Error(`下载失败 HTTP ${response.status}: ${(await response.text()).slice(0, 1000)}`);
if (!response.body) throw new Error('下载响应没有内容');
if (!(response.headers.get('Content-Type') || '').toLowerCase().startsWith('video/')) {
  throw new Error('下载响应不是视频，请检查错误信息');
}
await pipeline(Readable.fromWeb(response.body), createWriteStream('muse-video.mp4.part'));
await rename('muse-video.mp4.part', 'muse-video.mp4');
console.log('已保存 muse-video.mp4');
```

Windows PowerShell 设置环境变量时使用 `$env:SUB2API_API_KEY="…"`、`$env:SUB2API_BASE_URL="…"`；Bash 示例中的 `export` 不能直接照搬到 PowerShell。使用 curl 时可明确调用 `curl.exe`。

### 通用 HTTP 与 SDK 注意事项

这两份完整示例使用原生 Muse 线路。Omni 和 Grok 共用创建、查询、下载路径；替换请求体时须采用各自参数表，并同步修改报价的模型和分辨率档位，不能只替换模型名称。

Seedance 队列、按秒视频接口和混合视频分组支持 OpenAI Videos 的 JSON 和 multipart 文本字段；按当前模型的报价档位选择 SDK 示例后，再通过 `extra_body` 传扩展字段。使用原生 Muse、Omni 或 Grok 时需核对客户端采用的请求格式和任务状态。

- 本文推荐 JSON HTTP 客户端，避免 SDK 模型类型限制。
- Muse 的 `seconds` 必须是数字；Omni 接受数字字符串；不要共用未经转换的 SDK 默认请求体。
- xAI SDK 的 `image_url`、`last_frame_url`、`video_url` 或 Vercel SDK 的 `aspectRatio`、`frameImages`、`providerOptions` 属于 SDK 封装参数，**不是本文 HTTP JSON 的字段名称**。
- 使用 SDK 时须确认其 `base_url` 指向本平台、请求实际发往 `/v1/videos` 或对应路径、字段完整保留，并兼容本文任务状态。
- `pollTimeoutMs`、`poll_interval` 等通常属于客户端轮询设置，不应当作模型请求参数发送。

## 计费与常见问题

### 计费规则

| 使用的本站 Key | 提交前如何报价 | 成功后的结算 |
| --- | --- | --- |
| 按秒视频接口 | 查询当前模型分辨率档的每秒单价，以请求时长估算 | 用提交时确定的每秒单价乘已核实的成片秒数。例如请求 7 秒，实际成片 5.25 秒，按 5.25 秒结算。无法核实时保留下载并进入人工核对 |
| 混合视频分组 | Muse 查请求时长档，Magi 查 `standard` 或 `premium` 档 | 成功后按命中档位结算一次，选档条件见「混合视频分组」 |
| Seedance 队列 | 查询对应模型的按次单价 | 每个成功任务结算一次。失败或安全拦截不扣费 |

以上分组的状态查询和重复下载均不产生新的生成费用。

1. 使用当前 Key 调用 `/v1/videos/pricing`，按所选模型和分辨率读取单价。
2. 按次模式：预估费用 = `unit_price × 任务数量`，不乘视频时长。
3. 按秒模式：常规生成预估费用 = `unit_price × 提交秒数 × 任务数量`。Muse 的秒数是期望时长，建议以站点配置的按次价卡为准。
4. `unit_price` 已含报价倍率。视频独立倍率、用户专属倍率、渠道价卡等由服务端处理，客户端不要重复计算。
5. 普通新建任务接收成功不代表已扣生成费；当前持久化任务通常在视频保存、可播放后结算。旧任务或非持久化路径可能在首次确认完成时结算。
6. 同一任务重复查询、下载使用已有去重逻辑，不应产生新的生成费用。重新 POST 创建新任务则属于新的一次生成。
7. 普通生成失败通常不收生成费；**Grok 明确的内容政策拒绝有单独规则**：当前代码对相应上游拒绝收取固定 `$0.10`，即使没有视频输出也可能产生费用，最终以使用记录为准。不要把所有失败一概理解成免费。
8. 报价用于提交前预估，不是锁价凭证。服务端任务保留计费模型等元数据，实际费用查看用量记录；编辑/延长的特殊口径见“Grok 视频编辑与延长”小节。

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
| 400，时长字段无效 | 原生 Muse 需要 1–10 的 JSON 整数，多参考图 Muse 只接受 5 或 10 秒 | 按报价选择对应的 Muse 章节并修正时长 |
| 400 `api_key_in_query_deprecated` | 把 Key 放在查询参数中 | 改为 Bearer 请求头 |
| 401 | Key 缺失、无效或被停用 | 检查请求头和 Key 状态 |
| 403 `permission_error` | 分组无媒体权限、模型不在允许列表 | 检查 Key 所属分组及模型权限 |
| 403 `API_KEY_EXPIRED` 等 | Key 已过期或额度限制 | 检查 Key 有效期、额度和账户状态 |
| 404 `not_found_error` | 任务不存在、不属于当前 Key、路由/平台不支持 | 检查任务 ID、原 Key 及后台版本 |
| 404，报价路径返回 `Video request not found` / `Videos API is not supported…` | 前端已更新、后端仍为不包含报价接口的旧版本 | 更新后端；不是未配置价格 |
| 409 `video_not_ready` | 内容尚不能下载 | 继续查询原任务 |
| 409 `idempotency_error` | Seedance 队列、按秒视频接口或混合视频分组重复使用幂等键，却修改了请求参数 | 恢复原请求时复用原参数。确需新建时使用新的幂等键 |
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
| `Idempotency-Key` 防重复创建 | Seedance 队列、按秒视频接口和混合视频分组支持按本站 Key 重放相同创建请求。Omni、原生 Muse 没有该项创建保证 |
| 一次请求 `n>1` | Omni/Muse 拒绝；Grok 官方生成 schema 未列批量 n，统一使用多任务 |
| `stream`、`fps`、`negative_prompt`、`watermark` | 请按具体模型参数表判断支持范围 |
| `POST /chat/completions` 输出视频 | 本指南不提供此工作流，视频任务走 `/v1/videos` |
| 取消单个统一视频任务 | 未提供；清空历史不是取消 |
| 模型扩展字段 | Seedance 队列、按秒视频接口和混合视频分组保留额外 JSON 字段，Grok 通常也会透传，具体效果由对应模型决定。Omni、原生 Muse 根据各自支持的字段构造请求 |
| 任意模型名 | 不支持；使用当前 Key 的目录和管理员已配置的映射 |

部署在特定第三方 Grok 代理上时，平台可能转换 `duration → seconds`、`image → image_url`，并缩减该代理不支持的比例/分辨率。用户优先发送本文标准字段；上游能力不完整时，以站点确认的能力为准。

Seedance 的 Ark 原生协议使用 `/contents/generations/tasks` 和 `content` 数组。本文的 Seedance 2.5 与 Pro 示例使用本站 `/v1/videos`。

`gemini-omni-1.2-flash` 是本次对接上游的模型名称，不能据此套用 Google Veo 或 Gemini 原生 `generateContent` API。
