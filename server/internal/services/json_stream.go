package services

import (
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// jsonFieldExtractor 从流式 JSON 文本中按路径提取白名单字符串字段的增量。
// 只处理字符串字面量，数字/布尔/枚举由最终完整 JSON 解析给出；路径白名单可防止
// 迁移题参考答案等敏感字段在作答前被推到前端。
type jsonFieldExtractor struct {
	allow func(path string) bool
	emit  func(field, text string)
	state jsonStreamState
	stack []jsonStreamFrame
	str   *jsonStreamString
	done  bool
}

type jsonStreamFrame struct {
	isArray bool
	path    string
	key     string
	index   int
}

type jsonStreamState int

const (
	jsonStateRoot jsonStreamState = iota
	jsonStateValue
	jsonStateObjectKeyOrEnd
	jsonStateObjectColon
	jsonStateObjectCommaOrEnd
	jsonStateArrayValueOrEnd
	jsonStateArrayCommaOrEnd
	jsonStateString
	jsonStateEscape
	jsonStateUnicode
	jsonStateSimple
	jsonStateDone
)

type jsonStreamString struct {
	isKey         bool
	field         string
	allow         bool
	keyBuf        strings.Builder
	unicodeDigits int
	unicodeVal    rune
	pendingHigh   rune
}

type fieldDelta struct {
	field string
	text  string
}

func newJSONFieldExtractor(allow func(string) bool, emit func(field, text string)) *jsonFieldExtractor {
	return &jsonFieldExtractor{allow: allow, emit: emit, state: jsonStateRoot}
}

// Feed 消费一段模型输出增量，把本段内白名单字段的文本增量回调出去。
func (e *jsonFieldExtractor) Feed(chunk string) {
	if e.done || chunk == "" {
		return
	}
	var out []fieldDelta
	for _, r := range chunk {
		e.step(r, &out)
		if e.done {
			break
		}
	}
	for _, d := range out {
		if d.field != "" && d.text != "" && e.emit != nil {
			e.emit(d.field, d.text)
		}
	}
}

func (e *jsonFieldExtractor) writeRune(r rune, out *[]fieldDelta) {
	s := e.str
	if s == nil {
		return
	}
	if s.isKey {
		s.keyBuf.WriteRune(r)
		return
	}
	if !s.allow {
		return
	}
	if n := len(*out); n > 0 && (*out)[n-1].field == s.field {
		(*out)[n-1].text += string(r)
	} else {
		*out = append(*out, fieldDelta{field: s.field, text: string(r)})
	}
}

func (e *jsonFieldExtractor) appendStringRune(r rune, out *[]fieldDelta) {
	s := e.str
	if s == nil {
		return
	}
	if s.pendingHigh != 0 {
		s.pendingHigh = 0
		e.writeRune(utf8.RuneError, out)
	}
	e.writeRune(r, out)
}

func hexValue(r rune) int {
	switch {
	case r >= '0' && r <= '9':
		return int(r - '0')
	case r >= 'a' && r <= 'f':
		return int(r-'a') + 10
	case r >= 'A' && r <= 'F':
		return int(r-'A') + 10
	}
	return -1
}

func isJSONSpace(r rune) bool {
	return r == ' ' || r == '\n' || r == '\r' || r == '\t'
}

func (e *jsonFieldExtractor) nextValuePath() string {
	if len(e.stack) == 0 {
		return ""
	}
	top := &e.stack[len(e.stack)-1]
	if top.isArray {
		return top.path + "[" + strconv.Itoa(top.index) + "]"
	}
	if top.path == "" {
		return top.key
	}
	return top.path + "." + top.key
}

func (e *jsonFieldExtractor) finishValue() {
	if len(e.stack) == 0 {
		e.state = jsonStateDone
		e.done = true
		return
	}
	top := &e.stack[len(e.stack)-1]
	if top.isArray {
		top.index++
		e.state = jsonStateArrayCommaOrEnd
	} else {
		e.state = jsonStateObjectCommaOrEnd
	}
}

func (e *jsonFieldExtractor) popContainer() {
	if len(e.stack) == 0 {
		e.state = jsonStateDone
		e.done = true
		return
	}
	e.stack = e.stack[:len(e.stack)-1]
	e.finishValue()
}

func (e *jsonFieldExtractor) stepSimple(r rune, out *[]fieldDelta) {
	if isJSONSpace(r) {
		e.finishValue()
		return
	}
	if r != ',' && r != '}' && r != ']' {
		return
	}
	e.finishValue()
	if e.state == jsonStateObjectCommaOrEnd {
		switch r {
		case ',':
			e.state = jsonStateObjectKeyOrEnd
		case '}':
			e.popContainer()
		}
		return
	}
	if e.state == jsonStateArrayCommaOrEnd {
		switch r {
		case ',':
			e.state = jsonStateArrayValueOrEnd
		case ']':
			e.popContainer()
		}
	}
}

func (e *jsonFieldExtractor) step(r rune, out *[]fieldDelta) {
	switch e.state {
	case jsonStateRoot:
		if r == '{' {
			e.stack = append(e.stack, jsonStreamFrame{isArray: false, path: ""})
			e.state = jsonStateObjectKeyOrEnd
		}
	case jsonStateValue:
		switch {
		case isJSONSpace(r):
		case r == '"':
			path := e.nextValuePath()
			allow := e.allow != nil && e.allow(path)
			e.str = &jsonStreamString{field: path, allow: allow}
			e.state = jsonStateString
		case r == '{':
			e.stack = append(e.stack, jsonStreamFrame{isArray: false, path: e.nextValuePath()})
			e.state = jsonStateObjectKeyOrEnd
		case r == '[':
			e.stack = append(e.stack, jsonStreamFrame{isArray: true, path: e.nextValuePath(), index: 0})
			e.state = jsonStateArrayValueOrEnd
		default:
			e.state = jsonStateSimple
			e.stepSimple(r, out)
		}
	case jsonStateObjectKeyOrEnd:
		switch {
		case isJSONSpace(r):
		case r == '}':
			e.popContainer()
		case r == '"':
			e.str = &jsonStreamString{isKey: true}
			e.state = jsonStateString
		}
	case jsonStateObjectColon:
		if r == ':' {
			e.state = jsonStateValue
		}
	case jsonStateObjectCommaOrEnd:
		switch {
		case isJSONSpace(r):
		case r == ',':
			e.state = jsonStateObjectKeyOrEnd
		case r == '}':
			e.popContainer()
		}
	case jsonStateArrayValueOrEnd:
		switch {
		case isJSONSpace(r):
		case r == ']':
			e.popContainer()
		default:
			e.state = jsonStateValue
			e.step(r, out)
		}
	case jsonStateArrayCommaOrEnd:
		switch {
		case isJSONSpace(r):
		case r == ',':
			e.state = jsonStateArrayValueOrEnd
		case r == ']':
			e.popContainer()
		}
	case jsonStateString:
		if r == '"' {
			s := e.str
			if s == nil {
				e.state = jsonStateDone
				e.done = true
				return
			}
			if s.pendingHigh != 0 {
				s.pendingHigh = 0
				e.writeRune(utf8.RuneError, out)
			}
			if s.isKey {
				if len(e.stack) > 0 {
					e.stack[len(e.stack)-1].key = s.keyBuf.String()
				}
				e.str = nil
				e.state = jsonStateObjectColon
			} else {
				e.str = nil
				e.finishValue()
			}
			return
		}
		if r == '\\' {
			e.state = jsonStateEscape
			return
		}
		e.appendStringRune(r, out)
	case jsonStateEscape:
		s := e.str
		if s == nil {
			e.state = jsonStateDone
			e.done = true
			return
		}
		switch r {
		case 'u':
			s.unicodeDigits = 0
			s.unicodeVal = 0
			e.state = jsonStateUnicode
		case '"', '\\', '/':
			e.appendStringRune(r, out)
			e.state = jsonStateString
		case 'b':
			e.appendStringRune('\b', out)
			e.state = jsonStateString
		case 'f':
			e.appendStringRune('\f', out)
			e.state = jsonStateString
		case 'n':
			e.appendStringRune('\n', out)
			e.state = jsonStateString
		case 'r':
			e.appendStringRune('\r', out)
			e.state = jsonStateString
		case 't':
			e.appendStringRune('\t', out)
			e.state = jsonStateString
		default:
			e.appendStringRune(r, out)
			e.state = jsonStateString
		}
	case jsonStateUnicode:
		s := e.str
		if s == nil {
			e.state = jsonStateDone
			e.done = true
			return
		}
		hex := hexValue(r)
		if hex < 0 {
			e.appendStringRune('u', out)
			e.state = jsonStateString
			return
		}
		s.unicodeVal = s.unicodeVal*16 + rune(hex)
		s.unicodeDigits++
		if s.unicodeDigits < 4 {
			return
		}
		val := s.unicodeVal
		s.unicodeDigits = 0
		s.unicodeVal = 0
		e.state = jsonStateString
		switch {
		case val >= 0xD800 && val <= 0xDBFF:
			if s.pendingHigh != 0 {
				s.pendingHigh = 0
				e.writeRune(utf8.RuneError, out)
			}
			s.pendingHigh = val
		case val >= 0xDC00 && val <= 0xDFFF:
			if s.pendingHigh != 0 {
				combined := utf16.DecodeRune(s.pendingHigh, val)
				s.pendingHigh = 0
				e.writeRune(combined, out)
			} else {
				e.writeRune(utf8.RuneError, out)
			}
		default:
			if s.pendingHigh != 0 {
				s.pendingHigh = 0
				e.writeRune(utf8.RuneError, out)
			}
			e.writeRune(val, out)
		}
	case jsonStateSimple:
		e.stepSimple(r, out)
	}
}

// indexedPathIndex 解析形如 claims[0].judgment 的路径；sub 为空表示数组元素本身。
func indexedPathIndex(path, field string) (int, string, bool) {
	prefix := field + "["
	if !strings.HasPrefix(path, prefix) {
		return 0, "", false
	}
	rest := path[len(prefix):]
	end := strings.IndexByte(rest, ']')
	if end <= 0 {
		return 0, "", false
	}
	n, err := strconv.Atoi(rest[:end])
	if err != nil || n < 0 {
		return 0, "", false
	}
	sub := rest[end+1:]
	if strings.HasPrefix(sub, ".") {
		sub = sub[1:]
	} else if sub != "" {
		return 0, "", false
	}
	return n, sub, true
}

func diagnosisStreamField(path string) bool {
	switch path {
	case "mainIssue", "reasoning", "nextStep":
		return true
	}
	if _, sub, ok := indexedPathIndex(path, "claims"); ok {
		return sub == "quote" || sub == "judgment" || sub == "nextQuestion"
	}
	return false
}

func hintGenerateStreamField(path string) bool {
	switch path {
	case "content", "why", "targetKnowledge":
		return true
	}
	return false
}

func revisionAssessStreamField(path string) bool {
	if path == "feedback" {
		return true
	}
	for _, field := range []string{"points", "addedPoints", "stillMissing"} {
		if _, sub, ok := indexedPathIndex(path, field); ok && sub == "" {
			return true
		}
	}
	return false
}

func transferGenerateStreamField(path string) bool {
	switch path {
	case "topic", "scenario", "knowledgePoint", "context", "question", "answerRequirement":
		return true
	}
	if _, sub, ok := indexedPathIndex(path, "requiredData"); ok && sub == "" {
		return true
	}
	if _, sub, ok := indexedPathIndex(path, "rubric"); ok && sub == "title" {
		return true
	}
	// referenceAnswer / expectedPoints 等答案字段明确不在白名单内，作答前不能流出。
	return false
}

func transferScoreStreamField(path string) bool {
	switch path {
	case "summary":
		return true
	}
	if _, sub, ok := indexedPathIndex(path, "missingPoints"); ok && sub == "" {
		return true
	}
	if _, sub, ok := indexedPathIndex(path, "dimensions"); ok && sub == "reason" {
		return true
	}
	return false
}
