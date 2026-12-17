package content

func init() {
	registerFamily(dimReductionFamily)
}

// dimReductionFamily 是“降维与特征提取”任务下的迁移题族。
var dimReductionFamily = ScenarioFamily{
	Code:     "DIM",
	TaskType: TaskDimReduction,
	Label:    "降维与特征提取（规则模板）",
	Params: []ScenarioParam{
		{Slot: "dim", Label: "保留维度", Options: []string{"2 维", "8 维"}},
		{Slot: "perp", Label: "t-SNE perplexity", Options: []string{"5", "50"}},
	},
	Variants: []ScenarioVariant{
		{
			Code:              "DIM-1",
			Topic:             "手写数字 PCA：标准化与维数选择",
			KnowledgePoint:    "特征标准化对 PCA 的影响、降维维数与下游任务效果",
			Archetypes:        []string{"E22"},
			Scenario:          "未标准化直接 PCA｜保留 {{dim}}｜累计方差解释率 95%",
			Context:           "某手写数字识别实验把 64 维像素特征直接做 PCA，没有做标准化，只保留了 {{dim}}，累计方差解释率达到 95%；学生认为信息基本没有丢失，所以用降维后的数据训练分类模型效果一定和原来一样好，也没有在验证集上比较不同维数。",
			Question:          "请评价这个结论：没有标准化会对 PCA 产生什么影响？累计方差解释率 95% 能说明什么、不能说明什么？你会怎样选择维数并验证降维效果？",
			RequiredData:      []string{"降维方法与保留维数", "是否标准化及做法", "方差解释率", "下游验证集结果"},
			AnswerRequirement: "先说明标准化与方差解释率的含义，再给出用下游任务验证维数选择的方案。",
			Rubric: []RubricDim{
				{
					Code: "scale", Title: "说明标准化对 PCA 的影响（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"标准化", "归一化", "z-score", "scale", "量纲"},
						{"方差", "主成分", "主导", "像素", "距离", "尺度"},
					},
					FullHitHint: "指出未标准化时大量纲特征会主导主成分方向，PCA 前需要标准化。",
					PartialHint: "提到标准化或主成分方向中的一项，建议把量纲对 PCA 的影响说清。",
					MissHint:    "没有讨论 PCA 前的标准化问题。",
				},
				{
					Code: "variance", Title: "解释方差解释率的含义与局限（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"方差解释率", "解释方差", "累计", "95%"},
						{"任务", "下游", "验证集", "标签", "信息", "不代表", "不保证", "不能说明"},
					},
					FullHitHint: "说明方差解释率只描述总方差占比，不能直接保证对下游任务有用。",
					PartialHint: "解释了方差解释率但缺少它与任务效果的区别，建议补上下游验证。",
					MissHint:    "直接把累计方差解释率 95% 当成了任务效果保证。",
				},
				{
					Code: "validate", Title: "用下游任务选择维数并验证（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"维数", "多少维", "下游", "任务", "评估"},
						{"验证集", "比较", "t-sne", "可视化", "距离", "定量"},
					},
					FullHitHint: "给出了在验证集上比较不同维数的下游效果，并区分可视化与定量结论。",
					PartialHint: "提到下游验证或可视化边界中的一项，建议补齐另一项。",
					MissHint:    "没有说明怎样验证降维维数是否合适。",
				},
			},
			ExpectedPoints: []string{
				"PCA 对特征量纲敏感，未标准化时数值大的像素/特征会主导主成分方向，应先标准化。",
				"累计方差解释率只表示总方差占比，不保证与预测任务有关的信息被保留，不能直接保证模型效果不变。",
				"应比较不同维数在验证集上的下游任务指标，t-SNE 等可视化图的距离只能作探索线索，不能当定量证据。",
			},
			ReferenceAnswer: "PCA 对特征量纲敏感：如果没有标准化，数值范围大的特征会主导主成分方向，得到的方差解释率也受尺度影响，所以应先做标准化（z-score 等）再降维。累计方差解释率 95% 只描述主成分方向上数据总方差的占比，不代表与标签相关的任务信息一定保留下来，也不能保证下游模型效果和原来一样好。要选择维数，应在验证集上比较不同维数（例如 {{dim}} 与其他取值）的下游任务评估指标，而不是只看方差解释率；t-SNE 等二维可视化图中的距离只用于探索，不能当作定量证据。",
		},
		{
			Code:              "DIM-2",
			Topic:             "用户行为 t-SNE 图：可视化分离不能当定量结论",
			KnowledgePoint:    "t-SNE / UMAP 仅用于可视化",
			Archetypes:        []string{"E21"},
			Scenario:          "t-SNE perplexity={{perp}}｜图上分得很开",
			Context:           "某用户分群探索中，学生用 t-SNE 把特征降到二维（perplexity={{perp}}），图上几组点分得很开，于是认为组间距离很大、数据天然适合分类，并直接把图中的分离程度当作结论，没有比较其它参数或随机种子，也没有做下游任务评估。",
			Question:          "请评价这个结论：t-SNE 图上的距离能代表原始空间中的真实距离吗？你会怎样验证这些组是否真的可分，以及怎样规范地报告降维结果？",
			RequiredData:      []string{"降维方法与参数（perplexity 等）", "随机种子与重复运行情况", "下游任务评估结果", "可视化用途说明"},
			AnswerRequirement: "说明 t-SNE 的局部性与全局距离扭曲，给出不依赖图距离的定量验证与参数稳定性检查。",
			Rubric: []RubricDim{
				{
					Code: "tsne", Title: "说明 t-SNE 的局部性与全局距离扭曲（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"t-sne", "tsne", "umap", "局部", "邻近"},
						{"全局", "距离", "扭曲", "perplexity", "随机种子", "参数"},
					},
					FullHitHint: "同时说明 t-SNE 保留局部邻近关系、扭曲全局距离且受参数影响。",
					PartialHint: "提到局部/全局或参数影响中的一项，建议补齐另一项。",
					MissHint:    "直接把图上的分离当成了原始空间的真实距离。",
				},
				{
					Code: "quant", Title: "给出不依赖图距离的定量验证（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"下游", "分类", "测试集", "验证集", "指标", "评估"},
						{"不依赖", "图", "距离", "基线", "比较", "原始特征"},
					},
					FullHitHint: "说明应回到原始特征或下游任务做定量评估，而不是看图下结论。",
					PartialHint: "提到下游评估或原始特征中的一项，建议说明如何设计对照。",
					MissHint:    "没有给出任何不依赖图形的定量验证方式。",
				},
				{
					Code: "stable", Title: "检查参数与随机种子稳定性并规范报告（0—2 分）", MaxScore: 2,
					KeywordGroups: []KeywordGroup{
						{"perplexity", "参数", "随机种子", "重复", "多种"},
						{"报告", "对比", "一致", "稳定", "不同"},
					},
					FullHitHint: "说明要对比不同参数/随机种子并报告结果是否一致稳定。",
					PartialHint: "提到参数或报告中的一项，建议补齐稳定性对比。",
					MissHint:    "没有检查参数变化与重复运行对图形的影响。",
				},
			},
			ExpectedPoints: []string{
				"t-SNE 主要保留局部邻近关系、扭曲全局距离，并受 perplexity 与随机种子影响。",
				"图的分离只能作为探索线索，验证亚组是否真的可分应回到原始特征训练下游模型并在验证集/测试集评估。",
				"应比较不同 perplexity、随机种子与重复运行的结果并报告一致性与稳定性。",
			},
			ReferenceAnswer: "t-SNE 图只保留局部邻近关系，并为了可视化扭曲全局距离，图中的分离程度受 perplexity={{perp}}、随机种子和参数设置影响，不能把图上的距离当作原始特征空间中的真实距离或定量结论。验证这些组是否真的可分，应回到原始特征训练下游分类模型，在独立测试集或验证集上用指标评估，并设置基线做比较，而不是依赖图上的距离。规范做法是尝试多种 perplexity 与随机种子、重复运行，报告不同参数下结果是否一致稳定，并把可视化只作为探索线索。",
		},
	},
}
