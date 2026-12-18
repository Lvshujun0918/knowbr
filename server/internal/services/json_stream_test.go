package services

import (
	"strings"
	"testing"
)

func collectJSONDeltas(t *testing.T, allow func(string) bool, raw string, step int) map[string]string {
	t.Helper()
	got := map[string]string{}
	e := newJSONFieldExtractor(allow, func(field, text string) {
		got[field] += text
	})
	runes := []rune(raw)
	if step <= 0 {
		step = len(runes)
	}
	for i := 0; i < len(runes); i += step {
		end := i + step
		if end > len(runes) {
			end = len(runes)
		}
		e.Feed(string(runes[i:end]))
	}
	return got
}

func TestJSONFieldExtractorStreamsDiagnosisFields(t *testing.T) {
	raw := "```json\n" + `{
		"mainIssue": "模型只预测多数类",
		"reasoning": "理由\n第二行 \"引号\"",
		"claims": [
			{"quote": "准确率 90%", "knowledgePoint": "分类指标", "status": "partial", "judgment": "判断一", "reason": "隐藏理由", "nextQuestion": "怎么验证？"},
			{"quote": "结论", "judgment": "判断二"}
		],
		"nextStep": "请逐类计算召回率",
		"teacherReason": "不应流出"
	}` + "\n```"
	// 每次 3 个字符，刻意跨过转义、字段边界与代码块围栏。
	got := collectJSONDeltas(t, diagnosisStreamField, raw, 3)
	if got["mainIssue"] != "模型只预测多数类" {
		t.Errorf("mainIssue 流式内容不对：%q", got["mainIssue"])
	}
	if got["reasoning"] != "理由\n第二行 \"引号\"" {
		t.Errorf("reasoning 转义内容不对：%q", got["reasoning"])
	}
	if got["claims[0].quote"] != "准确率 90%" || got["claims[0].judgment"] != "判断一" || got["claims[0].nextQuestion"] != "怎么验证？" {
		t.Errorf("claims[0] 字段不对：%v", got)
	}
	if got["claims[1].judgment"] != "判断二" || got["claims[1].quote"] != "结论" {
		t.Errorf("claims[1] 字段不对：%v", got)
	}
	if got["nextStep"] != "请逐类计算召回率" {
		t.Errorf("nextStep 不对：%q", got["nextStep"])
	}
	if _, ok := got["teacherReason"]; ok {
		t.Error("未在白名单内的 teacherReason 不应流出")
	}
}

func TestJSONFieldExtractorDecodesUnicodeEscapes(t *testing.T) {
	raw := `{"content":"\u4e2d\u6587 \ud83d\ude00","why":"原因","targetKnowledge":"知识点"}`
	got := collectJSONDeltas(t, hintGenerateStreamField, raw, 2)
	if got["content"] != "中文 😀" {
		t.Errorf("Unicode 转义解码不对：%q", got["content"])
	}
	if got["why"] != "原因" || got["targetKnowledge"] != "知识点" {
		t.Errorf("提示字段不全：%v", got)
	}
}

func TestJSONFieldExtractorTransferHidesReferenceAnswer(t *testing.T) {
	raw := `{
		"taskType":"generic","topic":"图书馆座位","context":"情境上下文",
		"requiredData":["每层 4 个区域"],
		"question":"如何比较？","answerRequirement":"说明条件",
		"rubric":[{"code":"goal","title":"明确比较目标","maxScore":2,"keywords":["比较"]},{"code":"metric","title":"选择指标","maxScore":2,"keywords":["利用率"]}],
		"referenceAnswer":"这是不能提前泄露的参考答案",
		"expectedPoints":["期望要点一","期望要点二"],
		"selectionReason":"内部选择理由"
	}`
	got := collectJSONDeltas(t, transferGenerateStreamField, raw, 4)
	if got["context"] != "情境上下文" || got["question"] != "如何比较？" || got["answerRequirement"] != "说明条件" {
		t.Errorf("题干字段不全：%v", got)
	}
	if got["requiredData[0]"] != "每层 4 个区域" || got["rubric[0].title"] != "明确比较目标" || got["rubric[1].title"] != "选择指标" {
		t.Errorf("数组字段不对：%v", got)
	}
	for field := range got {
		if strings.Contains(field, "referenceAnswer") || strings.Contains(field, "expectedPoints") || strings.Contains(field, "selectionReason") {
			t.Errorf("敏感字段不应流出：%s", field)
		}
	}
	if strings.Contains(strings.Join(valuesOf(got), ""), "不能提前泄露") {
		t.Error("参考答案正文不应出现在增量里")
	}
}

func TestJSONFieldExtractorTransferScoreAndRevision(t *testing.T) {
	score := collectJSONDeltas(t, transferScoreStreamField, `{"dimensions":[{"code":"goal","score":2,"reason":"说明了比较条件","evidenceQuote":"学生原话"}],"missingPoints":["缺少复核办法"],"summary":"整体不错"}`, 5)
	if score["summary"] != "整体不错" || score["dimensions[0].reason"] != "说明了比较条件" || score["missingPoints[0]"] != "缺少复核办法" {
		t.Errorf("评分增量不对：%v", score)
	}
	rev := collectJSONDeltas(t, revisionAssessStreamField, `{"progress":"partial","feedback":"补充了证据","points":["要点一","要点二"],"addedPoints":["新增要点"],"stillMissing":["还缺边界"],"teacherReason":"内部"}`, 3)
	if rev["feedback"] != "补充了证据" || rev["points[0]"] != "要点一" || rev["addedPoints[0]"] != "新增要点" || rev["stillMissing[0]"] != "还缺边界" {
		t.Errorf("修正增量不对：%v", rev)
	}
	if _, ok := rev["teacherReason"]; ok {
		t.Error("teacherReason 不应流出")
	}
}

func valuesOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
