package content

func init() {
	registerFamily(sequenceFamily)
}

// sequenceFamily 是“序列与文本建模”任务下的迁移题族。
var sequenceFamily = ScenarioFamily{
	Code:     "SEQ",
	TaskType: TaskSequence,
	Label:    "序列与文本建模（规则模板）",
	Params: []ScenarioParam{
		{Slot: "maxlen", Label: "最大序列长度", Options: []string{"32", "128"}},
	},
	Variants: []ScenarioVariant{
		{
			Code:              "SEQ-1",
			Topic:             "情感分类 padding 与 mask：损失计算口径",
			KnowledgePoint:    "序列补齐与 padding mask、序列级与词元级评估",
			Archetypes:        []string{"E24"},
			Scenario:          "统一补齐到 {{maxlen}}｜未使用 mask 计算损失与准确率",
			Context:           "某评论情感分类任务把不同长度的评论统一补齐到 {{maxlen}}，短评论只有几个真实词；代码在所有位置上计算交叉熵损失和准确率，没有使用 mask 排除 padding，不同 batch 的结果因为填充比例不同而差异很大。",
			Question:          "请指出当前损失与准确率计算的问题，说明 padding 与 mask 应该如何处理，以及你会报告哪些评估口径来保证不同长度样本之间可比。",
			RequiredData:      []string{"最大序列长度与补齐方式", "是否使用 padding mask", "损失与准确率的计算口径", "长度分布与评估结果"},
			AnswerRequirement: "说明未 mask 的 padding 会污染损失与指标，再给出带 mask 的计算方式与报告口径。",
			Rubric: []RubricDim{
				{
					Code: "mask", Title: "指出 padding 必须用 mask 排除（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"padding", "pad", "补齐", "填充"},
						{"mask", "掩码", "忽略", "排除", "真实 token", "损失", "准确率"},
					},
					FullHitHint: "指出 padding 不是真实输入，应该用 mask 从损失、准确率或注意力中排除。",
					PartialHint: "提到 padding 或 mask 中的一项，建议说明 padding 为何会污染指标。",
					MissHint:    "没有提出用 mask 排除 padding。",
				},
				{
					Code: "metric", Title: "说明评估口径与长度影响（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"序列级", "词元", "token", "句子", "长度", "分母"},
						{"准确率", "损失", "指标", "报告", "口径", "平均"},
					},
					FullHitHint: "说明要区分序列级与词元级指标、报告分母与长度口径。",
					PartialHint: "提到评估口径或长度影响中的一项，建议补齐另一项。",
					MissHint:    "没有说明不同长度样本的评估口径如何保持一致。",
				},
				{
					Code: "length", Title: "检查长度分布与截断策略（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"长度", "分布", "截断", "maxlen", "{{maxlen}}", "batch"},
						{"比较", "验证集", "测试集", "指标", "影响", "报告"},
					},
					FullHitHint: "说明要检查长度分布与截断影响，并在验证集/测试集上比较不同 batch 的结果。",
					PartialHint: "提到长度分布或比较中的一项，建议补齐另一项。",
					MissHint:    "没有检查长度分布和截断对结果的影响。",
				},
			},
			ExpectedPoints: []string{
				"padding 位置不是真实词元，必须在损失、准确率和注意力计算中用 mask 排除。",
				"应按真实词元数或序列级口径计算指标，并在报告中说明分母、平均方式与长度分布。",
				"应检查最长长度 {{maxlen}} 的截断影响，并在验证集/测试集上比较不同长度和 batch 的结果。",
			},
			ReferenceAnswer: "当前问题是把补齐到 {{maxlen}} 的 padding 位置也当成了真实 token 参与损失和准确率计算：padding 没有真实标签，会把分母放大或稀释平均值，不同 batch 的填充比例不同还会让结果不可比。正确做法是使用 padding mask，把 padding 位置从损失、准确率和注意力计算中排除，只对真实 token 计算。评估时要区分序列级与词元级指标，报告准确率或损失的计算口径、分母与平均方式；同时检查长度分布与 {{maxlen}} 截断对结果的影响，在验证集和测试集上比较不同长度与 batch 的结果，确保报告一致可比。",
		},
		{
			Code:              "SEQ-2",
			Topic:             "Transformer 注意力权重当作因果解释",
			KnowledgePoint:    "上下文与注意力权重的作用边界",
			Archetypes:        []string{"E23"},
			Scenario:          "注意力权重最高的词＝预测原因？",
			Context:           "某 Transformer 文本分类实验中，学生把模型在预测时注意力权重最高的词标出来，认为这个词就是预测结果的真正原因，可以作为因果证据，并据此解释所有样本的决策依据。",
			Question:          "请评价“注意力最高即因果原因”的说法，说明注意力权重的含义与局限，并设计一个验证关键词是否真的影响预测的实验。",
			RequiredData:      []string{"模型注意力设置（层数/头数）", "关键词语义与位置", "替换或删除实验设计", "验证集或测试集上的评估口径"},
			AnswerRequirement: "说明注意力不是因果且受上下文影响，给出替换/删除等干预实验与评估方式。",
			Rubric: []RubricDim{
				{
					Code: "nature", Title: "说明注意力权重的含义与局限（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"注意力", "attention", "权重"},
						{"不是", "因果", "相关", "混合", "上下文", "层", "头", "不等于", "不能证明"},
					},
					FullHitHint: "指出注意力权重不是因果效应，受上下文、层与头影响，不能直接证明决策依据。",
					PartialHint: "提到注意力不是因果或受上下文影响中的一项，建议补齐另一项。",
					MissHint:    "直接接受了注意力最高就是预测原因的说法。",
				},
				{
					Code: "intervene", Title: "设计替换或删除的干预实验（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"替换", "删除", "消融", "干预", "扰动", "同义词", "遮挡"},
						{"预测", "变化", "概率", "对照", "实验", "影响"},
					},
					FullHitHint: "给出替换/删除关键词并观察预测变化的干预实验。",
					PartialHint: "提到干预方式或观察变化中的一项，建议补齐完整实验设计。",
					MissHint:    "没有设计任何验证关键词因果影响的实验。",
				},
				{
					Code: "boundary", Title: "说明评估口径与结论边界（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"验证集", "测试集", "序列级", "词元", "长度"},
						{"报告", "比较", "边界", "不能", "解释", "平均"},
					},
					FullHitHint: "说明在验证集/测试集上按序列级口径比较，并明确解释结论的边界。",
					PartialHint: "提到评估或边界中的一项，建议补齐报告与限制说明。",
					MissHint:    "没有说明如何评估或说明解释的适用边界。",
				},
			},
			ExpectedPoints: []string{
				"注意力权重反映表示混合强度，不是因果效应，受层、头与上下文影响，不能直接当作决策原因。",
				"应通过删除、替换或消融关键词并观察预测概率变化的对照实验来验证因果关系。",
				"解释结果要在验证集/测试集上按一致的序列级评估口径比较，并说明结论边界。",
			},
			ReferenceAnswer: "注意力权重是模型内部表示的混合强度，不是因果效应，也不一定等于预测真正依赖的依据；它会受上下文、层数、头数和输入长度影响，因此不能证明某个词就是预测原因，相关不等于因果。要验证关键词是否真的影响预测，应做替换、删除或消融等干预实验：例如把该词替换成同义词或遮挡，观察预测概率是否发生明显变化，并设置对照实验比较影响。解释时要在验证集和测试集上按一致的序列级与词元级口径报告结果，同时说明解释的适用边界，不能把注意力当作唯一依据。",
		},
	},
}
