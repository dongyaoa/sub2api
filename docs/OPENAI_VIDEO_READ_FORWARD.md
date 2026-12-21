# OpenAI API Key 视频理解转发

适用于上游也运行 Sub2API，并且已经为所用 Key 和模型启用服务端 `video_read` 的场景。客户端继续使用本地网关的 Key。上游会收到完整 MP4 和提问，由上游执行抽帧与推理。需要逐帧审核时，请在上游配置并验证审核策略。本地网关只能检查自己收到的请求，看不到上游抽取的帧。

## 配置

1. 在账号管理创建或编辑 OpenAI API Key 账号，填写该上游的自定义 Base URL 和 Key，例如 `https://sub.example.com/v1`。选择可信上游，避免填入网关自身或形成循环转发。
2. 启用「Responses / Chat Completions」文本端点和「Codex 视频读取桥接（video_read）」。保持 Responses 支持为「自动」。只有在已经确认支持、但探测结果有误时，才改为「强制 Responses」。
3. 把账号加入目标分组，核对允许的模型和模型映射。多个上游可以批量开关，也可以按分组隔离。未开启转发的 API Key 继续处理普通请求。
4. 上游需要允许同一个 Key 调用 `POST /v1/files`、非流式 `POST /v1/responses` 和 `DELETE /v1/files/{id}`。上游使用 OAuth 时，仍需开启它自己的视频读取桥接。

API Key 账号使用官方字段 `extra.codex_video_read_bridge`，默认关闭。需要为每个可信上游显式开启。渠道或全局的 OAuth 开关不会自动放行 API Key。升级时，数据库迁移会将原有的 `extra.openai_video_read_forward_enabled` 转为官方字段。已有官方字段优先，原来没有自定义地址或使用默认 OpenAI 地址的旧配置不会自动开启。新版本只写官方字段。

同一分组可包含提供相同模型的多个上游。只有启用了视频的账号能接收视频。需要隔离不同服务商时，请分组配置。官方的动态预检检查部分直连 OAuth 账号的 MCP 工具能力，API Key 上游仍须自行确认支持。两端网关都可以使用这项 OAuth 预检，取决于哪一端实际连接 OAuth 账号。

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

每次提问都独立推理、独立计费。验证时请检查响应中是否有已完成的服务端 `video_read_call` 及 `usage`。仅收到 HTTP 200 或一段文字不能证明上游执行了视频读取。下游按汇总用量及本地定价规则结算。上游逐轮定价、阶梯和倍率可能与下游不同。

## 多上游与文件生命周期

- 单个 MP4 最大 32 MiB，默认每用户最多 64 MiB，每实例共 128 MiB。上游也有自己的配额，多名下游用户共用一个上游账号会共享上游配额。文件只保存在进程内存里，默认有效期为上传后 15 分钟，重启会丢失。
- 用户只需向本地网关上传一次。在本地有效期内，同一个 `file_id` 可用于多次独立提问，必须使用同一个下游 Key。每次提问按官方流程向选定的 API Key 上游上传 MP4，替换文件 ID，再发起推理。无论推理成功还是失败，网关都会在请求结束时尝试删除这次上传的远端文件。上游删除失败时仍需依靠对方的过期机制。
- 智能切换默认生效。网关用本地文件 ID 作为调度偏好，优先复用仍有权限且可用的账号。原账号停用、失去模型或视频能力时可改选其他合格账号。更换账号不需要客户端重新上传，网关会从本地内存转存。没有合格账号时返回错误。
- 文件接口不支持、上游暂存空间不足和可切换的上传错误可触发换号。上游返回明确的内容审核拒绝时立即停止。文件格式或大小不符合要求时直接报错。推理请求一旦发出，即使遇到 429、超时或连接中断，也不会自动换号重放。
- 本地文件用完后主动删除。切换上游只发生在已启用视频的候选范围内。若上游在接收文件后丢失上传回执，网关可能没有文件 ID 可用于清理。
- **多实例部署时，两端的负载均衡都需要按各自的 Authorization 保持实例亲和**，使上传、推理和删除落在同一实例。MP4 不写入 Redis。反向代理要允许 MP4 加 multipart 开销，并留出多轮非流式推理的等待时间。
