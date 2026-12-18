package services

import (
	"strings"
	"testing"

	"knowbr/server/internal/models"
)

func TestBuildAnswerProcessSignals(t *testing.T) {
	content := strings.Repeat("我重新核对了报告里的结果与样本条件。", 4)
	process := BuildAnswerProcess("revision", content, models.AnswerProcessInput{
		ElapsedMs:   4000,
		InputEvents: 2,
		PasteCount:  1,
		PastedChars: 200,
	})
	if process.Kind != "revision" {
		t.Errorf("kind 不对：%q", process.Kind)
	}
	if process.ContentRunes != len([]rune(content)) {
		t.Errorf("字数应按字符统计：%d", process.ContentRunes)
	}
	if process.PastedChars != process.ContentRunes {
		t.Errorf("粘贴字数不应超过答案字数：%d vs %d", process.PastedChars, process.ContentRunes)
	}
	joined := strings.Join(process.Signals, "；")
	if !strings.Contains(joined, "大部分内容来自粘贴") || !strings.Contains(joined, "作答用时偏短") {
		t.Errorf("应生成粘贴占比与用时偏短提示，实际 %v", process.Signals)
	}

	short := BuildAnswerProcess("ask", "报告里这个指标是什么意思？", models.AnswerProcessInput{ElapsedMs: 30000})
	if len(short.Signals) != 0 {
		t.Errorf("短问题与正常耗时不产生提示，实际 %v", short.Signals)
	}
	if short.Signals == nil {
		t.Error("Signals 应初始化为空切片而不是 nil")
	}
}
