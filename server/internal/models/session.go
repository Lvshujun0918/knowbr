package models

import (
	"encoding/json"
	"time"
)

// 会话状态流转。
const (
	StatusDiagnosed = "diagnosed" // 已完成材料完整性检查与诊断
	StatusTutoring  = "tutoring"  // 正在分层辅导
	StatusTransfer  = "transfer"  // 已进入迁移测试
	StatusCompleted = "completed" // 已完成迁移测试与反馈
)

// Submission 是学生提交的实验材料。混淆矩阵可以按表格填写（ConfusionMatrix），
// 也可以粘贴文本（ConfusionMatrixText），两者同时存在时以表格为准。
type Submission struct {
	ExperimentTitle           string      `json:"experimentTitle"`
	ExperimentGoal            string      `json:"experimentGoal"`
	DatasetDescription        string      `json:"datasetDescription"`
	ModelName                 string      `json:"modelName"`
	CodeSnippet               string      `json:"codeSnippet"`
	ExecutionLog              string      `json:"executionLog"`
	ConfusionMatrix           [][]float64 `json:"confusionMatrix"`
	ConfusionMatrixText       string      `json:"confusionMatrixText"`
	ClassLabels               []string    `json:"classLabels"`
	MetricsText               string      `json:"metricsText"`
	StudentInitialExplanation string      `json:"studentInitialExplanation"`
	Question                  string      `json:"question"`
	DemoCaseID                string      `json:"demoCaseId"`
	UseLLM                    *bool       `json:"useLLM"`
}

// Hint 是一条已提供的分层提示记录。
// Why 与 TargetKnowledge 说明这一级提示为什么被选中、针对哪个知识点，
// 便于学生与教师核对“提示是否与最新回答相关”（需求文档 4.2 / 7 节）。
type Hint struct {
	Level              int    `json:"level"`
	Content            string `json:"content"`
	CreatedAt          string `json:"createdAt"`
	ArchetypeCode      string `json:"archetypeCode,omitempty"`
	Socratic           bool   `json:"socratic"`
	RequestedByStudent bool   `json:"requestedByStudent"`
	Why                string `json:"why,omitempty"`
	TargetKnowledge    string `json:"targetKnowledge,omitempty"`
	AddressesClaim     string `json:"addressesClaim,omitempty"`
	// Source 标注正文由谁组织：llm 表示大模型改写，rule 表示规则模板。
	Source string `json:"source,omitempty"`
}

// AskTurn 是学生向智能体提的一个问题与回答。
type AskTurn struct {
	Question  string `json:"question"`
	Answer    string `json:"answer"`
	CreatedAt string `json:"createdAt"`
}

// AnswerProcessInput 是前端随提交附带的作答过程元数据，可被前端伪造，仅作教师复核线索。
type AnswerProcessInput struct {
	ElapsedMs   int `json:"elapsedMs"`
	InputEvents int `json:"inputEvents"`
	PasteCount  int `json:"pasteCount"`
	PastedChars int `json:"pastedChars"`
}

// AnswerProcess 是服务端落库的作答过程留痕与提示。
type AnswerProcess struct {
	Kind         string   `json:"kind"`
	ContentRunes int      `json:"contentRunes"`
	ElapsedMs    int      `json:"elapsedMs"`
	InputEvents  int      `json:"inputEvents"`
	PasteCount   int      `json:"pasteCount"`
	PastedChars  int      `json:"pastedChars"`
	Signals      []string `json:"signals"`
	CreatedAt    string   `json:"createdAt"`
}

// Revision 是学生提交的一次修正解释及其反馈。
type Revision struct {
	Content           string   `json:"content"`
	CreatedAt         string   `json:"createdAt"`
	Feedback          string   `json:"feedback"`
	Progress          string   `json:"progress"` // improved | partial | none
	Points            []string `json:"points"`
	AddressedKeywords []string `json:"addressedKeywords"`
	MissingKeywords   []string `json:"missingKeywords"`
	// Source 标注分析来源：llm 表示大模型判断，rule 表示规则证据组。
	Source string `json:"source,omitempty"`
}

// HintState 记录提示等级推进状态与教师介入判断。
type HintState struct {
	NextLevel           int    `json:"nextLevel"`
	MaxLevel            int    `json:"maxLevel"`
	UsedLevels          []int  `json:"usedLevels"`
	NoProgressRounds    int    `json:"noProgressRounds"`
	TeacherIntervention bool   `json:"teacherIntervention"`
	TeacherReason       string `json:"teacherReason"`
}

// TeacherReview 是教师对系统诊断的人工复核，只保留最近一次结论。
// Verdict 取 agree / partly / disagree，由接口校验后写入。
type TeacherReview struct {
	Verdict     string `json:"verdict"`
	Note        string `json:"note"`
	OralChecked bool   `json:"oralChecked"`
	OralNote    string `json:"oralNote"`
	UpdatedAt   string `json:"updatedAt"`
}

// TeacherReviewView 是复核结论在接口中的返回结构，附带中文标签。
type TeacherReviewView struct {
	Verdict      string `json:"verdict"`
	VerdictLabel string `json:"verdictLabel"`
	Note         string `json:"note"`
	OralChecked  bool   `json:"oralChecked"`
	OralNote     string `json:"oralNote"`
	UpdatedAt    string `json:"updatedAt"`
}

// Session 是一次完整学习过程的持久化记录。
// 复合结构以 JSON 文本列保存，便于在 SQLite 中直接查看与迁移。
type Session struct {
	ID        string    `gorm:"primaryKey;size:40" json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`

	Status            string `gorm:"size:20;index" json:"status"`
	Mode              string `gorm:"size:10" json:"mode"` // demo | rule | llm
	LLMUsed           bool   `json:"llmUsed"`
	LLMFallbackReason string `gorm:"size:255" json:"llmFallbackReason"`
	IsDemo            bool   `json:"isDemo"`
	DemoCaseID        string `gorm:"size:40" json:"demoCaseId"`
	// MaterialID 指向通过上传报告创建的材料；旧的手动填表流程为空。
	MaterialID string `gorm:"size:40;index" json:"-"`

	ExperimentTitle    string `gorm:"size:200" json:"experimentTitle"`
	ExperimentGoal     string `gorm:"type:text" json:"experimentGoal"`
	DatasetDescription string `gorm:"type:text" json:"datasetDescription"`
	ModelName          string `gorm:"size:200" json:"modelName"`
	CodeSnippet        string `gorm:"type:text" json:"codeSnippet"`
	ExecutionLog       string `gorm:"type:text" json:"executionLog"`
	ClassLabelsJSON    string `gorm:"type:text" json:"-"`
	MatrixJSON         string `gorm:"type:text" json:"-"`
	MatrixRaw          string `gorm:"type:text" json:"-"`
	MetricsText        string `gorm:"type:text" json:"metricsText"`

	StudentInitialExplanation string `gorm:"type:text" json:"studentInitialExplanation"`
	StudentQuestion           string `gorm:"type:text" json:"question"`

	DiagnosisJSON     string `gorm:"type:text" json:"-"`
	MetricsJSON       string `gorm:"type:text" json:"-"`
	HintsJSON         string `gorm:"type:text" json:"-"`
	RevisionsJSON     string `gorm:"type:text" json:"-"`
	AsksJSON          string `gorm:"type:text" json:"-"`
	AnswerProcessJSON string `gorm:"type:text" json:"-"`
	TransferJSON      string `gorm:"type:text" json:"-"`
	SummaryJSON       string `gorm:"type:text" json:"-"`
	HintStateJSON     string `gorm:"type:text" json:"-"`

	MainIssue           string `gorm:"size:255" json:"mainIssue"`
	CategoriesCSV       string `gorm:"size:255" json:"-"`
	PrimaryArchetype    string `gorm:"size:10" json:"primaryArchetype"`
	TransferScore       int    `json:"transferScore"` // -1 表示尚未评分
	LastEngine          string `gorm:"size:20" json:"-"`
	LastLatencyMs       int    `json:"-"`
	TeacherIntervention bool   `json:"teacherIntervention"`
	TeacherSummary      string `gorm:"type:text" json:"teacherSummary"`

	// 教师复核：最近一次人工结论与便于统计的结论列。
	TeacherReviewJSON string `gorm:"type:text" json:"-"`
	TeacherVerdict    string `gorm:"size:16;index" json:"-"`
}

// AgentRun 记录智能体每一次决策运行，供教师视图观测、回放与评测使用。
type AgentRun struct {
	ID        string `gorm:"primaryKey;size:40" json:"id"`
	SessionID string `gorm:"size:40;index" json:"sessionId"`
	// Kind 区分决策运行（decision）与模型能力运行（capability）。
	Kind             string    `gorm:"size:16;index" json:"kind,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	TraceID          string    `gorm:"size:40;index" json:"traceId"`
	Engine           string    `gorm:"size:32" json:"engine"`
	EngineLabel      string    `gorm:"size:40" json:"engineLabel"`
	DecidedBy        string    `gorm:"size:16" json:"decidedBy"`
	Action           string    `gorm:"size:32" json:"action"`
	ActionLabel      string    `gorm:"size:64" json:"actionLabel"`
	FallbackReason   string    `gorm:"type:text" json:"fallbackReason,omitempty"`
	FallbacksJSON    string    `gorm:"type:text" json:"-"`
	DurationMs       int64     `json:"durationMs"`
	PromptTokens     int       `json:"promptTokens"`
	CompletionTokens int       `json:"completionTokens"`
	TotalTokens      int       `json:"totalTokens"`
	ToolCallsJSON    string    `gorm:"type:text" json:"-"`
	DecisionJSON     string    `gorm:"type:text" json:"-"`
	ActionExecuted   bool      `json:"actionExecuted"`
	ActionNote       string    `gorm:"type:text" json:"actionNote,omitempty"`
	PromptID         string    `gorm:"size:64" json:"promptId,omitempty"`
	PromptVersion    string    `gorm:"size:16" json:"promptVersion,omitempty"`
}

// AgentFallback 是一次引擎链回退记录。
type AgentFallback struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

// AgentRunDTO 是返回给前端与教师视图的决策运行记录。
type AgentRunDTO struct {
	ID               string          `json:"id"`
	SessionID        string          `json:"sessionId"`
	Kind             string          `json:"kind,omitempty"`
	CreatedAt        string          `json:"createdAt"`
	TraceID          string          `json:"traceId"`
	Engine           string          `json:"engine"`
	EngineLabel      string          `json:"engineLabel"`
	DecidedBy        string          `json:"decidedBy"`
	Action           string          `json:"action"`
	ActionLabel      string          `json:"actionLabel"`
	Fallbacks        []AgentFallback `json:"fallbacks"`
	FallbackReason   string          `json:"fallbackReason,omitempty"`
	DurationMs       int64           `json:"durationMs"`
	PromptTokens     int             `json:"promptTokens"`
	CompletionTokens int             `json:"completionTokens"`
	TotalTokens      int             `json:"totalTokens"`
	ToolCalls        json.RawMessage `json:"toolCalls,omitempty"`
	Decision         json.RawMessage `json:"decision,omitempty"`
	ActionExecuted   bool            `json:"actionExecuted"`
	ActionNote       string          `json:"actionNote,omitempty"`
	PromptID         string          `json:"promptId,omitempty"`
	PromptVersion    string          `json:"promptVersion,omitempty"`
}

// ExperimentDTO 是提交材料在接口返回中的结构。
type ExperimentDTO struct {
	ExperimentTitle    string   `json:"experimentTitle"`
	ExperimentGoal     string   `json:"experimentGoal"`
	DatasetDescription string   `json:"datasetDescription"`
	ModelName          string   `json:"modelName"`
	CodeSnippet        string   `json:"codeSnippet"`
	ExecutionLog       string   `json:"executionLog"`
	ClassLabels        []string `json:"classLabels"`
	MetricsText        string   `json:"metricsText"`
	InitialExplanation string   `json:"studentInitialExplanation"`
	Question           string   `json:"question"`
}

// SessionDTO 是返回给前端的完整会话结构。
type SessionDTO struct {
	ID                string             `json:"id"`
	CreatedAt         string             `json:"createdAt"`
	UpdatedAt         string             `json:"updatedAt"`
	Status            string             `json:"status"`
	Mode              string             `json:"mode"`
	ModeLabel         string             `json:"modeLabel"`
	ModeNotice        string             `json:"modeNotice"`
	LLMUsed           bool               `json:"llmUsed"`
	LLMFallbackReason string             `json:"llmFallbackReason,omitempty"`
	IsDemo            bool               `json:"isDemo"`
	DemoCaseID        string             `json:"demoCaseId,omitempty"`
	MaterialID        string             `json:"materialId,omitempty"`
	Material          *MaterialDTO       `json:"material,omitempty"`
	DataNotice        string             `json:"dataNotice,omitempty"`
	Experiment        ExperimentDTO      `json:"experiment"`
	Matrix            json.RawMessage    `json:"matrix,omitempty"`
	Metrics           json.RawMessage    `json:"metrics,omitempty"`
	Diagnosis         json.RawMessage    `json:"diagnosis,omitempty"`
	Hints             []Hint             `json:"hints"`
	HintState         HintState          `json:"hintState"`
	Revisions         []Revision         `json:"revisions"`
	Asks              []AskTurn          `json:"asks"`
	Transfer          json.RawMessage    `json:"transfer,omitempty"`
	Summary           json.RawMessage    `json:"summary,omitempty"`
	TeacherSummary    string             `json:"teacherSummary"`
	MainIssue         string             `json:"mainIssue"`
	Categories        []string           `json:"categories"`
	TransferScore     int                `json:"transferScore"`
	TeacherReview     *TeacherReviewView `json:"teacherReview,omitempty"`
}

// RecordDTO 是学习记录列表中的一行。
type RecordDTO struct {
	ID                  string             `json:"id"`
	Title               string             `json:"title"`
	CreatedAt           string             `json:"createdAt"`
	UpdatedAt           string             `json:"updatedAt"`
	Status              string             `json:"status"`
	StatusLabel         string             `json:"statusLabel"`
	Mode                string             `json:"mode"`
	ModeLabel           string             `json:"modeLabel"`
	LLMUsed             bool               `json:"llmUsed"`
	IsDemo              bool               `json:"isDemo"`
	MaterialID          string             `json:"materialId,omitempty"`
	MainIssue           string             `json:"mainIssue"`
	Categories          []string           `json:"categories"`
	CategoryLabels      []string           `json:"categoryLabels"`
	PrimaryArchetype    string             `json:"primaryArchetype"`
	HintLevelsUsed      []int              `json:"hintLevelsUsed"`
	RevisionImproved    bool               `json:"revisionImproved"`
	RevisionCount       int                `json:"revisionCount"`
	TransferScore       int                `json:"transferScore"`
	TransferMaxScore    int                `json:"transferMaxScore"`
	TeacherIntervention bool               `json:"teacherIntervention"`
	TeacherReview       *TeacherReviewView `json:"teacherReview,omitempty"`
	LastEngine          string             `json:"lastEngine,omitempty"`
	LastLatencyMs       int                `json:"lastLatencyMs,omitempty"`
}
