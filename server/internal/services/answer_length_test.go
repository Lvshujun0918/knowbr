package services

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"knowbr/server/internal/content"
)

// 长回答只要通过数字与范围校验就应完整返回，不能在后端截成省略号。
func TestAnswerQuestionKeepsLongValidatedAnswerComplete(t *testing.T) {
	longAnswer := strings.Repeat("这一步的作用是让长文本可检索并保持语义连续。", 40)
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, chatBody(longAnswer))
	})
	defer srv.Close()
	req := AskRequest{
		Question: "请梳理实验报告的整体流程与各模块作用。",
		TaskType: content.TaskGeneric,
		Diagnosis: Diagnosis{
			TaskType:  content.TaskGeneric,
			MainIssue: "尚未说明各模块作用。",
		},
	}
	got, err := client.AnswerQuestion(context.Background(), req)
	if err != nil {
		t.Fatalf("完整长回答不应报错：%v", err)
	}
	if got != longAnswer {
		t.Errorf("长回答被截断或改写：got %d runes, want %d runes", len([]rune(got)), len([]rune(longAnswer)))
	}
	if strings.HasSuffix(got, "…") {
		t.Errorf("完整回答不应以省略号结尾：%q", got[len(got)-20:])
	}
}
