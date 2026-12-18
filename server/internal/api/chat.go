package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

const (
	chatQuestionMaxRunes = 2000
	chatAnswerTimeout    = 30 * time.Second
)

func chatMessageDTO(m models.ChatMessage) models.ChatMessageDTO {
	dto := models.ChatMessageDTO{
		ID:        m.ID,
		CreatedAt: m.CreatedAt.Format(time.RFC3339),
		Role:      m.Role,
		Kind:      m.Kind,
		Content:   m.Content,
	}
	if strings.TrimSpace(m.PayloadJSON) != "" {
		dto.Payload = []byte(m.PayloadJSON)
	}
	return dto
}

func (s *Server) addChatMessage(sessionID, role, kind, content string, payload any) (*models.ChatMessage, error) {
	payloadJSON := ""
	if payload != nil {
		payloadJSON = encodeJSON(payload)
	}
	msg := &models.ChatMessage{
		SessionID:   sessionID,
		CreatedAt:   time.Now().UTC(),
		Role:        role,
		Kind:        kind,
		Content:     content,
		PayloadJSON: payloadJSON,
	}
	if err := s.store.CreateChatMessage(msg); err != nil {
		return nil, err
	}
	return msg, nil
}

func (s *Server) chatMessages(sessionID string) ([]models.ChatMessageDTO, error) {
	list, err := s.store.ListChatMessages(sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]models.ChatMessageDTO, 0, len(list))
	for _, m := range list {
		out = append(out, chatMessageDTO(m))
	}
	return out, nil
}

// sessionMaterialContext 读取会话关联的材料与证据卡；旧的手动填表会话返回 nil。
func (s *Server) sessionMaterialContext(sess *models.Session) (*models.Material, *services.EvidenceCard) {
	if sess == nil || sess.MaterialID == "" {
		return nil, nil
	}
	m, err := s.store.GetMaterial(sess.MaterialID)
	if err != nil {
		return nil, nil
	}
	var ev services.EvidenceCard
	if strings.TrimSpace(m.EvidenceJSON) != "" {
		if err := json.Unmarshal([]byte(m.EvidenceJSON), &ev); err != nil {
			return m, nil
		}
		return m, &ev
	}
	return m, nil
}

// GetChat 处理 GET /api/sessions/:id/chat：返回对话消息列表与最新会话状态。
func (s *Server) GetChat(c *gin.Context) {
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	msgs, err := s.chatMessages(sess.ID)
	if err != nil {
		fail(c, 500, "INTERNAL", "读取对话失败："+err.Error(), "")
		return
	}
	c.JSON(200, gin.H{"ok": true, "messages": msgs, "session": s.sessionDTO(sess)})
}

// PostChat 处理 POST /api/sessions/:id/chat：学生提问或首条回复。
// 首条回复被记为学生自己的实验解释并触发诊断；之后的提问走报告问答。
func (s *Server) PostChat(c *gin.Context) {
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	var body struct {
		Message string `json:"message"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, "BAD_JSON", "消息格式不正确，请检查后重试。", err.Error())
		return
	}
	message := strings.TrimSpace(body.Message)
	if message == "" {
		fail(c, 400, "CHAT_EMPTY", "请先写下你的问题或对报告的理解。", "")
		return
	}
	if utf8.RuneCountInString(message) > chatQuestionMaxRunes {
		fail(c, 400, "CHAT_TOO_LONG", "单条消息请控制在 2000 字以内。", "")
		return
	}
	if _, err := s.addChatMessage(sess.ID, models.ChatRoleUser, models.ChatKindText, message, nil); err != nil {
		fail(c, 500, "INTERNAL", "保存消息失败："+err.Error(), "")
		return
	}
	ctx := s.withCapabilityObserver(c.Request.Context(), sess.ID)
	mat, ev := s.sessionMaterialContext(sess)

	if strings.TrimSpace(sess.StudentInitialExplanation) == "" {
		sess.StudentInitialExplanation = message
		if strings.TrimSpace(sess.StudentQuestion) == "" {
			sess.StudentQuestion = message
		}
		s.recomputeDiagnosis(ctx, sess, mat, ev)
		diag, _ := decodeJSON[services.Diagnosis](sess.DiagnosisJSON)

		// 如果学生第一条就是疑问，先解答疑惑，再给诊断卡，再反问。
		if looksLikeQuestion(message) {
			answer, err := s.answerChatQuestion(ctx, sess, message, mat, ev)
			if err != nil {
				answer = "这个问题暂时没有得到回答：" + err.Error()
			}
			if _, err := s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindText, answer, nil); err != nil {
				fail(c, 500, "INTERNAL", "保存回答失败："+err.Error(), "")
				return
			}
			s.appendAskTurn(sess, message, answer)
		}
		if _, err := s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindDiagnosis, diag.MainIssue, diag); err != nil {
			fail(c, 500, "INTERNAL", "保存诊断卡片失败："+err.Error(), "")
			return
		}
		if probe := followUpQuestion(diag); probe != "" {
			if _, err := s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindText, probe, nil); err != nil {
				fail(c, 500, "INTERNAL", "保存追问失败："+err.Error(), "")
				return
			}
		}
	} else {
		answer, err := s.answerChatQuestion(ctx, sess, message, mat, ev)
		if err != nil {
			answer = "这个问题暂时没有得到回答：" + err.Error()
		}
		if _, err := s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindText, answer, nil); err != nil {
			fail(c, 500, "INTERNAL", "保存回答失败："+err.Error(), "")
			return
		}
		s.appendAskTurn(sess, message, answer)
	}
	var agentInfo gin.H
	result, execResult, err := s.runChatAgentStep(ctx, sess, "", false, false)
	if err != nil {
		log.Printf("记录智能体决策建议失败：%v", err)
	} else {
		agentInfo = chatAgentPayload(result, execResult)
	}
	sess.UpdatedAt = time.Now().UTC()
	if err := s.store.Save(sess); err != nil {
		fail(c, 500, "INTERNAL", "保存会话失败："+err.Error(), "")
		return
	}
	s.respondChat(c, sess, agentInfo)
}

func (s *Server) appendAskTurn(sess *models.Session, question, answer string) {
	asks, _ := decodeJSON[[]models.AskTurn](sess.AsksJSON)
	asks = append(asks, models.AskTurn{
		Question:  question,
		Answer:    answer,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	})
	sess.AsksJSON = encodeJSON(asks)
}

func looksLikeQuestion(text string) bool {
	if strings.ContainsAny(text, "?？") {
		return true
	}
	for _, w := range []string{"吗", "为什么", "怎么", "如何", "是否", "能不能", "可不可以", "什么", "哪", "是不是", "请问"} {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

func followUpQuestion(diag services.Diagnosis) string {
	for _, want := range []string{services.ClaimError, services.ClaimPartial, services.ClaimInsufficient} {
		for _, c := range diag.Claims {
			if c.Status == want && strings.TrimSpace(c.NextQuestion) != "" {
				return c.NextQuestion
			}
		}
	}
	if strings.TrimSpace(diag.NextStep) != "" {
		return diag.NextStep
	}
	return "先说说你自己的判断：你认为这份报告的结果怎么样？依据是哪一项结果？"
}

// recomputeDiagnosis 依据学生首条解释与报告证据重新诊断，保持旧流程的规则引擎与字段不变。
func (s *Server) recomputeDiagnosis(ctx context.Context, sess *models.Session, mat *models.Material, ev *services.EvidenceCard) {
	metrics, _ := decodeJSON[services.MatrixMetrics](sess.MetricsJSON)
	var mp *services.MatrixMetrics
	if metrics.Total > 0 || len(metrics.Classes) > 0 {
		mp = &metrics
	}
	override := ""
	if ev != nil {
		override = ev.Profile
	}
	input := services.DiagnoseInput{
		ExperimentTitle:    sess.ExperimentTitle,
		ExperimentGoal:     sess.ExperimentGoal,
		ModelName:          sess.ModelName,
		Explanation:        sess.StudentInitialExplanation,
		Question:           sess.StudentQuestion,
		DatasetDescription: sess.DatasetDescription,
		MetricsText:        sess.MetricsText,
		ExecutionLog:       sess.ExecutionLog,
		CodeSnippet:        sess.CodeSnippet,
		HaveMatrix:         mp != nil,
		Metrics:            mp,
		HaveMaterial:       mat != nil,
		Evidence:           ev,
		TaskTypeOverride:   override,
	}
	diag := services.Diagnose(input)
	if s.llm.Available() {
		llmCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		enhanced, err := services.AnalyzeDiagnosisWithLLM(llmCtx, s.llm, diag, input)
		cancel()
		if err != nil {
			sess.LLMFallbackReason = truncateForColumn(err.Error(), 240)
		} else {
			diag = enhanced
			sess.Mode = ModeLLM
			sess.LLMUsed = true
			sess.LLMFallbackReason = ""
		}
	}
	sess.DiagnosisJSON = encodeJSON(diag)
	sess.MainIssue = truncateForColumn(diag.MainIssue, 240)
	sess.CategoriesCSV = services.CategoriesCSV(diag.Categories)
	sess.PrimaryArchetype = diag.PrimaryArchetype
	sess.TeacherIntervention = diag.TeacherIntervention
	if sess.Status == models.StatusDiagnosed {
		sess.Status = models.StatusDiagnosed
	}
}

// answerChatQuestion 回答学生针对报告的提问：优先走大模型（带报告数字校验），规则模式下只返回报告原文摘录。
func (s *Server) answerChatQuestion(ctx context.Context, sess *models.Session, question string, mat *models.Material, ev *services.EvidenceCard) (string, error) {
	diag, _ := decodeJSON[services.Diagnosis](sess.DiagnosisJSON)
	metrics, _ := decodeJSON[services.MatrixMetrics](sess.MetricsJSON)
	hints, _ := decodeJSON[[]models.Hint](sess.HintsJSON)
	revisions, _ := decodeJSON[[]models.Revision](sess.RevisionsJSON)
	report := ""
	if mat != nil {
		report = selectReportExcerpt(mat.Markdown, question, 4000)
	}
	if !s.llm.Available() {
		return ruleAnswerQuestion(report, ev, question), nil
	}
	askCtx, cancel := context.WithTimeout(ctx, chatAnswerTimeout)
	defer cancel()
	return s.llm.AnswerQuestion(askCtx, services.AskRequest{
		Question:    question,
		TaskType:    diag.TaskType,
		Diagnosis:   diag,
		Metrics:     metricsPtr(metrics),
		Hints:       hints,
		Revisions:   revisions,
		Title:       sess.ExperimentTitle,
		Goal:        sess.ExperimentGoal,
		Dataset:     sess.DatasetDescription,
		ModelName:   sess.ModelName,
		Log:         sess.ExecutionLog,
		Explanation: sess.StudentInitialExplanation,
		StudentQ:    sess.StudentQuestion,
		Report:      report,
		Evidence:    ev,
	})
}

// ruleAnswerQuestion 在未配置大模型时给出诚实的降级回答：只摘录报告证据，不自由组织结论。
func ruleAnswerQuestion(report string, ev *services.EvidenceCard, question string) string {
	lines := searchReportLines(report, question, 3)
	if len(lines) == 0 && ev != nil {
		for i, kr := range ev.KeyResults {
			if i >= 2 {
				break
			}
			lines = append(lines, kr.Label+"："+kr.Value)
		}
		if ev.CoreClaim != "" && len(lines) == 0 {
			lines = append(lines, "报告核心声明："+ev.CoreClaim)
		}
	}
	if len(lines) == 0 {
		return "当前是规则模式（未配置大模型），我在报告里没有找到与这个问题直接相关的内容。可以先查看左侧的报告原文与证据卡；也可以把想法写进修正解释，配置大模型后可以直接追问。"
	}
	var b strings.Builder
	b.WriteString("当前是规则模式（未配置大模型），我不能自由组织回答；下面是我按报告原文找到的相关内容：\n")
	for i, line := range lines {
		fmt.Fprintf(&b, "%d. %s\n", i+1, line)
	}
	b.WriteString("配置大模型后可以直接追问；也可以把想法写进修正解释。")
	return b.String()
}

func questionBigrams(q string) []string {
	clean := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\n', '\t', '，', '。', '？', '?', '！', '!', '、', '；', ';', '：', ':', '（', '）', '(', ')', '"', '\'', '“', '”':
			return -1
		}
		return r
	}, strings.ToLower(q))
	rs := []rune(clean)
	if len(rs) < 2 {
		if len(rs) == 1 {
			return []string{string(rs)}
		}
		return nil
	}
	out := make([]string, 0, len(rs)-1)
	for i := 0; i+1 < len(rs); i++ {
		out = append(out, string(rs[i:i+2]))
	}
	return out
}

func searchReportLines(report, question string, max int) []string {
	if strings.TrimSpace(report) == "" {
		return nil
	}
	tokens := questionBigrams(question)
	if len(tokens) == 0 {
		return nil
	}
	type scored struct {
		line  string
		score int
		order int
	}
	var candidates []scored
	for i, raw := range strings.Split(report, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "$$") || strings.HasPrefix(line, "```") || line == "" {
			continue
		}
		if strings.HasPrefix(line, "|") {
			// 表格行也是报告证据：把竖线换成空格，保留单元格文本。
			cells := strings.Split(strings.Trim(line, "|"), "|")
			parts := make([]string, 0, len(cells))
			sepOnly := true
			for _, c := range cells {
				c = strings.TrimSpace(c)
				if c != "" && strings.Trim(c, ":- ") != "" {
					sepOnly = false
				}
				if c != "" {
					parts = append(parts, c)
				}
			}
			if sepOnly {
				continue
			}
			line = strings.Join(parts, " ")
		}
		if len([]rune(line)) < 4 {
			continue
		}
		line = strings.TrimLeft(line, "#-*+ ")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		low := strings.ToLower(line)
		score := 0
		for _, tok := range tokens {
			if strings.Contains(low, tok) {
				score++
			}
		}
		if score > 0 {
			if strings.ContainsAny(line, "0123456789") {
				score++
			}
			candidates = append(candidates, scored{line: truncateRunes(line, 180), score: score, order: i})
		}
	}
	// 选择得分最高的几行，保持原文顺序；不把重叠的相邻行重复输出。
	best := make([]scored, 0, len(candidates))
	for _, c := range candidates {
		dup := false
		for _, b := range best {
			if b.line == c.line {
				dup = true
				break
			}
		}
		if !dup {
			best = append(best, c)
		}
	}
	for i := 0; i < len(best); i++ {
		for j := i + 1; j < len(best); j++ {
			if best[j].score > best[i].score || (best[j].score == best[i].score && best[j].order < best[i].order) {
				best[i], best[j] = best[j], best[i]
			}
		}
	}
	if len(best) > max {
		best = best[:max]
	}
	for i := 0; i < len(best); i++ {
		for j := i + 1; j < len(best); j++ {
			if best[j].order < best[i].order {
				best[i], best[j] = best[j], best[i]
			}
		}
	}
	out := make([]string, 0, len(best))
	for _, b := range best {
		out = append(out, b.line)
	}
	return out
}

func selectReportExcerpt(report, question string, maxRunes int) string {
	report = strings.TrimSpace(report)
	if report == "" {
		return ""
	}
	if len([]rune(report)) <= maxRunes {
		return report
	}
	lines := searchReportLines(report, question, 16)
	var b strings.Builder
	b.WriteString("【与问题相关的报告片段】\n")
	for _, l := range lines {
		b.WriteString(l)
		b.WriteString("\n")
	}
	b.WriteString("【报告开头摘录】\n")
	b.WriteString(truncateRunes(report, maxRunes/2))
	return truncateRunes(b.String(), maxRunes)
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// PostChatAction 处理 POST /api/sessions/:id/chat/action：对话里的结构化动作。
// 现有提示、修正、迁移与摘要能力都复用原服务，只是改成卡片消息返回。
func (s *Server) PostChatAction(c *gin.Context) {
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	var body struct {
		Action  string `json:"action"`
		Content string `json:"content"`
		Answer  string `json:"answer"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, "BAD_JSON", "请求格式不正确。", err.Error())
		return
	}
	switch body.Action {
	case "hint":
		s.chatActionHint(c, sess)
	case "revision":
		s.chatActionRevision(c, sess, body.Content)
	case "transfer":
		s.chatActionTransfer(c, sess)
	case "transfer_answer":
		s.chatActionTransferAnswer(c, sess, body.Answer)
	case "complete":
		s.chatActionComplete(c, sess)
	default:
		fail(c, 400, "UNKNOWN_ACTION", "不支持的对话动作。", body.Action)
	}
}

func (s *Server) chatActionHint(c *gin.Context, sess *models.Session) {
	hints, _ := decodeJSON[[]models.Hint](sess.HintsJSON)
	if len(hints) >= 3 {
		fail(c, 400, "HINT_EXHAUSTED", "三级提示已经全部给出，可以提交你的修正解释或进入迁移测试。", "")
		return
	}
	result, execResult, err := s.runChatAgentStep(c.Request.Context(), sess, services.AgentGiveHint, true, true)
	if err != nil {
		fail(c, 400, "HINT_FAILED", "智能体暂时无法给出提示："+err.Error(), "")
		return
	}
	sess.UpdatedAt = time.Now().UTC()
	if err := s.store.Save(sess); err != nil {
		fail(c, 500, "INTERNAL", "保存提示失败："+err.Error(), "")
		return
	}
	s.respondChat(c, sess, chatAgentPayload(result, execResult))
}

func (s *Server) chatActionRevision(c *gin.Context, sess *models.Session, content string) {
	content = strings.TrimSpace(content)
	if content == "" {
		fail(c, 400, "REVISION_EMPTY", "请先写下你现在的解释，再提交。提交后系统会判断是否有所修正。", "")
		return
	}
	if utf8.RuneCountInString(content) > chatQuestionMaxRunes {
		fail(c, 400, "REVISION_TOO_LONG", "修正解释请控制在 2000 字以内。", "")
		return
	}
	if _, err := s.addChatMessage(sess.ID, models.ChatRoleUser, models.ChatKindText, content, nil); err != nil {
		fail(c, 500, "INTERNAL", "保存消息失败："+err.Error(), "")
		return
	}
	diag, _ := decodeJSON[services.Diagnosis](sess.DiagnosisJSON)
	metrics, _ := decodeJSON[services.MatrixMetrics](sess.MetricsJSON)
	revisions, _ := decodeJSON[[]models.Revision](sess.RevisionsJSON)
	state, ok := decodeJSON[models.HintState](sess.HintStateJSON)
	if !ok {
		state = models.HintState{NextLevel: 1, MaxLevel: 3}
	}
	_, ev := s.sessionMaterialContext(sess)
	req := services.RevisionRequest{
		Content:            content,
		InitialExplanation: sess.StudentInitialExplanation,
		Previous:           revisions,
		Diagnosis:          diag,
		Metrics:            metricsPtr(metrics),
		State:              state,
		TaskType:           diag.TaskType,
		Evidence:           ev,
	}
	ctx := s.withCapabilityObserver(c.Request.Context(), sess.ID)
	res := services.AnalyzeRevision(req)
	if s.llm.Available() {
		llmCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		llmRes, err := services.AnalyzeRevisionWithLLM(llmCtx, s.llm, req, res)
		cancel()
		if err != nil {
			log.Printf("大模型分析修正失败，沿用规则判断：%v", err)
		} else {
			res = llmRes
		}
	}
	revisions = append(revisions, res.Revision)
	sess.RevisionsJSON = encodeJSON(revisions)
	newState := res.State
	escalated := false
	if newState.NoProgressRounds >= 2 && !newState.TeacherIntervention {
		newState.TeacherIntervention = true
		newState.TeacherReason = "连续两轮修正解释没有进展，建议教师介入。"
		escalated = true
	}
	if newState.TeacherIntervention {
		sess.TeacherIntervention = true
	}
	sess.HintStateJSON = encodeJSON(newState)
	if sess.Status == models.StatusDiagnosed {
		sess.Status = models.StatusTutoring
	}
	sess.UpdatedAt = time.Now().UTC()
	if _, err := s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindRevision, res.Revision.Feedback, gin.H{
		"revision":  res.Revision,
		"improved":  res.Improved,
		"hintState": newState,
	}); err != nil {
		fail(c, 500, "INTERNAL", "保存修正反馈失败："+err.Error(), "")
		return
	}
	if escalated {
		_, _ = s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindText,
			"这已经是连续两轮没有进展了，我把本次学习标记为建议教师介入，并记录了原因："+newState.TeacherReason, nil)
	}
	var agentInfo gin.H
	result, execResult, err := s.runChatAgentStep(ctx, sess, "", true, false)
	if err != nil {
		log.Printf("修正后继续决策失败：%v", err)
	} else {
		agentInfo = chatAgentPayload(result, execResult)
	}
	if err := s.store.Save(sess); err != nil {
		fail(c, 500, "INTERNAL", "保存解释失败："+err.Error(), "")
		return
	}
	s.respondChat(c, sess, agentInfo)
}

func (s *Server) chatActionTransfer(c *gin.Context, sess *models.Session) {
	result, execResult, err := s.runChatAgentStep(c.Request.Context(), sess, services.AgentAdvanceTransfer, true, false)
	if err != nil {
		fail(c, 500, "TRANSFER_FAILED", "生成迁移题失败："+err.Error(), "")
		return
	}
	sess.UpdatedAt = time.Now().UTC()
	if err := s.store.Save(sess); err != nil {
		fail(c, 500, "INTERNAL", "保存迁移题失败："+err.Error(), "")
		return
	}
	s.respondChat(c, sess, chatAgentPayload(result, execResult))
}

func (s *Server) generateOrLoadTransfer(ctx context.Context, sess *models.Session) (services.TransferState, error) {
	if existing, ok := decodeJSON[services.TransferState](sess.TransferJSON); ok && existing.ItemID != "" {
		return existing, nil
	}
	diag, _ := decodeJSON[services.Diagnosis](sess.DiagnosisJSON)
	var archetypes []string
	for _, a := range diag.MatchedArchetypes {
		archetypes = append(archetypes, a.Code)
	}
	if len(archetypes) == 0 && diag.PrimaryArchetype != "" && diag.PrimaryArchetype != "NONE" {
		archetypes = append(archetypes, diag.PrimaryArchetype)
	}
	taskType := diag.TaskType
	if taskType == "" {
		taskType = content.TaskGeneric
	}
	usedIDs, usedTopics := s.previousTransferHistory(sess.ID)
	reportContext := "当前诊断主要问题：" + diag.MainIssue
	if _, ev := s.sessionMaterialContext(sess); ev != nil {
		reportContext = services.EvidenceCardPromptText(*ev) + "\n" + reportContext
	}
	genInput := services.GenerateInput{
		TaskType:       taskType,
		Archetypes:     archetypes,
		MasteredPoints: services.TransferMasteredPoints(diag),
		FocusPoints:    services.TransferFocusPoints(taskType),
		UsedItemIDs:    usedIDs,
		UsedTopics:     usedTopics,
		ExampleTexts:   content.ExampleScenarioTexts,
		Seed:           sess.ID,
		ReportContext:  reportContext,
	}
	var state services.TransferState
	generated := false
	if s.llm.Available() {
		llmState, err := services.GenerateTransferWithLLM(ctx, s.llm, genInput)
		if err != nil {
			log.Printf("大模型生成迁移题失败，沿用规则题库：%v", err)
		} else {
			state = llmState
			generated = true
		}
	}
	if !generated {
		item, gen := services.GenerateTransfer(genInput)
		state = services.NewTransferState(item)
		state.SelectionReason = gen.SelectionReason
		state.DedupNote = gen.DedupNote
		state.ComparedItems = gen.ComparedItems
		state.SimilarityMax = gen.SimilarityMax
	}
	sess.TransferJSON = encodeJSON(state)
	sess.Status = models.StatusTransfer
	sess.UpdatedAt = time.Now().UTC()
	return state, nil
}

func (s *Server) chatActionTransferAnswer(c *gin.Context, sess *models.Session, answer string) {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		fail(c, 400, "ANSWER_EMPTY", "请先写下你的答案再提交；参考答案会在提交之后显示。", "")
		return
	}
	if utf8.RuneCountInString(answer) > chatQuestionMaxRunes {
		fail(c, 400, "ANSWER_TOO_LONG", "答案请控制在 2000 字以内。", "")
		return
	}
	current, ok := decodeJSON[services.TransferState](sess.TransferJSON)
	if !ok || current.ItemID == "" {
		fail(c, 400, "TRANSFER_NOT_STARTED", "还没有生成迁移题，请先进入迁移测试。", "")
		return
	}
	ctx := s.withCapabilityObserver(c.Request.Context(), sess.ID)
	var scored services.TransferState
	ok = false
	if s.llm.Available() {
		llmScored, err := services.ScoreTransferStateWithLLM(ctx, s.llm, current, answer)
		if err != nil {
			log.Printf("大模型迁移题评分失败，沿用规则评分：%v", err)
		} else {
			scored, ok = llmScored, true
		}
	}
	if !ok {
		scored, ok = services.ScoreTransferState(current, answer)
	}
	if !ok {
		fail(c, 500, "ITEM_MISSING", "找不到对应的迁移题，无法评分。", current.ItemID)
		return
	}
	scored.Completed = false
	revealed := services.RevealReference(scored)
	sess.TransferJSON = encodeJSON(revealed)
	sess.TransferScore = revealed.Score
	sess.Status = models.StatusTransfer
	sess.UpdatedAt = time.Now().UTC()
	if _, err := s.addChatMessage(sess.ID, models.ChatRoleUser, models.ChatKindText, "我的迁移题回答："+answer, nil); err != nil {
		fail(c, 500, "INTERNAL", "保存答案失败："+err.Error(), "")
		return
	}
	if _, err := s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindTransferResult,
		"评分："+revealed.ScoreLabel, revealed); err != nil {
		fail(c, 500, "INTERNAL", "保存评分失败："+err.Error(), "")
		return
	}
	var agentInfo gin.H
	result, execResult, err := s.runChatAgentStep(ctx, sess, "", false, false)
	if err != nil {
		log.Printf("评分后记录智能体决策建议失败：%v", err)
	} else {
		agentInfo = chatAgentPayload(result, execResult)
	}
	if err := s.store.Save(sess); err != nil {
		fail(c, 500, "INTERNAL", "保存答案失败："+err.Error(), "")
		return
	}
	s.respondChat(c, sess, agentInfo)
}

func (s *Server) chatActionComplete(c *gin.Context, sess *models.Session) {
	state, ok := decodeJSON[services.TransferState](sess.TransferJSON)
	if !ok || state.ItemID == "" || !state.Answered {
		fail(c, 400, "TRANSFER_INCOMPLETE", "请先完成迁移题作答，再结束本次学习。", "")
		return
	}
	result, execResult, err := s.runChatAgentStep(c.Request.Context(), sess, services.AgentComplete, true, false)
	if err != nil {
		fail(c, 500, "INTERNAL", "生成学习摘要失败："+err.Error(), "")
		return
	}
	sess.UpdatedAt = time.Now().UTC()
	if err := s.store.Save(sess); err != nil {
		fail(c, 500, "INTERNAL", "保存学习反馈失败："+err.Error(), "")
		return
	}
	s.respondChat(c, sess, chatAgentPayload(result, execResult))
}

func (s *Server) respondChat(c *gin.Context, sess *models.Session, agent gin.H) {
	msgs, err := s.chatMessages(sess.ID)
	if err != nil {
		fail(c, 500, "INTERNAL", "读取对话失败："+err.Error(), "")
		return
	}
	resp := gin.H{"ok": true, "messages": msgs, "session": s.sessionDTO(sess)}
	if agent != nil {
		resp["agent"] = agent
	}
	c.JSON(200, resp)
}
