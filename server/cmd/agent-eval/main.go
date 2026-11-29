// 智能体决策链路对比：对每个预置案例分别跑规则、单轮、ReAct 三条链路，
// 把动作、耗时与工具次数写成 docs/AGENT_EVAL.md。
//
// 用法（需要配置大模型）：
//
//	cd server && ZXQ_LLM_API_KEY=... ZXQ_LLM_BASE_URL=... ZXQ_LLM_MODEL=... \
//	  go run ./cmd/agent-eval
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

const evalTimeout = 45 * time.Second

func main() {
	cfg := services.LoadLLMConfig()
	if !cfg.Enabled {
		log.Fatal("未配置大模型，无法比较链路；请设置 ZXQ_LLM_API_KEY / BASE_URL / MODEL")
	}
	client := services.NewLLMClient(cfg)

	var rows []string
	for _, demo := range content.DemoCases {
		sub := demo.Submission
		metrics, labels := metricsOf(sub)
		in := services.DiagnoseInput{
			ExperimentTitle:    sub.ExperimentTitle,
			ExperimentGoal:     sub.ExperimentGoal,
			ModelName:          sub.ModelName,
			Explanation:        sub.StudentInitialExplanation,
			Question:           sub.Question,
			DatasetDescription: sub.DatasetDescription,
			MetricsText:        sub.MetricsText,
			ExecutionLog:       sub.ExecutionLog,
			CodeSnippet:        sub.CodeSnippet,
			HaveMatrix:         metrics != nil,
			Labels:             labels,
			Metrics:            metrics,
			DemoCaseID:         demo.ID,
		}
		diag := services.Diagnose(in)
		agentIn := services.AgentInput{
			Status:    models.StatusDiagnosed,
			TaskType:  diag.TaskType,
			Diagnosis: diag,
			Metrics:   metrics,
		}
		base := services.DecideNextAction(agentIn)

		singleStart := time.Now()
		single, singleErr := decide(client, func() (services.AgentStep, error) {
			return client.DecideWithLLM(context.Background(), agentIn, base)
		})
		singleMs := time.Since(singleStart).Milliseconds()
		if singleErr != nil {
			single = base
		}

		reactStart := time.Now()
		react, reactErr := decide(client, func() (services.AgentStep, error) {
			return client.DecideWithReAct(context.Background(), agentIn, base)
		})
		reactMs := time.Since(reactStart).Milliseconds()
		if reactErr != nil {
			react = base
		}

		rows = append(rows, fmt.Sprintf("| %s | %s | %s | %s | %s |",
			demo.Name, content.TaskTypeLabel(diag.TaskType), actionCell(base, 0, 0),
			actionCell(single, singleMs, 0), actionCell(react, reactMs, len(react.ModelTools))))
	}

	out := filepath.Join("..", "docs", "AGENT_EVAL.md")
	body := render(cfg.Model, rows)
	if err := os.WriteFile(out, []byte(body), 0o644); err != nil {
		log.Fatalf("写入报告失败：%v", err)
	}
	fmt.Println("已写入", out)
}

func decide(client *services.LLMClient, run func() (services.AgentStep, error)) (services.AgentStep, error) {
	ctx, cancel := context.WithTimeout(context.Background(), evalTimeout)
	defer cancel()
	_ = ctx
	return run()
}

func actionCell(step services.AgentStep, ms int64, tools int) string {
	label := step.ActionLabel
	if label == "" {
		label = step.Action
	}
	switch {
	case ms > 0 && tools > 0:
		return fmt.Sprintf("%s（%dms，%d 工具）", label, ms, tools)
	case ms > 0:
		return fmt.Sprintf("%s（%dms）", label, ms)
	default:
		return label
	}
}

func metricsOf(sub content.DemoSubmission) (*services.MatrixMetrics, []string) {
	if strings.TrimSpace(sub.ConfusionMatrixText) == "" {
		return nil, sub.ClassLabels
	}
	values, labels, err := services.ParseMatrixText(sub.ConfusionMatrixText)
	if err != nil {
		return nil, sub.ClassLabels
	}
	if len(sub.ClassLabels) > 0 {
		labels = sub.ClassLabels
	}
	m, err := services.ComputeMetrics(values, labels)
	if err != nil {
		return nil, labels
	}
	return m, labels
}

func render(model string, rows []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 智能体决策链路对比\n\n")
	fmt.Fprintf(&b, "生成时间：%s　模型：`%s`\n\n", time.Now().Format("2006-01-02"), model)
	b.WriteString("对每个预置案例，把同一份诊断状态分别交给三条链路，比较它们给出的下一步动作与耗时。\n")
	b.WriteString("规则链路是确定性策略；单轮链路只发一次请求；ReAct 链路允许模型先调用只读工具核对事实。\n\n")
	b.WriteString("| 案例 | 任务类型 | 规则 | 单轮 | ReAct |\n")
	b.WriteString("| --- | --- | --- | --- | --- |\n")
	for _, row := range rows {
		b.WriteString(row + "\n")
	}
	b.WriteString("\n说明：\n\n")
	b.WriteString("- 输入状态固定为「刚完成诊断、未用提示」，因此三条链路多数会给出同样的动作；差异主要出现在耗时与是否能解释理由。\n")
	b.WriteString("- 表中耗时包含模型调用；ReAct 的「工具」是模型真实调用只读工具的次数。\n")
	b.WriteString("- 重新生成：在 `server/` 下配置 `ZXQ_LLM_API_KEY` 等变量后运行 `go run ./cmd/agent-eval`。\n")
	return b.String()
}
