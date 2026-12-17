package services

import (
	"strings"

	"knowbr/server/internal/content"
)

// DetectTaskType 判定当前实验属于哪一类任务（需求文档 3.1「当前实验」上下文）。
// 判定依据按字段重要性加权：实验名称/目标 > 运行日志/代码 > 学生解释 > 数据与指标描述。
func DetectTaskType(in DiagnoseInput) string {
	title := in.ExperimentTitle + " " + in.ExperimentGoal
	code := in.CodeSnippet + " " + in.ModelName
	log := in.ExecutionLog
	explanation := in.Explanation + " " + in.Question
	data := in.DatasetDescription + " " + in.MetricsText

	scores := map[string]float64{}
	for _, profile := range AllTaskProfiles() {
		if profile.Code == content.TaskGeneric {
			continue
		}
		words := profile.Signals
		s := 0.0
		s += 3 * countSignals(title, words)
		s += 2.5 * countSignals(log, words)
		s += 2 * countSignals(code, words)
		s += 2 * countSignals(explanation, words)
		s += 1 * countSignals(data, words)
		scores[profile.Code] = s
	}
	// 提供了混淆矩阵时，分类任务的证据已经存在，给一个下限权重。
	if in.Metrics != nil || in.HaveMatrix {
		if scores[content.TaskClassification] < 2 {
			scores[content.TaskClassification] = 2
		}
	}
	best, bestScore := "", 0.0
	for _, t := range content.TaskTypes {
		if t.Code == content.TaskGeneric {
			continue
		}
		if scores[t.Code] > bestScore {
			best, bestScore = t.Code, scores[t.Code]
		}
	}
	if best == "" {
		if in.Metrics != nil || in.HaveMatrix {
			return content.TaskClassification
		}
		return content.TaskGeneric
	}
	return best
}

func countSignals(text string, words []string) float64 {
	low := strings.ToLower(text)
	n := 0.0
	for _, w := range words {
		if w == "" {
			continue
		}
		if strings.Contains(low, strings.ToLower(w)) {
			n++
		}
	}
	return n
}

// archetypeAppliesToTask 判断一条规则是否适用于当前任务类型。
// 这是阻止跨任务模板漂移的机制：训练稳定性任务不会再命中分类指标类规则。
func archetypeAppliesToTask(a content.Archetype, taskType string) bool {
	if len(a.TaskTypes) == 0 {
		return true
	}
	for _, t := range a.TaskTypes {
		if t == taskType {
			return true
		}
	}
	return false
}
