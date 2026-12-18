package services

import (
	"strings"
	"testing"
)

func TestSummaryMarkdownIncludesGuardrails(t *testing.T) {
	md := SummaryMarkdown(Summary{
		ModeLabel:  "规则模板模式",
		Disclaimer: summaryDisclaimer,
		Guardrails: []GuardrailNote{{CreatedAt: "2026-12-18T12:00:00Z", Kind: "fallback", ActionLabel: "学习诊断核对", Reason: "大模型能力执行失败，回退规则：超时"}},
	})
	if !strings.Contains(md, "本次校验与回退记录") || !strings.Contains(md, "学习诊断核对") {
		t.Errorf("摘要应包含校验与回退记录：%s", md)
	}
	empty := SummaryMarkdown(Summary{ModeLabel: "规则模板模式", Disclaimer: summaryDisclaimer})
	if !strings.Contains(empty, "本次没有触发模型输出校验拦截或回退") {
		t.Errorf("没有校验记录时应明确说明：%s", empty)
	}
}
