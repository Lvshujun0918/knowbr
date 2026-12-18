package api_test

import (
	"net/http"
	"testing"
)

// 对话流程的每个动作都会写入 agent_runs，教师视图的运行质量统计随之变为真实数据。
func TestChatFlowRecordsAgentRunsAndTeacherQuality(t *testing.T) {
	h, _ := newMaterialTestHandler(t)
	_, sessionID := createChatSession(t, h, "soil_report.md", testReportMarkdown, "")

	// 首条对话消息：诊断后记录一次智能体建议（不自动执行副作用）。
	rec, first := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat", map[string]any{
		"message": "我认为早晨的土壤湿度更高，因为报告表格里北门花坛早晨 38.2、傍晚 31.5，说明早晨湿度更高。",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("首条对话失败：%d %s", rec.Code, rec.Body.String())
	}
	if got := digStr(t, first, "agent", "step", "action"); got == "" {
		t.Errorf("首条对话响应应附带智能体决策动作：%v", dig(first, "agent"))
	}
	if got := digStr(t, first, "agent", "step", "engine"); got != "rule" {
		t.Errorf("未配置大模型时应由规则引擎决策，实际 %s", got)
	}
	if executed, _ := dig(first, "agent", "executed").(bool); executed {
		t.Error("首条对话的建议动作不应自动执行")
	}
	if trace := digStr(t, first, "agent", "step", "traceId"); trace == "" {
		t.Error("智能体决策应带 traceId")
	}

	// 请求提示：学生显式请求由智能体动作层执行并落库。
	rec, hinted := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{"action": "hint"})
	if rec.Code != http.StatusOK {
		t.Fatalf("请求提示失败：%d %s", rec.Code, rec.Body.String())
	}
	if action := digStr(t, hinted, "agent", "step", "action"); action != "give_hint" {
		t.Errorf("请求提示应由智能体给出 give_hint，实际 %s", action)
	}
	if executed, _ := dig(hinted, "agent", "executed").(bool); !executed {
		t.Error("请求提示的动作应标记为已执行")
	}

	// 修正解释：规则分析后智能体继续判断下一步并记录运行。
	rec, revised := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{
		"action":  "revision",
		"content": "我重新看了报告：早晨测量值整体高于傍晚，例如北门花坛 38.2 高于 31.5，所以我认为早晨湿度更高；但这个结论只基于 6 个采样点。",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("提交修正失败：%d %s", rec.Code, rec.Body.String())
	}
	if got := digStr(t, revised, "agent", "step", "action"); got == "" {
		t.Error("修正后应记录智能体的下一步决策")
	}

	// 迁移题、作答、完成都走统一的智能体动作层。
	rec, transferred := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{"action": "transfer"})
	if rec.Code != http.StatusOK {
		t.Fatalf("进入迁移测试失败：%d %s", rec.Code, rec.Body.String())
	}
	if action := digStr(t, transferred, "agent", "step", "action"); action != "advance_transfer" {
		t.Errorf("进入迁移测试应由智能体执行 advance_transfer，实际 %s", action)
	}
	rec, scored := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{
		"action": "transfer_answer",
		"answer": "我会重新核对样本量与测量条件，并说明这个结论只在当前调查范围内成立。",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("提交迁移答案失败：%d %s", rec.Code, rec.Body.String())
	}
	if got := digStr(t, scored, "agent", "step", "action"); got == "" {
		t.Error("迁移题评分后应记录智能体建议")
	}
	rec, done := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{"action": "complete"})
	if rec.Code != http.StatusOK {
		t.Fatalf("完成学习失败：%d %s", rec.Code, rec.Body.String())
	}
	if action := digStr(t, done, "agent", "step", "action"); action != "complete" {
		t.Errorf("完成学习应由智能体执行 complete，实际 %s", action)
	}

	// 运行记录可通过接口回放：每条都有动作、引擎与 traceId。
	rec, runsBody := do(t, h, http.MethodGet, "/api/sessions/"+sessionID+"/agent/runs?limit=50", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("读取智能体运行记录失败：%d %s", rec.Code, rec.Body.String())
	}
	runs := digList(t, runsBody, "runs")
	if len(runs) < 6 {
		t.Fatalf("完整对话流程应记录至少 6 次决策运行，实际 %d", len(runs))
	}
	actions := map[string]int{}
	for _, raw := range runs {
		run := raw.(map[string]any)
		action, _ := run["action"].(string)
		actions[action]++
		if action == "" || run["actionLabel"] == "" || run["engine"] == "" || run["traceId"] == "" {
			t.Errorf("运行记录字段不完整：%v", run)
		}
	}

	// 教师视图的智能体运行质量来自这些真实记录。
	rec, overview := do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("读取教师视图失败：%d", rec.Code)
	}
	if total := digNum(t, overview, "agentQuality", "totalRuns"); total != float64(len(runs)) {
		t.Errorf("教师视图运行数应等于已保存记录数 %d，实际 %v", len(runs), total)
	}
	if fallback := digNum(t, overview, "agentQuality", "fallbackRuns"); fallback != 0 {
		t.Errorf("未配置大模型的规则决策不应产生回退，实际 %v", fallback)
	}
	byEngine, _ := dig(overview, "agentQuality", "byEngine").(map[string]any)
	if byEngine["rule"] == nil {
		t.Errorf("引擎分布应包含规则引擎：%v", byEngine)
	}
	foundLastRun := false
	for _, raw := range digList(t, overview, "records") {
		row := raw.(map[string]any)
		if digStr(t, row, "record", "id") != sessionID {
			continue
		}
		lastRun, _ := row["lastRun"].(map[string]any)
		if lastRun == nil {
			t.Fatal("该记录应带最近一次智能体运行 lastRun")
		}
		if lastRun["traceId"] == "" || lastRun["engine"] == "" {
			t.Errorf("lastRun 字段不完整：%v", lastRun)
		}
		foundLastRun = true
	}
	if !foundLastRun {
		t.Fatal("教师视图应包含该会话记录")
	}
}

// 运行记录接口对不存在的会话返回 404，避免返回空数组掩盖会话不存在。
func TestAgentRunsUnknownSession(t *testing.T) {
	h, _ := newMaterialTestHandler(t)
	rec, body := do(t, h, http.MethodGet, "/api/sessions/not-exist/agent/runs", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在的会话应返回 404，实际 %d", rec.Code)
	}
	if code := digStr(t, body, "error", "code"); code != "NOT_FOUND" {
		t.Errorf("错误码应为 NOT_FOUND，实际 %s", code)
	}
}

const cloudComparisonReport = `# 地基云图六分类实验报告

## 数据集

本文基于 Cloud-ImVN1.0 公开数据集，该数据集包含 2,100 张六类云图图像。

## 实验结果

| 模型 | 准确率 |
| --- | --- |
| ResNet-18 | 0.950 |
| MobileNetV3 | 0.876 |
`

// 回归：报告缺少混淆矩阵/按类指标时，点击一级提示仍应给出提示而不是被材料完整性挡住。
func TestRequestedHintNotBlockedByMissingEvidence(t *testing.T) {
	h, _ := newMaterialTestHandler(t)
	_, sessionID := createChatSession(t, h, "cloud_report.md", cloudComparisonReport,
		"本文基于 Cloud-ImVN1.0 公开数据集比较多种深度学习架构的性能，ResNet-18 准确率 0.950。")

	rec, chat := do(t, h, http.MethodGet, "/api/sessions/"+sessionID+"/chat", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("读取会话失败：%d %s", rec.Code, rec.Body.String())
	}
	if got := digStr(t, chat, "session", "diagnosis", "taskType"); got != "classification_metrics" {
		t.Fatalf("前置条件不成立：样例应诊断为分类任务，实际 %q", got)
	}
	needs := digList(t, chat, "session", "diagnosis", "evidenceNeeds")
	missing := 0
	for _, raw := range needs {
		need, _ := raw.(map[string]any)
		required, _ := need["required"].(bool)
		present, _ := need["present"].(bool)
		if required && !present {
			missing++
		}
	}
	if missing == 0 {
		t.Fatal("前置条件不成立：样例应缺少必需材料")
	}

	rec, hinted := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{"action": "hint"})
	if rec.Code != http.StatusOK {
		t.Fatalf("请求一级提示失败：%d %s", rec.Code, rec.Body.String())
	}
	if action := digStr(t, hinted, "agent", "step", "action"); action != "give_hint" {
		t.Errorf("缺少必需材料时请求提示仍应给出 give_hint，实际 %s", action)
	}
	if executed, _ := dig(hinted, "agent", "executed").(bool); !executed {
		t.Error("提示动作应已执行")
	}
}
