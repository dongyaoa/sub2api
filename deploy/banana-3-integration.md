# Banana 3 生图上线与验收

[上游接口说明](https://router.yy2img.ai/help/docs/banana-3.html) · [站内图片生成文档](../frontend/src/features/integration-docs/content/image.md) · [付费验收用例](../backend/internal/integration/e2e_banana_image_test.go)

## 上线配置

1. 使用项目锁文件安装前端依赖。前后端同时更新，确认启动迁移 `291_usage_logs_image_8k.sql` 成功。该迁移放宽用量表的尺寸约束，不改已有价格、账号或历史用量。
2. Gemini API Key 账号的 Base URL 填 `https://router.yy2img.ai`。分组需开启生图，账号映射、渠道和分组白名单允许 `gemini-nano-banana-3`。若需要旧版 Chat 8K，再开放 `gemini-nano-banana-3-8k`。不同账号为同一别名配置不一致的能力时，工作台不会展示冲突的高级选项。
3. 在渠道或分组的**模型定价卡**中选择图片计费，指定普通单价和 `8K` 阶梯单价。图片定价优先查渠道模型，再查分组模型。1K、2K、4K 可共用普通单价。旧版 8K 名称如独立开放，也要覆盖其定价。分组旧表单的 4K 栏不代表 8K 报价。没有 8K 阶梯时沿用卡片默认单价，无模型价时使用系统最高档兜底。上线前用对应分组的 Key 确认 `GET /v1/images/pricing?model=gemini-nano-banana-3` 的 `tiers["8K"].unit_price` 与运营定价一致。
4. 创作工作台需要 Redis 和已启用的图片对象存储。异步任务默认从上游取 URL 并逐个转存。检查后台“单个图片文件转存上限”，新配置默认 128 MiB，旧配置保留已存数值。允许站点来源跨域 GET 才能在浏览器中打包 ZIP。SVG 原件按附件下载，预览用位图。代理/CDN 应保留对象的 `Content-Disposition`。
5. 原生非流式 Base64 返回还受 `gateway.upstream_response_read_max_bytes` 限制，旧部署样例可能设为 8 MiB。建议按并发与内存核对，8K 多层优先用 `response_format: "url"`。检查反向代理超时、请求体限制和网关等待响应头时间，8K 客户端读取建议至少 10 分钟。

## 验收

在工作台选中模型后，确认 8K、目标 2–6 层、分层 SVG 与蒙版编辑可见。图生图的蒙版输入只接受本地文件。查询历史记录时确认所有图层均有独立链接，按顺序叠加，并验证 ZIP 内文件。查看用量记录时，普通拆层按实际张数，成功的 SVG 任务按两个单价，蒙版按单张计算。对象存储失败时，先查用量再决定是否重提，避免重复扣费。

真实模型测试需要专用 Key，会产生费用。测试默认关闭。在 `backend` 目录设置 `BASE_URL` 为与 Key 匹配的服务根地址，`GEMINI_API_KEY` 由环境注入，另设 `BANANA_LIVE=1` 后按需运行。请勿把密钥写入脚本或版本库。

```bash
go test -tags=e2e ./internal/integration -run '^TestBananaImageLive$/^layers$' -count=1 -timeout=20m -v
```

将 `layers` 替换为 `8K`、`svg` 或 `mask` 可分别验证。测试只向指定根地址发起原生请求，使用合成参考图，检查图像像素、PNG 透明通道、SVG 文件及预览是否可解析。蒙版结果的视觉效果和真实费用需结合所用线路核对。
