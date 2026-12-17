package services

import (
	"strings"
	"testing"
)

// 工具结果超过预算时在记录与事件里同时截断，避免 ReAct 上下文被单个工具结果撑爆。
func TestToolResultBudgetTruncatesTraceAndEvent(t *testing.T) {
	tool := fakeTool{
		spec: ToolSpec{Name: "test_long_tool", Purpose: "测试长结果", Desc: "返回很长的文本"},
		out:  strings.Repeat("长", 60),
	}
	env := ToolEnv{MaxResultRunes: 10}
	var events []AgentEvent
	call := executeToolCall(tool, env, nil, func(ev AgentEvent) {
		events = append(events, ev)
	})
	if r := []rune(call.Result); len(r) > 11 {
		t.Errorf("工具结果应截断到预算内，实际 %d 字", len(r))
	}
	if !strings.HasSuffix(call.Result, "…") {
		t.Errorf("截断结果应以省略号提示：%q", call.Result)
	}
	if len(events) < 2 || events[1].Type != "tool_end" || events[1].Result != call.Result {
		t.Errorf("tool_end 事件应携带截断后的结果：%+v", events)
	}

	// 规则与 ReAct 默认都有结果预算，不会无限拼接工具输出。
	env = newToolEnv(agentInputFromDemo(t), nil, BuildAgentMemory(nil))
	if env.MaxResultRunes != defaultToolResultRunes {
		t.Errorf("默认工具预算应为 %d，实际 %d", defaultToolResultRunes, env.MaxResultRunes)
	}
}
