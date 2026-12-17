package api

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"

	"knowbr/server/internal/services"
)

// 运行模式标签。
const (
	ModeDemo = "demo"
	ModeRule = "rule"
	ModeLLM  = "llm"
)

// fail 返回统一结构的错误响应，前端据此展示友好提示并保留用户输入。
func fail(c *gin.Context, status int, code, message, detail string) {
	c.JSON(status, gin.H{
		"ok": false,
		"error": gin.H{
			"code":    code,
			"message": message,
			"detail":  detail,
		},
	})
}

func failValidation(c *gin.Context, err error) {
	if ve, ok := err.(*services.ValidationError); ok {
		c.JSON(http.StatusBadRequest, gin.H{
			"ok": false,
			"error": gin.H{
				"code":    ve.Code,
				"field":   ve.Field,
				"message": ve.Message,
				"detail":  ve.Detail,
			},
		})
		return
	}
	fail(c, http.StatusBadRequest, "BAD_REQUEST", err.Error(), "")
}

func notFound(c *gin.Context) {
	fail(c, http.StatusNotFound, "NOT_FOUND", "学习记录不存在或已被删除。", "")
}

// modeInfo 返回模式标签与诚实说明文本。
// configured 表示服务端是否配置了大模型 API Key，fallback 非空表示已尝试调用但失败了。
func modeInfo(mode string, llmUsed bool, fallback, model string, configured bool) (label, notice string) {
	suffix := ""
	switch {
	case fallback != "":
		suffix = "服务端配了大模型，但这次调用未成功（" + fallback + "），系统自动回退到规则引擎，你提交的内容不会丢。"
	case !configured:
		suffix = "本次未配置大模型 API Key，结论全部来自内置规则和程序计算。"
	case !llmUsed:
		suffix = "这次按你的要求跳过了大模型，诊断和评分由内置规则和程序计算生成。"
	}
	switch mode {
	case ModeLLM:
		return "大模型模式", "这次诊断的自然语言由大模型（" + model + "）组织。诊断类别、指标数值和评分来自规则引擎与程序计算，模型没有改动它们。"
	case ModeDemo:
		return "演示模式（内置 PDF）", "当前使用系统内置演示 PDF（浙大人机 A Lab5 实验报告）与内置规则引擎运行，仅用于演示解析、证据卡与对话流程。" + suffix
	default:
		return "规则模板模式", "当前是规则模板模式：材料检查、诊断、分层提示和迁移评分都由内置规则生成。" + suffix
	}
}

// appModeInfo 返回首页展示的应用级运行模式标签与说明。
func appModeInfo(llm interface{ Available() bool }) (label, notice string) {
	if llm != nil && llm.Available() {
		return "大模型模式（已配置）", "服务端已配置大模型 API Key：诊断与反馈的自然语言会交给大模型组织，指标数值、诊断类别和迁移评分仍由程序与规则引擎计算。调用失败时自动回退到规则模板，已填写的内容不会丢。"
	}
	return "规则模板模式", "没检测到大模型 API Key：材料检查、诊断、分层提示和迁移评分全由内置规则完成，不依赖外部服务。"
}

func rawOrNil(s string) json.RawMessage {
	if s == "" {
		return nil
	}
	return json.RawMessage(s)
}

func decodeJSON[T any](s string) (T, bool) {
	var out T
	if s == "" {
		return out, false
	}
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return out, false
	}
	return out, true
}

func encodeJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
