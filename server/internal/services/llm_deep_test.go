package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
)

func chatBodyWithUsage(content string, promptTokens, completionTokens int) string {
	payload := map[string]any{
		"choices": []map[string]any{
			{"message": map[string]string{"role": "assistant", "content": content}},
		},
		"usage": map[string]int{
			"prompt_tokens":     promptTokens,
			"completion_tokens": completionTokens,
			"total_tokens":      promptTokens + completionTokens,
		},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

func TestExtractEvidenceWithLLMUsesAnchoredFields(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		out, _ := json.Marshal(map[string]any{
			"title":     "Agentic RAG 人物分析小助手",
			"profile":   "generic",
			"goal":      "构建可运行的 Agentic RAG 人物分析小助手",
			"coreClaim": "RAG 管道能为事实型问题提供可溯源答案。",
			"method":    "滑动窗口分块 + BGE-M3 向量检索 + ChromaDB",
			"data":      "《西游记》全文",
			"keyResults": []map[string]string{{
				"label": "RAG 溯源正确率", "value": "83.3%",
				"quote": "人工核对溯源正确率为 83.3%", "section": "实验结果",
			}},
			"limitations":   []string{"只在《西游记》语料上验证"},
			"openQuestions": []string{"加入重排序模型"},
			"evidenceTypes": []map[string]string{{"code": "rag_qa", "label": "RAG 问答样例"}},
			"artifacts":     []string{"6 组 RAG 问答样例"},
			"claims": []map[string]string{{
				"text": "RAG 提供可溯源答案", "quote": "能够为事实型问题提供可溯源的答案", "section": "核心声明",
			}},
			"fieldAnchors": map[string]map[string]string{
				"goal":      {"section": "实验目标与背景", "quote": "构建一个最小可运行的 Agentic RAG 人物分析小助手"},
				"coreClaim": {"section": "核心声明", "quote": "能够为事实型问题提供可溯源的答案"},
			},
		})
		fmt.Fprint(w, chatBodyWithUsage(string(out), 120, 60))
	})
	defer srv.Close()

	events := []CapabilityEvent{}
	ctx := WithCapabilityObserver(context.Background(), func(ev CapabilityEvent) { events = append(events, ev) })
	card := ExtractEvidenceWithLLM(ctx, client, sampleRAGReport, "浙大人机A_sky_lab6")
	if card.ExtractionSource != "llm" {
		t.Fatalf("证据卡应标记为大模型抽取，实际 %s（%s）", card.ExtractionSource, card.ExtractionNote)
	}
	if card.ExtractionModel != "test-model" || !strings.Contains(card.ExtractionPrompt, "evidence_extract") {
		t.Errorf("应记录模型与提示版本：model=%s prompt=%s", card.ExtractionModel, card.ExtractionPrompt)
	}
	if !strings.Contains(card.Goal, "可运行的 Agentic RAG") || !strings.Contains(card.CoreClaim, "可溯源") {
		t.Errorf("通用字段应优先采用模型抽取：goal=%q coreClaim=%q", card.Goal, card.CoreClaim)
	}
	if !strings.Contains(card.Method, "ChromaDB") || !strings.Contains(card.Data, "西游记") {
		t.Errorf("方法/数据应来自模型抽取：method=%q data=%q", card.Method, card.Data)
	}
	found := false
	for _, kr := range card.KeyResults {
		if strings.Contains(kr.Label, "RAG 溯源正确率") && kr.Value == "83.3%" {
			found = true
			if kr.Quote == "" || kr.Section != "实验结果" {
				t.Errorf("关键结果应保留原文锚点：%+v", kr)
			}
		}
	}
	if !found {
		t.Errorf("应合并模型抽取的关键结果：%+v", card.KeyResults)
	}
	if len(card.Claims) == 0 || card.FieldAnchors["goal"].Quote == "" {
		t.Errorf("应保存核心声明与字段锚点：claims=%v anchors=%v", card.Claims, card.FieldAnchors)
	}
	if len(card.Warnings) != 0 {
		t.Errorf("锚点与数字全部有据时不应有警告：%v", card.Warnings)
	}
	if len(events) != 1 {
		t.Fatalf("应发出 1 次能力观测事件，实际 %d", len(events))
	}
	ev := events[0]
	if ev.Capability != "evidence.extract" || ev.PromptID != PromptEvidenceExtract || ev.Error != "" {
		t.Errorf("能力事件字段不正确：%+v", ev)
	}
	if ev.Usage.PromptTokens != 120 || ev.Usage.CompletionTokens != 60 || ev.DurationMs < 0 {
		t.Errorf("能力事件应带 token 与耗时：%+v", ev)
	}
}

func TestExtractEvidenceWithLLMRejectsFabricatedNumbers(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		out, _ := json.Marshal(map[string]any{
			"goal": "构建 Agentic RAG 助手",
			"keyResults": []map[string]string{
				{"label": "编造准确率", "value": "99.9%", "quote": "模型准确率 99.9%"},
				{"label": "真实正确率", "value": "83.3%", "quote": "人工核对溯源正确率为 83.3%"},
			},
			"limitations": []string{"只在单一语料上验证"},
		})
		fmt.Fprint(w, chatBodyWithUsage(string(out), 10, 10))
	})
	defer srv.Close()
	card := ExtractEvidenceWithLLM(context.Background(), client, sampleRAGReport, "lab6")
	for _, kr := range card.KeyResults {
		if strings.Contains(kr.Value, "99.9") {
			t.Errorf("报告中没有的数值必须被过滤：%+v", kr)
		}
	}
	if len(card.Warnings) == 0 || !strings.Contains(strings.Join(card.Warnings, "；"), "99.9") && !strings.Contains(strings.Join(card.Warnings, "；"), "没有的数值") {
		t.Errorf("应记录被忽略的数字警告：%v", card.Warnings)
	}
	if card.Goal == "" {
		t.Error("其余合法字段仍应保留")
	}
}

func TestExtractEvidenceWithLLMFallsBackToRule(t *testing.T) {
	quickRetry(t)
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"error":{"message":"boom"}}`)
	})
	defer srv.Close()
	events := []CapabilityEvent{}
	ctx := WithCapabilityObserver(context.Background(), func(ev CapabilityEvent) { events = append(events, ev) })
	card := ExtractEvidenceWithLLM(ctx, client, sampleRAGReport, "lab6")
	ruleCard := ExtractEvidence(sampleRAGReport, "lab6")
	if card.ExtractionSource != "rule" {
		t.Errorf("模型失败时应回退规则版本，实际 %s", card.ExtractionSource)
	}
	if card.CoreClaim != ruleCard.CoreClaim || len(card.KeyResults) != len(ruleCard.KeyResults) {
		t.Error("回退时应返回规则抽取结果")
	}
	if len(events) == 0 || events[0].Error == "" {
		t.Errorf("失败也应发出带错误的观测事件：%+v", events)
	}
}

func TestAnalyzeDiagnosisWithLLMUsesEvidenceAndClaims(t *testing.T) {
	in := demoInput(t)
	base := Diagnose(in)
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		out, _ := json.Marshal(map[string]any{
			"mainIssue":           "只用整体准确率（90%）评价模型，忽略了类别 B、C 的召回率问题。",
			"reasoning":           "整体准确率被多数类主导，不能说明少数类识别能力。",
			"nextStep":            "请逐类计算召回率，并结合任务目标判断模型是否可用。",
			"teacherIntervention": true,
			"teacherReason":       "学生把准确率当作模型可用的唯一依据，需要教师确认是否理解类别不平衡。",
			"categories":          []string{"interpretation", "metric_selection"},
			"primaryCategory":     "interpretation",
			"claims": []map[string]any{{
				"quote": "我的模型准确率达到 90%", "knowledgePoint": "类别不平衡下的指标选择",
				"status": "partial", "judgment": "只引用整体准确率，没有讨论少数类召回。",
				"reason":           "类别分布不均衡时整体准确率会被多数类主导。",
				"evidence":         "提交的矩阵显示少数类召回为 0。",
				"evidenceBoundary": "结论只针对当前矩阵与解释。",
				"nextQuestion":     "请计算类别 B、C 的召回率。",
			}},
		})
		fmt.Fprint(w, chatBodyWithUsage(string(out), 80, 40))
	})
	defer srv.Close()
	diag, err := AnalyzeDiagnosisWithLLM(context.Background(), client, base, in)
	if err != nil {
		t.Fatalf("合规诊断不应失败：%v", err)
	}
	if diag.Source != "llm" || !diag.LLMUsed {
		t.Errorf("应标记为大模型诊断：source=%s llmUsed=%v", diag.Source, diag.LLMUsed)
	}
	if len(diag.Claims) != 1 || diag.Claims[0].ID != "llm-c1" || diag.Claims[0].Status != ClaimPartial {
		t.Errorf("应回写通过校验的逐条主张：%+v", diag.Claims)
	}
	if diag.Claims[0].StatusLabel != "部分掌握" {
		t.Errorf("主张状态应带中文标签：%q", diag.Claims[0].StatusLabel)
	}
	if !diag.TeacherIntervention || diag.TeacherReason == "" {
		t.Error("应保留模型给出的教师介入判断")
	}
	if len(diag.Categories) != 2 || diag.PrimaryCategory != "interpretation" {
		t.Errorf("类别应来自模型且经枚举校验：%v / %s", diag.Categories, diag.PrimaryCategory)
	}
	if diag.PrimaryArchetype != base.PrimaryArchetype || diag.TaskType != base.TaskType {
		t.Error("规则库命中的任务类型与典型误区应保持规则基线")
	}
}

func TestAnalyzeDiagnosisWithLLMRejectsFabricatedNumbers(t *testing.T) {
	in := demoInput(t)
	base := Diagnose(in)
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, chatJSON(t, map[string]any{
			"mainIssue": "准确率 77% 忽略了少数类。", "reasoning": "理由。", "nextStep": "下一步。",
			"claims": []map[string]any{{"quote": "我的模型准确率达到 90%", "knowledgePoint": "指标", "status": "partial", "judgment": "判断"}},
		}))
	})
	defer srv.Close()
	if _, err := AnalyzeDiagnosisWithLLM(context.Background(), client, base, in); err == nil {
		t.Fatal("主要问题里编造数字应被拒绝")
	}
}

// 引用不精确或状态写法不规范属于局部问题：丢弃该条主张并沿用规则基线，不整条回退。
func TestAnalyzeDiagnosisWithLLMSalvagesInvalidClaims(t *testing.T) {
	in := demoInput(t)
	base := Diagnose(in)
	cases := []struct {
		name string
		out  map[string]any
	}{
		{"引用不在原话", map[string]any{
			"mainIssue": "问题。", "reasoning": "理由。", "nextStep": "下一步。",
			"claims": []map[string]any{{"quote": "学生没说过这句话", "knowledgePoint": "指标", "status": "partial", "judgment": "判断"}},
		}},
		{"非法状态", map[string]any{
			"mainIssue": "问题。", "reasoning": "理由。", "nextStep": "下一步。",
			"claims": []map[string]any{{"quote": "我的模型准确率达到 90%", "knowledgePoint": "指标", "status": "unknown", "judgment": "判断"}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, chatJSON(t, tc.out))
			})
			defer srv.Close()
			diag, err := AnalyzeDiagnosisWithLLM(context.Background(), client, base, in)
			if err != nil {
				t.Fatalf("局部主张不合规不应导致整条回退：%v", err)
			}
			if diag.Source != "llm" || diag.MainIssue != "问题。" {
				t.Errorf("应保留模型给出的主要问题并标记 llm：%+v", diag)
			}
			if len(diag.Claims) != len(base.Claims) {
				t.Errorf("主张应沿用规则基线：got=%d base=%d", len(diag.Claims), len(base.Claims))
			}
		})
	}
}

// 单个字段缺失时用规则基线补齐，其余模型字段照常采用。
func TestAnalyzeDiagnosisWithLLMFillsMissingFieldFromBaseline(t *testing.T) {
	in := demoInput(t)
	base := Diagnose(in)
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, chatJSON(t, map[string]any{"mainIssue": "模型改写的主要问题"}))
	})
	defer srv.Close()
	diag, err := AnalyzeDiagnosisWithLLM(context.Background(), client, base, in)
	if err != nil {
		t.Fatalf("缺失字段应回填基线而不是整条回退：%v", err)
	}
	if diag.MainIssue != "模型改写的主要问题" {
		t.Errorf("应保留模型给出的字段：%q", diag.MainIssue)
	}
	if diag.Reasoning != base.Reasoning || diag.NextStep != base.NextStep {
		t.Error("缺失字段应沿用规则基线")
	}
	if diag.Source != "llm" {
		t.Errorf("应标记 llm：%s", diag.Source)
	}
}

// 模型轻微改写学生原话（标点/少量字词差异）时仍按有效主张接受。
func TestAnalyzeDiagnosisWithLLMAcceptsParaphrasedQuote(t *testing.T) {
	in := demoInput(t)
	base := Diagnose(in)
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, chatJSON(t, map[string]any{
			"mainIssue": "问题。", "reasoning": "理由。", "nextStep": "下一步。",
			"claims": []map[string]any{{
				"quote": "我的模型准确率达到90，效果很好", "knowledgePoint": "指标", "status": "部分掌握",
				"judgment": "判断", "nextQuestion": "你怎么看？",
			}},
		}))
	})
	defer srv.Close()
	diag, err := AnalyzeDiagnosisWithLLM(context.Background(), client, base, in)
	if err != nil {
		t.Fatalf("改写过的原话应宽容匹配：%v", err)
	}
	if len(diag.Claims) == 0 || diag.Claims[0].Status != ClaimPartial {
		t.Errorf("应接受轻微改写的引用并归一状态：%+v", diag.Claims)
	}
}

func TestGenerateHintWithLLMPlansTargetClaim(t *testing.T) {
	req, base := hintFixture()
	req.Diagnosis.Claims = []Claim{{ID: "c1", KnowledgePoint: "类别不平衡下的召回率", Status: ClaimPartial}}
	req.LatestClaims = req.Diagnosis.Claims
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]string{
			"targetClaimId":   "c1",
			"targetKnowledge": "类别不平衡下的召回率",
			"content":         "先看混淆矩阵里 B 类样本被预测成了哪一类？",
			"why":             "针对尚未解决的少数类召回问题，先引导你观察错误去向。",
		})))
	})
	defer srv.Close()
	events := []CapabilityEvent{}
	ctx := WithCapabilityObserver(context.Background(), func(ev CapabilityEvent) { events = append(events, ev) })
	got, err := GenerateHintWithLLM(ctx, client, req, base)
	if err != nil {
		t.Fatalf("合规提示不应失败：%v", err)
	}
	if got.Source != HintSourceLLM || got.TargetKnowledge != "类别不平衡下的召回率" || got.AddressesClaim != "c1" {
		t.Errorf("应回写模型选择的知识点与主张：%+v", got)
	}
	if got.Content == base.Content || !strings.Contains(got.Content, "？") {
		t.Errorf("提示正文应来自模型且一级提示为问句：%q", got.Content)
	}
	if len(events) != 1 || events[0].Capability != "hint.generate" || events[0].PromptID != PromptHintGenerate {
		t.Errorf("应记录 hint.generate 能力事件：%+v", events)
	}
}

func TestGenerateHintWithLLMRejectsLeakageAndFabricatedNumbers(t *testing.T) {
	req, base := hintFixture()
	req.Diagnosis.Claims = []Claim{{ID: "c1", KnowledgePoint: "类别不平衡下的召回率", Status: ClaimPartial}}
	cases := []map[string]string{
		{"content": "准确率只有 0.42，请先看 B 类？", "targetKnowledge": "召回率"},
		{"content": "先做一次梯度裁剪，再看 B 类召回率是多少？", "targetKnowledge": "召回率"},
	}
	for i, payload := range cases {
		client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(chatJSON(t, payload)))
		})
		_, err := GenerateHintWithLLM(context.Background(), client, req, base)
		srv.Close()
		if err == nil {
			t.Errorf("用例 %d 的不合规提示应被拒绝", i)
		}
	}
}

// 一级提示缺少问号时不回退：程序补齐问句并保留模型内容。
func TestGenerateHintWithLLMRepairsMissingQuestionMark(t *testing.T) {
	req, base := hintFixture()
	req.Diagnosis.Claims = []Claim{{ID: "c1", KnowledgePoint: "类别不平衡下的召回率", Status: ClaimPartial}}
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]string{
			"content": "你应该直接计算召回率再重新评估模型。", "targetKnowledge": "召回率",
		})))
	})
	defer srv.Close()
	got, err := GenerateHintWithLLM(context.Background(), client, req, base)
	if err != nil {
		t.Fatalf("缺少问号应自动补齐而不是回退：%v", err)
	}
	if got.Source != HintSourceLLM || !strings.ContainsAny(got.Content, "？?") {
		t.Errorf("应保留模型提示并补齐问句：%+v", got)
	}
}

func TestAnalyzeRevisionWithLLMJudgesProgress(t *testing.T) {
	req := RevisionRequest{
		Content:            "我重新看了报告：早晨测量值整体高于傍晚，例如北门花坛 38.2 高于 31.5，所以我认为早晨湿度更高；但这个结论只基于 6 个采样点。",
		InitialExplanation: "我认为早晨的土壤湿度更高，因为报告表格里北门花坛早晨 38.2、傍晚 31.5。",
		TaskType:           content.TaskGeneric,
		Diagnosis:          Diagnosis{TaskType: content.TaskGeneric, MainIssue: "结论缺少对采样局限的说明。"},
		State:              models.HintState{NextLevel: 1, MaxLevel: 3, NoProgressRounds: 1},
	}
	base := AnalyzeRevision(req)
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		out, _ := json.Marshal(map[string]any{
			"progress":     "improved",
			"feedback":     "这次补充了北门花坛 38.2 与 31.5 的对比，并指出只基于 6 个采样点，有推进。",
			"points":       []string{"补充了具体数值对比", "指出采样点较少的局限"},
			"addedPoints":  []string{"引用北门花坛 38.2 与 31.5 的对比"},
			"stillMissing": []string{"尚未讨论降雨等混杂因素"},
		})
		fmt.Fprint(w, chatBodyWithUsage(string(out), 70, 35))
	})
	defer srv.Close()
	res, err := AnalyzeRevisionWithLLM(context.Background(), client, req, base)
	if err != nil {
		t.Fatalf("合规修正分析不应失败：%v", err)
	}
	if res.Revision.Source != "llm" || res.Revision.Progress != "improved" || !res.Improved {
		t.Errorf("应标记模型判断的 improved：%+v", res.Revision)
	}
	if res.State.NoProgressRounds != 0 {
		t.Errorf("有进展时应清零连续无进展轮次，实际 %d", res.State.NoProgressRounds)
	}
	if len(res.Revision.AddressedKeywords) == 0 || len(res.Revision.MissingKeywords) == 0 || len(res.Revision.Points) == 0 {
		t.Errorf("应记录新增点、缺失点与依据：%+v", res.Revision)
	}
}

func TestAnalyzeRevisionWithLLMKeepsNoProgressGuard(t *testing.T) {
	req := RevisionRequest{
		Content:            "我觉得还是早晨湿度更高。",
		InitialExplanation: "我认为早晨湿度更高。",
		TaskType:           content.TaskGeneric,
		Diagnosis:          Diagnosis{TaskType: content.TaskGeneric, MainIssue: "结论缺少依据。"},
		State:              models.HintState{NextLevel: 1, MaxLevel: 3, NoProgressRounds: 1},
	}
	base := AnalyzeRevision(req)
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]any{
			"progress": "none", "feedback": "这次解释没有新增可核查的证据点。",
			"points": []string{"没有新增证据"}, "addedPoints": []string{}, "stillMissing": []string{"仍需引用数值与样本量"},
		})))
	})
	defer srv.Close()
	res, err := AnalyzeRevisionWithLLM(context.Background(), client, req, base)
	if err != nil {
		t.Fatalf("合规输出不应失败：%v", err)
	}
	if res.State.NoProgressRounds != 2 || !res.State.TeacherIntervention {
		t.Errorf("连续无进展计数与教师介入阈值仍应由程序维护：%+v", res.State)
	}
	if !strings.Contains(res.Revision.Feedback, "教师") {
		t.Errorf("达到阈值后反馈应提示教师介入：%q", res.Revision.Feedback)
	}
}

// 进度中文写法、超长反馈与缺少分点都按软偏差处理：归一/截断/补齐，不整条回退。
func TestAnalyzeRevisionWithLLMNormalizesSoftIssues(t *testing.T) {
	req := RevisionRequest{Content: "我补充了采样点说明。", InitialExplanation: "原始解释。", TaskType: content.TaskGeneric}
	base := AnalyzeRevision(req)
	longFeedback := strings.Repeat("这次补充了采样点说明，", 120)
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, chatJSON(t, map[string]any{
			"progress": "有进展", "feedback": longFeedback,
			"points": []string{}, "addedPoints": []string{}, "stillMissing": []string{"仍需补充数值"},
		}))
	})
	defer srv.Close()
	res, err := AnalyzeRevisionWithLLM(context.Background(), client, req, base)
	if err != nil {
		t.Fatalf("软偏差不应触发回退：%v", err)
	}
	if res.Revision.Source != "llm" || res.Revision.Progress != "improved" {
		t.Errorf("应归一中文进度为 improved：%+v", res.Revision)
	}
	if n := len([]rune(res.Revision.Feedback)); n > 700 {
		t.Errorf("超长反馈应截断到 700 字内，实际 %d", n)
	}
	if len(res.Revision.Points) == 0 {
		t.Error("缺少分点时应自动补一条兜底说明")
	}
}

func TestAnalyzeRevisionWithLLMRejectsFabricatedNumbers(t *testing.T) {
	req := RevisionRequest{Content: "我补充了数值。", InitialExplanation: "原始解释。", TaskType: content.TaskGeneric}
	base := AnalyzeRevision(req)
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]any{
			"progress": "improved", "feedback": "你把准确率提升到了 99.9%，很好。",
			"points": []string{"新增证据"}, "addedPoints": []string{"提升到 99.9%"},
		})))
	})
	defer srv.Close()
	if _, err := AnalyzeRevisionWithLLM(context.Background(), client, req, base); err == nil {
		t.Fatal("引入未提供数值的修正反馈应被拒绝")
	}
}

func transferLLMFixture(out map[string]any) map[string]any {
	return out
}

func TestGenerateTransferWithLLMAndFallbackScoring(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{
			"taskType": content.TaskClassification, "topic": "垃圾邮件过滤阈值调整", "scenario": "校园邮箱过滤",
			"knowledgePoint":    "错误代价与阈值选择",
			"context":           "某校园邮箱把 2% 的正常邮件误判为垃圾邮件，把 5% 的垃圾邮件漏放进来；管理员需要调整分类阈值。",
			"question":          "管理员应如何选择评价指标并调整阈值？请说明数据分布与错误代价。",
			"requiredData":      []string{"正常邮件 98%，垃圾邮件 2%", "漏放与误判代价不同"},
			"answerRequirement": "说明数据分布、主指标选择与阈值调整依据。",
			"maxScore":          6,
			"rubric": []map[string]any{
				{"code": "goal", "title": "识别错误代价与数据分布", "maxScore": 2, "keywords": []string{"误判", "代价", "垃圾邮件"}},
				{"code": "metric", "title": "选择匹配的指标", "maxScore": 2, "keywords": []string{"精确率", "召回率"}},
				{"code": "action", "title": "调整阈值并验证", "maxScore": 2, "keywords": []string{"阈值", "调整"}},
			},
			"referenceAnswer": "先看数据分布与错误代价，主指标选择精确率/召回率，再按可接受误判率调整阈值并在验证集上复核。",
			"expectedPoints":  []string{"指出数据分布与错误代价", "选择匹配指标并调整阈值"},
			"selectionReason": "围绕未解决的任务目标与指标选择生成新情境。",
		}
		fmt.Fprint(w, chatBodyWithUsage(chatJSONBody(t, out), 150, 80))
	})
	defer srv.Close()
	in := GenerateInput{
		TaskType:      content.TaskClassification,
		FocusPoints:   []string{"任务目标与错误代价决定评价指标"},
		ExampleTexts:  []string{"疾病筛查：阳性样本约占百分之一，漏诊的代价明显高于一次误报。"},
		ReportContext: "这是一份分类实验报告，主要问题是没有分析类别不平衡与误判代价。",
	}
	state, err := GenerateTransferWithLLM(context.Background(), client, in)
	if err != nil {
		t.Fatalf("合规迁移题不应失败：%v", err)
	}
	if state.Source != content.SourceLLMGenerated || state.SourceLabel == "" {
		t.Errorf("应标记为模型生成：source=%s label=%s", state.Source, state.SourceLabel)
	}
	if state.MaxScore != 6 || len(state.Rubric) != 3 || state.ReferenceAnswer == "" || len(state.ExpectedPoints) < 2 {
		t.Errorf("迁移题应保存维度、参考答案与期望要点：%+v", state)
	}
	if state.SimilarityMax >= content.SimilarityThreshold {
		t.Errorf("新题相似度应低于阈值：%v", state.SimilarityMax)
	}
	public := RevealReference(state)
	if public.ReferenceAnswer != "" || len(public.ExpectedPoints) != 0 {
		t.Error("未作答返回前应隐藏参考答案")
	}
	// 规则兜底评分使用模型生成的维度要点词，不依赖题库解析。
	fallback, ok := ScoreTransferState(state, "我先看误判代价和垃圾邮件漏放，再用精确率与召回率评估并调整阈值。")
	if !ok || fallback.ScoringSource != "rule" || fallback.Score == 0 {
		t.Errorf("模型题也应支持规则兜底评分：ok=%v state=%+v", ok, fallback)
	}
}

func TestGenerateTransferWithLLMRejectsBadRubric(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{
			"taskType": content.TaskClassification, "topic": "题", "scenario": "情境", "knowledgePoint": "点",
			"context": "情境描述", "question": "问题", "requiredData": []string{"数据"},
			"answerRequirement": "要求", "maxScore": 6,
			"rubric":          []map[string]any{{"code": "goal", "title": "维度", "maxScore": 2, "keywords": []string{"要点"}}},
			"referenceAnswer": "参考答案", "expectedPoints": []string{"要点一", "要点二"},
		}
		fmt.Fprint(w, chatJSON(t, out))
	})
	defer srv.Close()
	in := GenerateInput{TaskType: content.TaskClassification}
	if _, err := GenerateTransferWithLLM(context.Background(), client, in); err == nil {
		t.Fatal("分值之和与总分不一致的评分维度应被拒绝")
	}
}

func TestScoreTransferStateWithLLMUsesRubric(t *testing.T) {
	state := TransferState{
		ItemID: "LLM-test", Topic: "邮件过滤", Scenario: "校园邮箱", KnowledgePoint: "错误代价",
		TaskType: content.TaskClassification, TaskTypeLabel: content.TaskTypeLabel(content.TaskClassification),
		Context:  "某校园邮箱正常邮件占 98%，垃圾邮件占 2%，管理员要调整分类阈值。",
		Question: "应如何选择指标与调整阈值？", RequiredData: []string{"正常 98%，垃圾 2%"},
		AnswerRequirement: "说明指标与阈值依据", MaxScore: 6,
		Rubric: []RubricDimRef{
			{Code: "goal", Title: "识别错误代价", MaxScore: 2, Keywords: []string{"误判", "代价"}},
			{Code: "metric", Title: "选择合适指标", MaxScore: 2, Keywords: []string{"精确率", "召回率"}},
			{Code: "action", Title: "调整阈值", MaxScore: 2, Keywords: []string{"阈值", "调整"}},
		},
		ReferenceAnswer: "先看误判与漏放代价，再按精确率与召回率调整阈值并在验证集复核。",
		ExpectedPoints:  []string{"说明错误代价", "选择指标并调整阈值"},
	}
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{
			"dimensions": []map[string]any{
				{"code": "goal", "score": 2, "reason": "说明了误判与漏放代价。", "evidenceQuote": "误判代价"},
				{"code": "metric", "score": 1, "reason": "提到了精确率与召回率但没有说明如何结合。", "evidenceQuote": "精确率与召回率"},
				{"code": "action", "score": 0, "reason": "没有给出阈值调整方法。", "evidenceQuote": ""},
			},
			"missingPoints": []string{"缺少阈值调整方案"},
			"summary":       "能说明错误代价与指标，但阈值调整仍需补充。",
		}
		fmt.Fprint(w, chatBodyWithUsage(chatJSONBody(t, out), 90, 50))
	})
	defer srv.Close()
	answer := "我会先看误判代价与漏放代价，再结合精确率与召回率来评估。"
	scored, err := ScoreTransferStateWithLLM(context.Background(), client, state, answer)
	if err != nil {
		t.Fatalf("合规评分不应失败：%v", err)
	}
	if !scored.Answered || scored.Score != 3 || scored.ScoreLabel != "3 / 6" {
		t.Errorf("应按维度汇总得分：%+v", scored)
	}
	if scored.ScoringSource != "llm" || len(scored.RubricFeedback) != 3 {
		t.Errorf("应记录模型评分与逐维反馈：%+v", scored.RubricFeedback)
	}
	if scored.ReferenceAnswer == "" || len(scored.ExpectedPoints) == 0 {
		t.Error("作答后应保留并揭示参考答案")
	}
	if !strings.Contains(scored.ScoreSummary, "阈值调整") {
		t.Errorf("应保存模型总结：%q", scored.ScoreSummary)
	}
}

// 模型漏维度、写错原话引用、理由留空时局部补齐，不整题回退到规则评分。
func TestScoreTransferStateWithLLMFillsMissingDimensions(t *testing.T) {
	state := TransferState{
		TaskType: content.TaskClassification, MaxScore: 6,
		Rubric: []RubricDimRef{
			{Code: "goal", Title: "识别错误代价", MaxScore: 2, Keywords: []string{"误判", "代价"}},
			{Code: "metric", Title: "选择合适指标", MaxScore: 2, Keywords: []string{"精确率", "召回率"}},
			{Code: "action", Title: "调整阈值", MaxScore: 2, Keywords: []string{"阈值", "调整"}},
		},
		Question: "应如何选择指标与调整阈值？", ExpectedPoints: []string{"说明指标"},
	}
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, chatJSON(t, map[string]any{
			"dimensions": []map[string]any{
				{"code": "goal", "score": 2, "reason": "", "evidenceQuote": "答案中不存在的引用"},
				{"code": "metric", "score": 1, "reason": "只提到了部分指标。"},
				{"code": "extra", "score": 99, "reason": "多余的未知维度"},
			},
		}))
	})
	defer srv.Close()
	answer := "我会先看误判代价，再调整阈值。"
	scored, err := ScoreTransferStateWithLLM(context.Background(), client, state, answer)
	if err != nil {
		t.Fatalf("局部缺维度不应整题回退：%v", err)
	}
	if scored.ScoringSource != "llm" || len(scored.RubricFeedback) != 3 {
		t.Fatalf("应保留模型来源并补齐 3 个维度：%+v", scored.RubricFeedback)
	}
	if scored.Score != 5 || scored.ScoreLabel != "5 / 6" {
		t.Errorf("缺失维度应按要点词兜底得 2 分，总分应为 5：%+v", scored)
	}
	for _, fb := range scored.RubricFeedback {
		if fb.Reason == "" {
			t.Errorf("每个维度都应有评分理由：%+v", fb)
		}
	}
	if scored.ScoreSummary == "" {
		t.Error("空总结应补一条兜底说明")
	}
}

func TestScoreTransferStateWithLLMRejectsOutOfRange(t *testing.T) {
	state := TransferState{
		TaskType: content.TaskClassification, MaxScore: 6,
		Rubric:   []RubricDimRef{{Code: "goal", Title: "维度", MaxScore: 2}},
		Question: "问题", ExpectedPoints: []string{"要点"},
	}
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]any{
			"dimensions": []map[string]any{{"code": "goal", "score": 5, "reason": "超出上限"}},
			"summary":    "总结",
		})))
	})
	defer srv.Close()
	if _, err := ScoreTransferStateWithLLM(context.Background(), client, state, "答案"); err == nil {
		t.Fatal("超出维度满分的评分应被拒绝")
	}
}

func chatJSONBody(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

var _ = time.Second
