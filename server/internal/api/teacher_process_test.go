package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// 作答过程元数据随对话/动作提交落库，并在教师视图中作为复核线索展示。
func TestTeacherOverviewIncludesAnswerProcessTraces(t *testing.T) {
	h, _ := newMaterialTestHandler(t)
	id := createTeacherSession(t, h, "我认为早晨的土壤湿度更高，因为报告表格里北门花坛早晨 38.2、傍晚 31.5。")

	content := strings.Repeat("我重新核对了报告里的数据与测量条件。", 4)
	rec, body := do(t, h, http.MethodPost, "/api/sessions/"+id+"/chat/action", map[string]any{
		"action":  "revision",
		"content": content,
		"process": map[string]any{
			"elapsedMs":   4000,
			"inputEvents": 2,
			"pasteCount":  1,
			"pastedChars": 200,
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("提交修正失败：%d %s", rec.Code, body)
	}

	rec, overview := do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("读取教师视图失败：%d %s", rec.Code, rec.Body.String())
	}
	var matched map[string]any
	for _, raw := range digList(t, overview, "records") {
		row := raw.(map[string]any)
		if digStr(t, row, "record", "id") == id {
			matched = row
			break
		}
	}
	if matched == nil {
		t.Fatal("教师视图应包含该记录")
	}
	traces := digList(t, matched, "processTraces")
	if len(traces) != 1 {
		t.Fatalf("应记录 1 条作答过程，实际 %d", len(traces))
	}
	trace := traces[0].(map[string]any)
	if got := digStr(t, trace, "kind"); got != "revision" {
		t.Errorf("过程类型应为 revision，实际 %q", got)
	}
	signals := digList(t, trace, "signals")
	if len(signals) < 2 {
		t.Errorf("应包含粘贴与用时偏短两条提示，实际 %v", signals)
	}
}
