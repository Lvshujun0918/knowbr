package services

import (
	"strings"
	"testing"

	"knowbr/server/internal/content"
)

const sampleRAGReport = `# Lab6：基于 Agentic RAG 的《西游记》人物分析小助手

## 实验目标与背景

使用《西游记》全文构建一个最小可运行的 Agentic RAG 人物分析小助手，包括语料预处理、RAG 检索问答与 Agent 工具调用三个模块。

## 核心声明 (Core Claim)

在中文古典文学领域，通过“文本分块—向量检索—LLM生成”的 RAG 管道，能够为事实型问题提供可溯源的答案。证据来源为 6 组 RAG 问答和 5 组 Agent 问答的实际运行结果。

边界在于：回答质量取决于检索精度和 LLM 能力，检索失败时可能产生不完整回答；Agent 的工具选择依赖提示词质量，存在误判风险；BGE-M3 模型在 CPU 上推理较慢。

## 系统原理

系统先把 100 回全文按章回拆分，使用滑动窗口分块，再用 BGE-M3 生成向量写入 ChromaDB。检索器根据问题召回原文片段，交由大语言模型生成回答，Agent 层判断问题类型并选择工具。

## 实验结果

在 6 组 RAG 问答中，回答都引用了具体章回编号，人工核对溯源正确率为 83.3%。Agent 工具选择在 5 组问题中命中 4 组，成功率为 80.0%。向量检索平均耗时 1.2 秒。

## 局限与展望

系统只在《西游记》语料上验证，未测试其他古典小说；检索失败时回答会不完整。未来工作包括加入重排序模型与多轮对话记忆。
`

const sampleClassificationReport = `# 地基云图六分类实验报告

## 实验目的

基于 Cloud-ImVN 1.0 数据集比较多种卷积神经网络在地基云图六分类任务上的性能。

## 数据集

数据集包含 2,100 张六类云图图像，训练集与测试集按 8:2 划分。

## 实验结果

| 模型 | 准确率 | 宏平均 F1 |
| --- | --- | --- |
| ResNet-18 | 0.950 | 0.950 |
| MobileNetV3 | 0.876 | 0.871 |

## 混淆矩阵

| 真实\预测 | 晴空 | 花纹云 | 厚暗云 |
| --- | --- | --- | --- |
| 晴空 | 900 | 0 | 0 |
| 花纹云 | 90 | 0 | 0 |
| 厚暗云 | 10 | 0 | 0 |

## 局限

实验只在单一数据集上完成，未验证跨站点泛化；厚白云类别的召回率偏低。
`

func TestExtractEvidenceGenericRAGReport(t *testing.T) {
	card := ExtractEvidence(sampleRAGReport, "浙大人机A_sky_lab6")
	if card.Title == "" || !strings.Contains(card.Title, "Agentic RAG") {
		t.Errorf("标题抽取不正确：%q", card.Title)
	}
	if !strings.Contains(card.CoreClaim, "可溯源") {
		t.Errorf("核心声明应来自“核心声明”小节：%q", card.CoreClaim)
	}
	if !strings.Contains(card.Goal, "Agentic RAG") {
		t.Errorf("实验目标应来自“实验目标与背景”：%q", card.Goal)
	}
	if !strings.Contains(card.Method, "ChromaDB") {
		t.Errorf("方法应包含系统流程要点：%q", card.Method)
	}
	if len(card.KeyResults) == 0 {
		t.Fatal("应抽取到关键结果")
	}
	joined := ""
	for _, r := range card.KeyResults {
		joined += r.Label + "=" + r.Value + ";"
	}
	if !strings.Contains(joined, "83.3") && !strings.Contains(joined, "80") {
		t.Errorf("关键结果应包含报告中的数值：%s", joined)
	}
	if len(card.Limitations) == 0 {
		t.Error("应抽取到局限说明")
	}
	if card.Profile != content.TaskGeneric {
		t.Errorf("RAG 报告不应被强行归入既有任务类型，实际 %s", card.Profile)
	}
	if card.ProfileLabel != "通用项目" {
		t.Errorf("通用画像标签应为“通用项目”，实际 %q", card.ProfileLabel)
	}
	foundCorpus := false
	for _, et := range card.EvidenceTypes {
		if et.Code == "corpus_retrieval" {
			foundCorpus = true
		}
	}
	if !foundCorpus {
		t.Errorf("应识别出语料与检索类证据：%v", card.EvidenceTypes)
	}
	sub := EvidenceToSubmission(card, sampleRAGReport)
	if sub.ExperimentTitle == "" || sub.ExperimentGoal == "" || sub.MetricsText == "" {
		t.Errorf("映射到提交结构时不应丢失标题/目标/指标：%+v", sub)
	}
	if sub.StudentInitialExplanation != "" {
		t.Error("学生自己的解释不能由解析代替填写")
	}
}

func TestExtractEvidenceClassificationMatrix(t *testing.T) {
	card := ExtractEvidence(sampleClassificationReport, "云图分类")
	if card.Profile != content.TaskClassification {
		t.Errorf("分类报告应识别为分类指标任务，实际 %s", card.Profile)
	}
	if card.Metrics == nil {
		t.Fatal("应识别并计算混淆矩阵")
	}
	if card.Metrics.Total != 1000 {
		t.Errorf("总样本应为 1000，实际 %.0f", card.Metrics.Total)
	}
	if card.Metrics.Accuracy < 0.899 || card.Metrics.Accuracy > 0.901 {
		t.Errorf("准确率应为 0.9，实际 %.3f", card.Metrics.Accuracy)
	}
	foundResult := false
	for _, r := range card.KeyResults {
		if strings.Contains(r.Value, "0.950") {
			foundResult = true
		}
	}
	if !foundResult {
		t.Errorf("应抽取出结果表中的 0.950：%v", card.KeyResults)
	}
	sub := EvidenceToSubmission(card, sampleClassificationReport)
	if len(sub.ConfusionMatrix) != 3 {
		t.Errorf("映射提交结构时应带上混淆矩阵：%v", sub.ConfusionMatrix)
	}
}

func TestExtractEvidenceUnfamiliarProjectFallback(t *testing.T) {
	md := `# 社区花园土壤湿度调查

## 研究目标

了解小区内不同位置土壤湿度的差异。

## 调查方法

在 6 个采样点分别在早晨与傍晚测量，每个点测 3 次。

## 结果

| 采样点 | 早晨湿度 | 傍晚湿度 |
| --- | --- | --- |
| 北门花坛 | 38.2 | 31.5 |
| 中心草坪 | 45.0 | 36.8 |

## 局限

样本点较少，尚未考虑降雨影响。
`
	card := ExtractEvidence(md, "土壤湿度调查")
	if card.Profile != content.TaskGeneric {
		t.Errorf("无法归类的项目应走通用画像，实际 %s", card.Profile)
	}
	if card.Title == "" || card.Goal == "" {
		t.Errorf("通用字段应有抽取结果：%+v", card)
	}
	if len(card.KeyResults) == 0 {
		t.Error("应抽取出结果表")
	}
	if len(card.EvidenceTypes) == 0 {
		t.Error("应给出证据类型标签")
	}
}

func TestGenericMaterialDiagnosisUsesEvidence(t *testing.T) {
	card := ExtractEvidence(sampleRAGReport, "lab6")
	in := DiagnoseInput{
		ExperimentTitle:    card.Title,
		ExperimentGoal:     card.Goal,
		DatasetDescription: card.Data,
		ModelName:          "BGE-M3",
		ExecutionLog:       strings.Join(card.NumericFacts, "\n"),
		MetricsText:        evidenceMetricsText(card),
		Explanation:        "我认为这个 RAG 系统能给出可溯源的回答，因为报告里的 6 组问答都引用了具体章回，说明检索链路是通的。",
		HaveMaterial:       true,
		Evidence:           &card,
		TaskTypeOverride:   content.TaskGeneric,
	}
	diag := Diagnose(in)
	if diag.TaskType != content.TaskGeneric {
		t.Errorf("任务类型应为通用项目，实际 %s", diag.TaskType)
	}
	if !diag.Completeness.Sufficient {
		t.Errorf("有学生解释和报告证据时应足够诊断：%+v", diag.Completeness)
	}
	if diag.MainIssue == "" || diag.NextStep == "" {
		t.Errorf("通用诊断应给出主要问题与下一步：%+v", diag)
	}
	if len(diag.Evidence) == 0 {
		t.Error("诊断证据应包含报告解析结果")
	}
	foundSource := false
	for _, src := range diag.EvidenceSource {
		if src == "报告解析" {
			foundSource = true
		}
	}
	if !foundSource {
		t.Errorf("证据来源应标注报告解析：%v", diag.EvidenceSource)
	}
	if len(diag.Claims) == 0 {
		t.Error("通用项目也应拆分学生主张")
	}
	for _, c := range diag.Claims {
		if c.NextQuestion == "" || c.Judgment == "" || c.Status == "" {
			t.Errorf("主张应包含判断、理由与追问：%+v", c)
		}
	}
}

func TestGenericMaterialFlagsNumberNotInReport(t *testing.T) {
	card := ExtractEvidence(sampleRAGReport, "lab6")
	in := DiagnoseInput{
		ExperimentGoal:     card.Goal,
		DatasetDescription: card.Data,
		Explanation:        "这个系统准确率做到了 97%，非常可靠。",
		HaveMaterial:       true,
		Evidence:           &card,
		TaskTypeOverride:   content.TaskGeneric,
	}
	diag := Diagnose(in)
	found := false
	for _, c := range diag.Claims {
		if c.Status == ClaimInsufficient && strings.Contains(c.Judgment, "97") {
			found = true
		}
	}
	if !found {
		t.Errorf("应指出 97 在报告中无出处：%+v", diag.Claims)
	}
}

func TestEvidenceListStrippingKeepsMarkdownBold(t *testing.T) {
	condensed := condenseText("**表 2：训练损失**\n- **梯度裁剪** 有效\n1. **LSTM** 优于 Vanilla RNN", 1000)
	for _, want := range []string{"**表 2：训练损失**", "**梯度裁剪** 有效", "**LSTM** 优于 Vanilla RNN"} {
		if !strings.Contains(condensed, want) {
			t.Errorf("condenseText 应保留成对加粗标记 %q，实际 %q", want, condensed)
		}
	}
	if strings.Contains(condensed, "* **") {
		t.Errorf("列表标记应被剥离，实际 %q", condensed)
	}
	bullets := extractBullets("- **梯度裁剪** 有效\n1. **表 2：损失**", 4)
	if len(bullets) != 2 || !strings.HasPrefix(bullets[0], "**梯度裁剪**") || !strings.HasPrefix(bullets[1], "**表 2：损失**") {
		t.Errorf("extractBullets 应保留成对加粗，实际 %#v", bullets)
	}
}

func TestTruncateTextDropsDanglingMath(t *testing.T) {
	got := truncateText("温度关系 $P(i) \\propto \\exp(z_i/T)$ 一致，极端 $T = 1.5 时分布", 34)
	if strings.Count(got, "$")%2 != 0 {
		t.Errorf("截断后不应留下未配对的 $：%q", got)
	}
	if strings.Contains(got, "$T = 1.5") {
		t.Errorf("被截断的半截公式应被去掉：%q", got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("截断结果应以省略号结尾：%q", got)
	}
}
