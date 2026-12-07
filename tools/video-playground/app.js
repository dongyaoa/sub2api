(() => {
  "use strict";

  const byId = id => document.getElementById(id);
  const form = byId("generator");
  const provider = byId("provider");
  const model = byId("model");
  const refs = byId("refs");
  const phases = {
    idle: "等待生成", restored: "已有任务", draft: "准备新任务", unknown: "提交结果待核对",
    creating: "正在提交", rejected: "未提交", retry: "提交待确认", polling: "查询中",
    paused: "查询已暂停", fetching: "正在加载成片", completed: "视频已就绪", failed: "任务失败",
    declined: "创建被拒绝"
  };
  const timeRange = (min, max) => Array.from({ length: max - min + 1 }, (_, index) => min + index);
  const seedRatios = ["16:9", "9:16", "1:1", "4:3", "21:9"];
  const tideRatios = ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
  const seed20 = {
    durations: timeRange(5, 15), resolutions: ["720p", "480p"], ratios: seedRatios,
    limits: { image: 9, video: 3, audio: 3 }, firstFrame: true, exclusiveFrame: true
  };
  const tide = {
    durations: timeRange(4, 30), resolutions: ["720p"], ratios: tideRatios,
    limits: { image: 30, video: 10, audio: 10 }
  };
  const catalog = {
    task_video: {
      "muse-video": {
        durations: [5, 10], resolutions: ["720p"],
        ratios: ["16:9", "9:16", "1:1", "4:3", "3:4", "3:2", "2:3", "21:9", "5:2"],
        limits: { image: 4 }, hint: "支持最多 4 张参考图；5 秒和 10 秒按提交时长分档。"
      },
      "muse-video-60s": {
        durations: [5, 10, 15, 20, 30, 40, 50, 60], resolutions: ["720p"], ratios: ["16:9", "9:16"],
        limits: { image: 8, video: 1, audio: 1 }, hint: "支持 8 张图、1 段视频和 1 段音频。参考视频最长 120 秒。"
      },
      "magi-2": {
        durations: timeRange(4, 25), defaultDuration: 5, resolutions: ["1080p"], ratios: tideRatios,
        limits: { image: 10, video: 5, audio: 5 },
        hint: "支持混合参考。13–25 秒、使用 HTTP 素材或视频与音频合计超过 3 段时进入高价档。"
      }
    },
    second_video: {
      "kling-v4.0": {
        durations: timeRange(4, 30), resolutions: ["720p", "1080p"], ratios: ["16:9", "9:16", "1:1", "21:9", "adaptive"],
        limits: { image: 10, video: 5, audio: 3 }, firstFrame: true, exclusiveFrame: true, hint: "支持首帧或参考图；成片始终带声音。"
      },
      "minimax-h3": {
        durations: timeRange(4, 15), resolutions: ["768p", "2k"],
        ratios: ["16:9", "9:16", "1:1", "2:3", "3:2", "3:4", "4:3", "21:9", "adaptive"],
        limits: { image: 9, video: 3, audio: 3 }, hint: "参考音频总时长最多 15 秒。可在其他参数中用 options.generate_audio 关闭声音。"
      },
      "seedance-2.0": seed20,
      "seedance-2.0-fast": seed20,
      "seedance-2.5": {
        durations: timeRange(4, 30), resolutions: ["720p", "480p", "1080p"], ratios: [...seedRatios, "adaptive"],
        limits: { image: 30, video: 10, audio: 10 }, firstFrame: true
      },
      "seedance-2.5-flash": {
        durations: timeRange(4, 30), resolutions: ["480p", "720p"], ratios: [...seedRatios, "adaptive"],
        limits: { image: 10, video: 5, audio: 5 }, firstFrame: true,
        hint: "仅音频参考已在 720p 验证，请选择 720p，工作台会省略操作名。仅一段参考视频在 480p 和 720p 的测试均被拒绝；可自行选择 Kling 或 H3 处理参考视频。"
      }
    },
    seedance_task: {
      "seedance-2.5": { ...tide, hint: "支持图像、视频、音频参考 URL，合计最多 30 项，按成功任务计费。" },
      "seedance-2.5-pro": { ...tide, hint: "含音频时至少带一张图。超过 9 张图或含视频、音频时最少 5 秒；参考视频与音频合计最长 30 秒。" }
    }
  };

  const refLabels = { image: "参考图", video: "参考视频", audio: "参考音频", first_frame: "首帧" };
  const reserved = new Set([
    "model", "prompt", "version", "operation", "duration_seconds", "duration", "seconds", "resolution", "aspect_ratio", "ratio",
    "size", "image_size", "media_inputs", "input_reference", "images", "videos", "audios", "image_urls", "video_urls",
    "audio_urls", "content", "provider", "group", "base_url", "api_key", "headers", "authorization", "__proto__", "constructor", "prototype"
  ]);
  let task = null;
  let phase = "idle";
  let operation = null;
  let previewURL = null;
  let attempt = null;
  let newTaskIntent = false;
  const savedTaskKey = "video-playground.last-task.v1";

  function spec() {
    return catalog[provider.value][model.value];
  }

  function populate(select, values, chosen, describe = String) {
    select.replaceChildren(...values.map(value => new Option(describe(value), String(value))));
    if (chosen !== undefined && values.map(String).includes(String(chosen))) select.value = String(chosen);
  }

  function referenceTypes() {
    return [...Object.keys(spec().limits), ...(spec().firstFrame ? ["first_frame"] : [])];
  }

  function setModels() {
    populate(model, Object.keys(catalog[provider.value]), model.value);
    setParameters();
  }

  function setParameters() {
    const current = spec();
    populate(byId("duration"), current.durations, current.defaultDuration || current.durations[0], value => value + " 秒");
    populate(byId("resolution"), current.resolutions);
    populate(byId("ratio"), current.ratios);
    byId("hint").textContent = current.hint ||
      "支持最多 " + current.limits.image + " 张图、" + current.limits.video + " 段视频和 " + current.limits.audio + " 段音频。";
    // Preserve entered media. An unsupported role remains visible until the user changes or removes it.
    for (const row of refs.children) {
      const select = row.querySelector("select");
      const old = select.value;
      const types = referenceTypes();
      populate(select, types.includes(old) ? types : [...types, old], old,
        value => refLabels[value] + (types.includes(value) ? "" : "（此模型不支持）"));
    }
  }

  function addReference() {
    const row = document.createElement("div");
    row.className = "ref-row";
    const type = document.createElement("select");
    type.setAttribute("aria-label", "素材类型");
    populate(type, referenceTypes(), undefined, value => refLabels[value]);
    const url = document.createElement("input");
    url.type = "text";
    url.inputMode = "url";
    url.placeholder = "https://…";
    url.setAttribute("aria-label", "素材地址");
    const remove = document.createElement("button");
    remove.type = "button";
    remove.className = "remove-ref";
    remove.textContent = "移除";
    remove.addEventListener("click", () => row.remove());
    row.append(type, url, remove);
    refs.append(row);
    url.focus();
  }

  function normalizedBase(entered) {
    let url;
    try { url = new URL(entered); } catch { throw new Error("请填写完整的本站地址，例如 https://api.example.com。"); }
    const loopback = ["localhost", "[::1]"].includes(url.hostname) || /^127(?:\.\d{1,3}){3}$/.test(url.hostname);
    if ((url.protocol !== "https:" && !(url.protocol === "http:" && loopback)) ||
        !["/", "/v1", "/v1/"].includes(url.pathname) || url.username || url.password || /[?#]/.test(entered)) {
      throw new Error("请填写 HTTPS 站点根地址或 /v1 基础地址。仅本机调试可使用 HTTP。");
    }
    return url.origin;
  }

  function credentials() {
    const base = normalizedBase(byId("base").value.trim());
    const key = byId("key").value.trim();
    if (!key || /\s/.test(key)) throw new Error("请填写本站 API Key，不用加 Bearer 前缀。");
    return { base, key };
  }

  function readExtras() {
    const raw = byId("options").value.trim();
    if (!raw) return {};
    let value;
    try { value = JSON.parse(raw); } catch { throw new Error("其他 API 参数不是有效的 JSON。"); }
    if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("其他 API 参数必须是一个 JSON 对象。");
    for (const field of Object.keys(value)) {
      if (reserved.has(field.toLowerCase())) throw new Error("字段 " + field + " 已由表单控制，请从其他 API 参数中移除。");
    }
    if ("options" in value && (!value.options || typeof value.options !== "object" || Array.isArray(value.options))) {
      throw new Error("options 必须是 JSON 对象。");
    }
    return value;
  }

  function readMedia() {
    const media = [];
    const counts = { image: 0, video: 0, audio: 0 };
    let firstFrames = 0;
    for (const row of refs.children) {
      const type = row.querySelector("select").value;
      if (!referenceTypes().includes(type)) throw new Error(refLabels[type] + " 不适用于当前模型，请调整或移除。");
      const input = row.querySelector("input").value.trim();
      let url;
      try { url = new URL(input); } catch { throw new Error("请为每一项参考素材填写有效链接，或移除空白行。"); }
      const kind = type === "first_frame" ? "image" : type;
      const httpAllowed = provider.value === "seedance_task" || (provider.value === "task_video" && ["magi-2", "muse-video"].includes(model.value));
      const dataAllowed = model.value === "muse-video" && kind === "image" && /^data:image\/[\w.+-]+;base64,[A-Za-z0-9+/]+={0,2}$/i.test(input);
      if (!dataAllowed && ((url.protocol !== "https:" && !(httpAllowed && url.protocol === "http:")) || url.username || url.password || !url.hostname)) {
        throw new Error(refLabels[type] + " 需要使用此模型支持的公开素材链接。");
      }
      counts[kind]++;
      if (counts[kind] > spec().limits[kind]) throw new Error(refLabels[kind] + " 超过上限 " + spec().limits[kind] + " 项。");
      if (type === "first_frame") firstFrames++;
      let role = "reference";
      if (type === "first_frame") role = "first_frame";
      if (kind === "audio" && model.value !== "magi-2") role = "audio_reference";
      media.push({ kind, role, url: input });
    }
    if (firstFrames > 1 || (firstFrames && counts.image > 1 && spec().exclusiveFrame)) {
      throw new Error("最多允许一个首帧，且该模式的首帧不能与普通参考图组合。");
    }
    return { media, counts };
  }

  function payload() {
    const name = model.value;
    const prompt = byId("prompt").value.trim();
    const seconds = Number(byId("duration").value);
    const resolution = byId("resolution").value;
    const ratio = byId("ratio").value;
    if (!prompt) throw new Error("请输入视频提示词。");
    if ((provider.value === "seedance_task" || name === "magi-2") && [...prompt].length > 20000) throw new Error("提示词最多 20,000 个字符。");
    const extra = readExtras();
    const { media, counts } = readMedia();
    if (ratio === "adaptive" && !media.length && name !== "seedance-2.5-flash") throw new Error("adaptive 画幅需要参考素材。");
    if (provider.value === "seedance_task") {
      if (media.length > 30) throw new Error("三类素材合计最多 30 项。");
      if (name === "seedance-2.5-pro") {
        if (counts.audio && !counts.image) throw new Error("Pro 参考音频需要搭配至少一张参考图。");
        if (seconds < 5 && (counts.image > 9 || counts.video || counts.audio)) throw new Error("当前 Pro 参考素材组合需要至少 5 秒。");
      }
      const body = { ...extra, model: name, prompt, duration: seconds, resolution, aspect_ratio: ratio };
      for (const [kind, field] of [["image", "images"], ["video", "videos"], ["audio", "audios"]]) {
        if (counts[kind]) body[field] = media.filter(item => item.kind === kind).map(item => item.url);
      }
      return body;
    }
    if (name === "kling-v4.0" && extra.options?.generate_audio === false) throw new Error("Kling 4.0 始终带声，不能禁用音轨。");
    if (name === "muse-video-60s" && extra.options?.referenceVideoDurations !== undefined) {
      const durations = extra.options.referenceVideoDurations;
      if (!Array.isArray(durations) || durations.length !== counts.video || durations.some(n => typeof n !== "number" || n <= 0 || n > 120)) {
        throw new Error("referenceVideoDurations 要与参考视频逐一对应，每段 0–120 秒（不含 0）。");
      }
    }
    let mode = "text_to_video";
    if (counts.image || (name === "magi-2" && media.length)) mode = "image_to_video";
    if (counts.video && name !== "magi-2") mode = "video_to_video";
    const flashAudioOnly = provider.value === "second_video" && name === "seedance-2.5-flash" &&
      counts.audio > 0 && !counts.image && !counts.video;
    return { ...extra, version: "video.v1", model: name, prompt, duration_seconds: seconds,
      resolution, aspect_ratio: ratio, ...(!flashAudioOnly ? { operation: mode } : {}), ...(media.length ? { media_inputs: media } : {}) };
  }

  function errorText(text = "", severity = "error") {
    // Error bodies can echo credentials. The visible message should never contain the key.
    let clean = String(text);
    for (const value of [task?.key, byId("key").value.trim()]) {
      if (value) clean = clean.split(value).join("•••");
    }
    byId("error").textContent = clean.slice(0, 750);
    byId("error").hidden = !clean;
    byId("error").dataset.severity = severity;
    byId("error").setAttribute("role", severity === "warning" ? "status" : "alert");
  }

  function render(next, message, progress) {
    phase = next;
    byId("phase").textContent = phases[next];
    byId("status").textContent = message;
    const busy = ["creating", "polling", "fetching"].includes(next);
    const frozen = busy || next === "retry";
    for (const control of [provider, model, byId("duration"), byId("resolution"), byId("ratio"), byId("prompt"), byId("options"), byId("addRef"), ...refs.querySelectorAll("input, select, button")]) {
      control.disabled = frozen;
    }
    byId("base").disabled = frozen;
    byId("key").disabled = frozen;
    byId("taskId").readOnly = busy;
    updateTaskActions();
    byId("pause").disabled = next !== "polling" && next !== "fetching";
    byId("pause").hidden = byId("pause").disabled;
    byId("progressBar").hidden = !["creating", "polling", "fetching", "paused", "completed"].includes(next);
    if (progress === null) byId("progressBar").removeAttribute("value");
    else if (progress !== undefined) byId("progressBar").value = Math.max(0, Math.min(100, progress));
  }

  function updateTaskActions() {
    const id = byId("taskId").value.trim();
    const busy = ["creating", "polling", "fetching"].includes(phase);
    const existing = Boolean(task?.id || id);
    const protect = existing && !newTaskIntent;
    const originalRetry = phase === "retry";
    byId("generate").disabled = busy || (protect && !originalRetry);
    byId("generate").textContent = originalRetry ? "重试原提交" : newTaskIntent ? "确认生成新视频" : "生成视频";
    byId("resume").disabled = busy || !id;
    byId("newDraft").hidden = busy || newTaskIntent || (!existing && !originalRetry);
    byId("recover").dataset.active = String(protect || originalRetry);
    const note = byId("recoveryNote");
    note.hidden = !(protect || newTaskIntent || originalRetry);
    if (originalRetry) {
      note.textContent = "本次请求尚未取得任务 ID。若已知正确的 ID，可直接查询；重试原提交会沿用原幂等键。";
    } else if (newTaskIntent) {
      note.textContent = "已准备新任务。点击「确认生成新视频」将单独提交并可能产生新的费用。";
    } else if (protect) {
      note.textContent = "优先查询原任务。查询不会生成新视频，也不会重复提交。";
    }
  }

  function discardPreview() {
    const video = byId("video");
    video.pause();
    video.removeAttribute("src");
    video.load();
    video.hidden = true;
    byId("download").removeAttribute("href");
    byId("download").hidden = true;
    byId("emptyPreview").hidden = false;
    if (previewURL) URL.revokeObjectURL(previewURL);
    previewURL = null;
  }

  // Never put a server-supplied message, type, stack trace, or status string in the UI.
  // Older gateways may wrap their structured errors in another JSON message.
  function publicProblem(raw, status) {
    const codeList = [];
    const messages = [];
    let submitted;
    function inspect(value, depth = 0) {
      if (depth > 4 || value == null) return;
      if (typeof value === "string") {
        const text = value.slice(0, 4096).trim();
        messages.push(text);
        const start = text.indexOf("{");
        if (start >= 0) {
          try { inspect(JSON.parse(text.slice(start)), depth + 1); } catch { /* Unstructured response. */ }
        }
      } else if (typeof value === "object" && !Array.isArray(value)) {
        for (const code of [value.type, value.code]) {
          if (typeof code === "string") codeList.push(code.toLowerCase());
        }
        if (typeof value.submitted === "boolean" && (submitted === undefined || value.submitted)) submitted = value.submitted;
        inspect(value.error, depth + 1);
        inspect(value.message, depth + 1);
      }
    }
    inspect(raw);
    const has = (...names) => names.some(name => codeList.includes(name));
    const capacity = status === 503 && (
      codeList.some(code => /(?:^|_)no_(?:eligible|available)_accounts?$/.test(code)) ||
      messages.some(message => /^(?:(?:HTTP 503|service unavailable|upstream (?:request failed|error))(?:[:\s-]+)){0,2}(?:no (?:eligible|available)(?: [\w-]+){0,8} accounts?|video generation capacity is temporarily unavailable)[.!]?$/i.test(message))
    );
    const problem = (message, severity, priorToCreate = false) => ({
      message, severity, submitted: submitted ?? (priorToCreate ? false : undefined)
    });
    if (has("submission_unknown") || messages.some(text => /^upstream submission could not be confirmed\b/i.test(text))) {
      return { message: "暂时无法确认原任务是否已受理，请保留任务 ID 联系站点管理员。", severity: "warning", submitted: true, unknown: true };
    }
    if (capacity) return problem("所选分组或模型暂时没有可用的视频生成资源，请稍后再试或联系站点管理员。", "warning", true);
    if (has("video_submission_rejected")) {
      return { ...problem("生成服务拒绝了创建请求，未开始生成。请保留本站任务 ID 供管理员查单。", "warning"), declined: true };
    }
    if (has("video_pricing_unavailable", "pricing_not_configured")) return problem("当前分组没有可用的模型价档，请联系站点管理员。", "warning", true);
    if (has("content_policy_violation", "safety_blocked", "content_policy_rejection")) return problem("内容审核未通过，请调整提示词或参考素材。", "warning");
    if (has("insufficient_balance", "insufficient_quota") || status === 402) return problem("本站余额或额度不足，请检查当前 Key 的账户额度。", "warning");
    if (status === 401) return problem("API Key 无效或已失效，请检查后再试。", "error");
    if (status === 403) return problem("当前 Key 没有此操作权限，请检查分组和模型授权。", "error");
    if (status === 404) return problem("未找到接口或任务，请检查站点地址、任务 ID 和使用的 Key。", "error");
    if (has("video_not_ready")) return problem("视频尚未可供下载，请稍后继续查询。", "warning");
    if (status === 409) return problem("请求与已有任务冲突，请核对任务 ID 或请求参数。", "warning");
    if (status === 429) return problem("站点暂时限制请求频率，请稍后再试。", "warning");
    if ([400, 413, 415, 422].includes(status)) return problem("请求参数未通过校验，请检查模型、素材和其他 API 参数。", "error");
    if (status >= 500) return problem("视频服务暂时未能返回有效结果。", "warning");
    if (!status) return problem("视频任务未能完成。", "error");
    return problem("请求未成功，请检查站点设置。", "error");
  }

  class ApiError extends Error {
    constructor(status, raw, retryAfter = 0) {
      const problem = publicProblem(raw, status);
      super(problem.message + "（HTTP " + status + "）");
      this.status = status;
      this.retryAfter = retryAfter;
      this.submitted = problem.submitted;
      this.severity = problem.severity;
    }
  }

  function delay(ms, signal) {
    return new Promise((resolve, reject) => {
      signal.throwIfAborted();
      const timer = setTimeout(() => { signal.removeEventListener("abort", stop); resolve(); }, ms);
      function stop() { clearTimeout(timer); reject(signal.reason); }
      signal.addEventListener("abort", stop, { once: true });
    });
  }

  function retryDelay(header) {
    if (!header) return 0;
    const seconds = Number(header);
    return Math.min(60000, Math.max(0, Number.isFinite(seconds) ? seconds * 1000 : (Date.parse(header) - Date.now()) || 0));
  }

  async function request(job, path, signal, body) {
    const binary = path.endsWith("/content");
    const headers = { Authorization: "Bearer " + job.key, "X-Video-Base": job.base, Accept: binary ? "video/mp4" : "application/json" };
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
      headers["Idempotency-Key"] = job.idem;
    }
    const response = await fetch("/api/videos" + path, {
      method: body !== undefined ? "POST" : "GET", headers, body, signal,
      cache: "no-store", credentials: "omit", redirect: "error", referrerPolicy: "no-referrer"
    });
    if (!response.ok) {
      let raw = null;
      try { raw = await response.json(); } catch { /* Fall back to HTTP status. */ }
      throw new ApiError(response.status, raw, retryDelay(response.headers.get("Retry-After")));
    }
    if (!binary) return response.json();
    const mime = (response.headers.get("Content-Type") || "").toLowerCase().split(";")[0].trim();
    if (mime && !mime.startsWith("video/") && mime !== "application/octet-stream") throw new Error("下载接口返回的内容不是视频。");
    const result = await response.blob();
    if (!result.size) throw new Error("下载接口返回了空文件。");
    return mime.startsWith("video/") ? result : result.slice(0, result.size, "video/mp4");
  }

  function validTaskID(id) {
    return typeof id === "string" && /^[A-Za-z0-9][A-Za-z0-9._~-]{0,254}$/.test(id);
  }

  function rememberTask(job) {
    try {
      sessionStorage.setItem(savedTaskKey, JSON.stringify({ id: job.id, base: job.base }));
    } catch { /* The page also works when tab storage is disabled. */ }
  }

  function restoreTask() {
    try {
      const saved = JSON.parse(sessionStorage.getItem(savedTaskKey));
      if (!validTaskID(saved?.id) || typeof saved.base !== "string") return false;
      const base = normalizedBase(saved.base);
      task = { id: saved.id, base, boundBase: true };
      byId("taskId").value = saved.id;
      byId("base").value = base;
      return true;
    } catch { return false; }
  }

  function shouldRetry(error) {
    return !(error instanceof ApiError) || [408, 425, 429].includes(error.status) || error.status >= 500;
  }

  function showRequestError(error) {
    if (error instanceof ApiError) errorText(error.message, error.severity);
    else errorText("未能读取有效响应，请检查网络或稍后重试。", "warning");
  }

  async function monitor(job, initialState = null) {
    const controller = new AbortController();
    operation = controller;
    const signal = controller.signal;
    const path = "/" + encodeURIComponent(job.id);
    let state = initialState;
    let errors = 0;
    try {
      render("polling", "正在查询任务 " + job.id + "。", null);
      while (true) {
        signal.throwIfAborted();
        try {
          if (!state) state = await request(job, path, AbortSignal.any([signal, AbortSignal.timeout(45000)]));
          signal.throwIfAborted();
          job.verified = true;
          rememberTask(job);
          const status = String(state.status || "").toLowerCase();
          if (status === "completed" || status === "succeeded") {
            render("fetching", "生成完成，正在下载视频以供预览。", 100);
            const blob = await request(job, path + "/content", signal);
            signal.throwIfAborted();
            previewURL = URL.createObjectURL(blob);
            byId("video").src = previewURL;
            byId("video").hidden = false;
            byId("emptyPreview").hidden = true;
            const link = byId("download");
            link.href = previewURL;
            link.download = job.id + ".mp4";
            link.hidden = false;
            render("completed", "生成完成，可播放或下载 MP4。", 100);
            return;
          }
          if (["submission_unknown", "failed", "cancelled", "canceled", "expired", "rejected"].includes(status)) {
            const problem = publicProblem(status === "submission_unknown" ? { code: status } : state.error, 0);
            errorText(problem.message, problem.severity);
            if (problem.declined) {
              render("declined", "本站已记录这次提交，生成服务未受理。", 0);
            } else {
              render(problem.unknown ? "unknown" : "failed", problem.unknown ? "请先查询原任务，或联系站点管理员核对提交记录。" : "请保留任务 ID，以便需要时联系站点管理员。", 0);
            }
            return;
          }
          if (!["queued", "pending", "in_queue", "in_progress", "processing", "running", "submitted"].includes(status)) {
            render("paused", "返回了未识别的任务状态，请保留任务 ID 并稍后查询。");
            errorText("本站返回了无法识别的任务状态。", "warning");
            return;
          }
          const value = state.progress;
          errors = 0;
          errorText();
          render("polling", ["queued", "pending", "in_queue", "submitted"].includes(status) ? "任务已排队，页面会自动查询。" : "视频正在生成，页面会自动查询。", typeof value === "number" && Number.isFinite(value) ? value : null);
          state = null;
          await delay(5000, signal);
        } catch (error) {
          if (signal.aborted) return;
          if (!shouldRetry(error) || ++errors > 3) throw error;
          const wait = Math.max(error.retryAfter || 0, 2000 * 2 ** (errors - 1));
          showRequestError(error);
          render("polling", "网络或服务暂时不可用，" + Math.ceil(wait / 1000) + " 秒后重试查询或下载。");
          await delay(wait, signal);
        }
      }
    } catch (error) {
      if (!signal.aborted) {
        showRequestError(error);
        render("paused", "已暂停查询。保留任务 ID，点击继续查询即可恢复。");
      }
    } finally {
      if (operation === controller) operation = null;
    }
  }

  async function submit(event) {
    event.preventDefault();
    if (operation) return;
    if (phase !== "retry" && !newTaskIntent && (task?.id || byId("taskId").value.trim())) {
      updateTaskActions();
      byId("resume").focus();
      return;
    }
    errorText();
    let job;
    try {
      if (phase === "retry") {
        job = attempt;
      } else {
        const identity = credentials();
        job = { ...identity, body: JSON.stringify(payload()), idem: crypto.randomUUID(), id: "" };
      }
    } catch (error) { errorText(error.message); return; }
    attempt = job;
    newTaskIntent = false;
    const controller = new AbortController();
    operation = controller;
    render("creating", "正在提交生成请求，请等待任务 ID。", null);
    try {
      const response = await request(job, "", AbortSignal.any([controller.signal, AbortSignal.timeout(75000)]), job.body);
      if (!validTaskID(response.id)) throw new Error("创建响应缺少可用任务 ID。");
      job.id = response.id;
      job.verified = true;
      task = job;
      byId("taskId").value = job.id;
      rememberTask(job);
      discardPreview();
      attempt = null;
      await monitor(job, response.status ? response : null);
    } catch (error) {
      showRequestError(error);
      const ambiguous = error instanceof ApiError && error.submitted !== undefined ? error.submitted : shouldRetry(error);
      if (ambiguous) {
        render("retry", "尚未确认是否建单。点击「重试原提交」会复用同一个幂等键和原请求；已有任务 ID 可直接查询。", 0);
      } else {
        attempt = null;
        render("rejected", "本次请求未提交。可以修改分组或模型，也可以稍后重新生成。", 0);
      }
    } finally {
      if (operation === controller) operation = null;
    }
  }

  async function resume() {
    if (operation) return;
    errorText();
    try {
      const id = byId("taskId").value.trim();
      if (!validTaskID(id)) throw new Error("请输入创建时返回的有效任务 ID。");
      const identity = credentials();
      if ((task?.verified || task?.boundBase) && task.id === id && identity.base !== task.base) throw new Error("此任务属于创建时填写的站点，请恢复原站点地址。");
      if (task?.verified && task.id === id && identity.key !== task.key) throw new Error("查询此任务需要创建时使用的同一把 Key。");
      task = { id, ...identity, boundBase: Boolean(task?.boundBase && task.id === id), verified: Boolean(task?.verified && task.id === id) };
      newTaskIntent = false;
      attempt = null;
      discardPreview();
      await monitor(task);
    } catch (error) { errorText(error.message); }
  }

  provider.addEventListener("change", setModels);
  model.addEventListener("change", setParameters);
  byId("addRef").addEventListener("click", addReference);
  byId("toggleKey").addEventListener("click", () => {
    const input = byId("key");
    const visible = input.type === "password";
    input.type = visible ? "text" : "password";
    byId("toggleKey").textContent = visible ? "隐藏" : "显示";
    byId("toggleKey").setAttribute("aria-pressed", String(visible));
    byId("toggleKey").setAttribute("aria-label", visible ? "隐藏 API Key" : "显示 API Key");
  });
  form.addEventListener("submit", submit);
  byId("resume").addEventListener("click", resume);
  byId("newDraft").addEventListener("click", () => {
    if (operation) return;
    newTaskIntent = true;
    errorText();
    render("draft", "填写新任务的参数，已有任务 ID 仍可查询。", 0);
    byId("prompt").focus();
  });
  byId("taskId").addEventListener("input", () => {
    newTaskIntent = false;
    updateTaskActions();
  });
  byId("taskId").addEventListener("keydown", event => {
    if (event.key === "Enter") {
      event.preventDefault();
      if (!byId("resume").disabled) resume();
    }
  });
  byId("pause").addEventListener("click", () => {
    if (phase !== "polling" && phase !== "fetching") return;
    operation?.abort();
    operation = null;
    render("paused", "已暂停本地查询，视频任务继续运行。");
  });
  window.addEventListener("pagehide", () => {
    operation?.abort();
    if (previewURL) URL.revokeObjectURL(previewURL);
  });
  setModels();
  if (restoreTask()) {
    render("restored", "已恢复本标签页的任务 ID。填写原 Key 后点击「查询已有视频」。", 0);
  } else {
    render("idle", "填写站点、Key 和提示词后，点击生成视频。", 0);
  }
})();
