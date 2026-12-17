package services

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"knowbr/server/internal/models"
)

type recordingRetriever struct {
	calls int
	query string
	k     int
}

func (r *recordingRetriever) Recall(_ context.Context, query string, _ []models.Session, k int) []AgentSimilarCase {
	r.calls++
	r.query = query
	r.k = k
	return []AgentSimilarCase{{ID: "custom-1", Title: "自定义检索", MainIssue: "自定义命中", Similarity: 0.88}}
}

// Retriever 接口可替换：决策记忆与 memory_search 工具都走注入的实现，而不是写死字符二元组。
func TestMemoryRetrieverIsPluggable(t *testing.T) {
	retriever := &recordingRetriever{}
	in := agentInputFromDemo(t)
	in.Retriever = retriever
	in.History = []models.Session{{ID: "h1", ExperimentTitle: "历史实验"}}
	step := DecideNextAction(in)
	if step.Memory == nil || len(step.Memory.Similar) != 1 || step.Memory.Similar[0].ID != "custom-1" {
		t.Fatalf("决策记忆应使用注入的检索器：%+v", step.Memory)
	}
	if retriever.calls == 0 || retriever.k != 3 || !strings.Contains(retriever.query, "准确率") {
		t.Errorf("检索器应收到完整 query 与 k：%+v", retriever)
	}

	tool, ok := ToolByName(ToolMemorySearch)
	if !ok {
		t.Fatal("缺少 memory_search 工具")
	}
	env := newToolEnv(in, nil, BuildAgentMemory(in.History))
	args, _ := json.Marshal(map[string]any{"query": "自定义问题", "k": 9})
	out, err := tool.Run(env, args)
	if err != nil {
		t.Fatalf("memory_search 执行失败：%v", err)
	}
	if !strings.Contains(out, "自定义检索") || !strings.Contains(out, "0.88") {
		t.Errorf("memory_search 应返回检索器结果：%s", out)
	}
	if retriever.k != 5 {
		t.Errorf("k 应被限制在 5 以内，实际 %d", retriever.k)
	}
	if !strings.Contains(step.Reason, "历史记忆") {
		t.Logf("当前核心案例无重复误区时理由不涉及历史记忆：%s", step.Reason)
	}
}

// 默认检索器仍使用字符二元组相似度，行为与原实现一致。
func TestBigramRetrieverDefaultBehavior(t *testing.T) {
	mk := func(id, title, issue string) models.Session {
		raw, _ := json.Marshal(Diagnosis{MainIssue: issue})
		return models.Session{ID: id, ExperimentTitle: title, DiagnosisJSON: string(raw)}
	}
	history := []models.Session{
		mk("a", "高度相似", "只用整体准确率评价模型，忽略类别召回率"),
		mk("b", "无关记录", "环境报错，依赖版本冲突，需要先排查导入失败"),
	}
	got := BigramRetriever{}.Recall(context.Background(), "只用整体准确率评价模型，忽略类别 B、C 的召回率", history, 3)
	if len(got) == 0 || got[0].ID != "a" {
		t.Fatalf("默认检索应召回最相似记录：%+v", got)
	}
	if empty := (BigramRetriever{}).Recall(context.Background(), "   ", history, 3); len(empty) != 0 {
		t.Errorf("空查询不应召回记录：%+v", empty)
	}
}

// memory_search 工具在无查询参数时使用当前诊断文本，并对非法 JSON 参数返回错误。
func TestMemorySearchToolArgs(t *testing.T) {
	in := agentInputFromDemo(t)
	env := newToolEnv(in, nil, BuildAgentMemory(in.History))
	tool, _ := ToolByName(ToolMemorySearch)
	out, err := tool.Run(env, nil)
	if err != nil {
		t.Fatalf("nil 参数应使用默认查询：%v", err)
	}
	if !strings.Contains(out, "历史") && !strings.Contains(out, "没有检索到") {
		t.Errorf("默认查询结果异常：%s", out)
	}
	if _, err := tool.Run(env, json.RawMessage(`{"k":"bad"}`)); err == nil {
		t.Error("非法参数类型应返回错误")
	}
}
