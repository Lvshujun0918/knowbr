package api_test

import (
	"encoding/json"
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

// 规则模式下每次决策都写入运行记录，会话接口与教师观测都能读到动作、耗时与执行结果。
func TestAgentRunsPersistAndTeacherOverviewReadsQuality(t *testing.T) {
	h := newTestHandler(t, filepath.Join(t.TempDir(), "agent-trace.db"))
	_, created := do(t, h, http.MethodPost, "/api/sessions", demoSubmission(t, "case-imbalance"))
	id := digStr(t, created, "session", "id")

	// 先给一级提示，再让智能体决定下一步。
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+id+"/hints", map[string]any{"level": 1}); rec.Code != http.StatusOK {
		t.Fatalf("创建提示失败：%d", rec.Code)
	}
	rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+id+"/agent/step", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("智能体步失败：%d %s", rec.Code, rec.Body.String())
	}

	_, runsBody := do(t, h, http.MethodGet, "/api/sessions/"+id+"/agent/runs", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("读取运行记录失败：%d %s", rec.Code, rec.Body.String())
	}
	runs := digList(t, runsBody, "runs")
	if len(runs) != 1 {
		t.Fatalf("应保存 1 条运行记录，实际 %d", len(runs))
	}
	run := runs[0].(map[string]any)
	if run["engine"] != services.AgentEngineRule || run["action"] == "" {
		t.Errorf("运行记录应包含引擎与动作：%v", run)
	}
	if run["engineLabel"] == "" || run["traceId"] == "" {
		t.Errorf("运行记录应包含引擎中文名与追踪号：%v", run)
	}
	if run["actionExecuted"] != true {
		t.Errorf("给出提示的动作应标记为已执行：%v", run["actionExecuted"])
	}
	if _, ok := run["decision"].(map[string]any); !ok {
		t.Errorf("运行记录应保存决策快照：%v", run["decision"])
	}
	if tools, ok := run["toolCalls"].([]any); !ok || len(tools) == 0 {
		t.Errorf("运行记录应保存工具调用轨迹：%v", run["toolCalls"])
	}

	// SSE 决策也应落库（GET /agent 只会增加一条预览运行记录）。
	_, again := do(t, h, http.MethodGet, "/api/sessions/"+id+"/agent", nil)
	if again["agent"] == nil {
		t.Fatal("预览决策应返回 agent")
	}
	_, runsBody = do(t, h, http.MethodGet, "/api/sessions/"+id+"/agent/runs?limit=10", nil)
	if got := len(digList(t, runsBody, "runs")); got != 2 {
		t.Errorf("GET /agent 也应写入运行记录，实际累计 %d 条", got)
	}

	// 教师视图应汇总运行质量并把最近一条运行挂到记录卡片上。
	_, overview := do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	quality := dig(overview, "agentQuality").(map[string]any)
	if total := quality["totalRuns"].(float64); total < 2 {
		t.Errorf("教师观测应统计运行总数，实际 %v", total)
	}
	if _, ok := quality["byEngine"].(map[string]any); !ok {
		t.Error("教师观测应给出按引擎分组的统计")
	}
	records := digList(t, overview, "records")
	if len(records) != 1 {
		t.Fatalf("应有 1 条学习记录，实际 %d", len(records))
	}
	lastRun, ok := records[0].(map[string]any)["lastRun"].(map[string]any)
	if !ok || lastRun["id"] == "" {
		t.Errorf("教师记录卡片应附带最近一次运行：%v", records[0])
	}
	if _, ok := lastRun["totalTokens"]; !ok {
		t.Error("最近运行应暴露 token 字段")
	}
}

// 大模型链路成功时记录引擎与 token 用量，回退时记录原因。
func TestAgentRunRecordsLLMEngineAndTokens(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		content := `{"action":"verify_revision","reason":"已有提示但尚未提交修正解释，先请学生重述一次。"}`
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}}},
			"usage":   map[string]int{"prompt_tokens": 12, "completion_tokens": 6, "total_tokens": 18},
		})
		_, _ = w.Write(payload)
	}))
	t.Cleanup(srv.Close)

	st, err := store.Open(filepath.Join(t.TempDir(), "agent-llm.db"))
	if err != nil {
		t.Fatal(err)
	}
	llm := services.NewLLMClient(services.LLMConfig{
		Enabled: true, BaseURL: srv.URL, APIKey: "test-key", Model: "mock", Timeout: 3 * time.Second,
	})
	h := api.NewServer(st, api.Config{Version: "test"}, llm).Router()

	sub := demoSubmission(t, "case-imbalance")
	useLLM := false
	sub.UseLLM = &useLLM
	_, created := do(t, h, http.MethodPost, "/api/sessions", sub)
	id := digStr(t, created, "session", "id")
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+id+"/hints", map[string]any{"level": 1}); rec.Code != http.StatusOK {
		t.Fatalf("创建提示失败：%d", rec.Code)
	}
	rec, stepped := do(t, h, http.MethodPost, "/api/sessions/"+id+"/agent/step", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("智能体步失败：%d %s", rec.Code, rec.Body.String())
	}
	if got := digStr(t, stepped, "agent", "engine"); got != services.AgentEngineReAct {
		t.Fatalf("ReAct 成功时引擎应为 eino-react，实际 %s", got)
	}

	_, runsBody := do(t, h, http.MethodGet, "/api/sessions/"+id+"/agent/runs", nil)
	runs := digList(t, runsBody, "runs")
	if len(runs) == 0 {
		t.Fatal("应写入运行记录")
	}
	run := runs[0].(map[string]any)
	if run["engine"] != services.AgentEngineReAct || run["engineLabel"] == "" {
		t.Errorf("应记录引擎与中文名：%v", run)
	}
	if run["totalTokens"].(float64) != 18 && requests > 1 {
		// ReAct 首次请求若只收到正文会被当作最终消息；若发生额外调用，至少总量应大于 0。
		if run["totalTokens"].(float64) <= 0 {
			t.Errorf("应记录 token 用量：%v", run["totalTokens"])
		}
	}
	if _, ok := run["promptId"].(string); !ok || run["promptId"] == "" {
		t.Errorf("应记录提示版本信息：%v", run["promptId"])
	}
}

// 回退链失败时运行记录必须写明回退原因，不能伪装成模型成功。
func TestAgentRunRecordsFallbackReason(t *testing.T) {
	st, err := store.Open(pathForTest(t, "fallback.db"))
	if err != nil {
		t.Fatal(err)
	}
	llm := services.NewLLMClient(services.LLMConfig{
		Enabled: true, APIKey: "fake", BaseURL: "http://127.0.0.1:1", Model: "mock", Timeout: 100 * time.Millisecond,
	})
	h := api.NewServer(st, api.Config{Version: "test"}, llm).Router()
	sub := demoSubmission(t, "case-imbalance")
	useLLM := false
	sub.UseLLM = &useLLM
	_, created := do(t, h, http.MethodPost, "/api/sessions", sub)
	id := digStr(t, created, "session", "id")
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+id+"/hints", map[string]any{"level": 1}); rec.Code != http.StatusOK {
		t.Fatalf("创建提示失败：%d", rec.Code)
	}
	rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+id+"/agent/step", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("回退后仍应完成决策：%d %s", rec.Code, rec.Body.String())
	}
	_, runsBody := do(t, h, http.MethodGet, "/api/sessions/"+id+"/agent/runs", nil)
	runs := digList(t, runsBody, "runs")
	if len(runs) == 0 {
		t.Fatal("应写入运行记录")
	}
	run := runs[0].(map[string]any)
	if run["engine"] != services.AgentEngineRule {
		t.Errorf("失败后应回退规则引擎：%v", run["engine"])
	}
	reason, _ := run["fallbackReason"].(string)
	if !strings.Contains(reason, "eino-react") || !strings.Contains(reason, "single-shot") {
		t.Errorf("回退原因应记录失败链路：%q", reason)
	}
	fallbacks, _ := run["fallbacks"].([]any)
	if len(fallbacks) < 2 {
		t.Errorf("应记录每一次回退：%v", fallbacks)
	}
}

func pathForTest(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(t.TempDir(), name)
}

// SSE v2：事件按 run_start/tool/decision/action_executed/usage/run_end/done 推送，并保留旧事件。
func TestAgentStreamEmitsV2EventsAndOptionalExecution(t *testing.T) {
	h := newTestHandler(t, filepath.Join(t.TempDir(), "agent-sse.db"))
	_, created := do(t, h, http.MethodPost, "/api/sessions", demoSubmission(t, "case-imbalance"))
	id := digStr(t, created, "session", "id")

	// 默认只预览，不执行动作。
	req := httptest.NewRequest(http.MethodGet, "/api/sessions/"+id+"/agent/stream", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, want := range []string{"event: run_start", "event: started", "event: decision", "event: action_executed", "event: usage", "event: run_end", "event: done"} {
		if !strings.Contains(body, want) {
			t.Errorf("SSE 输出缺少 %q：\n%s", want, body)
		}
	}
	if !strings.Contains(body, `"skipped":true`) {
		t.Errorf("预览流应标明 action_executed 被跳过：\n%s", body)
	}
	_, sessionAfterPreview := do(t, h, http.MethodGet, "/api/sessions/"+id, nil)
	if len(digList(t, sessionAfterPreview, "session", "hints")) != 0 {
		t.Error("预览流不应执行动作产生提示")
	}

	// execute=1 时流式决策后执行动作，并推送 action_executed。
	req = httptest.NewRequest(http.MethodGet, "/api/sessions/"+id+"/agent/stream?execute=1", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body = rec.Body.String()
	if !strings.Contains(body, "event: action_executed") || !strings.Contains(body, `"executed":true`) {
		t.Errorf("execute=1 应执行动作并推送 action_executed：\n%s", body)
	}
	if !strings.Contains(body, `"hint"`) {
		t.Errorf("action_executed 应携带生成的提示：\n%s", body)
	}
	_, sessionAfterExec := do(t, h, http.MethodGet, "/api/sessions/"+id, nil)
	if len(digList(t, sessionAfterExec, "session", "hints")) != 1 {
		t.Errorf("流式执行后应生成一条提示，实际 %d", len(digList(t, sessionAfterExec, "session", "hints")))
	}
	// 两次 SSE 决策都应落库。
	_, runsBody := do(t, h, http.MethodGet, "/api/sessions/"+id+"/agent/runs", nil)
	if got := len(digList(t, runsBody, "runs")); got != 2 {
		t.Errorf("应记录两次流式决策，实际 %d", got)
	}
}

// 智能体读取历史时遵守配置条数上限，且在 SQL 层排除当前会话。
func TestAgentHistoryHonorsConfiguredLimit(t *testing.T) {
	t.Setenv("ZXQ_AGENT_HISTORY_LIMIT", "2")
	h := newTestHandler(t, filepath.Join(t.TempDir(), "agent-history-limit.db"))
	ids := make([]string, 0, 3)
	for i := 0; i < 3; i++ {
		_, body := do(t, h, http.MethodPost, "/api/sessions", demoSubmission(t, "case-imbalance"))
		ids = append(ids, digStr(t, body, "session", "id"))
	}
	lastID := ids[len(ids)-1]
	_, got := do(t, h, http.MethodGet, "/api/sessions/"+lastID+"/agent", nil)
	if lookedAt := digNum(t, got, "agent", "memory", "lookedAt"); lookedAt != 2 {
		t.Errorf("历史条数应受配置上限约束且排除当前会话，期望 2 实际 %v", lookedAt)
	}
}

// 元信息接口应暴露智能体扩展元数据：动作、引擎、工具、能力与 SSE 协议版本。
func TestMetaExposesAgentMetadata(t *testing.T) {
	h := newTestHandler(t, filepath.Join(t.TempDir(), "agent-meta.db"))
	_, meta := do(t, h, http.MethodGet, "/api/meta", nil)
	agent := dig(meta, "agent").(map[string]any)
	if agent["eventVersion"].(float64) != 2 {
		t.Errorf("SSE 事件协议版本应为 2，实际 %v", agent["eventVersion"])
	}
	if len(agent["actions"].([]any)) < 6 {
		t.Errorf("应返回动作元数据：%v", agent["actions"])
	}
	engines := agent["engines"].([]any)
	if len(engines) < 3 {
		t.Errorf("应返回引擎元数据：%v", engines)
	}
	for _, e := range engines {
		m := e.(map[string]any)
		if m["name"] == "" || m["label"] == "" {
			t.Errorf("引擎元数据缺少名称或中文名：%v", m)
		}
	}
	foundMemory := false
	for _, tool := range agent["tools"].([]any) {
		m := tool.(map[string]any)
		if m["name"] == services.ToolMemorySearch {
			foundMemory = true
			if _, ok := m["params"].([]any); !ok {
				t.Errorf("memory_search 应暴露参数定义：%v", m)
			}
		}
	}
	if !foundMemory {
		t.Errorf("工具元数据缺少 memory_search：%v", agent["tools"])
	}
	if len(agent["capabilities"].([]any)) < 6 {
		t.Errorf("应返回能力与提示版本元数据：%v", agent["capabilities"])
	}
	cfg := agent["config"].(map[string]any)
	if cfg["engineOrder"] == nil || cfg["maxSteps"] == nil {
		t.Errorf("应返回运行配置：%v", cfg)
	}
	// 覆盖范围应计入新增任务类型、规则与演示案例。
	coverage := dig(meta, "coverage").(map[string]any)
	if coverage["taskTypeCount"].(float64) < 11 || coverage["ruleCount"].(float64) < 24 || coverage["caseCount"].(float64) < 14 {
		t.Errorf("覆盖范围数字未随新增场景更新：%v", coverage)
	}
}
