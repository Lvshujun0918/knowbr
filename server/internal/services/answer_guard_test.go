package services

import "testing"

func TestAnswerGuardBlocksTransferLeak(t *testing.T) {
	reference := "需要比较上午与下午的座位使用比例，并说明每层各选四个区域、各记录一次的样本条件，结论只在本次调查范围内成立。"
	state := TransferState{ItemID: "item-1", ReferenceAnswer: reference}
	leak := reference + " 另外还要结合样本量说明局限。"
	if !AnswerLeaksTransferReference(leak, state) {
		t.Fatal("与隐藏参考答案高度相似的问答回答应被拦截")
	}
	if AnswerLeaksTransferReference("请先观察表格里上午与下午的数字差异，再说说你的依据。", state) {
		t.Error("普通引导性回答不应被误判为泄露参考答案")
	}
	state.Answered = true
	if AnswerLeaksTransferReference(leak, state) {
		t.Error("迁移题作答后不应再拦截参考答案")
	}
}
