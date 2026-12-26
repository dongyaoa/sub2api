# 视频生成 API 用户调用文档

[视频生成接入文档](../frontend/public/docs/video-api.md) 是用户指南的唯一维护源。站内的 `/integration-docs?category=video`、公开地址 `/docs/video-api.md` 与导出的 Markdown 均使用它。请在「视频分组参数」查找不同模型的字段、素材限制与请求示例。Gemini Omni 与 Grok 保留独立说明。

同一分组内的授权、模型映射和价卡决定每把 Key 的可用范围。核对时用实际创建任务的本站 Key 查询 `GET /v1/models?video_studio=1`、`GET /v1/models/{model}?video_studio=1` 及 `GET /v1/videos/pricing?model={model}`。对照组内价格确认分辨率与计费单位。无需向用户提供上游凭据。

同组配置与上游价卡详见 [视频上游配置](VIDEO_UPSTREAM_SETUP.md)。

## 本地客户端

在 [video-api-examples](video-api-examples/) 目录运行以下示例。可将目标模型的完整请求体另存为 JSON 并通过 `--payload` 指定。提交会创建真实生成任务，恢复查询时只传原任务号。

- [Python 3.10+ 标准库客户端](video-api-examples/video_client.py)
- [Node.js 20+ 客户端](video-api-examples/video_client.mjs)
- [Omni 请求示例 JSON](video-api-examples/payload.json)

客户端包含创建、轮询、失败处理、视频下载和断线后继续查询。不会自动重试 POST 创建；会打印任务 ID，之后可恢复轮询。默认每 5 秒轮询，GET 暂时故障最多尝试 3 次，`--timeout` 默认 900 秒，覆盖这次创建/查询/下载的整体等待预算。单次普通请求上限 120 秒，首次内容下载可等待最多 600 秒，均受整体剩余预算限制。

脚本以 `/v1/videos` 创建常规生成任务，不提供编辑/延长的创建选项；这两个操作可先用对应 HTTP 端点创建，再使用 `--task-id` 继续查询。下载先写临时文件，确认 MP4/WebM 内容和完整长度后再替换输出文件。

两份脚本都可以直接读取「视频分组参数」里的 `muse2` 纯尾帧请求。请换成可访问的图片地址。带图片、视频或指定帧时，可以省略 `prompt` 字段，保留空字符串会被拒绝。`muse-video-2` 仍需要提示词。

### Python

```bash
export SUB2API_BASE_URL='https://api.example.com'
export SUB2API_API_KEY='YOUR_SUB2API_KEY'
python video_client.py --payload payload.json --output result.mp4
```

恢复已有任务，不重新创建：

```bash
python video_client.py --task-id 'task_example' --output result.mp4
```

Windows PowerShell：

```powershell
$env:SUB2API_BASE_URL = 'https://api.example.com'
$env:SUB2API_API_KEY = 'YOUR_SUB2API_KEY'
python .\video_client.py --payload .\payload.json --output .\result.mp4
```

### Node.js

```bash
export SUB2API_BASE_URL='https://api.example.com'
export SUB2API_API_KEY='YOUR_SUB2API_KEY'
node video_client.mjs --payload payload.json --output result.mp4
```

```bash
node video_client.mjs --task-id 'task_example' --output result.mp4
```

### 本地视频测试页

如果手头有本项目的代码，可以在项目根目录运行下面的命令打开本地测试页。Windows 也可以双击 `tools/video-playground/launch.cmd`。本地服务默认监听 `http://127.0.0.1:8793/`。

```shell
python tools/video-playground/serve.py --open
```

本地测试页可用于恢复已有任务。使用预设前核对字段是否符合当前分组的请求体，必要时改用上面的 JSON 客户端。

## 浏览器跨域

第三方网页直接从浏览器调用本站时，可在运行配置中按完整网页来源添加视频跨域许可。例如：

```yaml
cors:
  video_allowed_origins:
    - "https://canvas.best"
```

该专用列表默认为空，填写来源时使用协议、域名和必要的端口。对使用这项专用许可的来源，中间件允许 `POST /v1/videos`、`GET /v1/models`、`GET /v1/videos/…` 及相应的 `OPTIONS` 预检。它允许 `Authorization`、`Content-Type`、`Idempotency-Key`、`Range` 和 `Accept` 请求头。API Key 的鉴权、分组和模型授权仍按每个请求执行。

## 异常任务核对

管理端对提交阶段分别展示 `submission_error_code`（远端错误码）和 `submission_trace_id`（远端提交追踪号）。两者与本站任务 ID、公共 `error.code` 和上游任务 ID 用途不同。仅在收到可信响应且提取到可安全保存的对应字段时才记录；空值、旧记录缺项或只有 HTTP 状态，都不能证明远端是否处理过请求。按相同账号、映射型号、尝试时间和已记录的追踪号查供应商日志，再核对生成与结算记录。

支持人员排查时收集本站任务 ID、模型、请求时间和 HTTP 状态，无需用户提供 API Key。用户用创建任务时的本站 Key 和返回的完整 ID，在原站点通过 `GET /v1/videos/{id}` 复查。

管理员进入「视频生成」→「按本站任务 ID 核对」，粘贴以 `video_job_` 开头的完整任务号，保留小写 UUID。旧的 `video_yy_` 任务号仍可查询。该入口的只读接口为 `GET /api/v1/admin/usage/video-generations/queue/{本站任务ID}`。旧的 `video_sd25_` 任务使用普通任务状态接口查询。管理诊断会返回本地状态、计费状态、原账号 ID、创建及首次尝试时间，还可返回提交诊断、上游 HTTP 状态及已取得的上游任务号。用户端只需使用本站任务字段。升级前没有采集的诊断项，旧记录中可能为空。

| 台账或请求表现 | 下一步 |
| --- | --- |
| 创建请求在调度阶段被拒绝，尚无本站任务 ID | 核对 Key 的媒体权限、账号池、服务基础地址、模型映射和价卡。先用同一把 Key 查询模型目录和报价，修正后再提交 |
| 记录显示 DNS、拨号、TLS 或出站校验失败 | 在实际运行网关的服务器检查网络、证书和该账号的出站代理，结合「尝试时间」定位首次连接失败 |
| 上游返回 HTTP 错误 | 按记录中的 HTTP 状态排查账号授权、模型权限或请求参数；同时查看计费状态 |
| 任务返回 `submission_unknown` | 按原账号、模型、尝试时间比对远端任务与扣费记录。等待响应超时、响应缺少有效任务号或提交结果保存前进程中断时，都可能需要人工核对。在核实受理情况前保留原 ID，避免再次创建 |

视频队列的后台首次向远端提交时，等待预算取 `gateway.response_header_timeout` 的正整数秒数，最多 1800 秒。当前项目运行配置的默认值为 600 秒；配置值为 0 或后台没有正值配置时，此次首次提交回退到 300 秒。查询、核对及整条任务的完成时间使用各自的流程，客户端可保存 ID 后继续轮询。

Haoji 的 `muse2`、`seedance-2.0-fast`、`seedance-2.6-flash` 等模型按任务返回的最终用量结算。旧版按秒视频协议缺少输出秒数时会读取 MP4 的成片时长。若仍不能确认，已完成视频可正常下载，账本标记为 `needs_review`。管理员可按任务 ID 从 `seedance_queue_tasks` 查看 `provider`、`upstream_id`、`output_seconds`、`reference_seconds`、`duration_source` 和 `error_code`，对照上游任务记录核实。

## 参考来源

- [Haoji 视频 API](https://haoji.io/docs/api/)
- [Across 公开文档](https://across.fyi/docs)
- Gemini Omni：上游提供的两张参数表和 OpenAI 风格 `/v1/videos` 示例。参数表 `duration` 为 3–15，教程正文另写 3–10；本平台按明确要求和参数表采用 **3–15 秒**。该材料不是 Google 官方 Veo 规格。
- xAI：[Video Overview](https://docs.x.ai/developers/model-capabilities/video/overview)。
- xAI：[Video Generation](https://docs.x.ai/developers/model-capabilities/video/generation)。
- xAI：[Image-to-Video](https://docs.x.ai/developers/model-capabilities/video/image-to-video)。
- xAI：[Reference-to-Video、参考声音、首尾帧与关键帧](https://docs.x.ai/developers/model-capabilities/video/reference-to-video)。
- xAI：[Video Editing](https://docs.x.ai/developers/model-capabilities/video/editing)。
- xAI：[Video Extension](https://docs.x.ai/developers/model-capabilities/video/extension)。
- xAI：[Videos REST API](https://docs.x.ai/developers/rest-api-reference/inference/videos) 与 [OpenAPI Schema](https://docs.x.ai/openapi.json)。
- xAI：[预设声音列表](https://docs.x.ai/developers/model-capabilities/audio/text-to-speech#voices)。

xAI 最新能力页已经说明 1.5 支持文生和图生；不能继续把旧工作台“1.5 只在图生选项中优先选择”的行为当作官方永久能力限制。官方 REST schema 与能力页也可能有更新差异，例如固定尾帧在能力页明确介绍；使用高级能力时应同时核对所选上游版本。

### 平台实现核对入口（供维护者）

- [视频路由](../backend/internal/server/routes/gateway.go)
- [Omni 参数与上游适配](../backend/internal/service/gemini_omni_video.go)
- [Grok 转发与兼容处理](../backend/internal/service/grok_media.go)
- [报价与价卡解析](../backend/internal/service/video_studio_pricing.go)
- [历史与下载接口](../backend/internal/handler/video_task.go)
- [任务持久化与状态](../backend/internal/service/video_task.go)
