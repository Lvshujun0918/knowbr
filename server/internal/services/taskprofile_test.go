package services

import (
	"testing"

	"knowbr/server/internal/content"
)

// 每个内置任务类型都必须有 Profile；新增/重复注册与白名单过滤符合预期。
func TestTaskProfileRegistryCoversBuiltins(t *testing.T) {
	for _, tt := range content.TaskTypes {
		p, ok := TaskProfileByCode(tt.Code)
		if !ok {
			t.Errorf("缺少任务 Profile：%s", tt.Code)
			continue
		}
		if p.Label == "" {
			t.Errorf("任务 Profile %s 缺少中文名", tt.Code)
		}
		if tt.Code != content.TaskGeneric && len(p.Signals) == 0 {
			t.Errorf("任务 Profile %s 缺少识别信号", tt.Code)
		}
		if specs := p.EvidenceSpecs(); len(specs) == 0 {
			t.Errorf("任务 Profile %s 缺少证据定义", tt.Code)
		}
	}

	custom := TaskProfile{
		Code: "test_task_profile", Label: "测试任务",
		Signals:        []string{"测试信号"},
		AllowedTools:   []string{ToolEvidence, ToolPermitted},
		AllowedActions: []string{AgentGiveHint, AgentVerifyRevision},
		PromptNote:     "只讨论测试范围",
	}
	if err := RegisterTaskProfile(custom); err != nil {
		t.Fatalf("首次注册任务 Profile 应成功：%v", err)
	}
	if err := RegisterTaskProfile(custom); err == nil {
		t.Fatal("重复注册任务 Profile 应报错")
	}
	got, ok := TaskProfileByCode("test_task_profile")
	if !ok || got.PromptNote != "只讨论测试范围" {
		t.Errorf("注册的 Profile 读取异常：%+v", got)
	}
	if ToolsAllowedForTask("test_task_profile", ToolEvidence) != true {
		t.Error("白名单内工具应允许")
	}
	if ToolsAllowedForTask("test_task_profile", ToolMetrics) != false {
		t.Error("白名单外工具应被过滤")
	}
	if ActionsAllowedForTask("test_task_profile", AgentGiveHint) != true {
		t.Error("白名单内动作应允许")
	}
	if ActionsAllowedForTask("test_task_profile", AgentComplete) != false {
		t.Error("白名单外动作应被过滤")
	}
	// 未配置白名单的任务默认全部允许。
	if !ToolsAllowedForTask(content.TaskClassification, ToolMetrics) || !ActionsAllowedForTask(content.TaskClassification, AgentComplete) {
		t.Error("默认 Profile 应允许全部内置工具与动作")
	}
	if !ToolsAllowedForTask("unknown_task", ToolMetrics) {
		t.Error("未知任务类型默认不额外限制")
	}
}

// Profile 的任务专属提示约束会注入决策提示；未配置时不产生额外文本。
func TestTaskProfilePromptNote(t *testing.T) {
	if note := taskPromptNote(content.TaskClassification); note != "" {
		t.Errorf("内置 Profile 默认没有任务专属提示：%q", note)
	}
	if note := taskPromptNote("test_task_profile"); note != "只讨论测试范围" {
		t.Errorf("应返回注册的提示约束：%q", note)
	}
}
