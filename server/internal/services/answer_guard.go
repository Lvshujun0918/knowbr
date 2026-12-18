package services

import (
	"strings"

	"knowbr/server/internal/content"
)

// transferLeakSimilarity 是问答回答与迁移题参考答案判定高度相似（疑似直接给答案）的阈值。
const transferLeakSimilarity = 0.32

// TransferGuardMessage 是迁移题进行中拦截直接答案后的统一回复。
const TransferGuardMessage = "迁移测试进行中，我不能直接给出这道题的参考答案或完整解答。你可以先写下自己的答案与依据；如果卡住，我可以给你思考方向或检查要点。"

// TransferLeakSimilarity 返回回答与未作答迁移题参考答案的字符二元组相似度。
func TransferLeakSimilarity(answer string, ts TransferState) float64 {
	if ts.ItemID == "" || ts.Answered || strings.TrimSpace(ts.ReferenceAnswer) == "" {
		return 0
	}
	return content.Similarity(strings.TrimSpace(answer), strings.TrimSpace(ts.ReferenceAnswer))
}

// AnswerLeaksTransferReference 判断报告问答在迁移题未作答时是否已接近完整参考答案。
// 仅在答案足够长且与隐藏参考答案高度相似时拦截，避免误伤普通答疑。
func AnswerLeaksTransferReference(answer string, ts TransferState) bool {
	if len([]rune(strings.TrimSpace(answer))) < 30 || len([]rune(strings.TrimSpace(ts.ReferenceAnswer))) < 20 {
		return false
	}
	return TransferLeakSimilarity(answer, ts) >= transferLeakSimilarity
}
