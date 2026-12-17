// 与 docs/API_CONTRACT.md（冻结版 v1）及 server/ 真实返回对齐的接口定义。
// 字段可空性按服务端实际行为标注：Go 的 json.RawMessage + omitempty 在为空时整个字段缺席；
// 部分切片字段（如 completeness.missing、transfer.missingPoints）为空时返回 null。

/** 统一错误信封：{ ok:false, error:{...} } */
export interface ApiErrorBody {
  code: string
  field?: string
  message: string
  detail?: string
}

/* ---------------- 元信息 ---------------- */

export interface MetaMode {
  code: string
  label: string
  notice: string
  llmConfigured: boolean
  llmModel: string
}

export interface StepDef {
  key: string
  title: string
}

export interface CategoryDef {
  code: string
  label: string
}

export interface ArchetypeDef {
  code: string
  name: string
  knowledgePoint: string
  categories: CategoryDef[]
  keywords: string[]
  teacherCondition: string
  direct: boolean
}

export interface StorageInfo {
  location: string
  note: string
}

export interface CoverageTaskType {
  code: string
  label: string
  families: number
}

export interface CoverageInfo {
  taskTypes: CoverageTaskType[]
  taskTypeCount: number
  ruleCount: number
  caseCount: number
  note: string
}

export interface AgentActionMeta {
  code: string
  label: string
  title: string
  permission: string
  executable: boolean
  autoCanAct: boolean
}

export interface AgentEngineMeta {
  name: string
  label: string
}

export interface AgentToolMeta {
  name: string
  purpose: string
  desc: string
  permission: string
  params?: Array<{ name: string; desc: string; type: string; required: boolean }>
}

export interface AgentCapabilityMeta {
  name: string
  promptId: string
  promptVersion: string
}

export interface AgentMeta {
  eventVersion: number
  actions: AgentActionMeta[]
  engines: AgentEngineMeta[]
  tools: AgentToolMeta[]
  capabilities: AgentCapabilityMeta[]
  config: {
    engineOrder: string[]
    maxSteps: number
    toolResultMaxRunes: number
    historyLimit: number
    runHistoryLimit: number
  }
}

export interface Meta {
  productName: string
  tagline: string
  course: string
  focus: string
  mode: MetaMode
  steps: StepDef[]
  categories: CategoryDef[]
  archetypes: ArchetypeDef[]
  honesty: string[]
  storage: StorageInfo
  coverage?: CoverageInfo
  agent?: AgentMeta
}

export interface MetaResponse extends Meta {
  ok: boolean
}

/* ---------------- 演示案例 ---------------- */

export interface DemoSubmission {
  experimentTitle: string
  experimentGoal: string
  datasetDescription: string
  modelName: string
  codeSnippet: string
  executionLog: string
  confusionMatrixText: string
  classLabels: string[]
  metricsText: string
  studentInitialExplanation: string
  question: string
}

export interface DemoCase {
  id: string
  name: string
  description: string
  dataNotice: string
  expectedFocus: string[]
  submission: DemoSubmission
}

export interface DemoCasesResponse {
  ok: boolean
  notice: string
  cases: DemoCase[]
}

/* ---------------- 混淆矩阵与指标 ---------------- */

export interface ClassMetric {
  index: number
  label: string
  support: number
  predicted: number
  truePositive: number
  falsePositive: number
  falseNegative: number
  recall: number
  recallUndefined: boolean
  precision: number
  precisionUndefined: boolean
  f1: number
}

export interface MatrixMetrics {
  labels: string[]
  values: number[][]
  total: number
  correct: number
  accuracy: number
  classes: ClassMetric[]
  macroRecall: number
  macroPrecision: number
  macroF1: number
  weightedF1: number
  maxClassRatio: number
  imbalanceRatio: number
  notes: string[]
  zeroRecallClasses: string[]
  imbalanced: boolean
}

export interface MetricsComputeRequest {
  confusionMatrix?: number[][]
  confusionMatrixText?: string
  classLabels?: string[]
}

export interface MetricsComputeResponse {
  ok: boolean
  metrics: MatrixMetrics | null
  labels?: string[]
  message?: string
}

/* ---------------- 提交材料 ---------------- */

export interface Submission {
  experimentTitle?: string
  experimentGoal?: string
  datasetDescription?: string
  modelName?: string
  codeSnippet?: string
  executionLog?: string
  confusionMatrix?: number[][]
  confusionMatrixText?: string
  classLabels?: string[]
  metricsText?: string
  studentInitialExplanation: string
  question?: string
  demoCaseId?: string
  useLLM?: boolean
}

/* ---------------- 诊断 ---------------- */

export interface CategoryRef {
  code: string
  label: string
}

export interface ArchetypeRef {
  code: string
  name: string
  knowledgePoint: string
}

export interface Contradiction {
  detected: boolean
  claim: string
  detail: string
}

export interface Completeness {
  sufficient: boolean
  haveExplanation: boolean
  haveMatrix: boolean
  havePerClassMetrics: boolean
  haveDistribution: boolean
  haveTaskGoal: boolean
  haveRunEvidence: boolean
  missing: string[] | null
  limitations: string[] | null
}

export interface EvidenceNeed {
  name: string
  required: boolean
  present: boolean
  impact: string
  note: string
}

/** 一条被单独分析的学生主张（需求文档 2.1 / 2.7）。 */
export interface Claim {
  id: string
  quote: string
  knowledgePoint: string
  taskType: string
  status: string
  statusLabel: string
  judgment: string
  reason: string
  evidence: string
  evidenceBoundary: string
  nextQuestion: string
  signals: string[] | null
}

/** 当前任务下的知识点状态：未涉及不等于未掌握。 */
export interface KnowledgeItem {
  code: string
  name: string
  status: string
  statusLabel: string
  note: string
  required: boolean
  applicable: boolean
}

export interface Diagnosis {
  taskType: string
  taskTypeLabel: string
  taskFocus: string[] | null
  taskOffTopic: string[] | null
  categories: CategoryRef[]
  primaryCategory: string
  primaryCategoryName: string
  mainIssue: string
  evidence: string[]
  evidenceSource: string[]
  evidenceNeeds: EvidenceNeed[] | null
  claims: Claim[] | null
  knowledge: KnowledgeItem[] | null
  primaryClaimId: string
  reasoning: string
  masteryStatus: string
  masteryLabel: string
  nextStep: string
  matchedArchetypes: ArchetypeRef[]
  primaryArchetype: string
  contradiction: Contradiction
  teacherIntervention: boolean
  teacherReason: string
  completeness: Completeness
  matrixFacts: string[] | null
  generatedAt: string
  llmUsed: boolean
  llmNote: string
  source: string
}

/* ---------------- 辅导 ---------------- */

export interface Hint {
  level: number
  content: string
  createdAt: string
  archetypeCode?: string
  socratic: boolean
  requestedByStudent: boolean
  why?: string
  targetKnowledge?: string
  addressesClaim?: string
  /** 正文来源：llm 表示大模型改写，rule 表示规则模板。 */
  source?: string
}

/** 学生向智能体提的一个问题与回答。 */
export interface AskTurn {
  question: string
  answer: string
  createdAt: string
}

export interface Revision {
  content: string
  createdAt: string
  feedback: string
  progress: string // improved | partial | none
  points: string[] | null
  addressedKeywords: string[] | null
  missingKeywords: string[] | null
}

export interface HintState {
  nextLevel: number
  maxLevel: number
  usedLevels: number[] | null
  noProgressRounds: number
  teacherIntervention: boolean
  teacherReason: string
}

/* ---------------- 迁移测试 ---------------- */

export interface RubricDimRef {
  code: string
  title: string
  maxScore: number
}

export interface RubricFeedback {
  code: string
  title: string
  score: number
  maxScore: number
  reason: string
  matchedKeywords: string[] | null
}

export interface TransferState {
  itemId: string
  topic: string
  scenario: string
  knowledgePoint: string
  taskType: string
  taskTypeLabel: string
  context: string
  question: string
  requiredData: string[] | null
  answerRequirement: string
  maxScore: number
  rubric: RubricDimRef[]
  answer?: string
  answered: boolean
  score: number
  scoreLabel: string
  rubricFeedback: RubricFeedback[] | null
  referenceAnswer?: string
  expectedPoints?: string[] | null
  scoredAt?: string
  completed: boolean
  disclaimer: string
  generationNote: string
  source: string
  sourceLabel: string
  variantCode?: string
  familyLabel?: string
  paramsUsed?: Record<string, string> | null
  selectionReason: string
  dedupNote: string
  comparedItems: string[] | null
  similarityMax: number
  matchedKeywords: string[] | null
  missingPoints: string[] | null
}

/* ---------------- 学习反馈 ---------------- */

export interface TransferSummary {
  itemId: string
  topic: string
  scenario: string
  taskType: string
  taskTypeLabel: string
  knowledgePoint: string
  question: string
  answer: string
  score: number
  maxScore: number
  scored: boolean
  completed: boolean
  source: string
  sourceLabel: string
  selectionReason: string
  dedupNote: string
  generationNote: string
  rubricFeedback: RubricFeedback[] | null
  matchedKeywords: string[] | null
  missingPoints: string[] | null
  referenceAnswer?: string
}

export interface MasteryStatusRef {
  status: string
  label: string
}

export interface Summary {
  generatedAt: string
  learningGoal: string
  initialExplanation: string
  keyEvidence: string[] | null
  taskType: string
  taskTypeLabel: string
  claims: Claim[] | null
  knowledge: KnowledgeItem[] | null
  stillOpen: string[] | null
  resolved: string[] | null
  evidenceLimits: string[] | null
  mainIssue: string
  issueEvidence: string[] | null
  diagnosisReasoning: string
  categories: CategoryRef[]
  hintLevels: number[] | null
  hintTrail: Hint[] | null
  revisionSummary: string
  revisionImproved: boolean
  revisionCount: number
  transfer?: TransferSummary | null
  mastery: MasteryStatusRef
  studentNextSteps: string[] | null
  teacherNotes: string[] | null
  teacherSummary: string
  mode: string
  modeLabel: string
  llmUsed: boolean
  dataNotice: string
  disclaimer: string
  teacherIntervention: boolean
}

/* ---------------- 报告材料与证据卡 ---------------- */

export interface EvidenceItem {
  label: string
  value: string
  source?: string
}

export interface EvidenceTypeRef {
  code: string
  label: string
}

/** 从报告里抽取的通用证据卡：通用字段 + 按需出现的专项内容。 */
export interface EvidenceCard {
  title: string
  profile: string
  profileLabel: string
  profileSource: string
  goal: string
  coreClaim: string
  method: string
  data: string
  keyResults: EvidenceItem[] | null
  limitations: string[] | null
  openQuestions: string[] | null
  outline: string[] | null
  evidenceTypes: EvidenceTypeRef[] | null
  missing: string[] | null
  numericFacts: string[] | null
  metrics?: MatrixMetrics | null
  classLabels?: string[] | null
  matrixValues?: number[][] | null
  reportChars: number
  sourceName?: string
  parseSource?: string
  generatedAt: string
}

export interface Material {
  id: string
  createdAt: string
  updatedAt: string
  title: string
  sourceName: string
  fileType: string
  size: number
  status: 'parsing' | 'parsed' | 'failed' | string
  error?: string
  parseSource: string
  markdown: string
  evidence?: EvidenceCard | null
}

export interface MaterialResponse {
  ok: boolean
  material: Material
}

export interface ChatMessage {
  id: number
  createdAt: string
  role: 'user' | 'assistant' | string
  kind: 'text' | 'diagnosis' | 'hint' | 'revision' | 'transfer_question' | 'transfer_result' | 'summary' | string
  content: string
  payload?: unknown
}

export interface ChatResponse {
  ok: boolean
  messages: ChatMessage[]
  session: Session
}

/* ---------------- 会话与记录 ---------------- */

export interface ExperimentDTO {
  experimentTitle: string
  experimentGoal: string
  datasetDescription: string
  modelName: string
  codeSnippet: string
  executionLog: string
  classLabels: string[] | null
  metricsText: string
  studentInitialExplanation: string
  question: string
}

export interface Session {
  id: string
  createdAt: string
  updatedAt: string
  status: string
  mode: string
  modeLabel: string
  modeNotice: string
  llmUsed: boolean
  llmFallbackReason?: string
  isDemo: boolean
  demoCaseId?: string
  materialId?: string
  material?: Material | null
  dataNotice?: string
  experiment: ExperimentDTO
  matrix?: number[][] | null
  metrics?: MatrixMetrics | null
  diagnosis?: Diagnosis | null
  hints: Hint[]
  hintState: HintState
  revisions: Revision[]
  asks?: AskTurn[]
  transfer?: TransferState | null
  summary?: Summary | null
  teacherSummary: string
  mainIssue: string
  categories: string[]
  transferScore: number
  teacherReview?: TeacherReview
}

/** 教师对系统诊断的人工复核结论，没有复核时整个字段缺席。 */
export interface TeacherReview {
  verdict: string
  verdictLabel: string
  note: string
  updatedAt: string
}

export interface RecordDTO {
  id: string
  title: string
  createdAt: string
  updatedAt: string
  status: string
  statusLabel: string
  mode: string
  modeLabel: string
  llmUsed: boolean
  isDemo: boolean
  materialId?: string
  mainIssue: string
  categories: string[]
  categoryLabels: string[]
  primaryArchetype: string
  hintLevelsUsed: number[] | null
  revisionImproved: boolean
  revisionCount: number
  transferScore: number
  transferMaxScore: number
  teacherIntervention: boolean
  teacherReview?: TeacherReview
  lastEngine?: string
  lastLatencyMs?: number
}

export interface SessionListStorage {
  location: string
  total: number
  demoRecords: number
  realRecords: number
  note: string
}

/* ---------------- 教师视图 ---------------- */

export interface TeacherRecord {
  record: RecordDTO
  mainIssue: string
  hintLevels: number[] | null
  summary: string
  intervention: boolean
  lastRun?: AgentRun | null
}

export interface CommonIssue {
  code: string
  label: string
  count: number
  recordIds: string[]
}

export interface TeacherCounts {
  total: number
  real: number
  demo: number
}

/** 按任务类型汇总的本机记录统计，数字全部来自实际记录。 */
export interface TeacherTaskStat {
  code: string
  label: string
  records: number
  demo: number
  hintUsed: number
  avgTopHintLevel: number
  transferScored: number
  avgTransferRate: number
  intervention: number
  reviewed: number
}

/** 迁移题来源与去重核对行。 */
export interface TeacherTransferCheck {
  recordId: string
  title: string
  taskType: string
  taskTypeLabel: string
  familyLabel: string
  source: string
  sourceLabel: string
  selectionReason: string
  dedupNote: string
  similarityMax: number
  threshold: number
  duplicate: boolean
  answered: boolean
}

/** 复核结论选项，标签由服务端给出，前后端不各写一份。 */
export interface TeacherVerdictOption {
  code: string
  label: string
}

/* ---------------- 接口响应 ---------------- */

export interface SessionResponse {
  ok: boolean
  session: Session
}

export interface SessionListResponse {
  ok: boolean
  records: RecordDTO[]
  storage: SessionListStorage
}

/* ---------------- 智能体决策 ---------------- */

export interface AgentToolCall {
  name: string
  purpose: string
  result: string
  /** 这次工具调用的耗时（毫秒），规则工具可能为 0。 */
  durationMs?: number
}

export interface AgentPlanItem {
  step: string
  title: string
  status: string
  note?: string
}

export interface AgentRepeatedIssue {
  code: string
  label: string
  count: number
  advice: string
}

export interface AgentSimilarCase {
  id: string
  title: string
  mainIssue: string
  similarity: number
}

export interface AgentMemory {
  lookedAt: number
  repeated: AgentRepeatedIssue[] | null
  mastered: string[] | null
  milestones: string[] | null
  similar?: AgentSimilarCase[] | null
  note: string
}

export interface AgentStep {
  action: string
  actionLabel: string
  title: string
  reason: string
  requires: string[] | null
  suggestHintLevel: number
  blocked: boolean
  blockedReason?: string
  canAct: boolean
  plan: AgentPlanItem[] | null
  tools: AgentToolCall[] | null
  memory?: AgentMemory | null
  decidedAt: string
  policyNote: string
  /** 决策来源：rule 是确定性策略，llm 是模型在允许集合里选的。 */
  decidedBy?: string
  /** ReAct 代理本次真实调用过的只读工具。 */
  modelTools?: AgentToolCall[] | null
  /** 决策链路：eino-react / single-shot / rule。 */
  engine?: string
  /** 决策链路中文名，由服务端注册表提供。 */
  engineLabel?: string
  /** 本次决策耗时（毫秒）。 */
  durationMs?: number
  /** 本次运行的追踪编号。 */
  traceId?: string
}

export interface HintResponse {
  ok: boolean
  hint: Hint
  hints: Hint[]
  hintState: HintState
  alreadyProvided: boolean
}

export interface AgentDecisionResponse {
  ok: true
  agent: AgentStep
}

export interface AgentStepResponse {
  ok: true
  agent: AgentStep
  executed: boolean
  executedNote: string
  hint?: Hint
  hints: Hint[]
  hintState: HintState
  session: Session
}

export interface AskResponse {
  ok: boolean
  ask: AskTurn
  asks: AskTurn[]
}

export interface RevisionResponse {
  ok: boolean
  revision: Revision
  revisions: Revision[]
  hintState: HintState
  hints?: Hint[]
  /** 智能体在修正后自动补的下一级提示；没有则为 null。 */
  autoHint?: Hint | null
  improved: boolean
}

export interface TransferQuestionResponse {
  ok: boolean
  transfer: TransferState
  reused: boolean
}

export interface TransferResponse {
  ok: boolean
  transfer: TransferState
}

export interface TransferCompleteResponse {
  ok: boolean
  transfer: TransferState
  summary: Summary
  markdown: string
  session: Session
}

export interface SummaryResponse {
  ok: boolean
  summary: Summary
  markdown: string
  teacherSummary: string
}

export interface AgentFallback {
  from: string
  to: string
  reason: string
}

export interface AgentRun {
  id: string
  sessionId: string
  createdAt: string
  traceId: string
  engine: string
  engineLabel: string
  decidedBy: string
  action: string
  actionLabel: string
  fallbacks?: AgentFallback[]
  fallbackReason?: string
  durationMs: number
  promptTokens: number
  completionTokens: number
  totalTokens: number
  toolCalls?: AgentToolCall[]
  decision?: AgentStep
  actionExecuted: boolean
  actionNote?: string
  promptId?: string
  promptVersion?: string
}

export interface AgentRunsResponse {
  ok: boolean
  runs: AgentRun[]
}

export interface AgentRecentFallback {
  sessionId: string
  traceId: string
  engine: string
  engineLabel: string
  action: string
  actionLabel: string
  reason: string
  createdAt: string
}

export interface AgentQuality {
  totalRuns: number
  fallbackRuns: number
  fallbackRate: number
  avgDurationMs: number
  promptTokens: number
  completionTokens: number
  totalTokens: number
  byEngine: Record<string, number>
  recentFallbacks: AgentRecentFallback[]
}

export interface TeacherOverviewResponse {
  ok: boolean
  records: TeacherRecord[]
  commonIssues: CommonIssue[]
  note: string
  counts: TeacherCounts
  byTaskType: TeacherTaskStat[]
  transferChecks: TeacherTransferCheck[]
  agentQuality?: AgentQuality
  reviewOptions: TeacherVerdictOption[]
}

export interface TeacherReviewResponse {
  ok: boolean
  recordId: string
  review: TeacherReview
}

export interface DeleteResponse {
  ok: boolean
  deleted?: number
}
