package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 教师评测导出应包含复核结论、口头复核、迁移题理由与过程/校验统计，便于离线评测与标注。
func TestTeacherEvalExportIncludesReviewAndProcessData(t *testing.T) {
	h, _ := newMaterialTestHandler(t)
	id := createTeacherSession(t, h, "我认为早晨的土壤湿度更高，因为报告表格里北门花坛早晨 38.2、傍晚 31.5。")

	rec, _ := do(t, h, http.MethodPost, "/api/teacher/records/"+id+"/review", map[string]any{
		"verdict":     "agree",
		"note":        "诊断成立",
		"oralChecked": true,
		"oralNote":    "能口头说明数据依据",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("保存复核失败：%d %s", rec.Code, rec.Body.String())
	}

	req, _ := http.NewRequest(http.MethodGet, "/api/teacher/eval-export", nil)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Fatalf("导出评测数据失败：%d %s", rec2.Code, rec2.Body.String())
	}
	if ct := rec2.Header().Get("Content-Type"); !strings.Contains(ct, "text/csv") {
		t.Errorf("导出应为 CSV，实际 %q", ct)
	}
	body := rec2.Body.String()
	if !strings.Contains(body, id) || !strings.Contains(body, "agree") || !strings.Contains(body, "能口头说明数据依据") {
		t.Errorf("导出内容缺少复核信息：%s", body)
	}
	if !strings.Contains(body, "process_traces") || !strings.Contains(body, "guardrail_count") {
		t.Errorf("导出表头缺少过程/校验列：%s", body)
	}

	_, overview := do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	rc := dig(overview, "reviewConsistency")
	obj, ok := rc.(map[string]any)
	if !ok {
		t.Fatalf("教师视图应返回复核一致性统计：%v", rc)
	}
	if agree, _ := obj["agree"].(float64); agree != 1 {
		t.Errorf("复核统计应记 1 条诊断成立，实际 %v", obj)
	}
	if oral, _ := obj["oralChecked"].(float64); oral != 1 {
		t.Errorf("复核统计应记 1 条口头复核，实际 %v", obj)
	}
}
