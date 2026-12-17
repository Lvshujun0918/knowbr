package services

import (
	"context"
	"math"
	"sort"
	"strings"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
)

// MemoryRetriever 是历史记忆检索接口：默认使用字符二元组相似度，
// 后续可替换为 embedding 或本地向量库实现，而无需改智能体决策与工具层。
type MemoryRetriever interface {
	Recall(ctx context.Context, query string, history []models.Session, k int) []AgentSimilarCase
}

// BigramRetriever 是不依赖向量服务的默认检索实现：用问题文本与历史诊断的字符二元组相似度召回。
type BigramRetriever struct{}

// Recall 返回与 query 相似度达到 0.3 的历史记录，按相似度从高到低最多 k 条。
func (BigramRetriever) Recall(_ context.Context, query string, history []models.Session, k int) []AgentSimilarCase {
	if strings.TrimSpace(query) == "" || len(history) == 0 {
		return nil
	}
	if k <= 0 {
		k = 3
	}
	type scored struct {
		item AgentSimilarCase
		sim  float64
	}
	all := make([]scored, 0, len(history))
	seen := map[string]bool{}
	for _, sess := range history {
		if sess.ID == "" || seen[sess.ID] {
			continue
		}
		seen[sess.ID] = true
		other, ok := decodeHistoryDiagnosis(sess.DiagnosisJSON)
		if !ok {
			continue
		}
		sim := content.Similarity(query, diagnosisText(other))
		if sim < 0.3 {
			continue
		}
		title := sess.ExperimentTitle
		if strings.TrimSpace(title) == "" {
			title = "未命名实验"
		}
		all = append(all, scored{item: AgentSimilarCase{
			ID: sess.ID, Title: title, MainIssue: other.MainIssue,
			Similarity: math.Round(sim*100) / 100,
		}, sim: sim})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].sim > all[j].sim })
	limit := min(len(all), k)
	out := make([]AgentSimilarCase, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, all[i].item)
	}
	return out
}

// diagnosisText 把诊断的主问题与知识点拼成用于相似度比较的文本。
func diagnosisText(diag Diagnosis) string {
	parts := []string{diag.MainIssue}
	for _, k := range diag.Knowledge {
		parts = append(parts, k.Name)
	}
	return strings.Join(parts, "；")
}

// attachSimilarCases 保留原有函数签名，使用默认检索器填充相似历史。
func attachSimilarCases(mem *AgentMemory, diag Diagnosis, history []models.Session) {
	if mem == nil {
		return
	}
	mem.Similar = BigramRetriever{}.Recall(context.Background(), diagnosisText(diag), history, 3)
}

// attachSimilarCasesWithRetriever 按 AgentInput 中的检索器（缺省 Bigram）召回相似历史。
func attachSimilarCasesWithRetriever(mem *AgentMemory, diag Diagnosis, in AgentInput) {
	if mem == nil {
		return
	}
	retriever := in.Retriever
	if retriever == nil {
		retriever = BigramRetriever{}
	}
	mem.Similar = retriever.Recall(context.Background(), diagnosisText(diag), in.History, 3)
}
