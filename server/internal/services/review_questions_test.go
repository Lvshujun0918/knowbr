package services

import (
	"encoding/json"
	"strings"
	"testing"

	"knowbr/server/internal/models"
)

func TestVerificationQuestionsFromClaimsAndTransfer(t *testing.T) {
	diag := Diagnosis{
		MainIssue: "只引用整体准确率，忽略少数类召回率",
		Claims: []Claim{
			{Quote: "准确率 90%，所以模型效果很好", KnowledgePoint: "整体准确率与类别不平衡", Status: ClaimPartial},
		},
	}
	ts := TransferState{
		ItemID:        "item-1",
		Topic:         "图书馆座位利用率调查",
		Answered:      true,
		Rubric:        []RubricDimRef{{Code: "goal", Title: "明确比较目标与数据条件", MaxScore: 2}},
		MissingPoints: []string{"说明上午与下午的比较条件"},
	}
	diagRaw, _ := json.Marshal(diag)
	tsRaw, _ := json.Marshal(ts)
	questions := VerificationQuestions(&models.Session{DiagnosisJSON: string(diagRaw), TransferJSON: string(tsRaw)})
	if len(questions) < 3 {
		t.Fatalf("应生成追问建议，实际 %v", questions)
	}
	joined := strings.Join(questions, "\n")
	if !strings.Contains(joined, "准确率 90%") || !strings.Contains(joined, "图书馆座位利用率调查") || !strings.Contains(joined, "说明上午与下午的比较条件") {
		t.Errorf("追问应针对学生主张、迁移题与缺失要点：%v", questions)
	}
}
