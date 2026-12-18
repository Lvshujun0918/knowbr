package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"knowbr/server/internal/services"
)

// sseHeartbeatInterval 是流式响应的心跳间隔：远小于网关（EdgeOne 等）默认 30 秒回源超时。
var sseHeartbeatInterval = 5 * time.Second

// sseEndpoint 包装会调用大模型的接口：客户端带 Accept: text/event-stream 时，
// 以 SSE 持续推送 progress 心跳与阶段事件，最后发送 result 或 error；其余客户端保持原 JSON 响应。
func (s *Server) sseEndpoint(startMessage string, handler gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !wantsSSE(c) {
			handler(c)
			return
		}
		// 先读完请求体再写 SSE 响应头：Go net/http 在处理器提前写响应后会关闭未读的请求体，
		// 后续 ShouldBindJSON / ParseMultipartForm 会读到 closed Body。这里按上传上限缓存后重新挂回。
		if c.Request.Body != nil {
			limit := materialMaxBytes() + (2 << 20) + 1
			raw, err := io.ReadAll(io.LimitReader(c.Request.Body, limit))
			_ = c.Request.Body.Close()
			if err != nil {
				fail(c, 400, "BODY_READ", "读取请求内容失败："+err.Error(), "")
				return
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(raw))
			c.Request.ContentLength = int64(len(raw))
		}
		real := c.Writer
		real.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		real.Header().Set("Cache-Control", "no-cache, no-transform")
		real.Header().Set("Connection", "keep-alive")
		real.Header().Set("X-Accel-Buffering", "no")
		real.WriteHeader(http.StatusOK)
		real.WriteHeaderNow()

		stream := &sseStream{w: real, flusher: real, started: time.Now()}
		stream.progress("started", startMessage)

		origReq := c.Request
		progressCtx := services.WithProgress(origReq.Context(), func(stage, message string) {
			stream.progress(stage, message)
		})
		progressCtx = services.WithDelta(progressCtx, func(capability, text string) {
			stream.delta(capability, "", text)
		})
		progressCtx = services.WithFieldDelta(progressCtx, func(capability, field, text string) {
			stream.delta(capability, field, text)
		})
		c.Request = origReq.WithContext(progressCtx)
		cw := newCaptureWriter()
		c.Writer = cw
		defer func() {
			c.Writer = real
			c.Request = origReq
		}()

		done := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := time.NewTicker(sseHeartbeatInterval)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					stream.heartbeat()
				}
			}
		}()

		func() {
			defer func() {
				close(done)
				wg.Wait()
			}()
			handler(c)
		}()

		stream.writeCaptured(cw)
	}
}

func wantsSSE(c *gin.Context) bool {
	return strings.Contains(strings.ToLower(c.GetHeader("Accept")), "text/event-stream")
}

type sseStream struct {
	w       http.ResponseWriter
	flusher http.Flusher
	started time.Time
	mu      sync.Mutex
	closed  bool
}

func (s *sseStream) progress(stage, message string) {
	payload := gin.H{"stage": stage, "elapsedMs": time.Since(s.started).Milliseconds()}
	if strings.TrimSpace(message) != "" {
		payload["message"] = message
	}
	s.write("progress", payload)
}

func (s *sseStream) heartbeat() {
	s.progress("heartbeat", "")
}

func (s *sseStream) delta(capability, field, text string) {
	if text == "" {
		return
	}
	payload := gin.H{
		"capability": capability,
		"text":       text,
		"elapsedMs":  time.Since(s.started).Milliseconds(),
	}
	if field != "" {
		payload["field"] = field
	}
	s.write("delta", payload)
}

func (s *sseStream) write(event string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		data = []byte(`{}`)
	}
	s.writeRaw(event, data)
}

func (s *sseStream) writeRaw(event string, data []byte) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		data = []byte(`{}`)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err == nil {
		data = compact.Bytes()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return
	}
	if s.flusher != nil {
		s.flusher.Flush()
	}
}

// writeCaptured 把原处理器的 JSON/文本响应转成 SSE 的 result 或 error 事件。
func (s *sseStream) writeCaptured(cw *captureWriter) {
	status := cw.Status()
	raw := bytes.TrimSpace(cw.body.Bytes())
	contentType := strings.ToLower(cw.header.Get("Content-Type"))
	isError := status >= http.StatusBadRequest

	if !isError && strings.Contains(contentType, "application/json") {
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err == nil {
			if ok, has := obj["ok"].(bool); has && !ok {
				isError = true
			}
		}
	}

	if isError {
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err == nil && payload != nil {
			if _, exists := payload["status"]; !exists {
				payload["status"] = status
			}
			if _, exists := payload["ok"]; !exists {
				payload["ok"] = false
			}
			s.write("error", payload)
			return
		}
		s.write("error", gin.H{
			"ok":     false,
			"status": status,
			"error": gin.H{
				"code":    fmt.Sprintf("HTTP_%d", status),
				"message": http.StatusText(status),
				"detail":  "",
			},
		})
		return
	}

	if strings.Contains(contentType, "application/json") && len(raw) > 0 {
		s.writeRaw("result", raw)
		return
	}
	if len(raw) > 0 {
		s.write("result", gin.H{
			"ok":                 true,
			"contentType":        cw.header.Get("Content-Type"),
			"contentDisposition": cw.header.Get("Content-Disposition"),
			"content":            string(raw),
		})
		return
	}
	s.writeRaw("result", []byte(`{}`))
}

// captureWriter 接住原处理器的响应，等处理器结束后再决定输出 result / error SSE 事件。
type captureWriter struct {
	header  http.Header
	body    bytes.Buffer
	status  int
	written bool
}

func newCaptureWriter() *captureWriter {
	return &captureWriter{header: make(http.Header), status: http.StatusOK}
}

func (w *captureWriter) Header() http.Header { return w.header }

func (w *captureWriter) WriteHeader(code int) {
	if !w.written {
		w.status = code
		w.written = true
	}
}

func (w *captureWriter) WriteHeaderNow() { w.written = true }

func (w *captureWriter) Write(b []byte) (int, error) {
	w.written = true
	return w.body.Write(b)
}

func (w *captureWriter) WriteString(s string) (int, error) {
	w.written = true
	return w.body.WriteString(s)
}

func (w *captureWriter) Flush() {}

func (w *captureWriter) Status() int { return w.status }

func (w *captureWriter) Size() int { return w.body.Len() }

func (w *captureWriter) Written() bool { return w.written }

func (w *captureWriter) Pusher() http.Pusher { return nil }

func (w *captureWriter) CloseNotify() <-chan bool { return make(chan bool) }

func (w *captureWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, errors.New("SSE 捕获响应不支持 Hijack")
}
