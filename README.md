# 知行桥 · 人工智能基础课程教学衔接智能体

面向本科低年级《人工智能基础（A）》实验教学的 Web 应用。学生提交实验报告后，系统先把材料解析成证据卡，再在对话工作台里完成诊断、逐级提示、修正反馈、迁移测试与学习反馈；教师可以查看本机记录并做人工复核。

技术栈：Go（Gin + GORM + SQLite）后端；Vue 3 + Vite + TypeScript 前端，界面使用 Nuxt UI 4、Tailwind CSS 4 与 Lucide 图标，支持明亮/暗色双主题（默认明亮）。

已覆盖《人工智能基础（A）》机器学习实验的 11 类任务、24 条典型误区规则（与 `GET /api/meta` 同源），并内置 1 份演示 PDF（已去除姓名、学号等信息的 RNN 序列建模实验报告样例，随服务端二进制打包），用于演示解析、证据卡与对话流程。其余课程模块尚未覆盖。演示报告不代表平台对学习成效的测量。

## 界面预览

截图来自实际运行的界面（规则模板模式，含内置演示报告）：

| 首页：产品定位与能力概览 | 演示模式：上传页内置 PDF 与证据卡 |
|---|---|
| ![首页](docs/screenshots/01-home.png) | ![演示模式](docs/screenshots/02-demo-upload.png) |
| **对话工作台**：左侧报告/证据卡，右侧解释、诊断与操作 | **学习记录**：本机 SQLite 保存与删除 |
| ![对话工作台](docs/screenshots/03-chat.png) | ![学习记录](docs/screenshots/04-records.png) |
| **教师视图**：本机统计、共性问题与人工复核 | **使用说明**：快速上手、支持格式与边界 |
| ![教师视图](docs/screenshots/05-teacher.png) | ![使用说明](docs/screenshots/06-help.png) |
| **暗色主题**：切换后持久化到本机 | **手机宽度**：导航与首页响应式适配 |
| ![暗色首页](docs/screenshots/07-home-dark.png) | ![手机端首页](docs/screenshots/08-mobile.png) |

## 项目特色

1. 先定任务类型，再谈诊断。每次诊断先判定报告属于分类指标、模型结构、训练稳定性、环境排障、回归、聚类、数据预处理、评估协议、过拟合与泛化、降维与特征提取还是序列与文本建模，后续提示、迁移题与修正反馈都限定在该任务类型的知识范围内；没有命中时按「通用项目」处理，不强行套用分类指标检查。
2. 诊断拆到主张一级。学生解释被拆成一条条主张，每条给出判断、原因、证据边界和下一步追问；知识点分六种状态，「未涉及」不算没掌握。实现见 `server/internal/services/claims.go`，相关用例在 `server/internal/services/` 与 `server/internal/api/chat_test.go`。
3. 迁移题配置大模型时由模型按任务类型、薄弱点与报告证据生成新情境题、评分维度与参考答案，并与示例情境和本机历史题目做字符二元组相似度去重；模型输出不合规或相似度过高时回退规则题库。评分优先由模型按维度给出，失败回退规则要点词评分；作答前不返回参考答案，相关不变量测试在 `server/internal/services/transfer_reference_test.go`。
4. 对话式工作流与智能体决策。学习记录以对话会话为主线：`POST /api/sessions/:id/chat` 写解释或提问，`POST /api/sessions/:id/chat/action` 统一处理 `hint`、`revision`、`transfer`、`transfer_answer`、`complete`；提示、修正、迁移评分与学习摘要都以卡片消息返回，服务端保持「作答前不返回参考答案」等接口约束。对话的每一步都会经过智能体决策层（`eino-react → single-shot → rule` 引擎链，单动作或学生显式请求时直接走规则），通过注册的动作执行器落副作用，并把引擎、动作、耗时、token、回退与 traceId 写入 `agent_runs`；对话页显示最近一次智能体决策，`GET /api/sessions/:id/agent/runs` 可回放，教师视图的「智能体运行质量」面板按这些真实运行统计。
5. 报告解析与证据卡。上传的 Markdown、TXT、LaTeX（.tex 本地转 Markdown 并保留公式）、PY、IPYNB、DOCX 在本地解析；PDF、图片、Word 通过外部 MinerU HTTP 服务解析。配置大模型时按章节分块由模型按固定 schema 抽取通用层（实验目标、核心声明、方法、数据、关键结果、局限、未决问题、证据类型、附件、核心声明摘录）与任务画像，每个字段带章节/原文摘录锚点，程序校验锚点存在与数字有据，表格指标与混淆矩阵仍由程序解析；失败或无 Key 回退规则抽取，证据卡标 `extractionSource` 与 warnings。解析结果先展示证据卡与默认折叠的报告正文预览。
6. 内置演示 PDF。首页「体验演示模式」或使用说明页按钮调用 `POST /api/demo/materials`，直接载入随服务端 `go:embed` 打包的演示报告 Markdown 与 PDF；`GET /api/demo/report.pdf` 可内联查看 PDF。演示会话标记 `isDemo`，界面与统计分开标注。
7. 教师复核留痕。教师可给每条记录标「诊断成立／部分成立／诊断不成立」并写备注，机器诊断原样保留；复核结论进入会话、教师视图与按任务类型统计。见 `server/internal/api/teacher.go` 与 `server/internal/api/teacher_api_test.go`。
8. 一键质量门。`make check` 跑后端 `go vet`、`go test ./...`、`go build` 与前端 Vitest、`vue-tsc --noEmit`、Vite 打包；GitHub Actions 跑同一套。真实浏览器界面冒烟脚本见 `scripts/ui-smoke.mjs`。

## 上传报告与对话式学习

学生端使用两页式流程（旧版填表入口、`/submit`、`/session/:id` 与对应组件已移除）：

1. **上传解析页 `/app`**：只接收报告文件上传，不提供粘贴正文或填表入口。上传后先显示解析出的证据卡与默认折叠的报告正文，确认后创建会话并进入对话。首页与使用说明的「体验演示模式」会跳转 `/app?demo=1`，自动调用 `POST /api/demo/materials` 载入内置演示 PDF；演示材料页面提供「查看内置 PDF」「上传自己的报告」与「确认并进入对话」。
2. **对话工作台 `/chat/:id`**：左侧展示项目与报告信息、证据卡和当前报告预览，右侧是对话消息与输入框。首条回复记作学生自己的实验解释并触发诊断；之后可以提问、请下一级提示、提交修正解释、进入迁移测试（独立作答后才显示评分与参考答案）、完成本次学习并导出学习摘要。演示会话顶部有「演示模式」提示与示例回答填充按钮。
3. **未知项目回退**：报告没有命中既有任务画像时按「通用项目」处理，不强行归入分类指标等任务，也不套用分类指标完整性检查；通用诊断只核对学生的表述是否引用了报告结果、数值是否有出处、是否说明了理由，并如实标注能力边界。证据卡按需展示专项内容（如混淆矩阵相关指标），没有对应证据时明确留空，不编造数据。
4. **学习记录与教师视图**：教师视图、学习记录、人工复核、按任务类型统计继续读取同一份本机会话数据。由材料创建的记录在记录页可回到对话页；早期版本遗留的旧记录仅在记录页列表中保留查看标题与删除，不再提供旧版五步详情入口。

接口：`POST /api/demo/materials`、`GET /api/demo/report.pdf`、`POST /api/materials`（multipart 文件字段 `file`，可选 `title`）、`GET /api/materials/:id`、`POST /api/materials/:id/sessions`、`GET/POST /api/sessions/:id/chat`、`POST /api/sessions/:id/chat/action`。相关环境变量见 `.env.example`：`ZXQ_MINERU_TOKEN`、`ZXQ_MINERU_BASE_URL`、`ZXQ_MINERU_DISABLED`、`ZXQ_MINERU_TIMEOUT_SECONDS`、`ZXQ_MATERIAL_MAX_MB`、`ZXQ_MATERIALS_DIR`。

## 依赖选型

前端只保留少量必要依赖：

- **Nuxt UI 4**（Vue 组件与交互原语，如按钮、输入框、确认框与下拉选择）：界面控件统一来自该库，搭配 Tailwind CSS 4 的设计令牌（`web/src/styles/tokens.css`）实现明亮/暗色双主题与品牌色。
- **Lucide 图标**（`i-lucide-*`）：导航、按钮与卡片图标统一图标集，不混用多套图标风格。
- **本地字体**：Outfit（界面标题）、Inter（正文）与 JetBrains Mono（代码/公式）随前端构建打包，不依赖在线字体服务。
- **Markdown/公式渲染**：markdown-it + KaTeX，用于报告正文与证据卡内公式预览。

没有引入 Element Plus、Ant Design Vue、Naive UI：它们自带整套后台模板观感，与首页的 Nuxt 风格产品页和对话式工作台不一致，覆盖主题选择器也会增加维护成本。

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

可选环境变量见根目录 [`.env.example`](.env.example)：`ZXQ_PORT`、`ZXQ_DB_PATH`、`ZXQ_WEB_DIST`、`ZXQ_LLM_*`、`ZXQ_AGENT_*`（内部服务与评测脚本使用的引擎链、超时、工具结果预算与历史上限）。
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

页脚右下角显示构建时的提交短哈希（完整哈希在悬浮提示中）。本地构建自动读取 `git rev-parse HEAD`；GitHub Actions 在 CI 打包与镜像发布时通过环境变量/构建参数 `APP_COMMIT` 传入当次 `github.sha`，本地 Docker 可用 `make docker-up` 自动传入。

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

- **不配置**：`GET /api/meta` 返回 `mode.code = "rule"`，界面显示「规则模板模式」。证据抽取、材料检查、诊断、三级提示、修正分析、迁移出题/评分与学习摘要全部由内置规则与程序完成，功能不缺失。
- **配置**：在服务端设置 `ZXQ_LLM_API_KEY`（可选 `ZXQ_LLM_BASE_URL`、`ZXQ_LLM_MODEL`、`ZXQ_LLM_TIMEOUT_SECONDS`、`ZXQ_LLM_MAX_TOKENS`、`ZXQ_LLM_EXTRA_HEADERS`、`ZXQ_LLM_USER_AGENT`）。密钥只放在服务端，前端拿不到。模型参与证据卡抽取、诊断逐条主张核对、提示生成（选择目标知识点与内容）、修正解释分析、迁移题生成与评分、报告问答及摘要润色；所有模型输出都走版本化 prompt、结构化 JSON 解析与校验（原文锚点、数字有据、维度分值、禁止泄题等），任一项不通过就回退规则版本并记下原因，学生填过的内容不会丢。遇到 429 或网关 5xx 会先退避重试两次；推理类模型要用 `ZXQ_LLM_MAX_TOKENS` 调大输出上限，否则思维链会占满额度、正文被截断。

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

1. 进入「上传材料」页（`/app`），选择报告文件并点击「上传并解析」。支持 PDF、图片、Word、Markdown、LaTeX（.tex）、TXT、PY、IPYNB、DOCX；上传前请自行去掉姓名、学号等个人信息。
2. 解析完成后先查看证据卡与报告正文预览，再点击「确认并进入对话」。没有待解析文件时也可在首页点「体验演示模式」，直接载入内置 PDF 演示报告走完整流程。
3. 在对话页的首条回复里写下自己对该报告结果的理解，系统给出诊断卡与逐条主张；之后可以提问、点击「获取提示」「提交修正解释」「进入迁移测试」并提交答案，最后点击「完成本次学习」查看学习摘要与导出 Markdown/TXT。
4. 在「学习记录」查看会话列表与删除；在「教师视图」查看本机记录统计、共性问题、迁移题核对与人工复核。

## 5. 已实现功能

- **首页与导航**：Nuxt 风格 Hero、产品预览、能力网格、五步流程、覆盖标签；「体验演示模式」入口；明亮/暗色主题切换并持久化到 `localStorage`。
- **报告上传与解析**：`POST /api/materials` 接收 multipart 文件；Markdown、LaTeX（.tex）、TXT、PY、IPYNB、DOCX 本地解析，PDF、图片、Word 走外部 MinerU（未配置或不可用时提示失败原因）；上传页展示证据卡与默认折叠的报告正文。
- **证据卡**：配置大模型时按章节由模型抽取目标、核心声明、方法、数据、关键结果、局限、未决问题、证据类型、附件与核心声明摘录，并做原文锚点与数字校验；表格指标与混淆矩阵由程序计算，失败/无 Key 回退规则抽取。不命中任务画像时按通用项目展示并写明边界。
- **内置演示模式**：`POST /api/demo/materials` 基于内置演示报告生成 `isDemo` 材料；`/app?demo=1` 自动载入；`GET /api/demo/report.pdf` 内联返回演示 PDF；演示会话使用 `demo` 模式与演示数据说明，统计中单独计数。
- **上传解析页 `/app`**：文件上传/重新上传、解析状态轮询、证据卡预览、报告预览默认折叠、确认进入对话；演示模式下提供「查看内置 PDF」与「上传自己的报告」。
- **对话工作台 `/chat/:id`**：左侧项目与报告、证据卡、报告预览；右侧对话消息与输入框，顶部显示最近一次智能体决策（动作、引擎、耗时与是否已执行）。首条回复触发诊断（逐条主张、知识点状态、下一步），之后可向本次实验范围内的智能体提问；提示、修正、迁移、作答与完成都由智能体动作层处理并记录运行。
- **分层辅导与迁移**：三级提示可由模型在等级策略下选择目标知识点与生成内容，修正解释由模型对照报告证据与主张判断并维护连续无进展/教师介入状态；迁移题由模型生成新情境与评分维度（保留去重与规则兜底），作答前不返回参考答案，评分由模型按维度给出并保留规则兜底；空/非法操作返回中文错误并保留输入。
- **学习摘要与导出**：结构化摘要、Markdown 文本、按 `md`/`txt` 下载导出。
- **学习记录**：服务端 SQLite 持久化；新流程记录可回到对话页，早期旧流程记录只保留列表与删除；支持删除单条与清空全部，不收集姓名、学号。
- **教师视图**：共性问题、按任务类型统计（记录数、提示使用、平均最高提示等级、迁移作答与平均得分率、教师介入、已复核数）、迁移题来源与去重核对、人工复核（诊断成立/部分成立/诊断不成立 + 500 字内备注，可清除）与智能体运行质量（决策运行与模型能力运行总数、回退率、平均耗时、累计 token、引擎分布与最近回退，只统计本机 `agent_runs`）。
- **规则模式与模型模式**：未配置大模型 API Key 时完整运行规则模板模式；配置后模型深度参与证据抽取、诊断核对、提示、修正分析、迁移出题与评分、问答与摘要，程序负责数值/锚点/枚举/维度校验与回退。界面标识当前模式、来源与回退原因。

## 6. 暂未实现 / 已知限制

- 未实现账号体系、真实班级管理与教务系统对接；教师视图只展示本机记录与共性问题计数，不生成班级通过率等未经测量的统计。
- 不执行用户提交的代码。PDF/图片/Word 解析依赖外部 MinerU 网络服务，未配置或不可用时只支持 Markdown、TXT、LaTeX（.tex）、PY、IPYNB、DOCX 本地解析。
- 内置演示 PDF 为随应用打包的课程实验报告样例（已去除姓名、学号与学校信息），仅用于展示解析与对话流程，不代表学习成效；学生上传自己的报告前仍应自行去除个人信息。
- 大模型接入为可选增强，未配置时完全走规则引擎；模型输出必须通过结构、数字与原文锚点校验，失败会回退到规则文本。
- 迁移题评分为模型或规则化反馈，不等同于人工评分或正式考试成绩；模型生成题与评分会记录来源与生成说明，支持教师复核。
- 教师复核是一句结论加备注，没有多轮协商，也不能按知识点逐条改判；机器诊断不会被复核覆盖。
- 规则库覆盖 11 类机器学习实验任务、24 条典型误区规则（`GET /api/meta` 的 `archetypes`）；其他课程模块未覆盖。

### 指标零分母约定

- 某类别**没有任何预测样本**时，其精确率分母为零：按本应用约定记 `precision = 0` 并标记 `precisionUndefined = true`，界面同时展示说明文字。
- 某类别**在数据中不存在**（样本数为 0）时，其召回率分母为零：记 `recall = 0` 并标记 `recallUndefined = true`。
- 宏平均 F1 对每个类别等权（未定义项按 0 计入），加权平均 F1 按各类别真实样本数加权。这些约定会随计算结果一并返回并原样展示。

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

仓库自带 `.github/workflows/ci.yml`，推送到 GitHub 后会自动跑与 `make check` 相同的步骤。

### 7.1 界面冒烟测试（可选，需要真实浏览器）

单元测试与接口测试都不会点击界面。下面这条命令用真实浏览器（Bun 内置的 `Bun.WebView`）把「首页 → 体验演示模式（内置 PDF 载入、证据卡、报告折叠、PDF 入口、退出演示）→ 上传 Markdown → 解析 → 确认进入对话 → 首条解释与诊断 → 提示 → 修正 → 迁移测试（作答前不泄露参考答案）→ 完成学习 → 学习记录删除」实际点一遍，并断言关键界面状态与页面控制台无报错：

```bash
cd server && go run .              # 另一个终端先启动服务
make smoke                         # 默认 http://127.0.0.1:8080
```

它需要 **Bun ≥ 1.4**（内置 WebView）与本机已安装 Chrome/Chromium；Bun 找不到浏览器时用 `BUN_CHROME_PATH` 指定可执行文件。该脚本会新建一条演示记录并删除它，请对着演示实例运行。当前共 **48 项断言**，已在本机 Chrome 上全部通过。

## 8. 目录结构

```text
knowbr/
├── README.md                  # 本文件
├── .env.example               # 环境变量示例（不含真实密钥）
├── docs/
│   ├── API_CONTRACT.md        # 前后端接口契约（对话式流程）
│   ├── DEMO_SCRIPT.md         # 5—7 分钟演示脚本
│   └── screenshots/           # README 使用的实际运行界面截图
├── Makefile                   # make check：一键质量门；make smoke：真实浏览器界面冒烟
├── scripts/
│   └── ui-smoke.mjs           # 界面冒烟测试（Bun.WebView 驱动真实 Chrome）
├── server/                    # Go + Gin + GORM
│   ├── main.go
│   └── internal/
│       ├── api/               # 路由、处理器、DTO、端到端测试、demo_assets/
│       ├── content/           # 任务类型、典型误区规则库、迁移题题库与模板
│       ├── models/            # GORM 模型与接口 DTO
│       ├── services/          # 指标计算、诊断、提示、修正、迁移、摘要、解析与模型能力
│       └── store/             # SQLite 持久化
└── web/                       # Vue 3 + Vite + TypeScript + Nuxt UI 4 + Tailwind CSS 4
    └── src/{pages,components,api,lib,styles}
```
