package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"knowbr/server/internal/content"
)

// 评测 fixture 必须覆盖多个任务类型与学习状态，且编号唯一。
func TestBuildAgentEvalFixturesCoversStates(t *testing.T) {
	fixtures := BuildAgentEvalFixtures()
	if len(fixtures) < 10 {
		t.Fatalf("评测样例过少：%d", len(fixtures))
	}
	ids := map[string]bool{}
	tasks := map[string]bool{}
	states := []string{}
	for _, f := range fixtures {
		if f.ID == "" || f.Name == "" || f.State == "" || f.TaskType == "" {
			t.Errorf("fixture 字段不完整：%+v", f)
		}
		if ids[f.ID] {
			t.Errorf("fixture 编号重复：%s", f.ID)
		}
		ids[f.ID] = true
		tasks[f.TaskType] = true
		states = append(states, f.ID)
	}
	joined := strings.Join(states, ",")
	for _, want := range []string{"missing-evidence", "hint-given", "revision-improved", "revision-no-progress", "no-progress-escalate", "transfer-pending", "training", "architecture", "environment", "regression", "clustering", "pipeline"} {
		if !strings.Contains(joined, want) {
			t.Errorf("fixture 列表缺少状态 %s：%v", want, states)
		}
	}
	for _, code := range []string{
		content.TaskClassification, content.TaskTraining, content.TaskArchitecture,
		content.TaskCodeEnv, content.TaskRegression, content.TaskClustering, content.TaskDataPipeline,
	} {
		if !tasks[code] {
			t.Errorf("fixture 未覆盖任务类型 %s", code)
		}
	}
}

// 未配置大模型时只跑规则引擎，不伪造模型结果，且所有规则决策都通过硬约束校验。
func TestAgentEvalRuleOnlyOffline(t *testing.T) {
	fixtures := BuildAgentEvalFixtures()
	report := RunAgentEval(context.Background(), NewLLMClient(LLMConfig{}), AgentConfig{}, fixtures)
	if !report.RuleOnly {
		t.Fatal("未配置大模型时应标记为 ruleOnly")
	}
	if len(report.Engines) != 1 || report.Engines[0] != AgentEngineRule {
		t.Fatalf("未配置大模型时引擎应只有规则：%v", report.Engines)
	}
	if len(report.Rows) != len(fixtures) {
		t.Fatalf("每个 fixture 应有一行规则结果，want=%d got=%d", len(fixtures), len(report.Rows))
	}
	for _, row := range report.Rows {
		if row.Engine != AgentEngineRule {
			t.Errorf("不应出现模型引擎行：%+v", row)
		}
		if row.Err != "" {
			t.Errorf("规则引擎不应失败：%s: %s", row.FixtureID, row.Err)
			continue
		}
		if !row.AllowedOK {
			t.Errorf("%s 动作不在允许集合内：%s %v", row.FixtureID, row.Action, row.AllowedSet)
		}
		if !row.GroundedOK {
			t.Errorf("%s 未通过数字有据校验：%s", row.FixtureID, row.ValidationError)
		}
	}
	if len(report.Summaries) != 1 || report.Summaries[0].Failed != 0 || report.Summaries[0].FallbackRate != 0 {
		t.Errorf("规则汇总异常：%+v", report.Summaries)
	}
	body := RenderAgentEvalMarkdown(report)
	if !strings.Contains(body, "只运行规则引擎") || !strings.Contains(body, "回退率") {
		t.Errorf("规则模式报告应明确标注并包含汇总指标")
	}
}

// mock 大模型契约测试：离线验证单轮引擎、token 采集、允许集合与数字校验的完整链路。
func TestAgentEvalWithMockLLM(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		content := `{"action":"verify_revision","reason":"学生已有提示但还没有提交修正解释，请先用自己的话重述一次。"}`
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}}},
			"usage":   map[string]int{"prompt_tokens": 4, "completion_tokens": 2, "total_tokens": 6},
		})
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	client := NewLLMClient(LLMConfig{
		Enabled: true, BaseURL: srv.URL, APIKey: "k", Model: "mock", Timeout: 3 * time.Second,
	})
	cfg := AgentConfig{EngineOrder: []string{AgentEngineSingleShot, AgentEngineRule}}
	report := RunAgentEval(context.Background(), client, cfg, BuildAgentEvalFixtures())
	if report.RuleOnly {
		t.Fatal("配置大模型后不应是 ruleOnly")
	}
	singleSucceeded := 0
	for _, row := range report.Rows {
		if row.Engine != AgentEngineSingleShot {
			continue
		}
		if row.Skipped {
			continue
		}
		if row.Err != "" {
			t.Errorf("%s 单轮调用失败：%s", row.FixtureID, row.Err)
			continue
		}
		singleSucceeded++
		if row.Action != AgentVerifyRevision {
			t.Errorf("应按 mock 选择 verify_revision，实际 %s", row.Action)
		}
		if !row.AllowedOK || !row.GroundedOK {
			t.Errorf("mock 决策应通过校验：allowed=%v grounded=%v err=%s", row.AllowedOK, row.GroundedOK, row.ValidationError)
		}
		if row.Usage.TotalTokens != 6 {
			t.Errorf("应采集 mock 的 token 用量 6，实际 %+v", row.Usage)
		}
	}
	if singleSucceeded == 0 {
		t.Fatal("至少应有一个 fixture 触发单轮模型决策")
	}
	foundSummary := false
	for _, s := range report.Summaries {
		if s.Engine == AgentEngineSingleShot {
			foundSummary = true
			if s.Succeeded == 0 || s.TotalTokens == 0 {
				t.Errorf("单轮汇总应包含成功与 token：%+v", s)
			}
		}
	}
	if !foundSummary {
		t.Error("汇总缺少单轮引擎")
	}
	if !strings.Contains(RenderAgentEvalMarkdown(report), "单轮决策") {
		t.Error("报告应包含单轮引擎结果")
	}
}

// 统一校验函数必须拦住越权动作与编造数字。
func TestValidateDecisionRejectsViolations(t *testing.T) {
	in := agentFixture()
	base := DecideNextAction(in)
	good := base
	good.Action = AgentVerifyRevision
	good.Reason = "请先用自己的话重述一次。"
	if err := ValidateDecision(in, base, good); err != nil {
		t.Fatalf("合规决策不应报错：%v", err)
	}
	badAction := good
	badAction.Action = AgentComplete
	if err := ValidateDecision(in, base, badAction); err == nil {
		t.Fatal("不在允许集合内的动作应被拒绝")
	}
	badNumber := good
	badNumber.Reason = "准确率 97% 说明可以进入下一步。"
	if err := ValidateDecision(in, base, badNumber); err == nil {
		t.Fatal("编造数值的理由应被拒绝")
	}
	emptyReason := good
	emptyReason.Reason = "  "
	if err := ValidateDecision(in, base, emptyReason); err == nil {
		t.Fatal("空理由应被拒绝")
	}
}
