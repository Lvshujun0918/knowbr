package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"knowbr/server/internal/services"
)

type sseParsedEvent struct {
	Event string
	Data  map[string]any
}

func parseSSEEvents(t *testing.T, body string) []sseParsedEvent {
	t.Helper()
	var out []sseParsedEvent
	for _, block := range strings.Split(body, "\n\n") {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		event := "message"
		var dataLines []string
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "event:"):
				event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			}
		}
		if len(dataLines) == 0 {
			continue
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(strings.Join(dataLines, "\n")), &data); err != nil {
			t.Fatalf("SSE data 不是 JSON：%s", block)
		}
		out = append(out, sseParsedEvent{Event: event, Data: data})
	}
	return out
}

func TestSSEEndpointStreamsProgressHeartbeatAndResult(t *testing.T) {
	gin.SetMode(gin.TestMode)
	old := sseHeartbeatInterval
	sseHeartbeatInterval = 10 * time.Millisecond
	defer func() { sseHeartbeatInterval = old }()

	srv := &Server{}
	r := gin.New()
	r.POST("/stream", srv.sseEndpoint("开始处理…", func(c *gin.Context) {
		services.ReportProgress(c.Request.Context(), "stage-a", "阶段一")
		time.Sleep(35 * time.Millisecond)
		c.JSON(http.StatusOK, gin.H{"ok": true, "answer": "完成"})
	}))

	req := httptest.NewRequest(http.MethodPost, "/stream", strings.NewReader("{}"))
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("SSE 状态码应为 200：%d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type 应为 text/event-stream，实际 %q", ct)
	}
	events := parseSSEEvents(t, rec.Body.String())
	var started, stage, heartbeat, result bool
	for _, ev := range events {
		if ev.Event == "progress" {
			if ev.Data["stage"] == "started" && ev.Data["message"] == "开始处理…" {
				started = true
			}
			if ev.Data["stage"] == "stage-a" && ev.Data["message"] == "阶段一" {
				stage = true
			}
			if ev.Data["stage"] == "heartbeat" {
				heartbeat = true
			}
		}
		if ev.Event == "result" && ev.Data["answer"] == "完成" {
			result = true
		}
	}
	if !started || !stage || !heartbeat || !result {
		t.Errorf("事件不完整：started=%v stage=%v heartbeat=%v result=%v，响应=%s", started, stage, heartbeat, result, rec.Body.String())
	}
}

func TestSSEEndpointEncodesHandlerError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	srv := &Server{}
	r := gin.New()
	r.POST("/err", srv.sseEndpoint("处理中…", func(c *gin.Context) {
		fail(c, http.StatusBadRequest, "BAD_INPUT", "参数不对", "")
	}))
	req := httptest.NewRequest(http.MethodPost, "/err", strings.NewReader("{}"))
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	events := parseSSEEvents(t, rec.Body.String())
	var found bool
	for _, ev := range events {
		if ev.Event != "error" {
			continue
		}
		found = true
		if ev.Data["status"] != float64(http.StatusBadRequest) {
			t.Errorf("error 事件应带原状态码 400，实际 %v", ev.Data["status"])
		}
		errObj, _ := ev.Data["error"].(map[string]any)
		if errObj["code"] != "BAD_INPUT" || errObj["message"] != "参数不对" {
			t.Errorf("error 事件内容不对：%v", errObj)
		}
	}
	if !found {
		t.Fatalf("应收到 error 事件：%s", rec.Body.String())
	}
}

func TestSSEEndpointWrapsRawContent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	srv := &Server{}
	r := gin.New()
	r.GET("/export", srv.sseEndpoint("正在生成…", func(c *gin.Context) {
		c.Header("Content-Disposition", `attachment; filename*=UTF-8''%E5%AD%A6%E4%B9%A0.md`)
		c.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte("# 学习反馈"))
	}))
	req := httptest.NewRequest(http.MethodGet, "/export", nil)
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	events := parseSSEEvents(t, rec.Body.String())
	var ok bool
	for _, ev := range events {
		if ev.Event == "result" {
			ok = true
			if ev.Data["content"] != "# 学习反馈" {
				t.Errorf("应返回导出内容原文：%v", ev.Data["content"])
			}
			if ev.Data["contentDisposition"] == "" {
				t.Error("应保留 Content-Disposition 供前端取文件名")
			}
		}
	}
	if !ok {
		t.Fatalf("应收到 result 事件：%s", rec.Body.String())
	}
}

func TestSSEEndpointKeepsJSONWithoutAccept(t *testing.T) {
	gin.SetMode(gin.TestMode)
	srv := &Server{}
	r := gin.New()
	r.POST("/json", srv.sseEndpoint("处理中…", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true, "value": 1})
	}))
	req := httptest.NewRequest(http.MethodPost, "/json", strings.NewReader("{}"))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("未带 Accept 时应保持 JSON：%q", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["value"] != float64(1) {
		t.Fatalf("JSON 响应不对：%s", rec.Body.String())
	}
}

// 真实 HTTP 连接下请求体必须在 SSE 响应头写出前读取，否则 Go 服务器会关闭未读请求体。
func TestSSEEndpointReadsJSONBodyOverRealHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	srv := &Server{}
	r := gin.New()
	r.POST("/echo", srv.sseEndpoint("处理中…", func(c *gin.Context) {
		var body struct {
			Message string `json:"message"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			fail(c, http.StatusBadRequest, "BAD_JSON", "读取失败", err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "message": body.Message})
	}))
	ts := httptest.NewServer(r)
	defer ts.Close()

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/echo", strings.NewReader(`{"message":"你好"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	events := parseSSEEvents(t, string(raw))
	var found bool
	for _, ev := range events {
		if ev.Event == "result" && ev.Data["message"] == "你好" {
			found = true
		}
	}
	if !found {
		t.Fatalf("SSE 应读取到 JSON 请求体并返回结果：%s", string(raw))
	}
}
