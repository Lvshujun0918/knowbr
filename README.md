<p align="center">
  <img src="web/public/favicon.svg" alt="知行桥图标" width="72" height="72">
</p>

<h1 align="center">知行桥 · 人工智能基础课程教学衔接智能体</h1>

<div align="center">
<img alt="CI" src="https://github.com/Lvshujun0918/knowbr/actions/workflows/ci.yml/badge.svg?branch=main"> <img alt="Version" src="https://img.shields.io/badge/version-1.0.0-blue"> <img alt="License" src="https://img.shields.io/badge/License-PolyForm%20Noncommercial%201.0.0-blue"> <img alt="Go" src="https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white"> <img alt="Vue" src="https://img.shields.io/badge/Vue-3-42b883?logo=vuedotjs&logoColor=white">
</div>

<p align="center">先看学生提交的实验材料找问题，逐级给提示，再用一道新情境题看是否真的弄懂。</p>

## 目录

- [项目简介](#项目简介)
- [界面预览](#界面预览)
- [核心能力](#核心能力)
- [技术架构](#技术架构)
- [快速开始](#快速开始)
  - [环境要求](#环境要求)
  - [Docker Compose 启动](#docker-compose-启动)
  - [拉取预构建镜像](#拉取预构建镜像)
  - [本地开发](#本地开发)
  - [生产模式](#生产模式)
  - [常用 make 命令](#常用-make-命令)
- [配置说明](#配置说明)
- [使用流程](#使用流程)
- [API 参考](#api-参考)
- [测试与质量门](#测试与质量门)
- [已知限制与路线图](#已知限制与路线图)
- [参与贡献](#参与贡献)
- [许可证](#许可证)

## 项目简介

知行桥（knowbr）是面向本科低年级《人工智能基础（A）》实验教学的 Web 应用。学生提交实验报告后，系统先把材料解析成证据卡，再在对话工作台里完成诊断、逐级提示、修正反馈、迁移测试与学习反馈；教师可以查看本机学习记录并做人工复核。

技术栈为 Go（Gin + GORM + SQLite）后端与 Vue 3 + Vite + TypeScript 前端，界面使用 Nuxt UI 4、Tailwind CSS 4 与 Lucide 图标，支持明亮与暗色两套主题（默认明亮）。

- **覆盖范围**：内置 11 类机器学习实验任务与 24 条典型误区规则（与 `GET /api/meta` 同源），未命中时按「通用项目」处理，不强行套用分类指标检查；其余课程模块尚未覆盖。
- **内置演示**：随服务端二进制打包两份演示 PDF（默认的校园报修工单三分类实验报告，以及 RNN 序列建模实验报告），用于演示解析、证据卡与对话流程。演示报告不代表平台对学习成效的测量。
- **运行模式**：未配置大模型时以「规则模板模式」完整运行；配置任意 OpenAI 兼容 Chat Completions 服务后，模型深度参与证据抽取、诊断、提示、修正分析、迁移出题与评分、问答和摘要。所有输出都经过校验：解析或校验失败先自动带错误让模型修复重试；长度、问句收尾、缺失字段等格式性偏差由程序收敛或沿用规则基线，只有模型不可用、传输失败或严重错误时才回退规则版本并记录原因。

> [!NOTE]
> 大模型 API Key 不是必需项。没有 Key 时应用仍可完成上传解析、证据卡、对话诊断、三级提示、迁移测试、学习反馈与教师复核的完整流程。

项目文档：

| 文档 | 内容 |
|---|---|
| [`docs/API_CONTRACT.md`](docs/API_CONTRACT.md) | 前后端接口契约（字段、返回结构与错误信封） |
| [`docs/DEMO_SCRIPT.md`](docs/DEMO_SCRIPT.md) | 5—7 分钟演示脚本与录屏动线 |
| [`docs/screenshots/`](docs/screenshots/) | README 使用的实际运行界面截图 |
| [`sample_reports/`](sample_reports/) | 7 份脱敏课程报告 PDF 样例 |
| [`docs/classification-report/main.tex`](docs/classification-report/main.tex) | 校园报修三分类演示报告的 LaTeX 源稿 |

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

## 核心能力

### 诊断与辅导

1. **先定任务类型，再谈诊断**。每次诊断先判定报告属于分类指标、模型结构、训练稳定性、环境排障、回归、聚类、数据预处理、评估协议、过拟合与泛化、降维与特征提取还是序列与文本建模，后续提示、迁移题与修正反馈都限定在该任务类型的知识范围内；没有命中时按「通用项目」处理。
2. **诊断拆到主张一级**。学生解释被拆成一条条主张，每条给出判断、原因、证据边界和下一步追问；知识点分六种状态，「未涉及」不算没掌握。实现见 `server/internal/services/claims.go`，相关用例在 `server/internal/services/` 与 `server/internal/api/chat_test.go`。
3. **三级提示与修正反馈**。提示逐级追问，不一次性给参考答案；修正解释由模型对照报告证据与主张判断进展，程序维护连续无进展轮数与教师介入阈值。
4. **迁移测试**。配置大模型时由模型按任务类型、薄弱点与报告证据生成新情境题、评分维度与参考答案，并与示例情境和本机历史题目做字符二元组相似度去重（阈值 0.45，当前报告采用更宽松的近重复阈值以免误杀同任务新情境）；模型输出不合规时先修复重试，仍失败或相似度过高才回退规则题库。评分优先由模型按维度给出，缺失维度用要点词局部补齐，只有分值越界等严重错误才回退规则评分；作答前不返回参考答案，相关不变量测试在 `server/internal/services/transfer_reference_test.go`。

### 智能体与可观测性

5. **对话式工作流与智能体动作层**。学习记录以对话会话为主线：`POST /api/sessions/:id/chat` 写解释或提问，`POST /api/sessions/:id/chat/action` 统一处理 `hint`、`revision`、`transfer`、`transfer_answer`、`complete`；提示、修正、迁移评分与学习摘要都以卡片消息返回。每次交互都会经过智能体决策层，通过注册的动作执行器落副作用，并把引擎、动作、耗时、token、回退与 `traceId` 写入 `agent_runs`。
6. **决策引擎链与只读工具**。默认按 `eino-react → single-shot → rule` 顺序尝试，单动作或学生显式请求时直接走规则路径，`rule` 始终固定在链尾兜底。已注册 6 个只读工具（证据核对、混淆矩阵指标计算、进度检查、历史记录、记忆检索、允许动作集合）；规则轨迹固定执行 5 个事实工具。对话页显示最近一次智能体决策，`GET /api/sessions/:id/agent/runs` 可回放，教师视图的「智能体运行质量」按真实运行统计。
7. **大模型能力深度接入**。模型能力以版本化 prompt 注册：`evidence.extract`、`diagnosis.analyze`、`hint.generate`、`revision.assess`、`transfer.generate`、`transfer.score`、`summary.enhance`、`ask.answer` 等。所有模型输出走结构化 JSON 解析与校验（原文锚点、数字有据、维度分值、禁止泄题等）：解析或校验失败先自动把错误反馈给模型修复重试一次；长度与一级问句、进度中英文写法、缺失字段、局部主张与评分维度等软偏差由程序收敛或沿用规则基线，不再整条回退。只有模型不可用、传输失败、JSON 无法解析，或编造数字、跨任务越界、越权动作、泄题等严重错误才回退规则版本并写明回退原因。模型输出中只允许出现学生材料里提供过的数字与程序计算的指标，两位及以上的未提供数值会被拦截。

### 材料、演示与教师端

8. **大模型接口 SSE 流式响应**。演示/上传材料、对话、对话动作与摘要导出等会触发大模型的接口均支持 `Accept: text/event-stream`：服务端持续推送 `progress` 阶段进度与 5 秒心跳；报告问答与摘要润色等纯文本能力把上游流式返回按 `delta` 事件逐 token 推给前端；学习诊断、提示、修正反馈、迁移出题与迁移评分等结构化卡片也通过流式 JSON 白名单字段增量实时渲染临时卡片（迁移题参考答案等敏感字段不进白名单），最终以 `result`/`error` 事件给出完整校验后的消息/卡片，避免长耗时模型调用被网关按 30 秒回源超时截断；前端全部走 SSE 并在骨架屏/按钮或等待区展示当前阶段。未带该请求头的客户端保持原 JSON 响应。详见 [`docs/API_CONTRACT.md`](docs/API_CONTRACT.md)。
9. **报告解析与证据卡**。本地解析支持 `.txt`、`.md/.markdown`、`.tex`（本地转 Markdown 并保留公式）、`.py`、`.ipynb`、`.json`、`.csv`、`.log`、`.html/.htm`、`.docx`；PDF、图片（`.png/.jpg/.jpeg/.bmp/.webp/.gif`）与旧版 Office/表格（`.doc/.ppt/.pptx/.xls/.xlsx`）通过外部 MinerU HTTP 服务解析。配置大模型时按章节分块由模型按固定 schema 抽取通用层（实验目标、核心声明、方法、数据、关键结果、局限、未决问题、证据类型、附件、核心声明摘录）与任务画像，每个字段带章节/原文摘录锚点，程序校验锚点存在与数字有据；表格指标与混淆矩阵仍由程序解析；失败或无 Key 回退规则抽取，证据卡标 `extractionSource` 与 `warnings`。解析结果先展示证据卡与默认折叠的报告正文预览。
10. **内置演示模式**。首页「体验演示模式」或使用说明页按钮调用 `POST /api/demo/materials`，直接载入随服务端 `go:embed` 打包的演示报告 Markdown 与 PDF；材料返回 `parsing` 后由后台抽取证据卡，页面轮询材料状态。`/app?demo=1` 载入校园报修工单三分类报告，`/app?demo=rnn` 载入 RNN 序列建模报告，页面可在两份报告间切换；`POST /api/demo/materials` 默认创建三分类演示材料，`?case=rnn` 可显式选择 RNN；`GET /api/demo/report.pdf?case=classification|rnn` 可内联查看 PDF。演示会话标记 `isDemo`，界面与统计分开标注。
11. **教师视图与人工复核留痕**。教师视图分为「总览」与「学习记录与复核」两个分区：总览含 KPI 卡、共性问题排行、按任务类型统计、复核一致性分布、智能体运行质量（回退率、引擎分布、最近回退）与迁移题来源/去重核对；记录工作台支持搜索、筛选与主从详情，并可给每条记录标「诊断成立／部分成立／诊断不成立」、填写 500 字内备注与口头复核记录，机器诊断原样保留。记录详情展示作答过程留痕（输入时长、粘贴字数等，仅作教师复核线索，不作为 AI 判定依据）、口头复核追问建议、迁移题作答理由与校验/回退记录，并支持导出离线评测 CSV。复核结论进入会话、教师视图与按任务类型统计。见 `server/internal/api/teacher.go`、`server/internal/api/eval_export.go` 与 `server/internal/api/teacher_api_test.go`。
12. **学习记录与隐私边界**。会话、消息、复核、作答过程留痕与智能体运行记录保存在本机 SQLite；支持删除单条与清空全部，不收集姓名、学号，不执行学生提交的代码。过程留痕只保存字数、用时、粘贴次数等统计，不保存剪贴板原文；前端上报可被伪造，仅作教师复核辅助线索。迁移题提交时会记录一句话作答理由；迁移测试进行中报告问答会拦截与隐藏参考答案高度相似的输出并记录校验拦截。上传文件保存在本机 `server/data/materials`（可通过环境变量修改）。
13. **工程质量门**。`make check` 跑后端 `go vet`、`go test ./...`、`go build` 与前端 Vitest、`vue-tsc --noEmit`、Vite 打包；GitHub Actions 跑同一套。真实浏览器界面冒烟脚本见 `scripts/ui-smoke.mjs`。

## 技术架构

| 层 | 技术 | 说明 |
|---|---|---|
| 后端 | Go 1.25.12、Gin 1.12、GORM 1.31 | 模块名 `knowbr/server`，入口 `server/main.go` |
| 存储 | SQLite（`glebarez/sqlite`，纯 Go） | 默认 `server/data/knowbr.db`，无需 cgo 与额外数据库 |
| 智能体 | `cloudwego/eino` 0.9.23、`eino-ext` OpenAI 适配 | `eino-react → single-shot → rule` 引擎链，动作执行器与只读工具注册表 |
| 前端 | Vue 3.5、Vue Router 4.5、Vite 5.4、TypeScript 5.6 | 入口 `web/src/main.ts`，页面在 `web/src/pages/` |
| UI | Nuxt UI 4.13、Tailwind CSS 4.3、Lucide 图标 | 本地字体 Outfit / Inter / JetBrains Mono，不依赖在线字体服务 |
| 渲染 | markdown-it 15、KaTeX 0.19 | 报告正文、证据卡与公式预览 |
| 测试 | Go test、Vitest 2、vue-tsc、Bun WebView 冒烟 | `make check` 与 `make smoke` |
| 部署 | 多阶段 Dockerfile、Docker Compose、GHCR Actions | 单容器同时托管前端静态资源与 `/api` |

<!-- Experimental: if rendering fails, preview on GitHub -->
```mermaid
graph TD
    Web["Vue 3 前端"] --> API["Gin API 层"]
    API --> Parse["报告解析与证据卡"]
    API --> Agent["智能体运行时"]
    API --> Store[("SQLite")]
    Agent --> Store
    Agent --> Tools["6 个只读工具"]
    Agent --> LLM["OpenAI 兼容接口<br/>可选"]
    Parse --> LLM
    Parse --> Store
    Parse --> MinerU["MinerU HTTP API<br/>可选"]
```

### 目录结构

```text
knowbr/
├── README.md
├── LICENSE                      # PolyForm Noncommercial 1.0.0
├── .env.example                 # 环境变量示例（不含真实密钥）
├── Makefile                     # check / smoke / run / dev / docker-up
├── Dockerfile
├── compose.yaml                 # 本地构建镜像并启动
├── compose.ghcr.yaml            # 直接拉取 GHCR 预构建镜像
├── .github/workflows/
│   ├── ci.yml                   # 与 make check 一致的质量门
│   └── release.yml              # 推送 main / v* 标签时构建并推送 GHCR 镜像
├── docs/
│   ├── API_CONTRACT.md          # 接口契约（对话式流程 v2）
│   ├── DEMO_SCRIPT.md           # 5—7 分钟演示脚本
│   ├── screenshots/             # README 使用的实际运行界面截图
│   └── classification-report/   # 三分类演示报告 LaTeX 源稿
├── sample_reports/              # 7 份脱敏课程报告 PDF 样例
├── scripts/
│   └── ui-smoke.mjs             # Bun.WebView 真实浏览器界面冒烟
├── server/                      # Go + Gin + GORM
│   ├── main.go
│   ├── cmd/agent-eval/          # 智能体决策评测矩阵
│   └── internal/
│       ├── api/                 # 路由、处理器、DTO、端到端测试、demo_assets/
│       ├── content/             # 任务类型、典型误区规则库、迁移题题库与模板
│       ├── models/              # GORM 模型与接口 DTO
│       ├── services/            # 指标、诊断、提示、修正、迁移、摘要、解析、智能体与模型能力
│       │   └── prompts/         # 版本化 prompt 模板
│       └── store/               # SQLite 持久化
└── web/                         # Vue 3 + Vite + TypeScript + Nuxt UI 4 + Tailwind CSS 4
    └── src/{pages,components,api,lib,styles,router}
```

## 快速开始

### 环境要求

| 组件 | 版本 | 说明 |
|---|---|---|
| Go | 1.25.12+ | 后端，使用纯 Go 的 SQLite 驱动，无需 cgo |
| Node.js | 18+（本项目在 24 上验证） | 前端构建；CI 使用 22 |
| pnpm | 10+（本项目在 12 上验证） | 前端包管理；`web/pnpm-workspace.yaml` 使用 pnpm 10+ 的 `allowBuilds` 写法 |
| 数据库 | 无需额外安装 | 默认使用 SQLite 文件 `server/data/knowbr.db` |
| Docker | 可选 | 只想运行应用时使用 Docker Compose，无需在宿主机安装 Go、Node.js 或 pnpm |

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

SQLite 与上传文件保存在 `knowbr-data` 命名卷中，容器重建和 `docker compose down` 不会删除学习记录。以下命令用于查看状态、日志和停止服务：

```bash
docker compose ps
docker compose logs -f knowbr
docker compose down
```

> [!CAUTION]
> `docker compose down -v` 会删除命名卷及全部学习记录，只在需要清空容器数据时使用。源码更新后再次执行 `docker compose up -d --build --wait` 即可更新。

`make docker-up` 等价于带 `APP_COMMIT` 的构建启动命令，会把当前 git 提交传给前端页脚。

### 拉取预构建镜像

每次推送到 `main` 或打 `v*` 标签，`.github/workflows/release.yml` 会构建镜像并推到 GitHub Container Registry。镜像发布在 `ghcr.io`，国内拉取走南京大学镜像站 `ghcr.nju.edu.cn`（同一路径的只读代理）：

```bash
docker pull ghcr.nju.edu.cn/lvshujun0918/knowbr:latest

cp .env.example .env      # 填 ZXQ_LLM_API_KEY / BASE_URL / MODEL
docker compose -f compose.ghcr.yaml up -d
```

想直连官方地址，把 `ZXQ_IMAGE` 换成 `ghcr.io/lvshujun0918/knowbr:latest`；拉不动时再换回镜像站。也可以不用 Compose：

```bash
docker run -d --name knowbr -p 8080:8080 \
  -e ZXQ_LLM_API_KEY='<YOUR_API_KEY>' \
  -e ZXQ_LLM_BASE_URL='<YOUR_BASE_URL>' \
  -e ZXQ_LLM_MODEL='<YOUR_MODEL>' \
  -e ZXQ_LLM_MAX_TOKENS=4096 -e ZXQ_LLM_TIMEOUT_SECONDS=90 \
  -v knowbr-data:/app/data ghcr.nju.edu.cn/lvshujun0918/knowbr:latest
```

镜像标签：`latest`（默认分支）、`main`、`sha-<短提交>`，打 tag 时另加版本号。

### 本地开发

后端（默认端口 8080）：

```bash
cd server
go mod tidy          # 首次运行，下载依赖
go run .             # 默认 http://127.0.0.1:8080
```

前端（开发模式，端口 5173）：

```bash
cd web
pnpm install
pnpm dev             # Vite 开发服务器，/api 自动代理到 127.0.0.1:8080
```

打开 <http://127.0.0.1:5173>。

> [!NOTE]
> 本地 `go run .` 从进程环境读取配置，不会自动加载 `.env` 文件；请使用 `export` 设置变量后再启动。Compose 会自动读取根目录 `.env`。

页脚右下角显示构建时的提交短哈希（完整哈希在悬浮提示中）。本地构建自动读取 `git rev-parse HEAD`；GitHub Actions 在 CI 打包与镜像发布时通过环境变量/构建参数 `APP_COMMIT` 传入当次 `github.sha`，本地 Docker 可用 `make docker-up` 自动传入。

### 生产模式

单端口演示，推荐录屏使用：

```bash
cd web && pnpm build          # 产出 web/dist
cd ../server && go run .      # 后端会自动托管 ../web/dist，访问 http://127.0.0.1:8080
```

后端在检测到 `web/dist/index.html` 存在时托管前端静态资源，并支持单页应用回退。

### 常用 make 命令

| 命令 | 作用 |
|---|---|
| `make check` | 提交前质量门：后端 `go vet` + `go test` + `go build`，前端安装依赖、单元测试、类型检查与打包 |
| `make check-server` | 仅后端：`go vet` + `go test` + `go build` |
| `make check-web` | 仅前端：安装依赖 + 单元测试 + 类型检查与打包 |
| `make run` | 构建前端后由后端单端口托管 |
| `make dev` | 提示如何分两个终端启动后端 8080 与 Vite 5173 |
| `make smoke` | 真实浏览器界面冒烟（需先启动服务，另需 Bun ≥ 1.4） |
| `make docker-up` | 使用 Docker Compose 构建并启动（自动传入 `APP_COMMIT`） |
| `make help` | 查看全部可用命令 |

## 配置说明

- **规则模板模式**：不配置 `ZXQ_LLM_API_KEY` 时，`GET /api/meta` 返回 `mode.code = "rule"`，界面显示「规则模板模式」。证据抽取、材料检查、诊断、三级提示、修正分析、迁移出题/评分与学习摘要全部由内置规则与程序完成，功能不缺失。
- **大模型增强模式**：配置 `ZXQ_LLM_API_KEY`（可选 `ZXQ_LLM_BASE_URL`、`ZXQ_LLM_MODEL`、`ZXQ_LLM_TIMEOUT_SECONDS`、`ZXQ_LLM_MAX_TOKENS`、`ZXQ_LLM_EXTRA_HEADERS`、`ZXQ_LLM_USER_AGENT`）。密钥只放在服务端，前端拿不到。

### 基础与模型配置

| 变量 | 默认值 | 说明 |
|---|---|---|
| `ZXQ_PORT` | `8080` | 本地服务端口；Compose 中为宿主机映射端口，容器内部固定 8080 |
| `ZXQ_DB_PATH` | `data/knowbr.db` | SQLite 路径（相对 `server/`；容器固定 `/app/data/knowbr.db`） |
| `ZXQ_WEB_DIST` | `../web/dist` | 前端构建产物目录；容器固定 `/app/web/dist` |
| `ZXQ_DEBUG` | `false` | 设为 `true` 输出 Gin 调试日志 |
| `ZXQ_LLM_API_KEY` | 空 | OpenAI 兼容接口密钥；留空时使用规则模板模式。未设置时也会读取 `OPENAI_API_KEY` |
| `ZXQ_LLM_BASE_URL` | `https://api.openai.com/v1` | 模型服务地址，任何 OpenAI 兼容 Chat Completions 服务均可接入 |
| `ZXQ_LLM_MODEL` | `gpt-4o-mini` | 模型名 |
| `ZXQ_LLM_TIMEOUT_SECONDS` | `20` | 流式调用等待首个输出与相邻增量间隔的上限，不限制整段流式响应总时长；超过该时间没有新输出即中断并回退规则模式。转发层忽略 stream 参数返回完整 JSON 时仍按单次调用总时长处理。遇到 429 或网关 5xx 会先退避重试两次；输出校验失败会自动修复重试一次 |
| `ZXQ_LLM_MAX_TOKENS` | `0` | 单次回复输出上限；`0` 或留空表示不传。推理类模型请显式调大，否则思维链会占满额度、正文可能被截断 |
| `ZXQ_LLM_DISABLED` | `false` | 设为 `true` 可强制关闭大模型（即使配置了密钥） |
| `ZXQ_LLM_USER_AGENT` | `zhixingqiao-knowbr/1.0` | 声明调用方身份，便于服务端区分流量 |
| `ZXQ_LLM_EXTRA_HEADERS` | 空 | 附加请求头，格式为 `名称=取值`，多项用 `;`、`,` 或换行分隔；`{{session}}` 会替换为当前学习会话编号 |

### 接入大模型示例

任何 OpenAI 兼容的 Chat Completions 服务都可以直接接入。下面这组配置已在 `deepseek-v4.1-flash` 上联调过完整诊断与摘要：

```bash
cd server
export ZXQ_LLM_API_KEY="<YOUR_API_KEY>"          # 仅服务端可见，不要写入前端或仓库
export ZXQ_LLM_BASE_URL="https://opencode.ai/zen/go/v1"
export ZXQ_LLM_MODEL="deepseek-v4.1-flash"
export ZXQ_LLM_USER_AGENT="zhixingqiao-knowbr/1.0"
# OpenCode Go 要求客户端上报稳定的会话标识，{{session}} 会被替换为本次学习会话编号
export ZXQ_LLM_EXTRA_HEADERS="x-opencode-session={{session}}"
go run .
```

- 换成其它服务商时，只需改 `ZXQ_LLM_BASE_URL` / `ZXQ_LLM_MODEL`，并删掉 `ZXQ_LLM_EXTRA_HEADERS`；不需要附加请求头时留空即可。
- `ZXQ_LLM_EXTRA_HEADERS` 条目格式不合法时自动跳过，不会阻断启动。
- 模型参与证据卡抽取、诊断核对、提示生成、修正分析、迁移出题与评分、问答及摘要润色；程序负责数值、锚点、枚举与维度校验。解析或校验失败时先自动带错误让模型修复重试一次，仍失败才回退规则版本并写明原因；长度、问句收尾、缺失字段等格式性偏差由程序收敛或沿用规则基线。学生填过的内容不会丢。
- 数值审查规则：模型输出里只允许出现学生自己提交过的数字与程序计算的指标；单个数字（如「第 3 轮」「2 类」）视为序数放行，两位及以上的未提供数值会被拦下，回退原因会写明具体是哪个数值。

<details>
<summary>展开查看智能体运行配置</summary>

| 变量 | 默认值 | 说明 |
|---|---|---|
| `ZXQ_AGENT_ENGINES` | `eino-react,single-shot,rule` | 引擎链按顺序尝试，任一失败自动回退；`rule` 始终固定为最终兜底 |
| `ZXQ_AGENT_REACT_TIMEOUT_SECONDS` | `30` | ReAct 决策单次超时（秒） |
| `ZXQ_AGENT_SINGLE_SHOT_TIMEOUT_SECONDS` | `15` | 单轮决策单次超时（秒） |
| `ZXQ_AGENT_MAX_STEPS` | `5` | ReAct 最大循环步数 |
| `ZXQ_AGENT_TOOL_RESULT_MAX_RUNES` | `800` | 工具结果摘要截断上限（字符） |
| `ZXQ_AGENT_HISTORY_LIMIT` | `100` | 智能体读取本机历史记录的条数上限 |
| `ZXQ_AGENT_RUN_HISTORY_LIMIT` | `500` | `agent_runs` 表保留的最近运行记录条数 |

</details>

<details>
<summary>展开查看 MinerU 与材料解析配置</summary>

| 变量 | 默认值 | 说明 |
|---|---|---|
| `ZXQ_MINERU_TOKEN` | 空 | MinerU 令牌；不填时使用 Agent API（免 token，单文件 ≤ 10MB、≤ 20 页），填写后使用 Standard API（≤ 200MB、≤ 200 页） |
| `ZXQ_MINERU_BASE_URL` | `https://mineru.net` | MinerU 服务地址 |
| `ZXQ_MINERU_DISABLED` | `false` | 设为 `true` 完全禁用外部解析，只保留本地文本类文件解析 |
| `ZXQ_MINERU_TIMEOUT_SECONDS` | `180` | MinerU 解析超时（秒） |
| `ZXQ_MATERIAL_MAX_MB` | `25` | 上传文件大小上限（MB，可配置范围 1—200） |
| `ZXQ_MATERIALS_DIR` | `data/materials` | 上传文件保存目录（相对 `server/`；容器内位于 `/app/data` 卷中） |

</details>

> [!IMPORTANT]
> 密钥、`.env` 文件与真实学生报告不要提交到仓库；`.gitignore` 已忽略 `.env`、`server/data/` 与本地数据库文件。

## 使用流程

学生端使用两页式流程（旧版填表入口、`/submit`、`/session/:id` 与对应组件已移除）：

1. **首页 `/`**：Nuxt 风格产品页，展示定位、能力网格、五步流程与覆盖范围；「体验演示模式」入口；右上角可切换明亮/暗色主题并持久化到 `localStorage`。
2. **上传解析页 `/app`**：只接收报告文件上传，不提供粘贴正文或填表入口。上传后先显示解析出的证据卡与默认折叠的报告正文，确认后创建会话并进入对话。首页与使用说明的「体验演示模式」跳转 `/app?demo=1`，自动调用 `POST /api/demo/materials` 载入校园报修三分类演示 PDF；`/app?demo=rnn` 载入 RNN 演示 PDF，页面提供「查看内置 PDF」「上传自己的报告」「确认并进入对话」与报告切换按钮。
3. **对话工作台 `/chat/:id`**：左侧展示项目与报告信息、证据卡和当前报告预览，右侧是对话消息与输入框。首条回复记作学生自己的实验解释并触发诊断；之后可以提问、请下一级提示、提交修正解释、进入迁移测试（独立作答后才显示评分与参考答案）、完成本次学习并导出学习摘要。演示会话顶部有「演示模式」提示与示例回答填充按钮。
4. **学习记录 `/records`**：查看本机会话列表与删除单条/清空全部；由材料创建的记录可回到对话页，早期版本遗留的旧记录仅保留列表查看标题与删除。
5. **教师视图 `/teacher`**：总览与学习记录复核两个分区。总览显示 KPI、共性问题、按任务类型统计、智能体运行质量与迁移题去重核对；记录与复核分区可搜索、筛选、查看学习轨迹与智能体运行，并保存人工复核。`?tab=records` 支持刷新与深链。
6. **使用说明 `/help`**：快速上手、支持格式、运行模式与产品边界说明。

> [!WARNING]
> 上传前请自行去除姓名、学号等个人信息。上传文件保存在本机 `server/data/materials`，会话与运行记录保存在本机 SQLite；系统不要求实名，不收集姓名、学号。演示报告是脱敏或教学模拟材料，不代表真实学生记录，也不代表平台对学习成效的测量。

## API 参考

后端默认地址 `http://127.0.0.1:8080`，所有接口以 `/api` 开头。成功返回 `{"ok":true,...}`；失败统一返回：

```json
{
  "ok": false,
  "error": {
    "code": "MATERIAL_NOT_FOUND",
    "field": "id",
    "message": "中文可读提示",
    "detail": ""
  }
}
```

### 接口列表

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/health` | 健康检查：服务名、版本、时间、运行时长、模型模式与本机记录数 |
| `GET` | `/api/meta` | 产品信息、当前运行模式、步骤、诊断类别、规则库、覆盖范围、诚实声明与智能体元数据 |
| `POST` | `/api/demo/materials?case=classification\|rnn` | 用内置演示报告创建可直接确认的演示材料（默认 `classification`） |
| `GET` | `/api/demo/report.pdf?case=rnn\|classification` | 内联返回内置演示 PDF |
| `POST` | `/api/materials` | 上传材料（`multipart/form-data`：`file` 必填，`title` 可选） |
| `GET` | `/api/materials/:id` | 获取材料与解析状态，上传页轮询直至 `parsed` 或 `failed` |
| `POST` | `/api/materials/:id/sessions` | 由材料创建会话并进入对话工作台 |
| `GET` | `/api/sessions` | 本机学习记录列表与存储统计 |
| `DELETE` | `/api/sessions` | 清空全部本机学习记录 |
| `DELETE` | `/api/sessions/:id` | 删除单条记录 |
| `GET` | `/api/sessions/:id/chat` | 获取会话与消息列表 |
| `POST` | `/api/sessions/:id/chat` | 发送解释或提问，请求体 `{"message":"..."}`；首条消息触发诊断 |
| `POST` | `/api/sessions/:id/chat/action` | 执行对话动作（见下表） |
| `GET` | `/api/sessions/:id/agent/runs?limit=20` | 回放该会话最近的智能体运行（`limit` 上限 100） |
| `GET` | `/api/sessions/:id/export?format=md\|txt&download=1` | 导出学习摘要，`format` 默认 `md`，`download=1` 带下载头 |
| `GET` | `/api/teacher/overview` | 教师视图统计、共性问题、任务类型统计、迁移题去重核对、人工复核与智能体运行质量 |
| `POST` | `/api/teacher/records/:id/review` | 保存人工复核：`{"verdict":"agree\|partly\|disagree","note":"500 字以内备注"}` |
| `DELETE` | `/api/teacher/records/:id/review` | 清除人工复核 |

### 对话动作

| `action` | 额外字段 | 行为 |
|---|---|---|
| `hint` | 无 | 给出下一级提示（最多 3 级，逐级追问） |
| `revision` | `content` | 记录修正解释并返回修正反馈 |
| `transfer` | 无 | 按当前任务类型与问题生成迁移题（已生成则复用） |
| `transfer_answer` | `answer` | 提交迁移题答案；作答前不返回参考答案，提交后评分并返回参考答案 |
| `complete` | 无 | 生成学习摘要与 Markdown 文本 |

完整字段与响应结构见 [`docs/API_CONTRACT.md`](docs/API_CONTRACT.md)。

### 调用示例

```bash
BASE=http://127.0.0.1:8080

# 1. 健康检查与元信息
curl -s "$BASE/api/health"
curl -s "$BASE/api/meta"

# 2. 创建内置演示材料（默认三分类；RNN 报告用 ?case=rnn）
curl -s -X POST "$BASE/api/demo/materials" \
  -H 'Content-Type: application/json' -d '{}'

# 3. 使用返回的 material.id 创建会话
curl -s -X POST "$BASE/api/materials/<MATERIAL_ID>/sessions"

# 4. 首条解释触发诊断；之后可请求提示、提交修正、生成迁移题等
curl -s -X POST "$BASE/api/sessions/<SESSION_ID>/chat" \
  -H 'Content-Type: application/json' \
  -d '{"message":"三分类准确率有 90%，说明模型整体效果很好。"}'

curl -s -X POST "$BASE/api/sessions/<SESSION_ID>/chat/action" \
  -H 'Content-Type: application/json' \
  -d '{"action":"hint"}'

# 5. 回放智能体运行、导出摘要、查看教师统计
curl -s "$BASE/api/sessions/<SESSION_ID>/agent/runs?limit=20"
curl -s "$BASE/api/sessions/<SESSION_ID>/export?format=md&download=1"
curl -s "$BASE/api/teacher/overview"
```

上传自己的报告：

```bash
curl -s -X POST "$BASE/api/materials" \
  -F "file=@/path/to/report.md" \
  -F "title=我的实验报告"
```

## 测试与质量门

一条命令跑完全部质量门（后端静态检查 + 全部测试 + 构建；前端单元测试 + 类型检查 + 打包）：

```bash
make check
```

也可以分开跑：

```bash
cd server && go vet ./... && go test ./... && go build ./...
cd web && pnpm test             # 前端单元测试（Vitest）
cd web && pnpm build            # vite build + vue-tsc --noEmit
```

仓库自带 `.github/workflows/ci.yml`，推送到 GitHub 后会自动跑与 `make check` 相同的步骤；`.github/workflows/release.yml` 在推送 `main` 或 `v*` 标签时构建并推送镜像。

### 界面冒烟测试

单元测试与接口测试都不会点击界面。下面这条命令用真实浏览器（Bun 内置的 `Bun.WebView`）把「首页 → 体验演示模式（内置 PDF 载入、证据卡、报告折叠、PDF 入口、退出演示）→ 上传 Markdown → 解析 → 确认进入对话 → 首条解释与诊断 → 提示 → 修正 → 迁移测试（作答前不泄露参考答案）→ 完成学习 → 学习记录删除」实际点一遍，并断言关键界面状态与页面控制台无报错：

```bash
cd server && go run .              # 另一个终端先启动服务
make smoke                         # 默认 http://127.0.0.1:8080
```

它需要 **Bun ≥ 1.4**（内置 WebView）与本机已安装 Chrome/Chromium；Bun 找不到浏览器时用 `BUN_CHROME_PATH` 指定可执行文件。该脚本会新建一条演示记录并删除它，请对着演示实例运行；当前正常路径共 **48 项断言**。也可以直接运行 `bun scripts/ui-smoke.mjs <服务地址>`。

### 智能体决策评测（可选）

```bash
cd server
go run ./cmd/agent-eval
```

对预置状态分别运行配置中的引擎链路，检查动作是否在允许集合内、数字是否有据，并记录耗时与 token，结果写入 `docs/AGENT_EVAL.md`。未配置大模型时只运行规则引擎，并在报告中明确标注。

## 已知限制与路线图

### 已知限制

- 未实现账号体系、真实班级管理与教务系统对接；教师视图只展示本机记录与共性问题计数，不生成班级通过率等未经测量的统计。
- 不执行用户提交的代码。PDF、图片与旧版 Office/表格解析依赖外部 MinerU 网络服务，未配置或不可用时只支持本地文本类文件解析。
- 内置演示 PDF 为随应用打包的课程实验报告样例（已去除姓名、学号与学校信息，或为教学模拟数据），仅用于展示解析与对话流程，不代表学习成效；学生上传自己的报告前仍应自行去除个人信息。
- 大模型接入为可选增强，未配置时完全走规则引擎；模型输出必须通过结构、数字与原文锚点校验，失败会先自动修复重试一次，仍失败才回退到规则文本。
- 迁移题评分为模型或规则化反馈，不等同于人工评分或正式考试成绩；模型生成题与评分会记录来源与生成说明，支持教师复核。
- 教师复核是一句结论加备注，没有多轮协商，也不能按知识点逐条改判；机器诊断不会被复核覆盖。
- 规则库覆盖 11 类机器学习实验任务、24 条典型误区规则（`GET /api/meta` 的 `archetypes`）；其他课程模块未覆盖。

### 路线图

- [x] 11 类专项实验任务与通用项目回退
- [x] 证据卡抽取（原文锚点、数字校验与规则回退）
- [x] 对话式学习流程、智能体决策层与 `agent_runs` 运行记录
- [x] 教师视图企业级仪表盘与人工复核留痕
- [x] 内置校园报修三分类与 RNN 两份演示报告
- [ ] 账号体系、班级管理与教务系统对接
- [ ] PDF 与图片的本地解析能力（当前依赖外部 MinerU）
- [ ] 扩展到更多课程模块与实验任务类型
- [ ] 更细粒度的教师复核与学习反馈导出格式

### 指标零分母约定

- 某类别**没有任何预测样本**时，其精确率分母为零：按本应用约定记 `precision = 0` 并标记 `precisionUndefined = true`，界面同时展示说明文字。
- 某类别**在数据中不存在**（样本数为 0）时，其召回率分母为零：记 `recall = 0` 并标记 `recallUndefined = true`。
- 宏平均 F1 对每个类别等权（未定义项按 0 计入），加权平均 F1 按各类别真实样本数加权。这些约定会随计算结果一并返回并原样展示。

## 参与贡献

- 提交改动前先运行 `make check`；涉及界面的改动再启动服务并运行 `make smoke`，确认真实浏览器流程没有回归。
- 行为改动请补充对应测试：后端放在 `server/internal/.../*_test.go`，前端放在 `web/src/lib/*.test.ts`；接口变化同步更新 `docs/API_CONTRACT.md`，新增环境变量同步更新 `.env.example`。
- 不要把 `.env`、API Key 或真实学生报告提交到仓库；仓库已忽略 `.env`、`server/data/` 与本地数据库文件。
- 仓库历史提交使用 `type(scope): 描述` 格式（如 `feat(web): ...`、`docs(api): ...`、`fix(render): ...`），新增提交请保持一致。
- 欢迎通过 GitHub Issue 反馈问题或提出改进建议；较大的改动建议先开 Issue 对齐范围。

## 许可证

本仓库的代码、文档与截图等全部内容采用 [PolyForm Noncommercial License 1.0.0](LICENSE) 授权，版权所有者：吕舒君。

- 允许用于个人学习、教学、学术研究和其他非商业用途，可修改与分发，但需保留许可证副本与 `Required Notice` 声明。
- 商业用途（包括商业产品、收费服务或商业部署）不在许可范围内，需要另行联系版权所有者获得授权。
- 具体条款以 [`LICENSE`](LICENSE) 文件为准。

> [!NOTE]
> PolyForm Noncommercial 1.0.0 是源码可用（source-available）许可证，不是 OSI 认可的开源许可证；它允许非商业使用，但限制商业用途。
