package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 多块证据抽取应并发请求模型，同时合并结果保持稳定。
func TestExtractEvidenceWithLLMRunsChunksConcurrently(t *testing.T) {
	var inFlight, maxInFlight, calls int32
	release := make(chan struct{})
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		n := atomic.AddInt32(&inFlight, 1)
		for {
			old := atomic.LoadInt32(&maxInFlight)
			if n <= old || atomic.CompareAndSwapInt32(&maxInFlight, old, n) {
				break
			}
		}
		if n >= 2 {
			close(release)
		} else {
			select {
			case <-release:
			case <-time.After(800 * time.Millisecond):
			}
		}
		atomic.AddInt32(&inFlight, -1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, chatBody(`{"title":"长报告","profile":"generic","goal":"目标","coreClaim":"核心结论","method":"方法","data":"数据","keyResults":[],"limitations":["局限"],"openQuestions":[],"evidenceTypes":[],"artifacts":[],"claims":[],"fieldAnchors":{}}`))
	})
	defer srv.Close()

	sectionA := "# 第一部分\n" + strings.Repeat("甲", 3000)
	sectionB := "# 第二部分\n" + strings.Repeat("乙", 3000)
	var md strings.Builder
	md.WriteString(sectionA + "\n\n" + sectionB)
	if chunks := buildEvidenceChunks(md.String()); len(chunks) != 2 {
		t.Fatalf("测试报告应切成 2 块，实际 %d", len(chunks))
	}

	card := ExtractEvidenceWithLLM(context.Background(), client, md.String(), "长报告")
	if card.ExtractionSource != "llm" {
		t.Fatalf("应使用模型抽取结果：%+v", card)
	}
	if atomic.LoadInt32(&calls) != 2 {
		t.Errorf("应调用模型 2 次（每块 1 次），实际 %d", calls)
	}
	if atomic.LoadInt32(&maxInFlight) < 2 {
		t.Errorf("多块应并发执行，最大并发 %d", maxInFlight)
	}
}

// 单块报告仍只调用一次模型。
func TestExtractEvidenceWithLLMSingleChunk(t *testing.T) {
	var calls int32
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		content, _ := json.Marshal(map[string]any{"title": "短报告", "goal": "目标", "coreClaim": "结论", "method": "方法", "data": "数据"})
		fmt.Fprint(w, chatBody(string(content)))
	})
	defer srv.Close()
	_ = ExtractEvidenceWithLLM(context.Background(), client, "# 短报告\n目标与结论。", "短报告")
	if atomic.LoadInt32(&calls) != 1 {
		t.Errorf("单块应只调用一次模型，实际 %d", calls)
	}
}
