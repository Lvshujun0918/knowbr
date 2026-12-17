# 知行桥智能体架构与扩展指南

本文说明当前智能体层的契约、注册表、运行链路与扩展方式。核心目标：新增工具、动作、引擎、模型接入、模型能力、记忆后端或任务场景时，只改对应的注册点或数据文件，不需要在接口层与决策层复制 switch。

## 1. 分层结构

```text
HTTP / SSE / 前端 / 评测脚本
          │  只认统一 Step / Event / Metadata
  api/agent.go + agent_exec.go + agent_trace.go
          │  agent.Service（AgentRuntime）
  services/agent_runtime.go
    ├── EngineChain：eino-react → single-shot → rule（可配置，rule 固定兜底）
    ├── ToolRegistry：只读事实工具（规则轨迹与 ReAct 共用）
    ├── ActionRegistry：动作元数据 + API Executor 注册表
    ├── CapabilityRegistry：模型能力 + 版本化 Prompt
    ├── MemoryRetriever：记忆检索接口（默认字符二元组，可替换）
    ├── TaskProfile：任务类型扩展配置
    └── UsageCollector / Trace：token、耗时、工具轨迹与回退原因
  services/llm_gateway.go + llm_usage.go
    └── 统一请求头、User-Agent、超时、重试与 usage 采集
```

关键文件：

| 文件 | 职责 |
|---|---|
| `server/internal/services/agent_contract.go` | 动作/工具契约与注册表、Engine 接口、Executor 接口、TokenUsage、DecisionResult |
| `server/internal/services/agent_tools.go` | 内置只读工具：evidence_check、metrics_compute、progress_check、history_lookup、memory_search、permitted_actions |
| `server/internal/services/agent_runtime.go` | 引擎链、超时与预算配置、回退记录、统一 Decide 入口 |
| `server/internal/services/agent.go` | 规则决策、允许动作集合、动作元数据、决策校验与共享 Step 构造 |
| `server/internal/services/agent_react.go` | eino ReAct 适配、工具事件、usage 回调 |
| `server/internal/services/capabilities.go` + `prompts/*.tmpl` | 能力注册、版本化提示模板、通用能力执行器 |
| `server/internal/services/memory.go` | MemoryRetriever 接口、默认 BigramRetriever |
| `server/internal/services/taskprofile.go` | TaskProfile 注册表、工具/动作白名单、任务提示约束 |
| `server/internal/services/agent_eval.go` | 多状态评测 fixture 与矩阵渲染 |
| `server/internal/api/agent.go` | 决策/步进/SSE 接口，只做协议适配 |
| `server/internal/api/agent_exec.go` | 动作 Executor 注册表与默认执行器 |
| `server/internal/api/agent_trace.go` | agent_runs 落库、运行查询、教师观测汇总 |

## 2. 不变量与边界

- 动作必须在 `PermittedActions` 允许集合内；证据不足先补材料、迁移题未作答不能结束等硬约束不开放。
- 决策理由必须通过数字有据校验：不得出现学生材料、诊断证据、程序指标与历史记录之外的数字。
- 模型输出先解析、再校验、再构造 Step；任何一步失败都回退到下一个引擎，最终由规则引擎兜底，不伪造模型已成功。
- 带副作用的动作只通过 Executor 执行，模型与只读工具不直接写库。
- 未配置大模型 API Key 时，全流程由规则引擎完成；界面与响应中的 `engine` / `source` 标注真实来源。
- 记忆按本机记录归并，无法确认属于同一名学生，界面与说明保留这一局限。
- 规则库与迁移题只覆盖已经实现的教学场景；新增场景必须同时补充任务类型、证据、典型误区、提示、迁移题族、演示案例与测试。

## 3. 注册表与扩展方式

### 3.1 新增只读工具

1. 在 `services` 中实现 `AgentTool`：
   ```go
   type myTool struct{}
   func (myTool) Spec() ToolSpec {
       return ToolSpec{Name: "my_tool", Purpose: "中文用途", Desc: "给模型看的说明", Permission: ActionPermissionRead}
   }
   func (myTool) Run(env ToolEnv, args json.RawMessage) (string, error) { return "事实摘要", nil }
   ```
2. 在 `init()` 中调用 `MustRegisterTool(myTool{})`（或返回错误的 `RegisterTool`）。
3. 如需要模型可调用，直接使用 `AllTools()` 的 ReAct 自动装载；如需限制到某任务类型，在对应 TaskProfile 的 `AllowedTools` 中配置。
4. 规则轨迹使用 `ruleToolOrder` 固定顺序；工具结果会按 `ZXQ_AGENT_TOOL_RESULT_MAX_RUNES` 截断并同步到 `tool_end` 事件。

工具参数用 `ToolParam` 描述（支持 string/integer/number/boolean），ReAct 会转换为 eino JSON Schema。工具不得写数据库或修改会话。

### 3.2 新增动作

1. 在 `services` 中注册 `ActionSpec`（代码、中文标签、标题、权限、是否有执行器、是否允许自动执行）。
2. 在 `PermittedActions` 中补充允许条件（硬约束仍然优先）。
3. 在 `api/agent_exec.go` 实现 `services.Executor`，并调用 `s.registerExecutor(actionCode, executor{...})`；新动作会自然进入 `POST /agent/step` 与 SSE `execute=1` 流。
4. 前端按钮与标签从服务端返回的 `actionLabel/title/canAct` 与 `/api/meta` 的 `agent.actions` 渲染，不需要写动作 switch。
5. 在 `agent_eval` 的 fixture 中补充覆盖该动作的状态。

### 3.3 新增决策引擎

1. 实现 `Engine`：
   ```go
   type myEngine struct{}
   func (myEngine) Name() string { return "my-engine" }
   func (myEngine) Decide(ctx context.Context, in AgentInput, base AgentStep, emit func(AgentEvent)) (AgentStep, error)
   ```
2. 在 `init()` 中用 `RegisterEngine("my-engine", "中文名", factory)` 注册。
3. 用 `ZXQ_AGENT_ENGINES=my-engine,eino-react,single-shot` 配置链；`rule` 会自动固定为链尾兜底，无需改接口层。
4. 通过 `ValidateDecision` 或共享的 `parseDecisionOutput/validateDecisionOutput` 复验动作、理由与数字。
5. 评测脚本按配置引擎链自动枚举新引擎，不需要改 `cmd/agent-eval`。

### 3.4 模型接入

当前内置适配面向 OpenAI 兼容 Chat Completions 接口：

- Chat 路径（`services/llm_gateway.go`）统一处理 `ZXQ_LLM_EXTRA_HEADERS`（含 `{{session}}` 替换）、`ZXQ_LLM_USER_AGENT`、超时与 429/5xx 退避重试，并解析响应中的 `usage`。
- ReAct 路径通过 `newToolCallingModel` 构造 eino ChatModel，复用同一套额外请求头、User-Agent、重试传输层，组成完整链路。
- 每个模型调用通过 context 携带的能力名、提示编号与版本写入 `UsageCollector`，运行结束后进入 `agent_runs`。

接入同协议服务只需修改 `ZXQ_LLM_BASE_URL` / `ZXQ_LLM_MODEL` 等配置；不同协议的适配器应在 `llm_gateway.go` 的 Chat 与 ToolCallingModel 两个入口实现，同时复用 `applyRequestHeaders`、`gatewayTransport`、`usageFromEino` 与 `withCallMeta`，避免另起一套配置。

### 3.5 新增模型能力

模型能力统一由 `CapabilitySpec[In, Out]` 描述：

```go
var myCapability = CapabilitySpec[myIn, myOut]{
    Name: "my.capability", PromptID: "my_capability", PromptVersion: "v1",
    BuildVars: func(in myIn) map[string]any { return map[string]any{"Facts": "..."} },
    Parse: func(raw string) (myOut, error) { ... },
    Validate: func(in myIn, out myOut) error { ... },
}
```

- 提示正文放在 `server/internal/services/prompts/<prompt_id>.<version>.tmpl`，第一行是系统提示，`---USER---` 之后是用户模板（`text/template`，缺变量会直接报错）。
- 在 `capabilities.go` 注册 `CapabilityInfo`；调用方使用 `ExecuteCapability`，自动完成可用性检查、提示渲染、标记提示版本、Chat 与校验。
- 失败由调用方回退到规则文本或规则决策，能力层不伪造成功。已有能力：诊断润色、摘要改写、学生问答、提示改写、单轮决策与 ReAct 决策。
- 新版本提示新增 `.v2.tmpl` 并更新对应 Spec 的 `PromptVersion`；历史 trace 保留当时的版本号。

### 3.6 替换记忆检索

实现 `MemoryRetriever` 并注入运行时：

```go
type memoryRetriever struct{}
func (memoryRetriever) Recall(ctx context.Context, query string, history []models.Session, k int) []AgentSimilarCase

runtime.SetRetriever(memoryRetriever{})
```

默认 `BigramRetriever` 使用字符二元组相似度（阈值 0.3，最多 3 条）。`memory_search` 工具支持 `query` 与 `k`（1—5）参数，决策记忆与工具共用注入的检索器；召回结果写入 trace 与工具事件。

### 3.7 新增任务场景

智能体核心不随任务类型增加而改动，扩展顺序：

1. `content/task_types.go`：新增任务常量、`TaskType`（关注知识点、必需/可选证据、越界概念、下一步学习）、`forbiddenByTask`。
2. `services/taskprofile.go`：注册 `TaskProfile`（识别信号、可选工具/动作白名单、`PromptNote`、评测样例）。
3. `content/archetypes.go`：新增典型误区规则（适用任务类型、触发词组、三级提示、下一步与教师介入条件）。
4. `services/claims.go` / `revision.go`：补充该任务的主张判定规则、证据要点与修正反馈；如任务有独立证据要求，在 `diagnosis.go` 的完整性检查与提示兜底中补充分支。
5. `content/transfer_<task>.go`：新增迁移题族（至少 2 个变体、3 个评分维度、可满分参考答案），并在 `init()` 注册。
6. `content/demo_cases.go`：新增预置演示案例；同步更新 `evaluation_test.go` 与 `flow_test.go` 的预期表、`agent_eval.go` 的 fixture 与 `scripts/ui-smoke.mjs` 的覆盖数字。
7. 运行 `make check`、`make eval` 与 `make agent-eval` 验证。

当前已扩展至 11 类具体任务（新增评估协议与交叉验证、过拟合与泛化、降维与特征提取、序列与文本建模），共 24 条典型误区规则、14 个演示案例。

## 4. 决策链与运行记录

- 运行时引擎链默认 `eino-react,single-shot,rule`；每环有独立超时，失败记录 `FallbackRecord{from,to,reason}` 并向 SSE 发出 `fallback` 事件。
- 每次决策（`GET /agent`、`POST /agent/step`、SSE 流、修正后自动推进）都会写入 `agent_runs` 表：traceId、engine、decidedBy、action、fallbackReason、durationMs、prompt/completion/total tokens、工具轨迹 JSON、决策快照 JSON、动作是否执行、promptId/promptVersion。
- `GET /api/sessions/:id/agent/runs?limit=20` 返回最近运行记录；默认保留最近 `ZXQ_AGENT_RUN_HISTORY_LIMIT`（500）条，删除会话或清空记录时一并清理。
- 教师视图 `/api/teacher/overview` 返回 `agentQuality`（总运行数、触发回退数与回退率、平均耗时、累计 token、按引擎分布、最近回退记录）以及每条会话的 `lastRun`。
- 前端智能体工作台按通用时间线渲染 `thinking/tool/fallback/action` 事件，并在侧栏列出历史决策记录，可回放当时的决策快照与工具轨迹。

## 5. SSE 事件协议 v2

`GET /api/sessions/:id/agent/stream` 保留旧事件并新增 v2 事件：

| 事件 | 负载 |
|---|---|
| `run_start` | `{version:2, engine, engineLabel, decidedBy}` |
| `started` | 与 `run_start` 相同的兼容事件 |
| `thinking` | `{message}` |
| `tool_start` | `{name, purpose, permission, message, args}` |
| `tool_end` | `{name, purpose, permission, result, durationMs}` |
| `fallback` | `{from, to, reason}`（同时保留 name/result/message 兼容字段） |
| `decision` | 完整 `AgentStep`（含 traceId、engineLabel） |
| `action_executed` | `{executed, note, action, actionLabel, hint?, hints?, hintState?, session?}`；默认预览流会标明 `skipped:true` |
| `usage` | `{promptTokens, completionTokens, totalTokens, traceId, promptId?, promptVersion?}` |
| `run_end` | `{engine, engineLabel, durationMs, traceId, fallbacks, actionExecuted, usage}` |
| `done` | 兼容旧客户端的结束事件 |

默认流只预览决策；`?execute=1` 时在决策后通过 Executor 注册表执行动作并推送 `action_executed`。

## 6. 配置项

| 环境变量 | 默认值 | 说明 |
|---|---|---|
| `ZXQ_AGENT_ENGINES` | `eino-react,single-shot,rule` | 决策引擎链；`rule` 固定为最终兜底 |
| `ZXQ_AGENT_REACT_TIMEOUT_SECONDS` | `30` | ReAct 单次决策超时 |
| `ZXQ_AGENT_SINGLE_SHOT_TIMEOUT_SECONDS` | `15` | 单轮决策超时 |
| `ZXQ_AGENT_MAX_STEPS` | `5` | ReAct 最大步数 |
| `ZXQ_AGENT_TOOL_RESULT_MAX_RUNES` | `800` | 工具结果摘要截断上限 |
| `ZXQ_AGENT_HISTORY_LIMIT` | `100` | 智能体读取本机历史条数上限 |
| `ZXQ_AGENT_RUN_HISTORY_LIMIT` | `500` | agent_runs 保留条数上限 |

模型配置沿用 `ZXQ_LLM_*`（见 `.env.example`）。`GET /api/meta` 的 `agent` 字段暴露当前动作、引擎、工具、能力（含提示版本）、运行配置与事件协议版本。

## 7. 评测与测试

- `make eval`：重新生成 `docs/EVALUATION.md`，覆盖全部 14 个预置案例的真实 HTTP 流程、提示跨任务隔离与迁移题族检查。
- `make agent-eval`：按 `ZXQ_AGENT_ENGINES` 枚举引擎，对 18 个状态 fixture（覆盖 11 类任务、缺证据、已给提示、修正有/无进展、连续无进展、迁移待答/完成等）输出动作、允许集合内、数字有据、耗时、token、失败/回退率与按引擎汇总，生成 `docs/AGENT_EVAL.md`；未配置大模型时只跑规则引擎并明确标注 `ruleOnly`。
- 离线契约测试：`agent_contract_test.go`（注册表、引擎链回退、usage 汇总）、`llm_gateway_test.go`（共享请求头与 usage）、`capabilities_test.go`（提示模板与校验）、`memory_test.go`（可替换检索器）、`taskprofile_test.go`、`agent_eval_test.go`（mock LLM 评测矩阵）、`agent_trace_test.go`（运行落库、SSE v2、元信息）。
- `make check` 保持为提交前质量门；改动规则库、任务场景或智能体扩展点时，先补契约测试与评测 fixture。
