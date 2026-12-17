# 知行桥 · 人工智能基础课程教学衔接智能体

面向本科低年级《人工智能基础（A）》实验教学的 Web 应用。学生提交实验材料后，系统按材料里的证据做诊断，用三级提示引导他自己推理，再出一道新情境题看是否真的理解，最后生成教师能用的学习反馈。

技术栈：Go（Gin + GORM + SQLite）后端；Vue 3 + Vite + TypeScript 前端，样式用 Tailwind CSS 4 加自建设计令牌，交互控件用 Reka UI 的无样式原语。

已经覆盖《人工智能基础（A）》机器学习实验的十一类任务：分类指标、模型结构、训练稳定性、环境排障、回归、聚类、数据预处理、评估协议与交叉验证、过拟合与泛化、降维与特征提取、序列与文本建模。其余课程模块还没做。首页和 `GET /api/meta` 读同一份规则库，页面上的 11 个任务类型、24 条典型误区规则、14 个演示案例跟着代码变。

演示案例里的数据都是人工构造的教学数据，不是真实训练结果，也不代表任何学生的学习成效。

## 界面预览

截图来自实际运行的界面，规则模板模式，加载的是预置模拟案例。

| 首页：产品定位与已覆盖教学场景 | 提交实验材料：10 个字段 + 混淆矩阵实时校验 |
|---|---|
| ![首页](docs/screenshots/01-home.png) | ![提交实验材料](docs/screenshots/02-submit.png) |
| **诊断结果**：问题类型、引用的证据、逐条主张与掌握情况 | **分层辅导**：三级提示 + 智能体决策、工具轨迹与跨会话记忆 |
| ![诊断结果](docs/screenshots/03-diagnosis.png) | ![分层辅导](docs/screenshots/04-tutoring.png) |
| **迁移测试**：作答前即可见评分维度，作答后才给参考答案 | **学习反馈**：结构化摘要与一键导出 Markdown / TXT |
| ![迁移测试](docs/screenshots/05-transfer.png) | ![学习反馈](docs/screenshots/06-report.png) |
| **教师视图**：共性问题、按任务类型统计与人工复核 | **窄屏适配**：手机宽度下的首页与全流程 |
| ![教师视图](docs/screenshots/07-teacher.png) | ![手机端首页](docs/screenshots/08-mobile.png) |

## 项目特色

下面九条都能在代码或测试里找到对应位置，不靠形容词。

1. 先定任务类型，再谈诊断。每次提交先判定属于分类指标、模型结构、训练稳定性、环境排障、回归、聚类还是数据预处理，诊断、三级提示、迁移题和修正反馈都限制在这一类的知识范围内。任务类型在 `server/internal/services/tasktype.go` 与 `server/internal/content/task_types.go`；`server/internal/api/evaluation_test.go` 逐案例断言三级提示与迁移题不得越界到别的任务类型。
2. 诊断拆到主张一级。学生的解释被拆成一条条主张，每条给出判断、原因、证据边界和下一步追问；知识点分六种状态，其中「未涉及」不算没掌握。实现见 `server/internal/services/claims.go`，`server/internal/api/flow_test.go` 里有一条用例要求在判定为错误时写出原因。
3. 迁移题可以重建，也会去重。题目由题目族、变体与参数组合生成，编号能反推出题路径，题库不写进学生记录；生成后与示例情境和本机历史题目做字符二元组相似度比较。代码在 `server/internal/content/transfer_*.go` 与 `server/internal/services/transfer.go`。
4. 评分不自相矛盾。有一条不变量测试：每道迁移题的参考答案在它自己的评分维度下必须满分，题族、变体、参数组合逐个核对，避免「写出标准答案却被扣分」。见 `server/internal/services/transfer_reference_test.go`。
5. 智能体的动作集合由规则引擎划定。每一步先跑工具注册表里的只读工具（证据完备性、指标计算、提示与修正进度、本机历史查询、相似历史检索），规则引擎据此算出允许的动作集合；配置了大模型时，用 eino 的 ReAct 代理让模型**自己调用只读工具核对事实**，再在集合内选一个动作并写理由，硬约束（证据不足先补材料、迁移题未作答不能结算）不开放选择。动作、工具与执行器都走注册表，新增能力不再改接口层的 switch。见 `server/internal/services/agent_contract.go`、`agent_tools.go`、`agent_runtime.go` 与 `server/internal/api/agent_api_test.go`。
6. 大模型能力有统一契约与版本化提示。诊断润色、摘要改写、提示改写、学生问答、单轮决策与 ReAct 决策都通过 `CapabilitySpec` 声明提示编号/版本、解析与校验器，提示正文放在 `server/internal/services/prompts/*.tmpl`；数字必须能在学生材料或程序结果里找到，提示不得越界到别的任务概念，一级提示必须以问句收尾。任一项不通过就回退模板文本或规则决策，界面标注来源与链路。模型网关统一处理额外请求头、User-Agent、超时、重试与 usage 采集，ReAct 与普通 Chat 不再分叉。见 `server/internal/services/capabilities.go`、`llm_gateway.go`、`agent_react.go` 与 `docs/AGENT_ARCH.md`。
7. 教师复核留痕。教师可以给每条记录标「诊断成立／部分成立／诊断不成立」并写备注，机器诊断原样保留；复核结论进入会话详情、教师视图和按任务类型的统计。见 `server/internal/api/teacher.go` 与 `server/internal/api/teacher_api_test.go`。
8. 质量门一条命令。`make check` 跑后端 vet/test/build 加前端单元测试、类型检查、打包，CI 跑同一套；`make eval` 由测试生成十四案例评测矩阵 `docs/EVALUATION.md`，`make agent-eval` 生成十八状态决策评测矩阵 `docs/AGENT_EVAL.md`。见 `Makefile`、`.github/workflows/ci.yml`、`server/internal/api/evaluation_test.go` 与 `server/cmd/agent-eval`。
9. 智能体至今可扩展：每次决策的运行记录（引擎、动作、耗时、token、工具轨迹、回退原因、决策快照）持久化到 `agent_runs`，支持 `GET /api/sessions/:id/agent/runs` 与前端回放；SSE 协议 v2 推送 `tool_start/tool_end/fallback/action_executed/usage/run_end`；教师视图汇总运行数、回退率、平均耗时、累计 token；记忆检索抽象为 `MemoryRetriever`，任务类型扩展走 `TaskProfile` 注册表。完整结构与扩展步骤见 `docs/AGENT_ARCH.md`。

## 上传报告与对话式学习（新流程）

学生端使用两页式流程（旧版填表入口已移除；`/session/:id` 仅保留给既有历史记录查看）：

1. **上传解析页 `/app`**：上传报告文件（只接收文件上传，不提供粘贴正文入口）。PDF、图片、Office 文件通过外部 MinerU HTTP API 解析（不随主容器打包，Agent API 免 token 限制单文件 10MB/20 页，配置 `ZXQ_MINERU_TOKEN` 后可用 Standard API 至 200MB/200 页）；Markdown、LaTeX（.tex）、TXT、PY、IPYNB、DOCX 在本地解析（.tex 转成 Markdown 并保留公式）；解析结果先显示为通用证据卡（目标、核心声明、方法、数据、关键结果、局限、证据类型）和默认折叠的报告正文预览，确认后进入对话。
2. **对话工作台 `/chat/:id`**：左侧是项目信息、证据卡和当前报告原文，右侧是对话。首条学生回复记为学生自己的实验解释并触发诊断，随后先回答针对报告的提问（配置大模型时走带数字校验的 `AnswerQuestion`；规则模式只摘录报告原文），再给出诊断卡与反问。提示、修正解释、迁移题、评分与学习摘要都作为卡片消息出现在对话中，服务端复用原有诊断/提示/迁移/评分引擎与接口约束（例如作答前不返回参考答案）。
3. **未知项目回退**：报告没有命中既有任务画像时按「通用项目」处理，不强行归入分类指标等任务，也不套用分类指标完整性检查；通用诊断只核对学生的表述是否引用了报告结果、数值是否有出处、是否说明了理由，并如实标注能力边界。证据卡是「通用层 + 按需专项层」，分类混淆矩阵等专项内容只在报告中出现时填入，并在前端调用 `/api/metrics/compute` 同源规则重算。
4. **教师视图保留**：教师视图、学习记录、人工复核、按任务类型统计与可观测性继续读取同一份会话数据；从材料创建的记录在记录页会回到对话页，旧流程记录仍进五步会话页。

新增接口：`POST /api/materials`（multipart 文件字段 `file`）、`GET /api/materials/:id`、`POST /api/materials/:id/sessions`、`GET/POST /api/sessions/:id/chat`、`POST /api/sessions/:id/chat/action`。相关环境变量见 `.env.example`：`ZXQ_MINERU_TOKEN`、`ZXQ_MINERU_BASE_URL`、`ZXQ_MINERU_DISABLED`、`ZXQ_MINERU_TIMEOUT_SECONDS`、`ZXQ_MATERIAL_MAX_MB`、`ZXQ_MATERIALS_DIR`。

局限：MinerU 解析依赖网络与第三方服务，未配置/不可用时 PDF、图片无法解析，可改传 Markdown、TXT、DOCX 文本类文件；解析出的证据卡是规则抽取的草稿，数字与矩阵仍需学生在确认页/对话中核对；通用项目诊断只做证据引用与主张核对，不声称掌握度判定；界面冒烟测试覆盖上传解析、对话诊断、提示、修正、迁移、反馈与记录删除，共 41 项。

## 依赖选型

前端只引入两类库，都能替换，不绑定某家的视觉风格：

- **Tailwind CSS 4**：提供工具类，并把设计令牌映射成 `bg-surface`、`text-ink-2` 这类名字。颜色、字号、圆角仍然是 `web/src/styles/tokens.css` 里的变量，改一处全站跟着变。
- **Reka UI**：无样式、带可访问性的交互原语。目前用在三处需要键盘与读屏支持的地方：复核结论下拉（Select）、删除与清空的确认框（Dialog）、参考答案与生成说明的折叠（Collapsible）。

后端智能体编排用 **eino**（CloudWeGo 的 Go LLM 框架）跑 ReAct：只读工具 + 有界循环，不引 Python 侧框架。没选 langchaingo 与 Google ADK：前者的工具/代理抽象仍在演进，后者对 Go 的绑定较新；这里的工具统一注册、结果有预算截断，eino 的 `react.Agent` 负责单轮工具调用循环，失败还能按引擎链退回单轮决策与规则决策。架构与扩展指南见 `docs/AGENT_ARCH.md`。

没有选 Element Plus、Ant Design Vue、Naive UI：这几家自带整套后台模板观感，改主题要覆盖大量选择器，与本项目的排版相互打架；按需引入后体积也比现在大。当前只有十来个控件，无样式原语加一层自己的 CSS 更可控，界面也不会一夜之间变成另一个后台系统。

## 1. 环境要求

| 组件 | 版本 | 说明 |
|---|---|---|
| Go | 1.25.12+ | 后端，使用纯 Go 的 SQLite 驱动，无需 cgo |
| Node.js | 18+（本项目在 24 上验证） | 前端构建 |
| pnpm | 10+（本项目在 12 上验证） | 前端包管理；`web/pnpm-workspace.yaml` 用了 pnpm 10 起的 allowBuilds 写法 |
| 数据库 | 无需额外安装 | 默认使用 SQLite 文件 `server/data/knowbr.db` |

大模型 API Key **不是必需项**：未配置时应用以「规则模板模式」完整运行。

## 2. 安装与启动

### Docker Compose 启动

安装 Docker Engine / Docker Desktop 和 Docker Compose v2 后，在项目根目录运行：

```bash
docker compose up -d --build --wait
```

打开 <http://127.0.0.1:8080>。镜像会自动构建 Vue 前端与 Go 后端，无需在宿主机安装 Go、Node.js 或 pnpm。

可选：复制 `.env.example` 为 `.env` 后调整 `ZXQ_PORT`（宿主机端口）和 `ZXQ_LLM_*`。Compose 会自动读取根目录 `.env`；容器内部端口、数据库和静态资源路径固定，不使用 `.env` 中的 `ZXQ_DB_PATH`、`ZXQ_WEB_DIST`。例如已有服务占用 8080 时：

```bash
ZXQ_PORT=8081 docker compose up -d --build --wait
```

如果构建时无法访问默认 Go 依赖源，可在 `.env` 设置 `GOPROXY=https://goproxy.cn,direct`，或运行：

```bash
GOPROXY=https://goproxy.cn,direct docker compose up -d --build --wait
```

SQLite 保存在 `knowbr-data` 命名卷中，容器重建和 `docker compose down` 不会删除学习记录。以下命令用于查看状态、日志和停止服务：

```bash
docker compose ps
docker compose logs -f knowbr
docker compose down
```

`docker compose down -v` 会删除命名卷及全部学习记录，只在需要清空容器数据时使用。源码更新后再次执行 `docker compose up -d --build --wait` 即可更新。

### 2.1 启动后端（端口 8080）

```bash
cd server
go mod tidy          # 首次运行，下载依赖
go run .             # 默认 http://127.0.0.1:8080
```

可选环境变量见根目录 [`.env.example`](.env.example)：`ZXQ_PORT`、`ZXQ_DB_PATH`、`ZXQ_WEB_DIST`、`ZXQ_LLM_*`、`ZXQ_AGENT_*`（引擎链、超时、ReAct 步数、工具结果预算、历史与运行记录上限，详见 `docs/AGENT_ARCH.md`）。
后端从进程环境读取配置，不会自动加载 `.env` 文件；请使用 `export` 设置变量后启动。

### 2.2 启动前端（开发模式，端口 5173）

```bash
cd web
pnpm install
pnpm dev             # Vite 开发服务器，/api 自动代理到 127.0.0.1:8080
```

打开 <http://127.0.0.1:5173>。

### 2.3 生产模式（单端口演示，推荐录屏使用）

```bash
cd web && pnpm build          # 产出 web/dist
cd ../server && go run .      # 后端会自动托管 ../web/dist，访问 http://127.0.0.1:8080
```

后端在检测到 `web/dist/index.html` 存在时托管前端静态资源，并支持单页应用回退。

### 2.4 直接拉取 GitHub Actions 构建的镜像

每次推送到 `main` 或打 `v*` 标签，`.github/workflows/release.yml` 会构建镜像并推到 GitHub Container Registry。镜像发布在 `ghcr.io`，国内拉取走南京大学镜像站 `ghcr.nju.edu.cn`（同一路径的只读代理）：

```bash
docker pull ghcr.nju.edu.cn/lvshujun0918/knowbr:latest

cp .env.example .env      # 填 ZXQ_LLM_API_KEY / BASE_URL / MODEL
docker compose -f compose.ghcr.yaml up -d
```

想直连官方地址，把 `ZXQ_IMAGE` 换成 `ghcr.io/lvshujun0918/knowbr:latest`；拉不动时再换回镜像站。

也可以不用 Compose：

```bash
docker run -d --name knowbr -p 8080:8080 \
  -e ZXQ_LLM_API_KEY=... -e ZXQ_LLM_BASE_URL=... -e ZXQ_LLM_MODEL=... \
  -e ZXQ_LLM_MAX_TOKENS=4096 -e ZXQ_LLM_TIMEOUT_SECONDS=90 \
  -v knowbr-data:/app/data ghcr.nju.edu.cn/lvshujun0918/knowbr:latest
```

镜像标签：`latest`（默认分支）、`main`、`sha-<短提交>`，打 tag 时另加版本号。

## 3. 是否需要 API Key

- **不配置**：`GET /api/meta` 返回 `mode.code = "rule"`，界面显示「规则模板模式」。材料检查、诊断、三级提示、迁移评分、学习摘要全部由内置规则完成，功能不缺失。
- **配置**：在服务端设置 `ZXQ_LLM_API_KEY`（可选 `ZXQ_LLM_BASE_URL`、`ZXQ_LLM_MODEL`、`ZXQ_LLM_TIMEOUT_SECONDS`、`ZXQ_LLM_MAX_TOKENS`、`ZXQ_LLM_EXTRA_HEADERS`、`ZXQ_LLM_USER_AGENT`）。密钥只放在服务端，前端拿不到。交给大模型的只有诊断和摘要里的自然语言部分，指标数值、诊断类别和迁移评分仍由程序计算；模型输出要过结构校验和数值校验，任一项不通过就回退规则模式并记下原因，学生填过的内容不会丢。遇到 429 或网关 5xx 会先退避重试两次；推理类模型要用 `ZXQ_LLM_MAX_TOKENS` 调大输出上限，否则思维链会占满额度、正文被截断。

### 3.1 接入真实大模型（已验证示例：OpenCode Go 订阅 + DeepSeek V4）

任何 OpenAI 兼容的 Chat Completions 服务都可以直接接入。下面这组配置已在 `deepseek-v4.1-flash` 上实际跑通一次完整诊断与摘要（见下方“已验证”说明）：

```bash
cd server
export ZXQ_LLM_API_KEY="你的服务端密钥"          # 仅服务端可见，不要写入前端或仓库
export ZXQ_LLM_BASE_URL="https://opencode.ai/zen/go/v1"
export ZXQ_LLM_MODEL="deepseek-v4.1-flash"
export ZXQ_LLM_USER_AGENT="zhixingqiao-knowbr/1.0"
# OpenCode Go 要求客户端上报稳定的会话标识，{{session}} 会被替换为本次学习会话编号
export ZXQ_LLM_EXTRA_HEADERS="x-opencode-session={{session}}"
go run .
```

- `ZXQ_LLM_EXTRA_HEADERS` 为可选的附加请求头，格式为 `名称=取值`，多项用 `;`、`,` 或换行分隔；取值中的 `{{session}}` 会替换为当前学习会话编号，便于服务端做路由与提示缓存。条目不合法时自动跳过，不会阻断启动。
- `ZXQ_LLM_USER_AGENT` 用于声明调用方身份（默认 `zhixingqiao-knowbr/1.0`），便于服务端区分流量。
- **数值审查规则**：模型输出里只允许出现学生自己提交过的数字（标题、目标、数据描述、代码、日志、指标、解释，以及规则引擎结论）与程序计算的指标；单个数字（如“第 3 轮”“2 类”）视为序数放行，两位及以上的未提供数值会被拦下。回退原因会写明具体是哪个数值，例如“大模型输出引入了未提供的数值「97」”，便于当场核对而不是只看到一句“调用失败”。
- 换成其它服务商时，只需改 `ZXQ_LLM_BASE_URL` / `ZXQ_LLM_MODEL`，并删掉 `ZXQ_LLM_EXTRA_HEADERS` 即可。
- **已验证**：用本仓库 Actions 构建的镜像（经 `ghcr.nju.edu.cn` 拉取）启动后，接 DeepSeek 官方 `deepseek-flash`（DeepSeek-V4.1-Flash）跑通了一次真实诊断：进入 `llm` 模式、`llmUsed=true`，诊断的自然语言来自模型，诊断类别、指标数值与评分仍由程序计算；此前也在 OpenCode Go 的 `deepseek-v4.1-flash` 上联通过一次。都是一次人工联调，不代表长期线上表现；没有密钥时应用仍然完整运行在规则模式。

## 4. 如何上传报告并跑通一轮流程

1. 进入「上传材料」页（`/app`），选择报告文件并点击「上传并解析」。支持 PDF、Word、图片、Markdown、TXT、IPYNB、DOCX；上传前请自行去掉姓名、学号等个人信息。
2. 解析完成后先查看解析出的证据卡与报告原文预览，再点击「确认并进入对话」。
3. 在对话页的首条回复里写下自己对该报告结果的理解，系统给出诊断卡与逐条主张；之后可以提问、点击「给我下一级提示」获取提示、切换到「提交修正解释」提交修正并查看反馈。
4. 点击「进入迁移测试」：先独立作答并提交，**提交后**才显示评分依据与参考答案。
5. 点击「完成本次学习」查看学习摘要并导出 Markdown/TXT；学习记录与教师视图可见该会话、共性问题与人工复核入口。

## 5. 已实现功能

- **首页与导航**：产品定位、五步流程、四个入口、运行模式徽标、本期聚焦范围。
- **实验材料提交**：需求文档要求的 10 个字段（含混淆矩阵粘贴/表格双输入）+ 加载演示案例 + 清空 + 开始诊断。
- **材料完整性检查**：缺学生解释直接拦截；只有准确率时判定「证据不足」并追问类别分布、任务目标与逐类指标，不武断评价模型好坏。
- **学习问题诊断**：七类问题多选，输出主要问题、证据（含来源标注：学生输入 / 混淆矩阵计算）、诊断理由、掌握情况、建议下一步；识别「陈述与证据矛盾」。
- **分层辅导**：三级提示（观察方向 → 概念解释 → 局部计算示例），学生可随时向智能体提问（答问受任务范围与数值约束），提示引用本次矩阵的真实数值；环境类问题直接给排障步骤，不用苏格拉底式提问；学生修正反馈、推进状态与教师介入判断。
- **智能体自主推进**：学生提交修正解释后，智能体接着判断下一步；若仍需提示会直接给出下一级（界面注明「智能体已接着给出…」），需要学生作答或补材料时停下。
- **跨记录相似召回**：长期记忆里按字符二元组相似度召回本机历史上与本轮问题相近的记录（最多 3 条），只作参考并标注归并口径。
- **向智能体提问**：学生在辅导页可以直接提问，回答限定在本次实验范围内；数字只能来自学生材料或程序结果，问到别的任务概念会明确拒答。问答随记录一起保存。`POST /api/sessions/:id/ask`。
- **迁移测试**：题目由规则模板按当前实验的任务类型与命中的问题类型组合生成（情境与数据条件由模板参数决定），生成后与演示案例、提示示例及本机历史题目做相似度去重，并标注题目来源、选题依据与重复检查结果；三维度 0—2 分共 6 分，逐维给出理由；参考答案在学生作答前不返回（接口层面拦截）。
- **任务类型约束**：每次诊断先判定当前实验属于分类指标 / 模型结构 / 训练稳定性 / 环境排障 / 回归任务 / 聚类任务 / 数据预处理任务中的哪一类，诊断、三级提示、迁移题与修正反馈都限定在该类型的知识范围与必需证据内：训练稳定性任务不会要求混淆矩阵或分类指标，结构比较任务不会要求逐类召回率，回归任务只看误差量纲、泛化估计与基线对照，聚类任务只看内部指标含义、簇数选择、标准化与稳定性，预处理任务只看预处理与划分的顺序、特征可得性与评估流程一致性。
- **学习摘要与教师反馈**：结构化摘要 + 一键复制 + 导出 Markdown/TXT；教师视图展示记录摘要、提示轨迹、迁移表现与共性问题（统计仅来自本机记录）。
- **教师复核**：教师可以给每条记录标「诊断成立／部分成立／诊断不成立」并写备注（500 字以内），机器诊断原样保留，不改写、不重算；复核结论出现在会话详情、教师视图与统计的「已复核」列，随时可以清除。接口为 `POST /api/teacher/records/:id/review` 与 `DELETE /api/teacher/records/:id/review`。
- **题目来源批量核对**：教师视图列出每条记录的迁移题族、来源、最高相似度与阈值判定（达到 0.45 判为过近），可勾选只看需复查的题目。
- **按任务类型的统计**：教师视图按任务类型汇总本机记录数、用过提示的条数、平均最高提示等级、作答迁移题的条数与平均得分率、教师介入次数与已复核数；没用过提示或没作答的记录不参与对应的平均，单元格显示「—」。
- **学习记录**：服务端 SQLite 持久化，重启后仍在；支持查看详情、删除单条、清空全部；不收集姓名、学号等个人信息。
- **指标计算**：总样本数、正确数、准确率、逐类召回率/精确率/F1、宏平均与加权平均 F1、类别占比与不平衡比，全部由程序计算并有单元测试手工核对。
- **规则模式与模型模式**：`rule` / `demo` / `llm` 模式标识与诚实说明（是否真的调用过大模型）。
- **智能体决策**：每一步由服务端策略引擎先跑统一注册的只读工具（证据完备性、指标计算、提示与修正进度、本机历史查询、相似历史检索、允许动作），再选动作：补齐证据、给出某一级的提示、等待修正、推进迁移或建议教师介入，并输出可核对的分步计划与工具轨迹。有大模型时，先由 eino 的 ReAct 代理调用只读工具核对事实，再在规则引擎允许的集合内选择并写明理由；ReAct 失败退回单轮决策，再失败用规则决策。界面标注决策来源与链路（eino ReAct / 单轮 / 规则）、本次耗时，并列出模型调用过的工具与每个工具的耗时；决策过程用 SSE v2 流式推送，工具参数/结果、回退、动作执行与 token 用量边跑边显示。每次决策落库为运行记录，可在辅导页回放；教师视图汇总回退率、平均耗时与累计 token。证据不足时它拒绝直接给具体计算示例。跨会话记忆通过 `MemoryRetriever` 接口召回本机历史里反复出现的误区与相似记录（默认字符二元组实现，可替换为 embedding），下一轮从最基础的观察方向重新引导（没有账号体系，记忆按本机归并，界面会写明这个局限）。

## 6. 暂未实现 / 已知限制

- 未实现账号体系、真实班级管理与教务系统对接；教师视图只展示本机记录与共性问题计数，**不生成班级通过率、诊断准确率等未经测量的统计**。
- 不执行用户提交的 Python 代码。上传解析可通过外部 MinerU 解析 PDF/Word/图片（需网络；未配置或不可用时只支持 Markdown、TXT、IPYNB、DOCX 本地解析）。
- 大模型接入为可选增强，未配置时完全走规则引擎；已在 OpenCode Go 订阅的 DeepSeek V4.1 Flash 上完成过一次真实联通验证（诊断与摘要各一次调用），但仅此一次人工联调，未做长期线上稳定性与多服务商适配验证。接口、超时、请求头与会话标识、结构校验、编造数值拒绝与回退路径均有自动化测试覆盖（含成功路径）。
- 迁移题评分为关键词规则打分，只反映要点覆盖情况，不等于人工评分或正式考试成绩。
- 迁移题属于规则模板组合生成（未调用大模型）：情境与数据条件来自模板参数，不是开放式自由生成；界面与接口都会标注题目来源。
- 教师复核是一句结论加备注，没有多轮协商，也不能按知识点逐条改判；机器诊断不会被复核覆盖。
- 混淆矩阵必须为方阵且非负；零分母按约定处理（见下）。
- 规则库目前覆盖 11 类机器学习实验任务（分类指标、模型结构、训练稳定性、环境排障、回归、聚类、数据预处理、评估协议、过拟合与泛化、降维与特征提取、序列与文本建模），共 24 条典型误区规则（完整列表见 `GET /api/meta` 的 `archetypes`）；其他课程模块未覆盖。

### 指标零分母约定

- 某类别**没有任何预测样本**时，其精确率分母为零：按本应用约定记 `precision = 0` 并标记 `precisionUndefined = true`，界面同时展示说明文字。
- 某类别**在数据中不存在**（样本数为 0）时，其召回率分母为零：记 `recall = 0` 并标记 `recallUndefined = true`。
- 宏平均 F1 对每个类别等权（未定义项按 0 计入），加权平均 F1 按各类别真实样本数加权。这些约定会随计算结果一并返回在 `metrics.notes` 中并在界面原样展示。

## 7. 测试

一条命令跑完全部质量门（后端静态检查 + 全部测试 + 构建；前端单元测试 + 类型检查 + 打包）：

```bash
make check
```

也可以分开跑：

```bash
cd server && go vet ./... && go test ./... && go build ./...
cd web && pnpm test             # 前端单元测试（vitest）
cd web && pnpm build            # vue-tsc --noEmit + vite build
```

仓库自带 `.github/workflows/ci.yml`，推送到 GitHub 后会自动跑与 `make check` 完全相同的两步（后端 / 前端）。

### 7.1 界面冒烟测试（可选，需要真实浏览器）

单元测试与接口测试都不会点击界面。下面这条命令用真实浏览器（Bun 内置的 `Bun.WebView`）把「提交材料 → 诊断 → 分层辅导（含让智能体自主决定下一步）→ 修正解释 → 迁移测试（含作答前不泄露参考答案）→ 学习反馈 → 学习记录删除」实际点一遍，并断言关键界面状态与页面控制台无报错：

```bash
cd server && go run .              # 另一个终端先启动服务
make smoke                         # 默认 http://127.0.0.1:8080
```

它需要 **Bun ≥ 1.4**（内置 WebView）与本机已安装 Chrome/Chromium；Bun 找不到浏览器时用 `BUN_CHROME_PATH` 指定可执行文件。该脚本会新建一条演示记录并把它删除，请对着演示实例运行。当前共 **36 项断言**，已连续两次在 Chrome 上全部通过。

### 7.2 预置案例评测报告

`docs/EVALUATION.md` 列出**全部 14 个预置案例**在真实 HTTP 流程下的实际行为：任务类型、主误区、问题类型、三级提示的跨任务隔离检查、迁移题族与题目编号，以及系统输出的“主要问题”原文。这份文档由测试生成，不是手写：

```bash
make eval          # 重跑评测矩阵并重生 docs/EVALUATION.md
```

背后是一条表驱动测试（`server/internal/api/evaluation_test.go`）：每个案例都断言了预期任务类型、主误区、问题类型集合、三级提示与迁移题不得越界到其它任务类型的关键概念，以及迁移题必须来自对应题族。修改规则库或新加场景时，这张表会先报错。

`docs/AGENT_EVAL.md` 是决策链路评测矩阵（`make agent-eval`）：对 18 个覆盖多任务、多学习状态的 fixture 检查动作是否在允许集合内、理由是否数字有据，记录耗时/token/工具数与失败（触发回退）率，并按配置的引擎链输出对比；未配置大模型时只跑规则引擎并明确标注。

> 报告中的案例数据都是人工构造的教学演示数据，没有真实学生参与；其结论不能用来说明学习成效。

前端单元测试覆盖：时间/百分比/得分文本的边界（空值、非法值、未评分 -1、非有限值）、修正进度与主张六种状态的配色映射、会话状态到步骤序号的映射、提示等级文案、错误对象到中文提示的兜底、以及复制功能三个分支（clipboard 可用 / 退回隐藏 textarea / 两者都失败）。

后端测试覆盖：混淆矩阵指标手工核对（核心演示案例 900/90/10 得到准确率 0.9、B/C 召回率 0、宏平均 F1 = 1/3×F1_A）、非法矩阵（负数/行列不一致/非数字/全 0）、典型误区命中与误报边界、任务类型判定与跨任务规则隔离（训练稳定性任务不命中分类指标类规则）、逐条主张拆分与六种状态、三级提示与重复请求、修正进度按任务类型判定与教师介入、迁移评分确定性、迁移题参考答案在自身评分维度下必须满分（题目族 × 变体 × 参数组合逐一核对）、参考答案不提前泄露、迁移题按任务类型生成且与示例情境去重、完整演示闭环（诊断→提示→修正→迁移→反馈→教师视图）、Lab5-02 式 RNN 案例的主题一致性回归、回归任务场景（只看训练集误差 / 误用 R² 的诊断与提示不越界）、聚类任务场景（只看轮廓系数数值 / 用有监督指标评价聚类）、数据泄漏场景（先全量预处理再划分）、异常输入保留内容、记录持久化与删除、大模型可用时的接口层成功路径（进入 llm 模式、摘要采用模型文本、每次请求携带学习会话编号）与编造数值回退、教师复核（保存、清除、非法结论、超长备注、不存在的记录、复核不改动机器诊断与学习状态）与按任务类型统计（用过提示才计入平均等级、作答才计入得分率、复核数随复核变化）。

## 8. 目录结构

```text
knowbr/
├── README.md                  # 本文件
├── .env.example               # 环境变量示例（不含真实密钥）
├── docs/
│   ├── API_CONTRACT.md        # 前后端接口契约（冻结版）
│   ├── AGENT_ARCH.md          # 智能体架构与扩展指南
│   ├── AGENT_EVAL.md          # 智能体决策评测矩阵（由 make agent-eval 生成）
│   ├── DEMO_SCRIPT.md         # 5—7 分钟演示脚本
│   ├── EVALUATION.md          # 预置案例评测报告（由 make eval 生成）
│   └── screenshots/           # README 使用的实际运行界面截图
├── Makefile                   # make check：一键质量门；make smoke：真实浏览器界面冒烟
├── scripts/
│   └── ui-smoke.mjs           # 界面冒烟测试（Bun.WebView 驱动真实 Chrome）
├── server/                    # Go + Gin + GORM
│   ├── main.go
│   └── internal/
│       ├── api/               # 路由、处理器、DTO、端到端测试
│       ├── content/           # 演示案例、任务类型、典型误区规则库、迁移题题库与生成模板
│       ├── models/            # GORM 模型与接口 DTO
│       ├── services/          # 指标计算、诊断、提示、修正反馈、迁移评分、摘要、智能体运行时、能力注册与模型网关
│       └── store/             # SQLite 持久化
└── web/                       # Vue 3 + Vite + TypeScript + Tailwind
    └── src/{pages,components,components/ui,api,types,styles}
```
