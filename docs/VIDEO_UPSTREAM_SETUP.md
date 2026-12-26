# 视频上游同组配置

在同一个 OpenAI 或组合分组中添加两个 OpenAI API Key 账号，分别连接 [Haoji](https://haoji.io/docs/api/) 和 [Across](https://across.fyi/docs)。用户只需要一把绑定本站分组的 Key。用户侧字段、示例及错误说明见 [视频分组参数](../frontend/public/docs/video-api.md#视频分组参数)。

## 配置账号

1. 确保网关和队列进程都已升级，数据库已执行 `292_video_reference_usage.sql`。滚动升级时，先停止旧版本领取新视频任务，再放开新模型。旧任务和原来的按条价、按秒价保留。
2. 在目标分组开启媒体生成。使用组合分组时，确保以下模型路由至 OpenAI 平台。分组若有模型白名单或渠道限制，需同时放行要销售的模型。
3. 每个账号分别填写对应的 API 根地址和上游令牌，绑定到同一个分组。地址末尾的 `/v1` 可省略。避免填入文档页、具体的 `/videos` 路径或带查询参数的地址。
4. 在账号的模型白名单中填写实际开通的 ID，保持原名。Haoji 使用「所有模型」令牌可同时调用 `muse2`、`seedance-2.0-fast` 和 `seedance-2.6-flash`。如果使用独立令牌，请在「muse」账号上放行 `muse2`，在「SD按条」账号上放行两款 Seedance，两个账号仍可绑定到同一个本站分组。
5. 为每个模型设置本站销售价。下方单位按美元填写，报价会自动应用分组及用户倍率。未提供售价时网关不会套用 Grok 默认价。只填写已开通的分辨率，明确填 0 代表免费。

| 账号 | 自动识别的主机 | 模型 ID |
| --- | --- | --- |
| Haoji | `haoji.io`、`api.haoji.io` | `happywan-seconds`、`seedance-2.5`、`seedance-2.6`、`seedance-2.0-fast`、`seedance-2.6-flash`、`pixverse-v7`、`muse2`。旧版 `happywan` 仅在原账号仍可用时启用 |
| Across | `across.fyi`、`api.across.fyi` | `kling-4.5`、`happywanJM`、`minimax-h3`、`minimax-h3-30s`、`muse-video-2` |

Haoji 在文档里用 `api.example.com` 占位。请使用供应商实际提供的地址。上表是协议识别规则，不能据此判断某个主机是否为自己账户的 API 入口。使用供应商另行提供的域名时，在账号「视频生成协议（可选）」选择 Haoji 或 Across。对应的 `credentials.openai_capabilities` 值为 `haoji_video` 或 `across_video`，只选一个。已知主机始终按主机识别，防止账号协议选错。

同一组内如同时保留历史上游和重名模型，网关优先匹配价卡类型及档位，价卡同样适用时优先使用这次接入的协议。`seedance-2.0-fast` 在 Haoji 使用按条价和对象数组，旧版同名接口可能使用按秒价和 `media_inputs`。若还要对外提供旧版 `seedance-2.0-fast`、`seedance-2.5` 或 `minimax-h3` 请求格式，建议把旧账号保留在独立分组。查询、下载和 Kling 预览升级绑定原账号。已有未完成任务时，更新上游请新增账号并保留旧账号的地址和凭据。

`muse2` 和 `muse-video-2` 可以同时放在同一个分组，分别使用原 ID 和独立价卡。前者支持单尾帧、参考视频原声和按参考视频时长收费，后者使用链接字符串数组，仅按生成时长收费。请勿互相映射。

## 销售价卡

在分组模型定价或覆盖该分组的渠道定价中配置。按次和按秒模型请分开建立规则。`seedance-2.0-fast` 与 `seedance-2.6-flash` 都有 `720p` 档，单条售价或参考视频秒价不同时，请分别建价卡。

| 账号 | 模型 | 计价方式 | 可用档位 |
| --- | --- | --- | --- |
| Haoji | `happywan` | 按次 `per_request` | `480p`、`720p`、`1080p` 分别为每条价。相同清晰度的参考视频每秒价另填 `reference-480p`、`reference-720p`、`reference-1080p` |
| Haoji | `happywan-seconds`、`seedance-2.5` | 视频按秒 `video` | `480p`、`720p`、`1080p` |
| Haoji | `seedance-2.6` | 视频按秒 | `720p`、`1080p`、`4k` |
| Haoji | `seedance-2.0-fast` | 按次 `per_request` | 每条价填 `480p`、`720p`，对应的参考视频每秒价填 `reference-480p`、`reference-720p` |
| Haoji | `seedance-2.6-flash` | 按次 `per_request` | 每条价填 `720p`，参考视频每秒价填 `reference-720p` |
| Haoji | `muse2` | 视频按秒 `video` | 仅 `720p`，生成与参考视频共用同一秒价 |
| Haoji | `pixverse-v7` | 视频按秒 | `480p`、`720p`、`1080p`、`2k` |
| Across | `kling-4.5` | 视频按秒 | `480p`、`1080p`。升级按原时长创建新的 1080p 任务 |
| Across | `happywanJM` | 视频按秒 | `480p`、`720p`、`1080p` |
| Across | `minimax-h3`、`minimax-h3-30s` | 视频按秒 | `768p`、`480p`、`1088p`、`1440p`、`1536p`。请保留精确标签 |
| Across | `muse-video-2` | 视频按秒 | `720p` |

### 预留与结算

- 任务入队时保存当时的单价、参考视频单价和倍率。调整售价只影响后续任务。余额模式会在队列中预留费用，订阅与简单模式沿用原有策略。
- Haoji 的参考视频按模型允许的最大参考总时长预留。`seedance-2.0-fast` 上限 15 秒，`seedance-2.6-flash` 和 `muse2` 上限各 30 秒。完成后使用 `usage.state=final` 中的生成与参考秒数结算。按秒模型的两种秒价相同。按次模型收一条生成费，另按参考视频总秒数收费。未配置对应的 `reference-` 档位时，无法提交带视频参考的按次任务。
- Across 的 `happywanJM` 在入队前读取公开参考视频的 MP4/MOV 时长，合计后向上取整。素材需允许无凭据 HTTPS 下载，建议支持 Range。无法读取时长会在生成前拒绝。上游若回传参考秒数，优先采用回传值。其他四个模型只收生成费用。上游省略生成秒数时，使用任务已确认的请求时长。
- 已明确失败的任务不结算。提交后连接中断而无法确定上游是否受理时，后台保留任务供人工核对，避免自动重复发起付费生成。无法核实用量时会转入 `needs_review`，请按原任务核对。管理端视频生成页面支持用完整 `video_job_…` 任务号查询提交诊断。

## 上线核对

先用同一把本站 Key 调用以下只读接口。将变量设置为本站根地址、本站 Key。按模型核对每个档位的 `unit_price`，并检查目录中的 `video_capabilities`。Kling 4.5 Preview 的 API ID 为 `kling-4.5`，`happywanJM` 末尾两位大写。

```bash
curl -fsS "$SUB2API_BASE_URL/v1/models?video_studio=1" -H "Authorization: Bearer $SUB2API_API_KEY"
for model in happywan-seconds seedance-2.5 seedance-2.6 seedance-2.0-fast seedance-2.6-flash muse2 pixverse-v7 kling-4.5 happywanJM minimax-h3 minimax-h3-30s muse-video-2; do
  curl -fsS "$SUB2API_BASE_URL/v1/videos/pricing?model=$model" -H "Authorization: Bearer $SUB2API_API_KEY"
done
```

只核对实际开通的模型。旧账号保留 `happywan` 时可将其加入上述列表。检查新增的三个模型均返回 `video_capabilities.request_format=reference_objects`，两款 Seedance 返回 `billing_mode=per_request`，`muse2` 返回 `billing_mode=video`。

实际提交会产生上游费用。试运行时从每个账号各选一个最短时长的示例，确认创建、同 Key 查询、下载、一次结算以及相同幂等键返回同一任务号。再核对带参考视频的账单。对于 Across，成片链接有效期有限，建议生成后尽快通过本站 `/content` 保存。
