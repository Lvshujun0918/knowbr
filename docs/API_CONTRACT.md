# 知行桥 接口契约（对话式流程 v2）

后端：Go + Gin + GORM(SQLite)，默认 `http://127.0.0.1:8080`。
前端开发服务器通过 Vite 代理 `/api` 到 `http://127.0.0.1:8080`。
普通接口返回 JSON，成功为 `{"ok":true,...}`；失败统一为：

```json
{ "ok": false, "error": { "code": "MATERIAL_NOT_FOUND", "field": "id", "message": "中文可读提示", "detail": "" } }
```

数组字段在为空时返回 `[]`，可选对象未产生时整个字段省略。

### 大模型接口的 SSE 流式响应

会触发大模型的接口都支持 Server-Sent Events：请求头带 `Accept: text/event-stream` 时返回 `Content-Type: text/event-stream; charset=utf-8`，服务端每 5 秒发送心跳进度，避免长耗时请求被 EdgeOne 等网关按 30 秒回源超时截断。未带该 Accept 头的客户端仍保持原 JSON 响应。

适用接口：`POST /api/demo/materials`、`POST /api/materials`、`POST /api/sessions/:id/chat`、`POST /api/sessions/:id/chat/action`、`GET /api/sessions/:id/export`。

SSE 事件：

```
event: progress
data: {"stage":"started","message":"正在分析你的回复并生成诊断…","elapsedMs":0}

event: progress
data: {"stage":"heartbeat","elapsedMs":5000}

event: delta
data: {"capability":"ask.answer","text":"早晨","elapsedMs":5210}

event: result
data: {"ok":true,...}
```

- `progress`：阶段提示或心跳。`stage` 为 `started`、`heartbeat` 或具体阶段（`evidence`、`diagnosis`、`answer`、`hint`、`revision`、`transfer`、`summary`、`agent` 等），`message` 可直接展示，`elapsedMs` 为已用时间。
- `delta`：模型输出的增量预览（按 token/片段推送），前端收到 `result` 后替换为完整校验后的消息/卡片。两种形态：
  - 纯文本能力：`{ "capability": "ask.answer|summary.enhance", "text": "…" }`，前端追加到临时回复气泡。
  - 结构化 JSON 能力：`{ "capability": "diagnosis.analyze|hint.generate|revision.assess|transfer.generate|transfer.score", "field": "claims[0].judgment", "text": "…" }`，服务端按白名单路径从流式 JSON 中提取字符串字段增量，前端据此实时渲染临时卡片。诊断（mainIssue/reasoning/nextStep/claims）、提示（content/why/targetKnowledge）、修正（feedback/points/addedPoints/stillMissing）、迁移出题（topic/context/question/requiredData/rubric.title/answerRequirement）与迁移评分（summary/dimensions.reason/missingPoints）各有白名单；`referenceAnswer`、`expectedPoints` 等答案字段不进入白名单，作答前不会流出。字段增量是未校验预览，最终仍以完整 JSON 通过数字有据、禁止泄题等校验后的卡片为准。
- `result`：成功结果，`data` 与对应接口原 JSON 响应一致；`GET /export` 流式响应为 `{ "ok":true, "contentType":"…", "contentDisposition":"…", "content":"文件正文" }`。
- `error`：失败，`data` 为原错误信封并附带 `status`（原 HTTP 状态码）。SSE 已开始后 HTTP 状态码固定为 200，客户端按 `event: error` 处理。

示例：`curl -N -H 'Accept: text/event-stream' -H 'Content-Type: application/json' -X POST "$BASE/api/sessions/<ID>/chat" -d '{"message":"…"}'`。接口只保留对话式学习流程：旧版 `POST /api/sessions`、`/api/demo-cases`、`/api/metrics/compute`、`/hints`、`/revisions`、`/ask`、`/transfer/*` 与大部分 `/agent/*` 已移除；保留 `GET /api/sessions/:id/agent/runs` 用于回放决策运行。

## 1. 元信息

### GET /api/health
`{ ok, service, version, time, uptime, llmEnabled, llmModel, records, runningMode }`

### GET /api/meta
返回产品信息、当前运行模式、五步说明、诊断类别、规则库与覆盖范围：

```json
{
  "ok": true,
  "productName": "知行桥 · 人工智能基础课程教学衔接智能体",
  "tagline": "先看学生提交的实验材料找问题，逐级给提示，再用一道新情境题看是否真的弄懂。",
  "course": "《人工智能基础（A）》",
  "focus": "本期只做《人工智能基础（A）》的机器学习实验：…",
  "mode": { "code": "rule|llm", "label": "规则模板模式", "notice": "……", "llmConfigured": false, "llmModel": "" },
  "steps": [ {"key":"submit","title":"提交材料"}, {"key":"diagnosis","title":"学习诊断"}, {"key":"tutoring","title":"分层辅导"}, {"key":"transfer","title":"迁移测试"}, {"key":"report","title":"学习反馈"} ],
  "categories": [ {"code":"environment|concept|design|metric_selection|interpretation|boundary|insufficient","label":"中文名"} ],
  "archetypes": [ {"code":"E0..E24","name":"…","knowledgePoint":"…","categories":[{"code","label"}],"keywords":["…"],"teacherCondition":"…","direct":false} ],
  "coverage": { "taskTypes": [ {"code","label","families"} ], "taskTypeCount": 11, "ruleCount": 24, "caseCount": 1, "note": "…" },
  "honesty": ["…诚实声明…"],
  "storage": { "location": "服务端 SQLite（默认 data/knowbr.db）", "note": "…" },
  "agent": { "eventVersion": 2, "actions": [], "engines": [], "tools": [], "capabilities": [], "config": {} }
}
```

`agent` 字段暴露内部服务元数据（动作、引擎、工具与配置）。对话流程的每次交互都会经过智能体决策并写入 `agent_runs`，统一动作入口为第 4 节的 `POST /api/sessions/:id/chat/action`，决策运行可用 `GET /api/sessions/:id/agent/runs` 回放。

## 2. 演示模式

### POST /api/demo/materials
请求体可为空或 `{}`。使用服务端内置演示 PDF（随 `go:embed` 打包的课程实验报告样例）与预解析 Markdown 创建演示材料，不经过 MinerU。默认使用校园报修工单三分类报告，`?case=rnn` 选择 RNN 序列建模报告。接口立即返回 `status = "parsing"` 的材料，后台异步抽取证据卡；前端轮询 `GET /api/materials/:id` 直到 `parsed`（支持 SSE，见上文）。

返回：`{ ok: true, material: Material }`，其中 `material.isDemo = true`、`material.status = "parsing"`；完成后 `parseSource = "builtin-demo"`。

### GET /api/demo/report.pdf
返回 `Content-Type: application/pdf` 的演示 PDF 原文，默认返回三分类报告，`?case=rnn` 返回 RNN 报告，用于页面内「查看内置 PDF」。

## 3. 材料上传与解析

### POST /api/materials
`multipart/form-data`：`file`（必填），`title`（可选）。支持 Markdown、LaTeX（`.tex` 服务端转 Markdown）、TXT、PY、IPYNB、DOCX 本地解析；PDF、图片、Word 通过外部 MinerU 服务解析（未配置或失败时返回解析失败原因）。本地文本类文件的证据卡抽取与 PDF 的 MinerU 解析都在后台异步执行，接口立即返回 `status = "parsing"`，前端轮询 `GET /api/materials/:id` 直到 `parsed` 或 `failed`。上传前请自行去除姓名、学号等个人信息。

返回：`{ ok: true, material: Material }`（支持 SSE，见上文）。

### GET /api/materials/:id
返回：`{ ok: true, material: Material }`。前端在上传页轮询该接口直到 `status` 变为 `parsed` 或 `failed`。

**Material**
```json
{
  "id": "uuid", "createdAt": "RFC3339", "updatedAt": "RFC3339",
  "title": "报告标题", "sourceName": "report.md", "fileType": "md|tex|pdf|…",
  "size": 1234, "status": "parsing|parsed|failed", "error": "解析失败原因（仅失败时）",
  "parseSource": "mineru|local|builtin-demo", "isDemo": false,
  "markdown": "解析出的 Markdown 正文",
  "evidence": EvidenceCard
}
```

**EvidenceCard**
- `title`、`profile`（任务类型 code）、`profileLabel`、`profileSource`、`reportChars`
- `goal`、`coreClaim`、`method`、`data`
- `keyResults`: `[{ label, value, source? }]`
- `limitations`、`openQuestions`、`outline`、`evidenceTypes`: `[{ code, label }]`、`missing`
- `numericFacts`、`classLabels?`、`matrixValues?`、`metrics?`（仅报告包含分类矩阵时按需出现）
- 配置大模型时额外返回：`claims`（核心声明与原文摘录）、`artifacts`、`fieldAnchors`（字段→章节/原文摘录）、`extractionSource`（`llm|rule`）、`extractionModel`、`extractionPrompt`、`extractionNote`、`warnings`；`keyResults` 中每项带 `quote?` / `section?` 锚点

### POST /api/materials/:id/sessions
创建会话并进入对话工作台。演示材料创建的会话 `session.isDemo = true`，初始 `mode = "demo"` 并带 `dataNotice`；普通材料走规则/模型模式。

返回：`{ ok: true, session: Session }`。

## 4. 会话与对话

### GET /api/sessions
返回本机学习记录列表：

```json
{ "ok": true, "records": [RecordDTO], "storage": { "location": "…", "total": 1, "demoRecords": 1, "realRecords": 0 } }
```

### DELETE /api/sessions/:id
删除单条记录：`{ ok: true, deleted: 1 }`。

### DELETE /api/sessions
清空全部记录：`{ ok: true, deleted: N }`。

### GET /api/sessions/:id/chat
返回对话工作台数据：`{ ok: true, session: Session, messages: ChatMessage[] }`。

### POST /api/sessions/:id/chat
请求：`{ "message": "学生解释或提问" }`。第一条学生消息会记录为 `experiment.studentInitialExplanation` 并触发诊断卡片；之后的消息作为本次实验范围内的提问处理。服务端在处理完本轮消息后运行智能体决策并记录一条运行（`actionExecuted=false` 的建议下一步），返回同 `GET /chat` 的结构并追加消息与 `agent` 字段。

### POST /api/sessions/:id/chat/action
请求：`{ "action": "hint|revision|transfer|transfer_answer|complete", ... }`

| action | 额外字段 | 行为 |
|---|---|---|
| `hint` | 无 | 给出下一级提示（最多 3 级，逐级追问） |
| `revision` | `content`、可选 `process` | 记录修正解释并返回修正反馈；`process` 可带输入时长/粘贴情况 |
| `transfer` | 无 | 按当前任务类型与问题生成迁移题（已生成则复用） |
| `transfer_answer` | `answer`、可选 `rationale`、可选 `process` | 提交迁移题答案与一句话作答理由；作答前不返回参考答案，提交后评分并返回参考答案 |
| `complete` | 无 | 生成学习摘要与 Markdown 文本 |

返回：`{ ok: true, session: Session, messages: ChatMessage[], agent: { step: AgentStep, executed: boolean, note: string, fallbacks: AgentFallback[], usage: TokenUsage } }`。

对话动作全部由智能体动作层处理并落库：`hint`、`transfer`、`complete` 是学生显式请求的动作（`agent.step.action` 分别为 `give_hint`、`advance_transfer`、`complete`，`executed=true`）；`revision` 在分析修正后由智能体继续判断下一步并自动执行可执行动作（如给出下一级提示）；`transfer_answer` 在评分后记录智能体建议。未配置大模型或当前状态只有一种合规动作时使用规则引擎且不产生回退；配置大模型且存在多个合法动作时按 `eino-react → single-shot → rule` 引擎链决策并记录引擎、耗时、token 与回退。

配置大模型时的能力调用：
- `POST /api/sessions` 相关上传/解析阶段由 `evidence.extract` 按章节分块抽取证据卡（每字段带章节/原文锚点与数字校验，失败回退规则抽取）。
- 首条对话由 `diagnosis.analyze` 基于证据卡锚点重新核对学生主张，回写 `claims`、类别、主要问题与下一步。
- `hint` 由 `hint.generate` 在三级策略约束下选择目标知识点并生成提示；`revision` 由 `revision.assess` 判断 progress 与缺口（连续无进展计数与教师介入阈值仍由程序维护）。
- `transfer` 由 `transfer.generate` 生成新情境题、评分维度与参考答案（相似度去重，失败回退规则题库）；`transfer_answer` 由 `transfer.score` 逐维评分（失败回退维度要点词规则评分）；作答前 `referenceAnswer`/`expectedPoints` 不返回前端。
- 所有模型能力调用（含失败）以 `kind=capability`、`engine=llm`、`action` 为能力动作（`extract_evidence`/`analyze_diagnosis`/`generate_hint`/`assess_revision`/`generate_transfer`/`score_transfer`/`answer_question`/`enhance_summary` 等）写入 `agent_runs`，带 promptId/version、耗时与 token。错误按统一错误信封返回（如未作答先请求参考答案会被拒绝）。
- 迁移测试进行中，报告问答会收到禁止直接给当前迁移题答案的提示；若模型回答与隐藏参考答案高度相似，程序将拦截并改为自主作答引导，同时以 `kind=guardrail`、`action=guard_transfer_leak` 写入 `agent_runs`。

### GET /api/sessions/:id/agent/runs?limit=20
返回该会话最近的智能体运行记录：`{ ok: true, runs: AgentRun[] }`，`limit` 上限 100。每条 `AgentRun` 包含 `kind`（`decision|capability|guardrail`）、`traceId`、`engine`、`engineLabel`、`decidedBy`、`action`、`actionLabel`、`durationMs`、`promptTokens`、`completionTokens`、`totalTokens`、`fallbacks`、`fallbackReason`、`toolCalls`、`decision`、`actionExecuted`、`actionNote`、`promptId`、`promptVersion`。查询某会话时返回决策运行与该会话内的模型能力运行（材料上传阶段的证据抽取以材料 ID 记录）。教师视图的 `agentQuality` 与记录行的 `lastRun` 来自同一份记录。

### GET /api/sessions/:id/export?format=md|txt&download=1
导出当前学习摘要；`format` 默认 `md`，`download=1` 时带附件下载头。前端通过 SSE 等待摘要生成后再用 Blob 触发下载；不带 `Accept: text/event-stream` 时仍直接返回文件正文。

**ChatMessage**：`{ id, createdAt, role: "user|assistant", kind: "text|diagnosis|hint|revision|transfer_question|transfer_result|summary", content, payload? }`。诊断、提示、修正、迁移与摘要的结构化结果放在 `payload` 中，同时也会汇总在 `session` 对应字段里。

**Session 主要字段**
```json
{
  "id": "uuid", "createdAt": "…", "updatedAt": "…",
  "status": "diagnosed|transfer|completed", "mode": "demo|rule|llm", "modeLabel": "…", "modeNotice": "…",
  "llmUsed": false, "llmFallbackReason": "", "isDemo": false,
  "materialId": "uuid", "material": { "…": "Material（含 markdown 与 evidence）" },
  "dataNotice": "演示报告说明（演示会话）",
  "experiment": { "experimentTitle","experimentGoal","datasetDescription","modelName","codeSnippet","executionLog","classLabels","metricsText","studentInitialExplanation","question" },
  "diagnosis": Diagnosis, "hints": [Hint], "hintState": HintState, "revisions": [Revision],
  "transfer": TransferState | null, "summary": Summary | null,
  "mainIssue": "…", "teacherSummary": "…", "teacherReview": { "verdict","verdictLabel","note","oralChecked","oralNote","updatedAt" }
}
```

**RecordDTO**（列表行）：`{ id, title, createdAt, updatedAt, status, statusLabel, mode, modeLabel, llmUsed, isDemo, materialId?, mainIssue, categories, categoryLabels, primaryArchetype, hintLevelsUsed, revisionImproved, revisionCount, transferScore, transferMaxScore, teacherIntervention, teacherReview?, lastEngine?, lastLatencyMs? }`。早期版本的旧记录可能没有 `materialId`，前端在记录页显示为「历史记录」且不提供详情链接。

## 5. 教师视图

### GET /api/teacher/overview
返回本机统计、记录列表与复核选项：

```json
{
  "ok": true,
  "records": [ { "record": RecordDTO, "mainIssue": "…", "hintLevels": [1], "summary": "…", "intervention": false, "lastRun": null, "processTraces": [ { "kind": "revision", "contentRunes": 120, "elapsedMs": 4000, "inputEvents": 2, "pasteCount": 1, "pastedChars": 80, "signals": ["…"], "createdAt": "…" } ], "verificationQuestions": ["…"], "transferRationale": "…", "guardrails": [ { "kind": "guardrail|fallback", "actionLabel": "…", "reason": "…", "createdAt": "…" } ] } ],
  "commonIssues": [ { "code": "…", "label": "…", "count": 1, "recordIds": ["…"] } ],
  "byTaskType": [ { "code": "…", "label": "…", "records": 1, "demo": 1, "hintUsed": 0, "avgTopHintLevel": 1, "transferScored": 0, "avgTransferRate": 0, "intervention": 0, "reviewed": 0 } ],
  "transferChecks": [ { "recordId": "…", "title": "…", "taskType": "…", "taskTypeLabel": "…", "familyLabel": "…", "source": "…", "sourceLabel": "…", "selectionReason": "…", "dedupNote": "…", "similarityMax": 0, "threshold": 0.45, "duplicate": false, "answered": false } ],
  "counts": { "total": 1, "real": 0, "demo": 1 },
  "reviewConsistency": { "reviewed": 0, "agree": 0, "partly": 0, "disagree": 0, "oralChecked": 0, "diagnosisAcceptedRate": 0 },
  "reviewOptions": [ { "code": "agree", "label": "诊断成立" }, { "code": "partly", "label": "部分成立" }, { "code": "disagree", "label": "诊断不成立" } ],
  "agentQuality": { "totalRuns": 1, "fallbackRuns": 0, "fallbackRate": 0, "avgDurationMs": 0, "promptTokens": 0, "completionTokens": 0, "totalTokens": 0, "byEngine": { "rule": 1 }, "recentFallbacks": [] }
}
```

`byTaskType` 只对已有记录计数；没有用过提示或没有作答迁移题的记录，对应平均字段保持 0 并在界面显示「—」。`agentQuality` 统计本机 `agent_runs` 中已保存的决策运行与模型能力运行（`kind=capability`）；`byEngine` 按引擎分组（模型能力运行归入 `llm`），`recentFallbacks` 最多列出最近 5 条触发回退的运行。

### POST /api/teacher/records/:id/review
请求：`{ "verdict": "agree|partly|disagree", "note": "500 字以内备注", "oralChecked": false, "oralNote": "口头复核记录（500 字以内）" }`。
返回：`{ ok: true, recordId, review: { verdict, verdictLabel, note, oralChecked, oralNote, updatedAt } }`。只保存人工复核，不修改机器诊断或学习状态。非法 verdict 返回 400 `VERDICT_INVALID`，备注或口头复核记录超过 500 字返回 400 `NOTE_TOO_LONG` / `ORAL_NOTE_TOO_LONG`，记录不存在返回 404。

### GET /api/teacher/eval-export
导出本机记录的离线评测 CSV（含教师复核、口头复核、迁移题理由、过程留痕计数与校验回退次数），供外部标注与一致性统计使用。

### DELETE /api/teacher/records/:id/review
清除人工复核：`{ ok: true, recordId }`。

## 6. 前端路由

| 路径 | 页面 |
|---|---|
| `/` | 首页（Nuxt 风格产品页、演示模式入口、主题切换） |
| `/app` | 上传材料页；`/app?demo=1` 自动载入内置三分类演示报告，`/app?demo=rnn` 载入 RNN 报告 |
| `/chat/:id` | 对话学习工作台（项目/证据卡/报告 + 对话与动作卡片） |
| `/records` | 学习记录列表与删除（旧流程历史记录只保留列表/删除） |
| `/teacher` | 教师视图（统计、共性问题、迁移题核对、人工复核） |
| `/help` | 使用说明与常见问题 |
| 其他路径 | 重定向到 `/`（旧 `/submit`、`/session/:id` 已移除） |
