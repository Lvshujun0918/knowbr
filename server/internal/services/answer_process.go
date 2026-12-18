package services

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"knowbr/server/internal/models"
)

const answerProcessElapsedCapMs = 24 * 60 * 60 * 1000

// BuildAnswerProcess 把前端上报的输入过程整理成服务端留痕与非指控性提示。
// 前端时间与粘贴次数都可以被篡改，只能作为教师复核的辅助线索，不做“AI 判定”。
func BuildAnswerProcess(kind, content string, in models.AnswerProcessInput) models.AnswerProcess {
	runes := utf8.RuneCountInString(strings.TrimSpace(content))
	elapsed := clampProcessInt(in.ElapsedMs, 0, answerProcessElapsedCapMs)
	events := clampProcessInt(in.InputEvents, 0, 100000)
	pastes := clampProcessInt(in.PasteCount, 0, 10000)
	pasted := clampProcessInt(in.PastedChars, 0, 500000)
	if runes > 0 && pasted > runes {
		pasted = runes
	}
	process := models.AnswerProcess{
		Kind:         kind,
		ContentRunes: runes,
		ElapsedMs:    elapsed,
		InputEvents:  events,
		PasteCount:   pastes,
		PastedChars:  pasted,
		Signals:      []string{},
		CreatedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	if pasted > 0 {
		ratio := 0.0
		if runes > 0 {
			ratio = float64(pasted) / float64(runes)
		}
		switch {
		case runes >= 40 && ratio >= 0.6:
			process.Signals = append(process.Signals, fmt.Sprintf("大部分内容来自粘贴（约 %d%%）", int(ratio*100+0.5)))
		case pasted >= 80:
			process.Signals = append(process.Signals, fmt.Sprintf("检测到粘贴输入（约 %d 字）", pasted))
		default:
			process.Signals = append(process.Signals, "检测到粘贴输入")
		}
	}
	if elapsed > 0 && runes >= 60 && elapsed < 15000 {
		process.Signals = append(process.Signals, fmt.Sprintf("作答用时偏短（%d 秒约 %d 字）", elapsed/1000, runes))
	}
	return process
}

func clampProcessInt(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
