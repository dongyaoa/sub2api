# 图片生成接入文档

通过统一的图片异步接口接入 OpenAI、Gemini 和 Grok 图片模型，支持文生图、图片编辑和多参考图。GPT Image 可生成透明背景图片和 GIF 动图，Banana 3 支持 8K、图层拆分、SVG 与蒙版编辑。模型权限、可用档位、价格和并发额度以当前 API Key 所属分组及实际接口响应为准。

## 快速开始

### 地址与鉴权

| 项目 | 内容 |
| --- | --- |
| 站点根地址 | `https://api.zicc.cc`，不带 `/v1` |
| 文生图接口 | `POST /v1/images/generations/async` |
| 图片编辑接口 | `POST /v1/images/edits/async` |
| 查询任务 | `GET /v1/images/tasks/{task_id}` |
| 鉴权请求头 | `Authorization: Bearer YOUR_API_KEY` |
| JSON 请求类型 | `Content-Type: application/json` |

使用本站生成的用户 API Key，并确认其分组已开放所需模型和图片生成功能。创建任务、查询任务和读取历史都必须使用**提交任务时的同一个 Key**，同一用户的另一个 Key 不能代查。

接入流程：**提交图片任务 → 保存 `task_id` → 轮询至完成 → 读取 `result.data[]` → 保存图片**。

### 第一个请求

以下 cURL 示例使用 Bash / Git Bash 语法。将占位值替换为自己的 Key；生产应用建议从自己的后端调用接口。

```bash
export BASE_URL="https://api.zicc.cc"
export API_KEY="YOUR_API_KEY"

curl "$BASE_URL/v1/images/generations/async" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-image-2",
    "prompt": "白色陶瓷杯的电商产品摄影，浅灰背景，柔和自然光，无水印",
    "n": 1,
    "size": "1024x1024"
  }'
```

成功提交返回 HTTP `202` 和任务 ID；`202` 只表示已接受，图片仍在生成。将返回的 ID 用于后续查询：

```bash
curl "$BASE_URL/v1/images/tasks/imgtask_example" \
  -H "Authorization: Bearer $API_KEY"
```

Windows PowerShell 可使用「异步任务与结果」中的 Python 示例，或用 `curl.exe` 并调整续行语法。SDK 如果要求含版本的 Base URL，填写 `https://api.zicc.cc/v1`，避免重复 `/v1/v1`。

### 接口速查

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/v1/models?image_studio=1` | 查询当前 Key 可用的图片模型 |
| GET | `/v1/images/pricing?model={model}` | 查询当前模型报价 |
| POST | `/v1/images/generations/async` | 异步文生图，JSON 请求 |
| POST | `/v1/images/edits/async` | 异步图片编辑，推荐 multipart 请求 |
| GET | `/v1/images/tasks/{task_id}` | 查询任务与结果 |
| GET | `/v1/images/tasks?limit=10` | 当前 Key 的图片历史 |
| DELETE | `/v1/images/tasks/{task_id}` | 删除单条记录，不能取消生成 |
| DELETE | `/v1/images/tasks` | 清空当前 Key 的记录 |
| POST | `/v1/images/generations` | OpenAI / Grok 同步文生图 |
| POST | `/v1/images/edits` | OpenAI / Grok 同步编辑 |
| POST | `/v1beta/models/{model}:generateContent` | Gemini 原生生图 |
| POST | `/v1beta/models/{model}:streamGenerateContent?alt=sse` | Gemini 原生流式生图 |

生产接入优先使用异步接口，减少长请求受代理超时的影响。Gemini 使用异步 Images 兼容入口；其原生 `/v1beta/models/{model}:generateContent` 请求与响应不同，不能直接混用。异步接口需要站点对象存储配置可用。

## 模型与参数

### 查询当前 Key 的模型

```bash
curl "https://api.zicc.cc/v1/models?image_studio=1" \
  -H "Authorization: Bearer YOUR_API_KEY"
```

客户端应使用返回的完整 `id`，保留 `-preview` 等后缀。列表受分组白名单、账户模型配置和上游快照影响；模型广场展示某个模型，不代表当前 Key 一定有权限调用。

从 `GET /v1/models?image_studio=1` 返回的 `data[]` 中选择模型。使用别名时也请检查对应条目的能力字段，提交时仍填写该条目的 `id`。

| 目标 | 要检查的字段 | 请求参数 |
| --- | --- | --- |
| 透明背景 | `image_capabilities.transparent_background` 为 `true` | `background="transparent"`，建议用 PNG |
| GIF 动图 | `image_capabilities.gif` 为 `true` | `output_format="gif"` 和帧参数 |

### 图片模型

下表列出模型的适配档位，实际输出仍受当前渠道和上游支持限制。

| 平台 | 模型 ID | 可请求档位 | 说明 |
| --- | --- | --- | --- |
| OpenAI | `gpt-image-2` | 1K / 2K / 4K | 使用具体 `size` |
| OpenAI | `gpt-image-2.5` | 1K / 2K / 4K | 可请求透明背景，取决于本站模型映射 |
| OpenAI | `gpt-image-2.5-flare` | 1K / 2K / 4K | 文生图与图生图，可请求透明背景 |
| OpenAI | `gpt-image-2.5-sunburst` | 1K / 2K / 4K | 文生图与图生图，可请求透明背景 |
| OpenAI | `gpt-image-2.6` | 1K / 2K / 4K | 可请求透明背景和 GIF，取决于本站模型映射 |
| OpenAI | `gpt-image-2.6-flare` | 1K / 2K / 4K | 文生图与图生图，可请求透明背景和 GIF |
| OpenAI | `gpt-image-2.6-sunburst` | 1K / 2K / 4K | 文生图与图生图，可请求透明背景和 GIF |
| Gemini | `gemini-3-pro-image` | 1K / 2K / 4K 参数 | 价格需查询当前报价 |
| Gemini | `gemini-3-pro-image-preview` | 1K / 2K / 4K 参数 | 保留完整模型 ID |
| Gemini | `gemini-3.1-flash-image` | 1K / 2K / 4K | 使用异步兼容接口 |
| Gemini | `gemini-3.1-flash-image-preview` | 1K / 2K / 4K | 保留 `-preview` 后缀 |
| Gemini | `gemini-nano-banana-3` | 1K / 2K / 4K / 8K | 文生图、参考图与 PNG 拆层，SVG 和蒙版最高 4K |
| Gemini | `gemini-nano-banana-3-8k` | 固定 8K | 旧版名称，建议使用上一行的模型 |
| Gemini | `gemini-nano-banana-2.1` | 1K / 2K / 4K | 本站模型 ID，不推定对应其他官方型号 |
| Grok | `grok-imagine-image` | 1K / 2K | 本版未确认 4K |
| Grok | `grok-imagine-image-2.0` | 1K / 2K | 文生图与图生图 |
| Grok | `grok-imagine-image-quality` | 1K / 2K | 实际效果与耗时以生成结果为准 |

### 请求字段

| 字段 | 类型 | 要求 | 说明 |
| --- | --- | --- | --- |
| `model` | string | 必填 | 当前 Key 可调用的完整模型 ID |
| `prompt` | string | 必填 | 画面内容、风格、文字、构图等描述 |
| `n` | integer | 建议显式填写 | OpenAI 普通图片和 Grok 为 1–4。透明背景、GIF 和 Gemini 请填 1 |
| `size` | string | OpenAI 静态图建议填写 | 具体像素，如 `1024x1024`、`3840x2160`。GIF 改用 `frame_size` |
| `quality` | string | OpenAI 可选 | 工作台使用 `auto`、`low`、`medium`、`high` |
| `background` | string | GPT Image 2.5 / 2.6 可选 | `auto` 自动、`opaque` 不透明、`transparent` 透明。透明背景推荐 PNG |
| `output_format` | string | GPT Image 可选 | `png`（默认）。2.6 还可请求 `jpeg`、`webp`、`gif`。JPEG 不保留透明度 |
| `frame_size` | string | 仅 GIF | 每帧宽高，默认 `576x1024`，也可用 `1024x576`、`512x512`、`960x960` |
| `frame_count` | integer | 仅 GIF | 2–16 帧。`960x960` 最多 9 帧，`1024x576` 和 `576x1024` 最多 12 帧 |
| `frame_duration_ms` | integer | 仅 GIF | 单帧显示时长，单位为毫秒，默认 `2000`，请填写正整数 |
| `resolution` | string | Gemini / Grok 建议填写 | Gemini 支持 `1K` / `2K` / `4K`，Banana 3 另支持 `8K`。Grok 支持 `1k` / `2k` |
| `aspect_ratio` | string | Gemini / Grok 建议填写 | 如 `16:9`，范围见下表 |

异步接口不接受 `stream=true`。Banana 3 的 `mask` 为黑白蒙版文件。GPT Image 透明背景和 GIF 的用法见「透明背景与 GIF 动图」。

### 数量、参考图与比例

| 平台 | 输出数量 `n` | 参考图数量 | 推荐比例 |
| --- | --- | --- | --- |
| OpenAI | 普通图片 1–4，透明背景和 GIF 用 1 | API 接入建议不超过 10 张 | 静态图可用 1:1、3:2、2:3、16:9、9:16、4:3、3:4、21:9。GIF 用 `frame_size` |
| Banana 3 | 仅 1，可返回多层 | 最多 14 张，SVG 最多 1 张 | 下行全部比例及 4:5、5:4、21:9、8:1 |
| Gemini 其他模型 | 仅 1 | 最多 14 张 | 1:1、16:9、9:16、4:3、3:4、3:2、2:3 |
| Grok | 1–4 | 最多 10 张 | 1:1、16:9、9:16、4:3、3:4、3:2、2:3 |

参考图推荐 PNG、JPEG/JPG 或 WebP。创作工作台和 Gemini 异步编辑接口每张最多 30 MiB，总请求大小还受站点和反向代理限制。OpenAI 的 10 张是推荐接入上限，不是所有上游 API 的统一硬上限。`n` 是输出数量，与上传参考图数量无对应关系。

### 输出分辨率与画幅

静态图的文生图和图片编辑使用相同的尺寸字段。下表以横屏 16:9 为例。

| 平台 | 可选输出档位 | 2K 横屏请求字段 |
| --- | --- | --- |
| OpenAI | 1K、2K、4K | `"size": "2048x1152"`，使用 `quality` 单独设置画质 |
| Gemini | 1K、2K、4K，Banana 3 另有 8K | `"resolution": "2K", "aspect_ratio": "16:9"` |
| Grok | 1K、2K | `"resolution": "2k", "aspect_ratio": "16:9"` |

#### OpenAI 工作台尺寸

在工作台选择 1K 会使用方形 `1024x1024`。从方形切换到 2K 会自动选中 3:2。当前模型的报价返回 `openai4k_allowed: true` 时，工作台开放 4K 选项。调用 API 时直接将下表的宽高填入 `size`。

| 比例 | 2K 档工作台尺寸 | 4K 档工作台尺寸 |
| --- | --- | --- |
| 1:1 | 工作台会切换为 3:2；普通方形使用 `1024x1024` | `2880x2880` |
| 3:2 | `1536x1024` | `3456x2304` |
| 2:3 | `1024x1536` | `2304x3456` |
| 16:9 | `2048x1152` | `3840x2160` |
| 9:16 | `1152x2048` | `2160x3840` |
| 4:3 | `1536x1152` | `3072x2304` |
| 3:4 | `1152x1536` | `2304x3072` |
| 21:9 | `1792x768` | `3584x1536` |

4K 横屏 16:9 使用 `3840x2160`，不能统一写为 `4096x4096`。4K 取决于本站档位配置与上游支持；报价中的 `openai4k_allowed` 只是配置标志。Gemini / Grok 使用档位和比例组合，档位不保证固定输出像素。

## 透明背景与 GIF 动图

透明背景可选 GPT Image 2.5 或 2.6，GIF 动图请选 2.6。原版 `gpt-image-2` 不支持这两项功能。**本线路的透明图和 GIF 均使用 `n=1`**，需要多张时请分次提交。

以下示例沿用「快速开始」中的 `BASE_URL` 和 `API_KEY`。调用 `GET /v1/models?image_studio=1`，确认模型对应的 `image_capabilities.transparent_background` 或 `image_capabilities.gif` 为 `true`。

在创作台中，将「背景」设为「透明背景」即可请求透明图。要制作动图，选择 2.6 模型，在「输出格式」中选择「GIF 动图」，再设置帧尺寸、帧数和每帧时长。

### 透明背景 PNG

用 `background: "transparent"` 指定透明背景，用 `output_format: "png"` 保留透明通道。提示词中写明要保留的主体和边缘，避免同时指定背景颜色。

```bash
curl "$BASE_URL/v1/images/generations/async" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-image-2.5-flare",
    "prompt": "单枚橙子切片贴纸，轮廓清晰，主体外完全透明，无阴影",
    "n": 1,
    "size": "1024x1024",
    "background": "transparent",
    "output_format": "png"
  }'
```

### 循环 GIF

用 `output_format: "gif"` 请求动图。每次请求一张动图（`n=1`），用 `frame_count` 设置帧数。只传帧尺寸，省略 `size`、`resolution` 和 `aspect_ratio`。下例中 8 帧各显示 150 毫秒，一轮约 1.2 秒。

```bash
curl "$BASE_URL/v1/images/generations/async" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-image-2.6-flare",
    "prompt": "一只橙色小球原地弹跳，固定镜头，首尾自然循环",
    "n": 1,
    "quality": "high",
    "output_format": "gif",
    "frame_size": "512x512",
    "frame_count": 8,
    "frame_duration_ms": 150
  }'
```

| 帧尺寸 `frame_size` | 帧数 `frame_count` |
| --- | --- |
| `576x1024`（默认）、`1024x576` | 2–12 |
| `960x960` | 2–9 |
| `512x512` | 2–16 |

JSON 中的帧数和单帧时长请用整数。省略 `frame_duration_ms` 时，每帧默认显示 2000 毫秒。静态图片请省略全部 `frame_*` 字段。

### 使用参考图

编辑接口使用相同的字段名。以下示例将 `reference.png` 中的主体放在透明背景上。要制作动图，可把最后一行替换为 `-F "output_format=gif" -F "frame_size=512x512" -F "frame_count=8" -F "frame_duration_ms=150"`，并在提示词中描述动作。

```bash
curl "$BASE_URL/v1/images/edits/async" \
  -H "Authorization: Bearer $API_KEY" \
  -F "model=gpt-image-2.6-sunburst" \
  -F "prompt=去掉背景，保留商品及边缘细节" \
  -F "image=@reference.png;type=image/png" \
  -F "n=1" -F "quality=high" \
  -F "background=transparent" -F "output_format=png"
```

### 查询并验证结果

用原 Key 查询 `GET /v1/images/tasks/{task_id}`。任务完成后从 `result.data[0].url` 下载原文件。`output_format` 指定文件格式，`response_format` 控制同步响应返回链接还是 Base64。

部分渠道可能忽略参数，仍会生成图片并计费。批量提交前请先试一张。透明图可放在深浅两种底色上检查边缘。动图请确认下载的文件为 `image/gif` 且有多帧，按实际格式保存，避免转换为静态 PNG。

## 文生图示例

所有异步文生图均请求 `POST /v1/images/generations/async`。下面示例假设已按「快速开始」设置 `BASE_URL` 和 `API_KEY`；切换模型平台时，也需切换为有对应分组权限的 Key。

### OpenAI：普通方形图片

```bash
curl "$BASE_URL/v1/images/generations/async" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-image-2",
    "prompt": "白色陶瓷杯的电商产品摄影，浅灰背景，柔和自然光，无水印",
    "n": 1,
    "size": "1024x1024",
    "quality": "high"
  }'
```

需要 4K 横屏时，在确认权限和上游支持后将 `size` 改为 `3840x2160`。其他 OpenAI 图片模型可替换 `model`，须先确认其模型映射和可用性。

使用 `gpt-image-2.6`、`gpt-image-2.6-flare` 或 `gpt-image-2.6-sunburst` 时，将示例中的 `model` 替换为对应完整名称即可，接口路径不变。三个模型均支持 1K / 2K / 4K、文生图与图生图；请求时传入质量参数 `quality`。图片编辑示例也使用相同的模型名称，价格以该模型的当前报价为准。

### Gemini：2K 横屏图片

```bash
curl "$BASE_URL/v1/images/generations/async" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gemini-3.1-flash-image",
    "prompt": "白色陶瓷杯产品海报，画面简洁，中文标题为春日好时光",
    "n": 1,
    "resolution": "2K",
    "aspect_ratio": "16:9"
  }'
```

`resolution` 接受大小写归一。接口兼容 `size: "2K"`，建议统一使用 `resolution`，避免传入相互矛盾的档位。`21:9` 和 `8:1` 可用于 Banana 3，其他 Gemini 模型请使用上表列出的比例。

### Grok：2K 图片

```bash
curl "$BASE_URL/v1/images/generations/async" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "grok-imagine-image-2.0",
    "prompt": "白色陶瓷杯与一本打开的书，木质桌面，晨间阳光，产品摄影",
    "n": 1,
    "resolution": "2k",
    "aspect_ratio": "4:3"
  }'
```

### 同步调用补充

OpenAI / Grok 可通过 `POST /v1/images/generations` 同步等待结果，长请求可能遇到代理超时。成功响应示例：

```json
{
  "created": 1793000000,
  "data": [
    { "url": "https://assets.example.com/generated.png" }
  ]
}
```

部分渠道返回 `data[].b64_json`，需要 Base64 解码保存。同步数量和高级字段受上游限制，不能将异步接口 `n≤4` 当作所有同步供应商的统一规格。Gemini 不支持本文的同步 Images 兼容入口。

## 图片编辑与多参考图

使用 `POST /v1/images/edits/async` 和 `multipart/form-data`，每张参考图重复提交一个名为 **`image`** 的文件字段。参考图字段使用 `image`，不要写成 `image[]`。Banana 3 的链接和蒙版字段见专章。

让 cURL 或 HTTP 库自动生成 multipart 的 `Content-Type` 和 boundary，不要手写缺少 boundary 的请求头。示例需要自行准备 `reference-1.png` 和 `reference-2.jpg`。

### OpenAI：两张参考图

```bash
curl "$BASE_URL/v1/images/edits/async" \
  -H "Authorization: Bearer $API_KEY" \
  -F "model=gpt-image-2" \
  -F "prompt=保留第一张杯子的外形，参考第二张图的配色，将背景改为浅绿色" \
  -F "n=1" \
  -F "size=1536x1024" \
  -F "quality=high" \
  -F "image=@reference-1.png;type=image/png" \
  -F "image=@reference-2.jpg;type=image/jpeg"
```

OpenAI 编辑入口也支持 JSON 形式 `images: [{"image_url": "HTTPS_URL_OR_DATA_URL"}]`。这是 OpenAI 特定输入方式，不能套用于 Gemini；该路径不支持 `images[].file_id`。

### Gemini：多参考图

```bash
curl "$BASE_URL/v1/images/edits/async" \
  -H "Authorization: Bearer $API_KEY" \
  -F "model=gemini-nano-banana-2.1" \
  -F "prompt=将两张参考图中的产品组合到同一张简洁海报中，保持各产品外形" \
  -F "n=1" \
  -F "resolution=2K" \
  -F "aspect_ratio=16:9" \
  -F "image=@reference-1.png;type=image/png" \
  -F "image=@reference-2.jpg;type=image/jpeg"
```

最多 14 个 `image` 文件字段，输出数量仍为 `n=1`。该适配接口不使用 JSON URL 数组替代 multipart。

### Grok：多参考图

```bash
curl "$BASE_URL/v1/images/edits/async" \
  -H "Authorization: Bearer $API_KEY" \
  -F "model=grok-imagine-image-quality" \
  -F "prompt=保持第一张产品的外观，结合第二张的环境，生成统一光照的产品照片" \
  -F "n=1" \
  -F "resolution=2k" \
  -F "aspect_ratio=4:3" \
  -F "image=@reference-1.png;type=image/png" \
  -F "image=@reference-2.jpg;type=image/jpeg"
```

最多 10 张参考图。编辑任务的查询方式与文生图相同，任务对象可为 `image.edit.task`，`metadata.operation` 可为 `edit`。

## Banana 3 · 8K 与图层拆分

在创作工作台选择已开放 `gemini-nano-banana-3` 的 Gemini 分组。文生图可直接生成分层作品，图生图可上传原图或填写公开图片链接。蒙版编辑在图生图里，可上传黑白蒙版或在底图上绘制选区。

### 选择调用方式

| 目标 | 本站异步任务 | Gemini 原生接口 | 图片模式的计费单位 |
| --- | --- | --- | --- |
| 普通图片、参考图 | `resolution: "8K"` 等 | `imageSize: "8K"` 等 | 按返回张数 |
| 背景和透明 PNG | `layer: true` 和 `layer_max_count` | 同名字段放入 `imageConfig` | 该档单价 × 实际返回张数 |
| 分层 SVG | `task: "SVG_LAYERING"` | 同名字段放入 `imageConfig` | 一次成功任务按 2 个单价结算，含预览 |
| 蒙版编辑 | 上传 `image` 和 `mask` 两个文件 | `BASE_IMAGE` 和 `MASK` 两个图片 part | 普通单张 |

使用 **`gemini-nano-banana-3`** 即可选 1K、2K、4K、8K。普通出图和 PNG 拆层未指定时默认 2K。旧名 `gemini-nano-banana-3-8k` 固定 8K，不能用图层开关、SVG 或蒙版。只有新模型支持完整的字段组合。

- 比例可选 `1:1`、`2:3`、`3:2`、`3:4`、`4:3`、`4:5`、`5:4`、`9:16`、`16:9`、`21:9`、`8:1`。8K 是档位，实际像素由比例和模型决定。
- `GET /v1/models?image_studio=1` 返回的 `image_capabilities` 包含 `resolutions`、`aspect_ratios` 和可选的 `max_layers`、`svg_layering`、`mask_editing`。自定义模型名也应按能力显示选项。
- `GET /v1/images/pricing?model=gemini-nano-banana-3` 查询当前 Key 的报价。8K 使用 `tiers["8K"].unit_price`，不用再乘倍率。拆层按目标数预估，返回少于目标时按实际张数结算。若模型按 token 计费，请以用量记录为准。
- 8K 及拆图耗时较长。建议先用 1K 或 2K 验证构图，尤其是 **8K 同时拆层**。透明图层可能有位置偏差，也可能只返回一张合成预览。

### 异步生成 8K

以下示例沿用快速开始中的 `BASE_URL` 和 `API_KEY`。本站异步任务在服务端调用 Gemini 原生接口，完成后逐个转存文件。每个示例会创建独立任务，请选取需要的示例运行。

```bash
curl "$BASE_URL/v1/images/generations/async" \
  -H "Authorization: Bearer $API_KEY" -H "Content-Type: application/json" \
  -d '{"model":"gemini-nano-banana-3","prompt":"日出时的海岛灯塔，胶片摄影","resolution":"8K","aspect_ratio":"16:9","n":1}'
```

带公开参考图时可在 JSON 中加入 `"image_urls":["https://example.com/reference.png"]`，请替换成能直接访问的图片地址。也可用下方编辑接口重复上传 `image` 文件或重复填写 `image_url`。合计最多 14 张，文件先于链接传递。不要将 API Key 放进参考图链接。

### 一张原图拆成多层

```bash
curl "$BASE_URL/v1/images/edits/async" \
  -H "Authorization: Bearer $API_KEY" \
  -F "model=gemini-nano-banana-3" -F "prompt=保持原图内容和位置不变" \
  -F "image=@poster.png;type=image/png" -F "resolution=2K" \
  -F "layer=true" -F "layer_max_count=4" -F "n=1"
```

- `n` 始终为 1。目标层数含背景，范围 2–6，超过 6 按 6 处理。也接受 `layerMaxCount`。只传 `layer=true` 通常返回 4 张，层数由模型决定。
- 无原图时用文生图接口，在 JSON 中加入 `"layer":true,"layer_max_count":3`。提示词描述画面即可。只用提示词“拆分图层，拆成 3 层”也可能触发多图并按张结算，建议使用明确字段。
- 轮询 `GET /v1/images/tasks/{task_id}` 至 `completed`，**遍历全部 `result.data[]`**。首张通常是补全背景，后续为从后向前的透明 PNG。按返回顺序叠加，保留原始画布和透明通道。`image_url` 仅作快捷预览。

```json
{
  "status": "completed",
  "metadata": {"resolution":"2K","quantity":1,"layer":true,"layer_max_count":4},
  "result": {"data":[
    {"mime_type":"image/jpeg","url":"https://example.com/background.jpg"},
    {"mime_type":"image/png","url":"https://example.com/layer-1.png"},
    {"mime_type":"image/png","url":"https://example.com/layer-2.png"}
  ]}
}
```

上例目标 4 层，实际返回 3 张，图片计费按 3 张 2K 结算。任务 ID 和查询方法见“异步任务与结果”。工作台可逐层下载，也可选择“下载全部 ZIP”。在叠加预览中点击缩略图可切换图层显示，下载包仍保留全部原件。

### 分层 SVG 和预览图

```bash
curl "$BASE_URL/v1/images/generations/async" \
  -H "Authorization: Bearer $API_KEY" -H "Content-Type: application/json" \
  -d '{"model":"gemini-nano-banana-3","prompt":"咖啡店海报，标题 MORNING，杯子图标，纯色背景","resolution":"1K","aspect_ratio":"3:4","task":"SVG_LAYERING","n":1}'
```

需要转换已有图片时，使用编辑接口提交一张 `image` 并加 `-F "task=SVG_LAYERING"`。只支持单轮文字或一张参考图，分辨率为 1K、2K、4K，省略时为 1K。不能指定层数，也不能和 PNG 拆层或蒙版同时使用。按 `mime_type == "image/svg+xml"` 识别 SVG 原件，别依赖文件顺序。其他图片可用于预览。照片中的图层可能是嵌入式位图。下载文件后用矢量编辑器打开，网页展示请使用预览图。

### 黑白蒙版局部编辑

```bash
curl "$BASE_URL/v1/images/edits/async" \
  -H "Authorization: Bearer $API_KEY" \
  -F "model=gemini-nano-banana-3" -F "prompt=把杯子改为蓝色磨砂陶瓷" \
  -F "image=@base.jpg;type=image/jpeg" -F "mask=@mask.png;type=image/png" \
  -F "resolution=2K" -F "n=1"
```

底图和蒙版各上传一张，支持 PNG、JPEG、WebP，每张最多 2000 万像素，本站异步上传单文件最多 30 MiB。两张图的宽高比必须一致，建议尺寸完全相同。蒙版推荐用纯黑白 PNG，**白色编辑、黑色尽量保留**，全黑会报错。模型会重新生成画面，不能保证黑色区域逐像素不变。省略比例时自动匹配底图，省略分辨率时按底图长边选择档位，最长边不超过 1024 为 1K、不超过 2048 为 2K、更大为 4K。蒙版不支持 8K 和链接输入。

### Gemini 原生调用与保存全部结果

原生接口直接返回 `candidates[].content.parts[]`，没有异步任务 ID。使用本站 Key 作为 `x-goog-api-key`，根地址不带 `/v1`。原生请求将 `response_format` 放在最外层，选 `url` 或 `b64_json`，省略时取决于线路。URL 可能约 2 小时后失效，请及时保存。Base64 比原文件大约三分之一，8K 多层优先用链接。

```bash
curl --max-time 900 "$BASE_URL/v1beta/models/gemini-nano-banana-3:generateContent" \
  -H "x-goog-api-key: $API_KEY" -H "Content-Type: application/json" \
  -d '{
    "contents":[{"role":"user","parts":[{"text":"纸雕风格的森林、雾气与远山"}]}],
    "generationConfig":{"responseModalities":["IMAGE"],"imageConfig":{
      "imageSize":"8K","aspectRatio":"16:9","layer":true,"layer_max_count":3
    }},
    "response_format":"url"
  }'
```

流式路径为 `POST /v1beta/models/gemini-nano-banana-3:streamGenerateContent?alt=sse`，请求体相同。逐个读取 `data:` 事件，跳过空行、文字和 `[DONE]`，收集所有图片 part。遇到累计式分片时对重复图片去重。客户端读取超时建议 10 分钟以上。

下面的 Python 示例读取本地原图拆层，并保存所有返回文件。需安装 `requests`，设置 `MEDIA_API_KEY`，可用 `MEDIA_BASE_URL` 指定本站根地址。

```python
import base64
import os
from pathlib import Path
import requests

root = os.getenv("MEDIA_BASE_URL", "https://api.zicc.cc").rstrip("/")
model = "gemini-nano-banana-3"

def picture(filename, mime, kind=None):
    part = {"inlineData": {"mimeType": mime, "data": base64.b64encode(Path(filename).read_bytes()).decode()}}
    if kind:
        part["imageMetadata"] = {"referenceType": kind}
    return part

parts = [picture("poster.png", "image/png"), {"text": "保持原图内容和位置不变"}]
config = {"imageSize": "2K", "layer": True, "layer_max_count": 4}
response = requests.post(
    f"{root}/v1beta/models/{model}:generateContent",
    headers={"x-goog-api-key": os.environ["MEDIA_API_KEY"]},
    json={"contents": [{"role": "user", "parts": parts}],
          "generationConfig": {"responseModalities": ["IMAGE"], "imageConfig": config},
          "response_format": "url"},
    timeout=(15, 900),
)
response.raise_for_status()
body = response.json()
if "error" in body:
    raise RuntimeError(body["error"])
extensions = {"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp", "image/svg+xml": "svg"}
count = 0
for candidate in body.get("candidates", []):
    for part in candidate.get("content", {}).get("parts", []):
        item = part.get("inlineData") or part.get("fileData") or {}
        ext = extensions.get(item.get("mimeType"))
        if not ext or part.get("thought"):
            continue
        if item.get("data"):
            data = base64.b64decode(item["data"])
        elif item.get("fileUri"):
            # 下载文件时不要附带本站 API Key。
            asset = requests.get(item["fileUri"], timeout=(15, 180))
            asset.raise_for_status()
            data = asset.content
        else:
            continue
        if data.startswith(b"\xff\xd8\xff"):
            ext = "jpg"
        elif data.startswith(b"\x89PNG"):
            ext = "png"
        count += 1
        Path(f"output-{count:02}.{ext}").write_bytes(data)
if not count:
    raise RuntimeError("没有返回图片，请检查审核结果和请求参数")
```

替换上例的 `parts` 与 `config` 即可切换功能。参考图链接与本地图片可在普通生成和 PNG 拆层时混用。

```python
# 公开链接参考图
parts = [{"fileData": {"mimeType": "image/png", "fileUri": "https://example.com/product.png"}},
         {"text": "保留产品外形，改成室外场景"}]
config = {"imageSize": "8K", "aspectRatio": "4:5"}

# 分层 SVG
parts = [{"text": "极简蓝色山峰图标，文字 SUMMIT"}]
config = {"task": "SVG_LAYERING", "imageSize": "1K"}

# 蒙版标记和 inlineData 在同一个 part 里并列
parts = [picture("base.jpg", "image/jpeg", "BASE_IMAGE"),
         picture("mask.png", "image/png", "MASK"), {"text": "把杯子改为蓝色磨砂陶瓷"}]
config = {"imageSize": "2K"}
```

### Chat 兼容与常见错误

`/v1/chat/completions` 可做普通生图和参考图，图片放在用户消息的 `image_url.url` 中，支持公网地址或 `data:image/png;base64,...`，最多 16 张。返回内容是 Markdown 图片，格式由线路决定。Chat 要求 8K 时使用旧名 `gemini-nano-banana-3-8k`。拆层、SVG 和蒙版请用本站异步任务或原生接口，避免在不支持的协议里丢失字段。

```bash
curl --max-time 900 "$BASE_URL/v1/chat/completions" \
  -H "Authorization: Bearer $API_KEY" -H "Content-Type: application/json" \
  -d '{"model":"gemini-nano-banana-3","messages":[{"role":"user","content":[{"type":"text","text":"将参考图改为水彩画"},{"type":"image_url","image_url":{"url":"https://example.com/reference.png"}}]}]}'
```

遇到 400 请核对模型、档位、层数和图片比例。401 或 403 请检查 Key 和分组权限。内容被拦截时请修改提示词或换图。429 或 503 表示暂时繁忙。已收到任务 ID 时继续查询原任务，避免重复生成。若对象存储不可用，可改用原生接口并自行保存结果。

## 异步任务与结果

### 保存任务 ID

异步提交成功返回 HTTP `202 Accepted`，响应示例：

```json
{
  "id": "imgtask_example",
  "task_id": "imgtask_example",
  "object": "image.generation.task",
  "status": "processing",
  "created_at": 1793000000,
  "expires_at": 1793604800,
  "poll_url": "/v1/images/tasks/imgtask_example"
}
```

响应头包含 `Location` 查询路径与 `Retry-After: 3`。立即保存 `task_id`、所用 Key 的内部标识和提交参数，之后用原 Key 查询。日志和前端任务记录无需保存明文 Key。

### 轮询状态

```bash
curl "https://api.zicc.cc/v1/images/tasks/imgtask_example" \
  -H "Authorization: Bearer YOUR_API_KEY"
```

按 `Retry-After` 轮询；没有该头时，每 3 秒或更长查询一次。查询 HTTP `200` 不等于生成成功，要检查 `status`。

| `status` | 处理方式 |
| --- | --- |
| `processing` | 继续等待与轮询 |
| `completed` | 读取 `result.data[]` 并保存结果 |
| `failed` | 读取 `error`、`http_status`，停止成功等待流程 |

### 完成响应

```json
{
  "id": "imgtask_example",
  "task_id": "imgtask_example",
  "object": "image.generation.task",
  "status": "completed",
  "http_status": 200,
  "image_url": "https://assets.example.com/generated.png",
  "result": {
    "created": 1793000060,
    "data": [
      { "url": "https://assets.example.com/generated.png" }
    ]
  },
  "created_at": 1793000000,
  "completed_at": 1793000060,
  "expires_at": 1793604860,
  "metadata": {
    "operation": "generate",
    "model": "gpt-image-2",
    "quantity": 1,
    "size": "1024x1024"
  }
}
```

- 多图结果需要遍历 `result.data[]`；顶层 `image_url` 只是第一张的快捷字段。
- 异步结果通常返回对象存储 URL。及时下载，不依赖链接永久有效。
- 下载图片时使用结果资源地址，**不要把本站 `Authorization` 请求头转发到第三方资源域名**。预签名 URL 按原地址下载，应用应校验允许的资源来源。
- `metadata` 可能附带分组信息等可选字段，不应假设全部存在。
- 时间戳单位为 Unix 秒。存在 `completed_at` 时，耗时可按 `completed_at - created_at` 计算。

### 失败响应与多任务

任务失败时，查询请求本身仍可返回 HTTP `200`：

```json
{
  "task_id": "imgtask_example",
  "status": "failed",
  "http_status": 502,
  "error": {
    "type": "api_error",
    "message": "Upstream request failed"
  }
}
```

`n>1` 会拆成多个单图请求，任一子请求失败都可能使整体任务标记为 `failed`，且不返回已成功的部分图片。子请求仍按正常规则计费，因此整体失败不代表一定没有费用。生产接入建议每次 `n=1`，保存多个独立任务 ID，并设置有界并发。

收到任务 ID 后即可提交下一个任务，各任务独立轮询。本站异步任务不等同于离线 Batch API，不应使用 `/v1/images/batches` 替代，也不据此假设存在取消、Webhook 或服务重启自动续跑能力。默认任务执行等待上限为 30 分钟，不是完成时效承诺。

### Python：提交与轮询

安装 `requests`，将下面代码保存为 `image_client.py`。代码只定义函数，不会自动发起生成；在自己的程序中调用 `submit_image`，持久保存其返回的 ID 后调用 `wait_image`。本示例固定绑定一个 Key，跨 Key 并发应使用独立客户端。

```bash
python -m pip install requests
```

```python
import os
import time
from urllib.parse import quote

import requests

BASE_URL = os.environ.get("MEDIA_BASE_URL", "https://api.zicc.cc").rstrip("/")
API_KEY = os.environ["MEDIA_API_KEY"]
HEADERS = {"Authorization": f"Bearer {API_KEY}"}
RETRYABLE = {408, 409, 425, 429, 500, 502, 503, 504}


def submit_image(payload):
    # 不自动重试 POST：超时不代表服务端一定没有创建任务。
    response = requests.post(
        BASE_URL + "/v1/images/generations/async",
        headers=HEADERS,
        json=payload,
        timeout=(15, 180),
    )
    response.raise_for_status()
    body = response.json()
    task_id = body.get("task_id") or body.get("id")
    if not task_id:
        raise RuntimeError("未收到任务 ID，请保存响应并联系平台")
    return str(task_id)


def wait_image(task_id, wait_seconds=1800):
    url = BASE_URL + "/v1/images/tasks/" + quote(task_id, safe="")
    started = time.monotonic()
    while time.monotonic() - started < wait_seconds:
        try:
            response = requests.get(url, headers=HEADERS, timeout=(15, 60))
        except (requests.Timeout, requests.ConnectionError):
            time.sleep(3)
            continue
        retry_after = response.headers.get("Retry-After", "")
        delay = max(3, int(retry_after)) if retry_after.isdigit() else 3
        if response.status_code in RETRYABLE:
            time.sleep(delay)
            continue
        response.raise_for_status()
        body = response.json()
        if body.get("status") == "completed":
            return body
        if body.get("status") == "failed":
            raise RuntimeError(f"任务 {task_id} 失败：{body.get('error')}")
        time.sleep(delay)
    raise TimeoutError(f"停止等待，任务未取消；保留此 ID 继续查询：{task_id}")
```

运行自己的程序前设置环境变量 `MEDIA_API_KEY`；`MEDIA_BASE_URL` 可选，填写不带 `/v1` 的根地址。将「文生图示例」的 JSON 对象作为 `payload`。客户端超时后仍可用已保存的 ID 继续查询，不要自动重新提交生成。

## 报价与历史记录

### 查询当前报价

接入时以当前 Key 的模型报价和使用记录为准：

```bash
curl "https://api.zicc.cc/v1/images/pricing?model=gpt-image-2" \
  -H "Authorization: Bearer YOUR_API_KEY"
```

响应结构示例，数值仅用于展示格式：

```json
{
  "model": "gpt-image-2",
  "billing_model": "gpt-image-2",
  "billing_mode": "image",
  "pricing_source": "channel",
  "rate_multiplier": 1,
  "tiers": {
    "1K": { "base_price": 0.04, "unit_price": 0.04 },
    "2K": { "base_price": 0.04, "unit_price": 0.04 },
    "4K": { "base_price": 0.08, "unit_price": 0.08 }
  },
  "openai4k_allowed": true
}
```

| 字段 | 含义 |
| --- | --- |
| `model` | 请求的模型 ID |
| `billing_model` | 映射后用于计费的模型 ID |
| `billing_mode` | `image` 按图片模式；`token` 不适合按固定张价估算 |
| `pricing_source` | 报价来源，如 `channel` |
| `base_price` | 倍率前基础价格 |
| `unit_price` | 已含当前 Key 有效倍率的单价，不要再次乘倍率 |
| `tiers` | 分辨率阶梯；Token 模式下可能为 `null` |
| `openai4k_allowed` | OpenAI 4K 配置标志，不是上游能力实测 |

图片模式可用 `unit_price × 张数` 估算，实际结算还参考可识别的输出尺寸等信息。报价按模型解析，不要退回整个分组的旧统一图片单价。

### 读取历史

```bash
curl "https://api.zicc.cc/v1/images/tasks?limit=20" \
  -H "Authorization: Bearer YOUR_API_KEY"
```

默认 `limit=10`，最大 50，只返回当前 Key 的记录。响应示例：

```json
{
  "data": [],
  "retention_days": 7
}
```

`data` 中每项与任务查询结构相同；7 仅为示例，应读取实际 `retention_days` 和任务 `expires_at`。

### 记录与文件保留

任务记录保留期、图片对象生命周期、下载签名链接有效期分别管理。记录存在不代表文件或当前 URL 永久有效，重要结果应及时保存到自己的存储。参考图原始文件也应自行保存，不能依赖历史记录取回。

仅在任务已结束且不再需要结果时使用 `DELETE /v1/images/tasks/{task_id}` 或 `DELETE /v1/images/tasks`。删除记录不等于取消上游生成，也不保证删除对象存储文件；删除进行中的任务可能丢失后续查询入口。

## 常见问题

### HTTP 错误处理

| 状态码 | 常见原因 | 建议 |
| --- | --- | --- |
| `400` | 参数类型、格式、数量或比例不正确 | 检查模型对应参数后再提交 |
| `401` | Key 缺失、无效、停用或用户状态不允许 | 检查认证和账户状态 |
| `403` | 分组权限、余额/订阅、IP 限制、Key 过期 | 按错误信息处理，避免连续重试 |
| `404` | 模型不可用、入口不支持、异步未启用、任务不存在或 Key 不一致 | 区分模型、功能与任务错误 |
| `413` | 参考图或请求体超过限制 | 压缩图片、减少数量并确认总大小限制 |
| `429` | 并发、速率或 Key 额度限制 | 遵守 `Retry-After`；额度耗尽需处理额度 |
| `5xx` | 上游、存储或网关暂时异常 | 查询可退避重试；生成提交不盲目重发 |

错误响应通常包含 `error.message`，认证或中间件错误也可能使用顶层 `message`。程序应同时检查 HTTP 状态和错误正文。

```json
{
  "error": {
    "type": "invalid_request_error",
    "message": "错误说明"
  }
}
```

反馈问题时提供模型 ID、请求时间、HTTP 状态、脱敏错误以及响应头 `X-Request-Id`，不要提供完整 API Key。

### Gemini 同步接口为什么返回 404？

本文的同步 Images 兼容路由不支持 Gemini。文生图使用 `/v1/images/generations/async`，图生图使用 `/v1/images/edits/async`。如果异步请求提示 `async image tasks are not enabled`，请联系平台确认功能配置。

### 已提交但生成很慢，是否再次提交？

收到任务 ID 后继续查询原任务。网络超时不一定表示任务未创建，重复 POST 可能重复生成并再次计费。客户端停止等待也不等于服务端任务被取消。

### 为什么不建议一次请求多张？

当前 `n>1` 的子请求任一失败都可能导致整体失败，且已成功子请求仍按正常规则计费。需要逐张可靠处理时，使用多次 `n=1` 独立提交。Gemini 只能 `n=1`。

### 4K 能否统一填 4096×4096？

不能。OpenAI 使用具体像素，16:9 的 4K 示例为 `3840x2160`；其他比例参考尺寸表。Gemini 使用 `resolution` 档位和 `aspect_ratio`，Grok 本版未确认 4K 支持。

### 浏览器遇到 CORS 怎么处理？

可由自己的服务端调用本站，再向网页提供业务接口。直接浏览器接入需站点允许对应网页来源，且不要把生产 Key 暴露在公开网页或代码仓库中。
