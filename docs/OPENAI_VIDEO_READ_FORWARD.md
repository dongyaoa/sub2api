# OpenAI API Key 视频理解转发

适用于上游也运行 Sub2API，并且已经为所用 Key 和模型启用服务端 `video_read` 的场景。客户端继续使用本地网关的 Key。上游会收到完整 MP4 和提问，由上游执行抽帧与推理。需要逐帧审核时，请在上游配置并验证审核策略。本地网关只能检查自己收到的请求，看不到上游抽取的帧。

## 配置

1. 在账号管理创建或编辑 OpenAI API Key 账号，填写该上游的自定义 Base URL 和 Key，例如 `https://sub.example.com/v1`。选择可信上游，避免填入网关自身或形成循环转发。
2. 启用「Responses / Chat Completions」文本端点和「视频理解转发（video_read）」。保持 Responses 支持为「自动」。只有在已经确认支持、但探测结果有误时，才改为「强制 Responses」。
3. 把账号加入目标分组，核对允许的模型和模型映射。多个上游可以批量开关，也可以按分组隔离。未开启转发的 API Key 继续处理普通请求。
4. 上游需要允许同一个 Key 调用 `POST /v1/files`、非流式 `POST /v1/responses` 和 `DELETE /v1/files/{id}`。上游使用 OAuth 时，仍需开启它自己的视频读取桥接。

转发开关存储在账号的 `extra.openai_video_read_forward_enabled`，仅布尔值 `true` 生效，默认关闭。下游无需打开自动透传、全局 OAuth 桥接或渠道 OAuth 桥接。

建议把多个已开启转发的 API Key 放进同一专用分组。文件复用只覆盖本地网关到上游 Sub2API 这一段。混合分组中，首次调度也可能选中直连 OAuth。直连 OAuth 沿用原有上传流程，无法共享 API Key 上游的临时文件。上游 Sub2API 内部仍会按每次提问执行自己的 OAuth 处理流程。

## 请求示例

下面的 Bash 示例需要 curl、jq 和本地 MP4。将 `BASE`、`SUB_KEY`、`MODEL` 设置为本地网关地址（不含 `/v1`）、下游调用 Key 和允许视频读取的模型名。

```bash
set -euo pipefail
auth="Authorization: Bearer $SUB_KEY"
id=$(curl -fsS -H "$auth" -F purpose=user_data -F 'file=@clip.mp4;type=video/mp4' \
  "$BASE/v1/files" | jq -er '.id')
trap 'curl -fsS -X DELETE -H "$auth" "$BASE/v1/files/$id" >/dev/null || true' EXIT

ask_video() {
  jq -n --arg model "$MODEL" --arg id "$id" --arg text "$1" '{
    model: $model,
    stream: false,
    tools: [{type:"video_read",execution:"server"}],
    input: [{role:"user",content:[
      {type:"input_text",text:$text},
      {type:"input_video_reference",execution:"server",file_id:$id}
    ]}]
  }' | curl -fsS -H "$auth" -H 'Content-Type: application/json' \
    --data-binary @- "$BASE/v1/responses" | jq '{model, output, usage}'
}
ask_video '描述视频开头出现的物体。'
ask_video '画面最后有什么变化？'
```

每次提问都独立推理、独立计费。成功响应包含 `video_read_call` 和上游汇总的 `usage`。下游按汇总用量及本地定价规则结算。上游逐轮定价、阶梯和倍率可能与下游不同。

## 多上游与文件生命周期

- 单个 MP4 最大 32 MiB，默认每用户最多 64 MiB，每实例共 128 MiB。上游也有自己的配额，多名下游用户共用一个上游账号会共享上游配额。文件只保存在进程内存里，默认有效期为上传后 15 分钟，重启会丢失。
- 本地上传只做暂存。首次推理选定账号后才上传至上游。首次上传被明确拒绝时可按已有调度规则换号。成功后，原文件绑定到该账号、地址和 Key，同时提问也只共享一次上传。每次请求仍会检查分组、模型、权限和并发。
- 绑定账号暂不可用或模型不匹配时，返回 503。地址或 Key 更换后，原绑定不再使用，返回 409。可以稍后重试，或主动上传新文件重新选路。
- 仅当复用的上游文件明确返回 404、`invalid_request_error` 和 `Video file not found` 时，网关才使用本地副本向原账号补传并再试一次。推理中断、超时或其他错误不会自动跨账号重放。连续出现文件找不到时，请检查负载均衡。
- 用完后主动删除本地文件以释放两端空间。本地删除或过期后，最后一个在途请求结束时会异步清理上游文件。清理失败或进程意外退出时由上游自身的过期机制回收。
- **多实例部署时，两端的负载均衡都需要按各自的 Authorization 保持实例亲和**，使上传、推理和删除落在同一实例。文件和绑定不写入 Redis。反向代理要允许 MP4 加 multipart 开销，并留出多轮非流式推理的等待时间。
