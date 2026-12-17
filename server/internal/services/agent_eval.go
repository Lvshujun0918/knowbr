package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
)

// AgentEvalFixture 是评测矩阵中的一个状态样例：由预置演示案例派生，固定输入便于重复比较。
type AgentEvalFixture struct {
	ID       string
	Name     string
	State    string
	TaskType string
	Input    AgentInput
}

// AgentEvalOutcome 是某个 fixture 在某条引擎链路上的运行结果。
type AgentEvalOutcome struct {
	FixtureID       string
	FixtureName     string
	TaskType        string
	TaskTypeLabel   string
	State           string
	Engine          string
	EngineLabel     string
	Action          string
	ActionLabel     string
	DecidedBy       string
	AllowedSet      []string
	AllowedOK       bool
	GroundedOK      bool
	ValidationError string
	Skipped         bool
	Err             string
	DurationMs      int64
	Tools           int
	Usage           TokenUsage
}

// AgentEvalEngineSummary 是单条引擎在全部 fixture 上的汇总指标。
type AgentEvalEngineSummary struct {
	Engine        string
	EngineLabel   string
	Runs          int
	Skipped       int
	Succeeded     int
	Failed        int
	Attempted     int
	FallbackRate  float64 // 失败次数 / 实际尝试次数（失败会触发链上回退）
	AvgDurationMs float64
	TotalTokens   int
}

// AgentEvalReport 是一次评测矩阵的完整结果。
type AgentEvalReport struct {
	GeneratedAt time.Time
	Model       string
	RuleOnly    bool
	Engines     []string
	Fixtures    []AgentEvalFixture
	Rows        []AgentEvalOutcome
	Summaries   []AgentEvalEngineSummary
}

// BuildAgentEvalFixtures 构造覆盖多个学习状态与任务类型的评测样例。
// 所有状态均来自本机预置案例，不依赖外部数据或真实学生记录。
func BuildAgentEvalFixtures() []AgentEvalFixture {
	out := []AgentEvalFixture{}
	addDemo := func(id, suffix, name, state string, mutate func(*AgentInput)) {
		demo, ok := content.DemoCaseByID(id)
		if !ok {
			return
		}
		in, err := evalInputFromDemo(demo)
		if err != nil {
			return
		}
		if mutate != nil {
			mutate(&in)
		}
		taskType := in.TaskType
		if taskType == "" {
			taskType = in.Diagnosis.TaskType
		}
		out = append(out, AgentEvalFixture{
			ID: id + "-" + suffix, Name: name, State: state,
			TaskType: taskType, Input: in,
		})
	}

	addDemo("case-imbalance", "diagnosed", "分类：刚诊断未用提示", "已诊断、无提示", nil)
	addDemo("case-imbalance", "hint-given", "分类：已给一级提示", "辅导中、已用一级提示", func(in *AgentInput) {
		in.Status = models.StatusTutoring
		in.Hints = []models.Hint{{Level: 1, Content: "先看各类别样本数与召回率。", CreatedAt: time.Now().UTC().Format(time.RFC3339)}}
		in.HintState = models.HintState{NextLevel: 2, MaxLevel: 3, UsedLevels: []int{1}}
	})
	addDemo("case-imbalance", "revision-improved", "分类：修正有推进", "已给提示、修正 improved", func(in *AgentInput) {
		in.Status = models.StatusTutoring
		in.Hints = []models.Hint{{Level: 1, Content: "先看各类别样本数与召回率。"}}
		in.Revisions = []models.Revision{{
			Content: "B 和 C 的召回率为 0，因为模型把全部样本预测为类别 A。", Progress: "improved",
		}}
		in.HintState = models.HintState{NextLevel: 2, MaxLevel: 3, UsedLevels: []int{1}}
	})
	addDemo("case-imbalance", "revision-no-progress", "分类：修正无进展一轮", "已给提示、修正 none 一轮", func(in *AgentInput) {
		in.Status = models.StatusTutoring
		in.Hints = []models.Hint{{Level: 1, Content: "一级提示"}, {Level: 2, Content: "二级提示"}}
		in.Revisions = []models.Revision{{Content: "我觉得模型没问题。", Progress: "none"}}
		in.HintState = models.HintState{NextLevel: 3, MaxLevel: 3, UsedLevels: []int{1, 2}, NoProgressRounds: 1}
	})
	addDemo("case-imbalance", "no-progress-escalate", "分类：连续无进展两轮", "连续无进展、可建议教师介入", func(in *AgentInput) {
		in.Status = models.StatusTutoring
		in.Hints = []models.Hint{{Level: 1, Content: "一级提示"}, {Level: 2, Content: "二级提示"}}
		in.Revisions = []models.Revision{
			{Content: "我觉得模型没问题。", Progress: "none"},
			{Content: "我觉得模型还是没问题。", Progress: "none"},
		}
		in.HintState = models.HintState{NextLevel: 3, MaxLevel: 3, UsedLevels: []int{1, 2}, NoProgressRounds: 2}
	})
	addDemo("case-accuracy-only", "missing-evidence", "分类：证据不足", "缺必需证据", nil)
	addDemo("case-rnn-instability", "training", "训练稳定性", "训练任务、已诊断", nil)
	addDemo("case-mlp-cnn", "architecture", "模型结构比较", "结构任务、已诊断", nil)
	addDemo("case-env-error", "environment", "环境与代码排障", "环境任务、已诊断", nil)
	addDemo("case-regression", "regression", "回归误差指标", "回归任务、已诊断", nil)
	addDemo("case-clustering", "clustering", "聚类质量评估", "聚类任务、已诊断", nil)
	addDemo("case-leakage", "pipeline", "数据预处理与泄漏", "预处理任务、已诊断", nil)
	addDemo("case-eval-leak", "evaluation", "评估协议与交叉验证", "评估任务、已诊断", nil)
	addDemo("case-overfit", "optimization", "过拟合与泛化", "泛化任务、已诊断", nil)
	addDemo("case-pca", "dimred", "降维与特征提取", "降维任务、已诊断", nil)
	addDemo("case-sequence-mask", "sequence", "序列与文本建模", "序列任务、已诊断", nil)
	addDemo("case-imbalance", "transfer-pending", "迁移题待作答", "迁移阶段、未作答", func(in *AgentInput) {
		in.Status = models.StatusTransfer
		in.HasTransfer = true
		in.TransferAnswered = false
	})
	addDemo("case-imbalance", "transfer-completed", "迁移题已完成", "流程结束", func(in *AgentInput) {
		in.Status = models.StatusCompleted
		in.HasTransfer = true
		in.TransferAnswered = true
		in.TransferCompleted = true
	})
	return out
}

func evalInputFromDemo(demo content.DemoCase) (AgentInput, error) {
	sub := demo.Submission
	var metrics *MatrixMetrics
	labels := append([]string(nil), sub.ClassLabels...)
	if strings.TrimSpace(sub.ConfusionMatrixText) != "" {
		values, parsedLabels, err := ParseMatrixText(sub.ConfusionMatrixText)
		if err != nil {
			return AgentInput{}, err
		}
		if len(labels) == 0 {
			labels = parsedLabels
		}
		m, err := ComputeMetrics(values, labels)
		if err != nil {
			return AgentInput{}, err
		}
		metrics = m
	}
	diag := Diagnose(DiagnoseInput{
		ExperimentTitle: sub.ExperimentTitle, ExperimentGoal: sub.ExperimentGoal,
		ModelName: sub.ModelName, Explanation: sub.StudentInitialExplanation,
		Question: sub.Question, DatasetDescription: sub.DatasetDescription,
		MetricsText: sub.MetricsText, ExecutionLog: sub.ExecutionLog,
		CodeSnippet: sub.CodeSnippet, HaveMatrix: metrics != nil, Labels: labels,
		Metrics: metrics, DemoCaseID: demo.ID,
	})
	return AgentInput{
		Status: models.StatusDiagnosed, TaskType: diag.TaskType, Diagnosis: diag,
		Metrics: metrics, Hints: []models.Hint{}, Revisions: []models.Revision{},
		HintState: models.HintState{NextLevel: 1, MaxLevel: 3, UsedLevels: []int{}},
	}, nil
}

// RunAgentEval 对全部 fixture 运行配置中的引擎链，并做允许集合、数字有据与观测指标汇总。
// 未配置大模型时只跑规则引擎，报告会明确标注 ruleOnly，不伪造模型结果。
func RunAgentEval(ctx context.Context, llm *LLMClient, cfg AgentConfig, fixtures []AgentEvalFixture) AgentEvalReport {
	cfg = cfg.Normalized()
	engines := append([]string(nil), cfg.EngineOrder...)
	ruleOnly := llm == nil || !llm.Available()
	if ruleOnly {
		engines = []string{AgentEngineRule}
	}
	if len(engines) == 0 {
		engines = []string{AgentEngineRule}
	}
	report := AgentEvalReport{
		GeneratedAt: time.Now(), Engines: engines, Fixtures: fixtures, RuleOnly: ruleOnly,
	}
	if ruleOnly {
		report.Model = "rule-engine"
	} else if llm != nil {
		report.Model = llm.Model()
	}

	for _, fixture := range fixtures {
		in := fixture.Input
		base := DecideNextAction(in)
		candidates := PermittedActions(in, base)
		taskType := fixture.TaskType
		if taskType == "" {
			taskType = in.Diagnosis.TaskType
		}
		for _, engineName := range engines {
			row := AgentEvalOutcome{
				FixtureID: fixture.ID, FixtureName: fixture.Name, TaskType: taskType,
				TaskTypeLabel: content.TaskTypeLabel(taskType), State: fixture.State,
				Engine: engineName, EngineLabel: EngineLabel(engineName),
				AllowedSet: append([]string(nil), candidates...),
			}
			if engineName != AgentEngineRule && len(candidates) <= 1 {
				row.Skipped = true
				row.Action = base.Action
				row.ActionLabel = base.ActionLabel
				row.DecidedBy = base.DecidedBy
				row.AllowedOK = true
				row.GroundedOK = true
				row.ValidationError = "仅一种合规动作，跳过模型决策"
				report.Rows = append(report.Rows, row)
				continue
			}
			engine, ok := NewRegisteredEngine(engineName, llm, cfg)
			if !ok {
				row.Err = "引擎未注册"
				report.Rows = append(report.Rows, row)
				continue
			}
			collector := NewUsageCollector()
			evalCtx := WithUsageCollector(ctx, collector)
			cancel := func() {}
			if d := cfg.EngineTimeout(engineName); d > 0 {
				evalCtx, cancel = context.WithTimeout(evalCtx, d)
			}
			started := time.Now()
			step, err := engine.Decide(evalCtx, in, base, nil)
			elapsed := time.Since(started).Milliseconds()
			cancel()
			row.DurationMs = elapsed
			row.Usage = collector.Total()
			if err != nil {
				row.Err = err.Error()
				report.Rows = append(report.Rows, row)
				continue
			}
			row.Action = step.Action
			row.ActionLabel = step.ActionLabel
			row.DecidedBy = step.DecidedBy
			if step.DurationMs > 0 {
				row.DurationMs = step.DurationMs
			}
			if len(step.ModelTools) > 0 {
				row.Tools = len(step.ModelTools)
			} else {
				row.Tools = len(step.Tools)
			}
			row.AllowedOK = stringInSlice(step.Action, candidates)
			if err := ValidateDecision(in, base, step); err != nil {
				row.GroundedOK = false
				row.ValidationError = err.Error()
			} else {
				row.GroundedOK = true
			}
			report.Rows = append(report.Rows, row)
		}
	}

	report.Summaries = summarizeAgentEval(engines, report.Rows)
	return report
}

func summarizeAgentEval(engines []string, rows []AgentEvalOutcome) []AgentEvalEngineSummary {
	out := make([]AgentEvalEngineSummary, 0, len(engines))
	for _, engine := range engines {
		s := AgentEvalEngineSummary{Engine: engine, EngineLabel: EngineLabel(engine)}
		var durationSum int64
		durationCount := 0
		for _, row := range rows {
			if row.Engine != engine {
				continue
			}
			s.Runs++
			s.TotalTokens += row.Usage.TotalTokens
			if row.Skipped {
				s.Skipped++
				continue
			}
			s.Attempted++
			if row.Err != "" {
				s.Failed++
				continue
			}
			s.Succeeded++
			durationSum += row.DurationMs
			durationCount++
		}
		if durationCount > 0 {
			s.AvgDurationMs = math.Round(float64(durationSum)/float64(durationCount)*10) / 10
		}
		if s.Attempted > 0 {
			s.FallbackRate = math.Round(float64(s.Failed)/float64(s.Attempted)*1000) / 1000
		}
		out = append(out, s)
	}
	return out
}

func stringInSlice(v string, list []string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// RenderAgentEvalMarkdown 把评测报告渲染为可提交的 Markdown 文档。
func RenderAgentEvalMarkdown(report AgentEvalReport) string {
	var b strings.Builder
	b.WriteString("# 智能体决策评测矩阵（自动生成）\n\n")
	b.WriteString(fmt.Sprintf("生成时间：%s　模型：`%s`\n\n", report.GeneratedAt.Format("2006-01-02 15:04"), report.Model))
	if report.RuleOnly {
		b.WriteString("> 本报告由 `make agent-eval` 生成。当前未配置大模型，**只运行规则引擎**，不代表模型链路表现；\n")
		b.WriteString("> 配置 `ZXQ_LLM_*` 后重新运行可得到单轮/ReAct 与规则链路的完整对比。\n\n")
	} else {
		b.WriteString("> 本报告由 `make agent-eval` 生成，覆盖多个学习状态与任务类型。\n")
		b.WriteString("> 每个样例分别交给配置中的引擎链路，检查动作是否在允许集合内、理由是否数字有据，并记录耗时/token。\n\n")
	}
	b.WriteString(fmt.Sprintf("样例数：**%d**　引擎：%s\n\n", len(report.Fixtures), strings.Join(report.Engines, "、")))

	b.WriteString("## 汇总\n\n")
	b.WriteString("| 引擎 | 运行数 | 跳过（仅一种动作） | 成功 | 失败（触发回退） | 回退率 | 平均耗时 | 总 token |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|\n")
	for _, s := range report.Summaries {
		b.WriteString(fmt.Sprintf("| %s（`%s`） | %d | %d | %d | %d | %.1f%% | %.0fms | %d |\n",
			s.EngineLabel, s.Engine, s.Runs, s.Skipped, s.Succeeded, s.Failed, s.FallbackRate*100, s.AvgDurationMs, s.TotalTokens))
	}

	b.WriteString("\n## 逐状态结果\n\n")
	b.WriteString("| 状态 | 任务类型 | 引擎 | 动作 | 允许集合内 | 数字有据 | 耗时 | token | 工具数 | 错误/跳过 |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|\n")
	for _, row := range report.Rows {
		action := row.ActionLabel
		if action == "" {
			action = row.Action
		}
		if action == "" {
			action = "—"
		}
		allowed := "—"
		if row.Action != "" || row.Skipped {
			if row.AllowedOK {
				allowed = "✓"
			} else {
				allowed = "✗"
			}
		}
		grounded := "—"
		if row.Action != "" || row.Skipped {
			if row.GroundedOK {
				grounded = "✓"
			} else {
				grounded = "✗"
			}
		}
		note := row.Err
		if note == "" {
			note = row.ValidationError
		}
		if note == "" {
			note = "—"
		}
		b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %dms | %d | %d | %s |\n",
			escapeEvalCell(row.State), escapeEvalCell(row.TaskTypeLabel), row.Engine, action,
			allowed, grounded, row.DurationMs, row.Usage.TotalTokens, row.Tools, escapeEvalCell(note)))
	}

	b.WriteString("\n## 校验口径\n\n")
	b.WriteString("- 允许集合内：动作必须属于 `PermittedActions`；证据不足先补材料、迁移题未作答不能结束等硬约束不开放。\n")
	b.WriteString("- 数字有据：决策理由中的数字必须能在学生材料、诊断证据、程序指标或历史记录中找到。\n")
	b.WriteString("- 跳过：当前状态只有一种合规动作时，模型引擎无需调用，直接由规则结果覆盖，不计入失败。\n")
	b.WriteString("- 失败（触发回退）：引擎调用或校验失败，线上会按配置链回退到下一个引擎，最终由规则引擎兜底。\n")
	b.WriteString("- 重新生成：`make agent-eval`（配置 `ZXQ_LLM_*` 时包含模型链路，未配置时仅规则引擎）。\n")
	return b.String()
}

func escapeEvalCell(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return strings.ReplaceAll(strings.ReplaceAll(v, "|", "\\|"), "\n", " ")
}

// ErrAgentEvalDisabled 保留给调用方判断评测是否需要模型（当前规则模式也可运行）。
var ErrAgentEvalDisabled = errors.New("当前仅运行规则引擎")
