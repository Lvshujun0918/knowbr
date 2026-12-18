package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"knowbr/server/internal/api"
	"knowbr/server/internal/services"
	"knowbr/server/internal/store"
)

func mockCapabilityLLM(t *testing.T) (*httptest.Server, *services.LLMClient) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(raw, &req)
		system := ""
		if len(req.Messages) > 0 {
			system = req.Messages[0].Content
		}
		var content string
		switch {
		case strings.Contains(system, "证据抽取助手"):
			content = `{
				"title": "社区花园土壤湿度调查",
				"profile": "generic",
				"goal": "了解小区内不同位置土壤湿度的差异",
				"coreClaim": "不同采样点的土壤湿度存在差异。",
				"method": "在 6 个采样点分别于早晨与傍晚测量，每个点测 3 次。",
				"data": "6 个采样点，早晨与傍晚各测 3 次。",
				"keyResults": [{"label": "北门花坛早晨湿度", "value": "38.2", "quote": "北门花坛 | 38.2 | 31.5", "section": "结果"}],
				"limitations": ["样本点较少"],
				"openQuestions": ["尚未考虑降雨影响"],
				"evidenceTypes": [{"code": "measurement_table", "label": "测量数据表"}],
				"artifacts": ["湿度对比表"],
				"claims": [{"text": "不同位置湿度不同", "quote": "不同位置土壤湿度的差异", "section": "研究目标"}],
				"fieldAnchors": {"goal": {"section": "研究目标", "quote": "了解小区内不同位置土壤湿度的差异"}}
			}`
		case strings.Contains(system, "学习诊断助手"):
			content = `{
				"mainIssue": "学生引用了表格数值支持判断，但尚未说明结论的测量条件与样本局限。",
				"reasoning": "解释能对应报告中的采样点与数值，属于有依据的初步判断，但证据边界还需要补充。",
				"nextStep": "请说明这些测量值的条件与样本量对结论的限制。",
				"teacherIntervention": false,
				"teacherReason": "",
				"categories": ["boundary"],
				"primaryCategory": "boundary",
				"claims": [{
					"quote": "我认为早晨的土壤湿度更高",
					"knowledgePoint": "证据边界与测量条件",
					"status": "partial",
					"judgment": "能引用报告数值支持结论，但未说明局限。",
					"reason": "解释引用了采样点数据，但没有讨论样本量与测量条件。",
					"evidence": "报告写明在 6 个采样点各测 3 次。",
					"evidenceBoundary": "结论只在本次调查范围内成立。",
					"nextQuestion": "这些数据能支持多大的范围？"
				}]
			}`
		case strings.Contains(system, "只回答与当前实验任务相关的问题"):
			content = "早晨的土壤湿度更高，因为北门花坛早晨 38.2、傍晚 31.5。"
		case strings.Contains(system, "辅导助教") && strings.Contains(system, "分层提示"):
			content = `{"targetClaimId":"llm-c1","targetKnowledge":"证据边界与测量条件","content":"报告表格里早晨与傍晚的湿度数据有什么差异？","why":"先引导你观察表格里的数值差异。"}`
		case strings.Contains(system, "实验学习反馈助手"):
			content = `{
				"progress": "improved",
				"feedback": "这次补充了 38.2 与 31.5 的具体对比，并指出结论只基于 6 个采样点，比上一次更完整。",
				"points": ["补充了数值对比", "说明了采样点局限"],
				"addedPoints": ["引用北门花坛 38.2 与 31.5 的对比"],
				"stillMissing": ["尚未讨论降雨等混杂因素"],
				"teacherIntervention": false,
				"teacherReason": ""
			}`
		case strings.Contains(system, "迁移测试命题助手"):
			content = `{
				"taskType":"generic",
				"topic":"图书馆座位利用率调查",
				"scenario":"图书馆座位测量",
				"knowledgePoint":"调查结论的边界",
				"context":"某图书馆在不同楼层各选 4 个区域，分别在工作日上午与下午记录座位使用数量。",
				"question":"根据这些记录，如何判断上午与下午的座位利用率差异？请说明需要的证据与结论边界。",
				"requiredData":["每层 4 个区域、上午与下午各一次记录"],
				"answerRequirement":"说明比较方式、数据条件与结论适用范围。",
				"maxScore":6,
				"rubric":[
					{"code":"goal","title":"明确比较目标与数据条件","maxScore":2,"keywords":["比较","条件","楼层"]},
					{"code":"metric","title":"选择合适的比较指标","maxScore":2,"keywords":["利用率","比例"]},
					{"code":"action","title":"说明结论边界与检查","maxScore":2,"keywords":["边界","样本","复核"]}
				],
				"referenceAnswer":"应比较同一区域的上午与下午利用率，说明楼层与时间段条件，并指出样本量与重复测量限制了结论范围。",
				"expectedPoints":["说明比较对象与数据条件","指出样本量与范围限制"],
				"selectionReason":"针对证据边界与测量条件生成新情境。"
			}`
		case strings.Contains(system, "迁移测试评分助手"):
			content = `{
				"dimensions":[
					{"code":"goal","score":2,"reason":"说明了比较对象与楼层条件。","evidenceQuote":"我会先确认"},
					{"code":"metric","score":1,"reason":"提到利用率但没有说明计算方式。","evidenceQuote":"利用率"},
					{"code":"action","score":1,"reason":"提到样本局限但没有给出复核办法。","evidenceQuote":"样本"}
				],
				"missingPoints":["缺少利用率计算方式与复核办法"],
				"summary":"能说明比较条件与样本局限，仍需补充指标计算与复核步骤。"
			}`
		case strings.Contains(system, "面向教师的简要反馈"):
			content = "学生能够引用报告中的测量数据说明判断，并补充样本数量带来的局限；后续可继续练习测量条件与证据边界的表达，再接迁移任务。"
		default:
			content = "{}"
		}
		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			runes := []rune(content)
			mid := len(runes) / 2
			if mid == 0 {
				mid = len(runes)
			}
			for _, part := range []string{string(runes[:mid]), string(runes[mid:])} {
				if part == "" {
					continue
				}
				delta, _ := json.Marshal(map[string]any{
					"choices": []map[string]any{{"delta": map[string]string{"content": part}}},
				})
				fmt.Fprintf(w, "data: %s\n\n", delta)
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":8,\"total_tokens\":20}}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		payload := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"role": "assistant", "content": content}},
			},
			"usage": map[string]int{"prompt_tokens": 12, "completion_tokens": 8, "total_tokens": 20},
		}
		body, _ := json.Marshal(payload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	client := services.NewLLMClient(services.LLMConfig{
		Enabled: true, BaseURL: srv.URL, APIKey: "test-key", Model: "mock-model", Timeout: 5 * time.Second,
	})
	return srv, client
}

func newLLMTestHandler(t *testing.T, client *services.LLMClient) http.Handler {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "llm.db"))
	if err != nil {
		t.Fatalf("打开数据库失败：%v", err)
	}
	srv := api.NewServer(st, api.Config{Version: "test", MaterialDir: filepath.Join(dir, "materials")}, client)
	return srv.Router()
}

// 配置大模型时，证据抽取、诊断、提示、修正、迁移出题/评分与摘要增强都走模型能力，
// 并作为 capability 运行计入智能体运行质量；未作答前不泄露模型生成的参考答案。
func TestLLMDeepChatFlowRecordsCapabilityRuns(t *testing.T) {
	t.Setenv("ZXQ_AGENT_ENGINES", "rule")
	mockSrv, client := mockCapabilityLLM(t)
	defer mockSrv.Close()
	h := newLLMTestHandler(t, client)

	rec, body := uploadFileBytes(t, h, "soil_report.md", []byte(testReportMarkdown))
	if rec.Code != http.StatusOK {
		t.Fatalf("上传材料失败：%d %s", rec.Code, rec.Body.String())
	}
	if got := digStr(t, body, "material", "evidence", "extractionSource"); got != "llm" {
		t.Fatalf("证据卡应由大模型抽取，实际 %q：%s", got, rec.Body.String())
	}
	if got := digStr(t, body, "material", "evidence", "extractionPrompt"); !strings.Contains(got, "evidence_extract") {
		t.Errorf("证据卡应记录提示版本：%q", got)
	}
	matID := digStr(t, body, "material", "id")
	rec, created := do(t, h, http.MethodPost, "/api/materials/"+matID+"/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("创建会话失败：%d %s", rec.Code, rec.Body.String())
	}
	sessionID := digStr(t, created, "session", "id")

	rec, first := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat", map[string]any{
		"message": "我认为早晨的土壤湿度更高，因为报告表格里北门花坛早晨 38.2、傍晚 31.5，说明早晨湿度更高。",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("首条对话失败：%d %s", rec.Code, rec.Body.String())
	}
	if got := digStr(t, first, "session", "diagnosis", "source"); got != "llm" {
		t.Errorf("学生首条解释后诊断应标记为 llm，实际 %q", got)
	}
	if claims := digList(t, first, "session", "diagnosis", "claims"); len(claims) == 0 {
		t.Fatal("诊断应包含模型核对后的逐条主张")
	}

	rec, hinted := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{"action": "hint"})
	if rec.Code != http.StatusOK {
		t.Fatalf("请求提示失败：%d %s", rec.Code, rec.Body.String())
	}
	hintMsg := findMessage(digList(t, hinted, "messages"), "hint")
	if hintMsg == nil {
		t.Fatal("应出现提示卡")
	}
	if content := digStr(t, hintMsg, "content"); !strings.Contains(content, "湿度数据有什么差异") {
		t.Errorf("提示正文应来自大模型：%q", content)
	}

	rec, revised := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{
		"action":  "revision",
		"content": "我重新看了报告：早晨测量值整体高于傍晚，例如北门花坛 38.2 高于 31.5，所以我认为早晨湿度更高；但这个结论只基于 6 个采样点。",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("提交修正失败：%d %s", rec.Code, rec.Body.String())
	}
	revMsg := findMessage(digList(t, revised, "messages"), "revision")
	if revMsg == nil {
		t.Fatal("应出现修正反馈卡")
	}
	if payload, ok := revMsg["payload"].(map[string]any); ok {
		if rev, ok := payload["revision"].(map[string]any); ok {
			if got, _ := rev["source"].(string); got != "llm" {
				t.Errorf("修正分析应来自大模型，实际 %q", got)
			}
		}
	}

	rec, transferred := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{"action": "transfer"})
	if rec.Code != http.StatusOK {
		t.Fatalf("进入迁移测试失败：%d %s", rec.Code, rec.Body.String())
	}
	tq := findMessage(digList(t, transferred, "messages"), "transfer_question")
	if tq == nil {
		t.Fatal("应出现迁移题卡片")
	}
	if ref, _ := dig(tq, "payload", "referenceAnswer").(string); ref != "" {
		t.Errorf("作答前迁移题卡片不应返回参考答案：%q", ref)
	}
	if ref, _ := dig(transferred, "session", "transfer", "referenceAnswer").(string); ref != "" {
		t.Errorf("作答前会话状态也不应泄露参考答案：%q", ref)
	}
	if got := digStr(t, tq, "payload", "source"); got != "llm_generated" {
		t.Errorf("迁移题应标记为模型生成，实际 %q", got)
	}

	rec, scored := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{
		"action": "transfer_answer",
		"answer": "我会先确认楼层与时间段的条件，再看利用率比例，并说明样本范围限制。",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("提交迁移答案失败：%d %s", rec.Code, rec.Body.String())
	}
	tr := findMessage(digList(t, scored, "messages"), "transfer_result")
	if tr == nil {
		t.Fatal("应出现迁移评分卡")
	}
	if got := digStr(t, tr, "payload", "scoringSource"); got != "llm" {
		t.Errorf("迁移评分应来自大模型，实际 %q", got)
	}
	if ref, _ := dig(tr, "payload", "referenceAnswer").(string); ref == "" {
		t.Error("作答后应展示参考答案")
	}
	if score := digNum(t, scored, "session", "transferScore"); score != 4 {
		t.Errorf("迁移得分应按模型维度之和为 4，实际 %v", score)
	}

	rec, done := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{"action": "complete"})
	if rec.Code != http.StatusOK {
		t.Fatalf("完成学习失败：%d %s", rec.Code, rec.Body.String())
	}
	if findMessage(digList(t, done, "messages"), "summary") == nil {
		t.Fatal("应出现学习反馈卡")
	}

	// 会话运行记录应包含模型能力调用与决策运行。
	rec, runsBody := do(t, h, http.MethodGet, "/api/sessions/"+sessionID+"/agent/runs?limit=100", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("读取运行记录失败：%d", rec.Code)
	}
	actions := map[string]int{}
	llmRuns := 0
	for _, raw := range digList(t, runsBody, "runs") {
		run := raw.(map[string]any)
		action, _ := run["action"].(string)
		actions[action]++
		if run["engine"] == "llm" {
			llmRuns++
			if kind, _ := run["kind"].(string); kind != "capability" {
				t.Errorf("llm 运行应标记为 capability：%v", run)
			}
			if run["totalTokens"] != float64(20) {
				t.Errorf("能力运行应记录 token：%v", run["totalTokens"])
			}
		}
	}
	for _, want := range []string{"analyze_diagnosis", "generate_hint", "assess_revision", "generate_transfer", "score_transfer", "enhance_summary"} {
		if actions[want] == 0 {
			t.Errorf("运行记录缺少模型能力动作 %s：%v", want, actions)
		}
	}
	if llmRuns < 6 {
		t.Errorf("完整流程应至少有 6 次模型能力运行，实际 %d", llmRuns)
	}

	// 教师视图运行质量统计包含模型能力运行与上传阶段的证据抽取。
	rec, overview := do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("读取教师视图失败：%d", rec.Code)
	}
	byEngine, _ := dig(overview, "agentQuality", "byEngine").(map[string]any)
	if llm := byEngine["llm"]; llm == nil || llm.(float64) < 7 {
		t.Errorf("引擎分布应包含模型能力运行：%v", byEngine)
	}
	if fallback := digNum(t, overview, "agentQuality", "fallbackRuns"); fallback != 0 {
		t.Errorf("全部能力成功时不应计入回退：%v", fallback)
	}
	if tokens := digNum(t, overview, "agentQuality", "totalTokens"); tokens < 140 {
		t.Errorf("运行质量应累计模型能力 token，实际 %v", tokens)
	}
}
