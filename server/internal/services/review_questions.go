package services

import (
	"encoding/json"
	"fmt"
	"strings"

	"knowbr/server/internal/models"
)

// VerificationQuestions 根据会话已有状态生成 2—4 条口头复核追问建议。
// 追问不依赖大模型，用来请学生脱离原稿解释结论依据、补充缺失要点或复述迁移题思路，
// 供教师在口头复核时参考。
func VerificationQuestions(sess *models.Session) []string {
	if sess == nil {
		return []string{}
	}
	questions := []string{}
	var diag Diagnosis
	if strings.TrimSpace(sess.DiagnosisJSON) != "" {
		_ = json.Unmarshal([]byte(sess.DiagnosisJSON), &diag)
	}
	for _, claim := range diag.Claims {
		if claim.Status != ClaimError && claim.Status != ClaimPartial && claim.Status != ClaimInsufficient {
			continue
		}
		quote := truncate(strings.TrimSpace(claim.Quote), 40)
		if quote != "" {
			questions = append(questions, fmt.Sprintf("你说「%s」，请不看材料口头说明：报告里哪一项数据或结果支持这句话？", quote))
		} else if strings.TrimSpace(claim.KnowledgePoint) != "" {
			questions = append(questions, fmt.Sprintf("请口头说明「%s」这个问题上，你的判断依据是什么。", truncate(claim.KnowledgePoint, 30)))
		}
		if len(questions) >= 2 {
			break
		}
	}

	var ts TransferState
	if strings.TrimSpace(sess.TransferJSON) != "" {
		_ = json.Unmarshal([]byte(sess.TransferJSON), &ts)
	}
	if ts.ItemID != "" {
		if !ts.Answered {
			questions = append(questions, "请先用自己的话复述当前的迁移题在问什么，再说明你准备从哪些数据条件入手。")
		} else {
			if len(ts.Rubric) > 0 {
				questions = append(questions, fmt.Sprintf("针对迁移题「%s」，请口头说明你答案里「%s」这一维度的依据，不能照读原稿。", truncate(ts.Topic, 30), ts.Rubric[0].Title))
			}
			if len(ts.MissingPoints) > 0 {
				questions = append(questions, "迁移题答案里还没覆盖「"+truncate(ts.MissingPoints[0], 40)+"」，现在请补充说明这一点。")
			}
		}
	}
	if len(questions) == 0 {
		questions = append(questions, "请不看提交内容，口头复述这份报告的核心结论、最关键的证据与结论边界。")
	}
	if len(questions) < 2 && strings.TrimSpace(diag.MainIssue) != "" {
		questions = append(questions, "系统诊断的主要问题是「"+truncate(diag.MainIssue, 50)+"」，你同意吗？请说明理由。")
	}
	if len(questions) > 4 {
		questions = questions[:4]
	}
	return questions
}
