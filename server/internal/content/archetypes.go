package content

// 诊断类别：需求文档 5.1 功能 D 与 7 节诊断规则中定义的七类问题。
const (
	CategoryEnvironment     = "environment"      // 环境或代码问题
	CategoryConcept         = "concept"          // 概念理解问题
	CategoryDesign          = "design"           // 实验设计问题
	CategoryMetricSelection = "metric_selection" // 评价指标选择问题
	CategoryInterpretation  = "interpretation"   // 实验结果解释问题
	CategoryBoundary        = "boundary"         // 结论适用边界或模型局限性问题
	CategoryInsufficient    = "insufficient"     // 当前证据不足，暂时无法诊断
)

// Category 是一个诊断类别的注册信息。
type Category struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// Categories 按需求文档顺序列出全部诊断类别。
var Categories = []Category{
	{Code: CategoryEnvironment, Label: "环境或代码问题"},
	{Code: CategoryConcept, Label: "概念理解问题"},
	{Code: CategoryDesign, Label: "实验设计问题"},
	{Code: CategoryMetricSelection, Label: "评价指标选择问题"},
	{Code: CategoryInterpretation, Label: "实验结果解释问题"},
	{Code: CategoryBoundary, Label: "结论适用边界或模型局限性问题"},
	{Code: CategoryInsufficient, Label: "当前证据不足，暂时无法诊断"},
}

// CategoryLabel 返回类别中文名称。
func CategoryLabel(code string) string {
	for _, c := range Categories {
		if c.Code == code {
			return c.Label
		}
	}
	return code
}

// KeywordGroup 是一组同义关键词，任意命中一个即认为该组命中。
type KeywordGroup []string

// HintSet 是三级提示文本。
type HintSet struct {
	Level1 string `json:"level1"`
	Level2 string `json:"level2"`
	Level3 string `json:"level3"`
}

// Archetype 是需求文档 7 节要求的典型误区规则：触发语句、知识点、诊断理由、三级提示、
// 迁移题建议与教师介入条件。
type Archetype struct {
	Code                  string         `json:"code"`
	Name                  string         `json:"name"`
	KnowledgePoint        string         `json:"knowledgePoint"`
	TaskTypes             []string       `json:"taskTypes"` // 适用的任务类型；为空表示不限
	Groups                []KeywordGroup `json:"-"`
	Exclude               []string       `json:"-"`
	RequiresImbalance     bool           `json:"-"`
	RequiresZeroRecall    bool           `json:"-"`
	DirectTroubleshooting bool           `json:"-"`
	Categories            []string       `json:"categories"`
	DiagnosisReason       string         `json:"diagnosisReason"`
	Hints                 HintSet        `json:"hints"`
	NextStep              string         `json:"nextStep"`
	TransferItemIDs       []string       `json:"transferItemIds"`
	TeacherCondition      string         `json:"teacherCondition"`
}

// RawKeywords 仅用于前端展示规则触发词（便于回归测试与教学演示说明）。
func (a Archetype) RawKeywords() []string {
	var out []string
	for _, g := range a.Groups {
		out = append(out, g...)
	}
	return out
}

// Archetypes 是内置的典型误区规则库（E0 为环境排障，E1—E5 对应需求文档表格）。
var Archetypes = []Archetype{
	{
		Code:                  "E0",
		Name:                  "环境或代码异常",
		KnowledgePoint:        "运行环境、依赖与错误定位",
		TaskTypes:             []string{TaskCodeEnv},
		DirectTroubleshooting: true,
		Exclude:               []string{"没有报错", "不报错", "无报错", "没有错误", "未报错", "without error", "no error"},
		Groups: []KeywordGroup{
			{"报错", "error", "Error", "ERROR", "traceback", "Traceback", "异常", "崩溃", "闪退", "跑不起来", "运行失败", "ModuleNotFoundError", "ImportError", "No module named", "cannot import", "版本冲突", "依赖冲突"},
		},
		Categories:      []string{CategoryEnvironment},
		DiagnosisReason: "提交内容提到程序报错、依赖缺失或环境异常。这类问题属于工程排障，不适合用苏格拉底式提问绕圈，应先给出可直接执行的排查步骤。",
		Hints: HintSet{
			Level1: "先不看模型结论，先把报错本身读清楚：报错最后一行通常写着缺失的模块或出错的代码行。请把完整报错信息（含最后 3—5 行）贴出来，再对照下面的排查顺序。",
			Level2: "大多数 scikit-learn 实验环境问题来自三类原因：依赖未安装或版本不匹配、数据路径/编码错误、随机种子或数据形状不一致。请在终端依次执行 `python -c \"import sklearn; print(sklearn.__version__)\"` 与 `pip list | grep -i -E \"scikit|pandas|numpy\"`，确认版本与课程环境要求一致。",
			Level3: "可直接执行的排查步骤：1) 复制报错最后一行的模块名，执行 `pip install <模块名>`；2) 若报 FileNotFoundError，用 `os.path.abspath()` 打印实际读取路径，确认数据文件位置；3) 若报形状不一致，打印 `X.shape`、`y.shape` 与 `len(y)`；4) 仍然失败时，把“完整报错 + 相关代码片段 + 数据规模”一起记录，按下面的教师介入条件处理。",
		},
		NextStep:         "按三级提示中的排查顺序逐条执行，把执行后的完整报错或成功输出重新提交，再回到结果解释环节。",
		TransferItemIDs:  []string{"T3"},
		TeacherCondition: "若按排障步骤执行后仍报错，且错误涉及课程环境本身的版本问题（例如集体出现同一 ImportError），建议教师统一检查实验环境镜像。",
	},
	{
		Code:              "E1",
		Name:              "以整体准确率代替全部评价（忽视类别不平衡）",
		KnowledgePoint:    "准确率在不平衡数据上的误导性、各类别召回率、混淆矩阵",
		TaskTypes:         []string{TaskClassification},
		RequiresImbalance: true,
		Groups: []KeywordGroup{
			{"准确率", "accuracy", "acc", "正确率"},
			{"很好", "不错", "挺好", "优秀", "没问题", "肯定好", "效果好", "效果不错", "表现好", "理想", "完美", "很高", "达到", "较高"},
		},
		Categories:      []string{CategoryInterpretation, CategoryMetricSelection},
		DiagnosisReason: "解释只用整体准确率下结论，没有查看按类别分解的指标。在类别分布不平衡的数据上，整体准确率会被多数类主导，无法说明少数类的识别能力，因此这一判断缺少证据支撑。",
		Hints: HintSet{
			Level1: "先不要只看整体准确率。请观察混淆矩阵中真实类别 B 和 C 对应的两行：这两个类别的样本分别被预测成了什么？你认为这说明模型对每个类别的识别能力相同吗？",
			Level2: "准确率等于“正确样本数 / 总样本数”，它对每个样本等权，因此当某一类样本占绝大多数时，只要模型一直预测多数类，准确率也会很高。判断模型能不能用，需要回到按类别分解的指标：每类的召回率（该真实类别的样本有多少被找出来）和精确率（被判为该类的样本有多少是对的）。请把混淆矩阵逐行读一遍，分别算出各真实类别的召回率，再和整体准确率作比较。",
			Level3: "局部示例：若混淆矩阵中真实类别 B 一行是“被预测为 A 的 90 个、其余为 0”，则 B 的召回率 = 0 / 90 = 0%；类别 C 同理为 0 / 10 = 0%；而整体准确率仍为 900/1000 = 90%。请用同样的方式算一下你这份矩阵里每个类别的召回率，再回答：哪些类别实际上没有被识别出来？",
		},
		NextStep:         "请逐类计算召回率，并回答：在本次任务目标下，模型对少数类是否可用？如果不可用，你打算从数据层面还是损失函数层面改进？",
		TransferItemIDs:  []string{"T1"},
		TeacherCondition: "若学生连续两轮仍只重复整体准确率、未触及按类别指标，建议教师结合类别分布专门讲解一次“准确率陷阱”。",
	},
	{
		Code:           "E2",
		Name:           "只关注混淆矩阵对角线",
		KnowledgePoint: "混淆矩阵的非对角元素与类别间错误分布",
		TaskTypes:      []string{TaskClassification},
		Groups: []KeywordGroup{
			{"对角线"},
			{"只看", "只要", "只需要", "就够", "足够", "不用看", "不需要", "不用管", "忽略", "光看"},
		},
		Categories:      []string{CategoryInterpretation, CategoryConcept},
		DiagnosisReason: "把混淆矩阵简化为对角线上的正确数，等于只统计了正确率，丢掉了错误发生在哪些类别之间的信息，也就无法定位模型偏向。",
		Hints: HintSet{
			Level1: "对角线只能告诉你“预测对了多少”，不能告诉你“错在哪里”。请挑一行非对角线上的数字，问自己：这些样本本来是哪个类别，被模型认成了什么？",
			Level2: "混淆矩阵的第 i 行第 j 列表示“真实是类别 i、却被预测为类别 j”的样本数。对角线以外的数字正是错误的具体去向：它们反映模型倾向于把哪些类别混在一起。请列出错误最多的那一对类别（真实 X → 预测 Y）。",
			Level3: "局部示例：在“真实 B 行的 90 个样本全部落在预测 A 列”的情况下，非对角线元素 90 说明模型把整个 B 类判成了 A 类，B 的召回率为 0%。请在你的矩阵中指出错误最集中的行与列，并说明它对应哪一种实际风险（例如漏检某一类别）。",
		},
		NextStep:         "请写出你这份矩阵中错误最集中的“真实类别 → 预测类别”组合，并说明该错误在任务场景中意味着什么风险。",
		TransferItemIDs:  []string{"T2"},
		TeacherCondition: "若学生仍无法解释行与列的含义（把行当成预测类别），建议教师用一次板书示例澄清矩阵方向约定。",
	},
	{
		Code:           "E3",
		Name:           "假设各类别召回率大致相同",
		KnowledgePoint: "分类器对多数类的偏向、逐类召回率比较",
		TaskTypes:      []string{TaskClassification},
		Groups: []KeywordGroup{
			{"召回率", "recall", "查全率"},
			{"差不多", "大致相同", "都一样", "一样", "都差不多", "应该相同", "不会差", "都高", "都很好", "很接近", "均衡"},
		},
		Categories:      []string{CategoryConcept, CategoryInterpretation},
		DiagnosisReason: "在没有逐类计算的情况下假定各类别召回率接近，属于用先验直觉代替实证检查；类别不平衡时，分类器通常会偏向多数类，少数类召回率往往显著偏低。",
		Hints: HintSet{
			Level1: "这个“差不多”是怎么得到的？请先在混淆矩阵上把每个真实类别那一行的正确数除以该行总数，逐个算出召回率，再回来看是否接近。",
			Level2: "多数分类算法以整体损失最小为目标，当类别样本数相差悬殊时，把少数类判成多数类往往能换来更低的总损失，因此模型会系统性地偏向多数类。召回率是否接近是一个需要逐类验证的经验问题，不能靠默认假设。",
			Level3: "局部示例：若真实类别 A 有 900 个样本、B 有 90 个、C 有 10 个，而模型全部预测为 A，则三类召回率分别是 100%、0%、0%，差异极大。请按此方法列出你矩阵中各类别的样本数与召回率，并指出差异最大的类别。",
		},
		NextStep:         "请列出每个类别的样本数与召回率，并回答：召回率的差异与类别样本数之间是否存在关系？为什么？",
		TransferItemIDs:  []string{"T1"},
		TeacherCondition: "若学生算出逐类召回率后仍认为差异属于随机波动，建议教师补充一节关于类别不平衡对损失函数影响的讲解。",
	},
	{
		Code:           "E4",
		Name:           "指标选择未结合任务目标",
		KnowledgePoint: "漏报与误报的代价差异、指标与任务目标的匹配",
		TaskTypes:      []string{TaskClassification},
		Exclude:        []string{"漏报", "漏诊", "误报", "误诊", "代价", "成本", "任务目标", "业务", "风险", "召回率", "精确率"},
		Groups: []KeywordGroup{
			{"提高", "提升", "优化", "增加", "加大", "改进"},
			{"准确率", "accuracy", "acc"},
		},
		Categories:      []string{CategoryMetricSelection, CategoryDesign},
		DiagnosisReason: "把“继续提高准确率”当作唯一改进方向，而没有说明任务目标、错误代价与指标选择依据。指标应当由任务决定，而不是默认选择准确率。",
		Hints: HintSet{
			Level1: "在回答“怎样提高”之前，先回答“这个任务里哪种错误更不能接受”。漏掉一个正例和误判一个正例，代价一样吗？",
			Level2: "不同任务对错误的容忍度不同：筛检类任务更怕漏报，倾向关注召回率并接受一定误报；给用户强提醒的任务更怕误报，倾向关注精确率。请说明你的实验场景属于哪一类，以及对应的主指标是什么、辅助指标是什么。",
			Level3: "局部示例：若“未知样本”占比 90%，把所有样本都判为零风险，准确率可达 90%，但漏报率 100%。这说明单看准确率无法反映任务是否达标。请写出你任务的两种错误（假阳性、假阴性）各自的实际后果，再据此给出主指标与可接受的阈值范围。",
		},
		NextStep:         "请分别写出本任务中假阳性与假阴性的实际后果，并据此说明应当以哪个指标为主指标、以哪个为辅助指标。",
		TransferItemIDs:  []string{"T1"},
		TeacherCondition: "若学生无法说出任务目标与错误代价，说明实验背景理解不足，建议教师补充任务书解读环节。",
	},
	{
		Code:           "E5",
		Name:           "把程序运行成功等同于掌握知识",
		KnowledgePoint: "程序成功与概念掌握的区分、结果解释与迁移",
		TaskTypes:      []string{TaskClassification, TaskArchitecture, TaskGeneric},
		Groups: []KeywordGroup{
			{"代码", "程序", "跑通", "运行成功", "能运行", "编译通过", "跑完", "顺利完成", "没有报错"},
			{"学会", "掌握", "懂了", "会了", "没问题了", "学会了", "已经理解", "完成学习"},
		},
		Categories:      []string{CategoryConcept, CategoryBoundary, CategoryDesign},
		DiagnosisReason: "把“没有报错”当作“已经学会”。程序跑通只能证明代码可执行，不能证明能解释结果、判断模型局限；需要补充对结果含义、指标选择与适用边界的说明。",
		Hints: HintSet{
			Level1: "代码跑通说明流程没问题，但它没有回答三个问题：结果说明了什么？哪个指标支撑结论？这个结论在什么情况下会失效？请先回答第一个。",
			Level2: "“能运行”和“能解释”是两件事：能运行只说明接口调用正确，能解释需要说清数据、标签、指标与结论之间的关系。请用 2—3 句话说明本次实验结果的含义，并指出一个你认为模型可能失效的场景。",
			Level3: "局部示例：同样的代码换到样本更少或类别更不平衡的数据上，结论可能完全不同。请设计一个小验证：把某一类样本数量减半，重新训练并比较各召回率的变化，写出你预测的结果与理由。",
		},
		NextStep:         "请写出本次实验结论的适用条件，并说出一个会让该结论不成立的数据情形。",
		TransferItemIDs:  []string{"T3"},
		TeacherCondition: "若学生无法说出任何适用边界，建议教师在实验课中增加“结果解释口述”环节。",
	},
	{
		Code:           "E6",
		Name:           "训练异常归因缺少可区分的检查",
		KnowledgePoint: "训练损失与梯度范数的变化、假设与结论的区分",
		TaskTypes:      []string{TaskTraining},
		Groups: []KeywordGroup{
			{"梯度爆炸", "梯度", "grad_norm", "梯度范数", "loss", "损失", "nan", "不稳定", "发散"},
			{"可能", "也许", "不确定", "不能确定", "无法确定", "怀疑", "推测", "应该是", "肯定是", "一定是", "因为"},
		},
		Categories:      []string{CategoryInterpretation, CategoryDesign},
		DiagnosisReason: "日志记录了损失与梯度范数的变化，这是事实；把原因归结为梯度爆炸或学习率偏高属于推断。当前材料还不能排除损失或数据中的非有限值、实现错误等同样会产生该现象的原因，也还没有提供能把这些原因区分开的检查结果，因此假设有依据但尚未证实。",
		Hints: HintSet{
			Level1: "先把日志拆成三类信息：第 3—5 轮记录了什么数值（事实）、你对原因的判断（推断）、以及日志里查不到的信息（未知）。请各写一行，并指出哪一项检查能把“梯度爆炸”与“损失或数据中出现非有限值”区分开。",
			Level2: "梯度裁剪限制单步更新的幅度上限，学习率决定每次更新的基准尺度：两者都能抑制发散，但两者改的不是同一件事：裁剪不改变更新方向，学习率改变步长。要把原因缩小到一个变量，需要单变量对照：固定其它设置，分别只调学习率、只加裁剪，并在训练前检查输入与损失是否出现非有限值，再比较 loss 与梯度范数的曲线。",
			Level3: "局部示例（与你的训练稳定性问题同类型）：如果某轮梯度范数从 18.9 涨到 95.3、下一轮 loss 变成 NaN，可以确定的事实是“训练在该轮出现数值异常”，不能确定的是它由梯度爆炸、损失计算中的非有限值还是实现错误引起。最小对照可以这样设计：把学习率降为原来的十分之一再跑一次。若仍然出现 NaN，说明问题不只是学习率偏大；在训练循环里加一行断言检查输入与损失是否为有限值，可以排除数据或实现问题。",
		},
		NextStep:         "请按“事实 / 推断 / 未知”各写一行，并给出一个只改变单一变量的检查方案，说明什么结果会推翻“梯度爆炸”这一假设。",
		TeacherCondition: "若学生连续两轮仍无法区分日志中的事实与推断，建议教师面谈演示一次单变量对照的排查过程。",
	},
	{
		Code:           "E8",
		Name:           "把模型复杂度当作准确率更高的必然原因",
		KnowledgePoint: "全连接与卷积的结构差异",
		TaskTypes:      []string{TaskArchitecture},
		Groups: []KeywordGroup{
			{"复杂", "复杂度", "参数多", "层数多", "更大"},
			{"所以", "因此", "说明", "一定", "必然", "肯定", "导致", "就能"},
		},
		Categories:      []string{CategoryConcept, CategoryInterpretation},
		DiagnosisReason: "把“结构更复杂”当成了准确率更高的原因，跳过了具体的结构差异。卷积与全连接的区别在于局部连接、权重共享以及对图像空间信息的利用，是否带来更好的分类效果需要由这些机制和对照结果来解释，而不是由“更复杂”直接推出。",
		Hints: HintSet{
			Level1: "先把这句话拆成两半：一半是你在结构上的判断，一半是“更复杂所以更准”的因果判断。哪一半是数据支持的？哪一半只是推断？",
			Level2: "复杂度只说明假设空间更大，它既可能带来更强的拟合能力，也可能带来更高的过拟合风险。两个模型真正的结构差异在于：MLP 需要把图像展平成一维向量，空间关系被打破；CNN 通过局部连接与权重共享提取局部特征，参数随通道数增长而不是随像素数增长。",
			Level3: "局部示例：若 CNN 用了 3 万个参数就达到 92%，而 MLP 用了 60 万个参数只有 85%，那“更复杂所以更准”就解释不通了：参数更少的模型反而更好。请用你实验里的参数量与准确率数字做同样的比对，再说明结构差异在其中起什么作用。",
		},
		NextStep:         "请写出两个模型在结构上的两处具体差异，并说明每一处为什么可能影响图像分类效果。",
		TransferItemIDs:  []string{},
		TeacherCondition: "若学生仍以“模型更复杂”解释全部差异，建议教师在实验课上安排一次参数量与准确率的对照统计。",
	},
	{
		Code:           "E9",
		Name:           "认为增加模型容量必然提升性能",
		KnowledgePoint: "模型容量与数据规模的匹配",
		TaskTypes:      []string{TaskArchitecture},
		Groups: []KeywordGroup{
			{"增加", "加大", "继续加", "更多", "堆"},
			{"隐藏层", "神经元", "层数", "参数", "容量"},
			{"一定", "必然", "肯定", "就能", "超过", "保证"},
		},
		Categories:      []string{CategoryDesign, CategoryBoundary},
		DiagnosisReason: "容量增大只提高拟合能力的上限，能否转化为测试表现的提升取决于数据规模、正则化与训练是否充分；在数据量有限时，容量增大往往先表现为训练集与测试集表现差距扩大，而不是整体变好。",
		Hints: HintSet{
			Level1: "如果给 MLP 增加隐藏层，你预期训练集准确率和测试集准确率分别会怎么变？为什么要分开看这两个数字？",
			Level2: "模型容量、数据量、正则化三者共同决定泛化表现。只增加容量而不增加数据或正则化时，模型更容易把训练样本记住，训练集表现上升但测试集表现不一定上升。判断加层是否有效，需要同时记录训练集与测试集的表现，并保持数据划分一致。",
			Level3: "局部示例：如果一个模型训练集准确率 99%、测试集 91%，而加层后训练集升到 100%、测试集降到 88%，说明增加的容量被用去记忆训练样本。请按这个格式写下你实验中的两个数字，再判断加层是否值得。",
		},
		NextStep:         "请写出增加容量后你会记录哪些对照数据，并说明哪一种结果会让你放弃“加层就能超过 CNN”的想法。",
		TeacherCondition: "若学生无法说出训练集与测试集的区别，建议教师先补充一节过拟合与泛化的讲解。",
	},
	{
		Code:           "E10",
		Name:           "只用单一测试结果下结论，未比较训练集与测试集表现",
		KnowledgePoint: "训练集与测试集表现差异（过拟合）",
		TaskTypes:      []string{TaskArchitecture},
		Exclude:        []string{"训练集", "过拟合", "泛化", "验证集"},
		Groups: []KeywordGroup{
			{"准确率", "accuracy", "测试集", "结果"},
			{"最高", "更好", "超过", "所以", "说明"},
		},
		Categories:      []string{CategoryInterpretation, CategoryBoundary},
		DiagnosisReason: "只用单一测试结果下结论时，无法区分“模型拟合能力更强”与“模型在新数据上表现更好”。要判断结构差异的影响，至少需要同时给出训练集与测试集上的表现。",
		Hints: HintSet{
			Level1: "这两个准确率分别是在哪个数据集上得到的？请把训练集与测试集的数字分别写出来，再比较差距。",
			Level2: "训练集表现反映拟合能力，测试集表现反映在新数据上的效果，两者的差距才是判断过拟合的依据。只看一个测试数字，无法知道模型是把特征学到了还是把训练样本记住了。",
			Level3: "局部示例：如果两个模型测试集都是 90%，一个训练集 91%、另一个训练集 100%，后者说明容量大量用于记忆训练样本。请按这个格式补全你实验中的四个数字（两模型 × 训练/测试）。",
		},
		NextStep:         "请补全两个模型在训练集与测试集上的表现，并说明差距说明了什么。",
		TeacherCondition: "若学生无法区分训练集与测试集的作用，建议教师结合实验记录做一次逐项讲解。",
	},
	{
		Code:           "E11",
		Name:           "用 R² 代替误差量级（忽略可接受范围）",
		KnowledgePoint: "误差数值在目标变量单位下的含义与任务可接受范围",
		TaskTypes:      []string{TaskRegression},
		Groups: []KeywordGroup{
			{"r2", "r²", "决定系数", "拟合优度"},
			{"很好", "不错", "挺好", "优秀", "没问题", "可以", "够用", "理想", "误差很小", "直接用"},
		},
		Categories:      []string{CategoryInterpretation, CategoryMetricSelection},
		DiagnosisReason: "只用 R² 或“误差很小”这类无量纲说法下结论。R² 衡量模型解释了目标变量多少比例的方差，不携带误差量纲；同一个 R² 在不同量级的任务里可能对应完全不同的实际偏差，因此必须回到 MAE / RMSE 的绝对量级与任务允许范围。",
		Hints: HintSet{
			Level1: "先不要只看 R²。请把 MAE 或 RMSE 换算成目标变量的单位，说明这个误差在业务上意味着多大的偏差；再确认这个数值是在哪一部分数据上计算出来的。",
			Level2: "R² 是一个无量纲的比例：它说明模型解释了目标变量多少比例的方差，但不告诉你平均偏差是多少元、多少度。判断模型能否使用，需要回到 MAE 或 RMSE 的绝对量级，再与任务允许的误差范围比较；同一个 R² 在高均价与低均价任务里对应的偏差完全不同。",
			Level3: "局部示例（回归任务）：若目标变量是成交价、均价约 15 万元，模型 MAE = 4.8 万元，说明平均每次预测偏离约 4.8 万元，相当于均价的三十多个百分点，在报价参考场景下通常不能算“误差很小”。请用你实验里的 MAE 与目标变量均值做同样的换算，并回答它是否满足任务允许的误差范围。",
		},
		NextStep:         "请把 MAE 或 RMSE 换算成目标变量的单位与相对量级，并写出本任务允许的误差范围及其来源（任务书或业务要求）。",
		TransferItemIDs:  []string{},
		TeacherCondition: "若学生连续两轮仍以 R² 作为唯一依据，建议教师用一次板书对比 R² 与 MAE/RMSE 的差别。",
	},
	{
		Code:           "E12",
		Name:           "用训练集误差代替泛化误差",
		KnowledgePoint: "训练集与验证集表现差异（过拟合与泛化）",
		TaskTypes:      []string{TaskRegression},
		Exclude:        []string{"验证集", "测试集", "泛化", "划分", "过拟合", "未见", "新数据"},
		Groups: []KeywordGroup{
			{"训练集", "训练数据", "训练误差", "同一批数据", "全量数据"},
			{"误差", "mae", "rmse", "mse", "r2", "r²", "拟合"},
		},
		Categories:      []string{CategoryDesign, CategoryBoundary},
		DiagnosisReason: "在训练用的同一批数据上计算误差，并用它推断模型在新数据上的表现。训练误差会系统性偏乐观：模型可能记住了训练样本的细节，尤其是容量大或未做正则化时。估计泛化误差必须留出验证集或做交叉验证。",
		Hints: HintSet{
			Level1: "请先确认这组误差是在哪一部分数据上算出来的：是训练用的同一批数据，还是模型没见过的数据？如果两者是同一批，它能不能说明模型在新数据上的表现？",
			Level2: "在训练数据上评估误差会偏乐观：模型可以记住训练样本的细节。估计泛化误差需要把数据分成互不重叠的训练与验证两部分（或做交叉验证），分别报告两部分的误差，并比较它们的差距。",
			Level3: "局部示例（回归任务）：若模型在全量数据上训练后又在同一批数据上算得 RMSE = 12、R² = 0.97，而按时间顺序留出验证集后 RMSE 变成 90，说明前一个数字衡量的是拟合能力而不是泛化表现。请用同样方式报告你实验中的训练集与验证集误差，并说明差距说明了什么。",
		},
		NextStep:         "请说明你会如何留出验证集或做交叉验证，并分别给出训练集与验证集上要报告的误差指标。",
		TransferItemIDs:  []string{},
		TeacherCondition: "若学生无法区分训练集与未见过数据，建议教师在实验课上现场演示一次留出验证集的对比。",
	},
	{
		Code:           "E13",
		Name:           "用有监督指标评价聚类结果",
		KnowledgePoint: "无监督任务的评价方式",
		TaskTypes:      []string{TaskClustering},
		Groups: []KeywordGroup{
			{"准确率", "accuracy", "精确率", "召回率", "recall", "f1", "混淆矩阵"},
			{"聚类", "分群", "无监督", "簇"},
		},
		Categories:      []string{CategoryConcept, CategoryMetricSelection},
		DiagnosisReason: "准确率、召回率与混淆矩阵都需要真实标签才能计算，而聚类没有标签。用这些指标评价聚类结果，说明混淆了有监督与无监督任务在评价方式上的根本差别。",
		Hints: HintSet{
			Level1: "先确认这个数字需要什么条件才能算出来：准确率、召回率与混淆矩阵都需要每一条数据带真实标签。你这次的任务有真实标签吗？如果没有，这个数字是怎么得到的？",
			Level2: "有监督任务是已知正确标签、衡量预测与标签的一致程度；聚类没有标签，衡量的是“簇内相似、簇间相异”。所以聚类要用只依赖数据本身的内部指标（轮廓系数、惯性），或者用外部业务判断，不能用准确率、召回率、F1 或混淆矩阵。",
			Level3: "局部示例（聚类任务）：若把 K-means 的簇编号当成“预测类别”去和某个标签算准确率，这个数字会随簇编号的任意排列剧烈变化（簇 0 对应哪个类别是随机的），因此它衡量不了聚类质量。请改成报告轮廓系数与各簇规模，并说明每个簇在业务上代表什么。",
		},
		NextStep:         "请改用只依赖数据本身的指标（轮廓系数、惯性）报告聚类质量，并说明簇编号与业务含义的对应关系。",
		TransferItemIDs:  []string{},
		TeacherCondition: "若学生连续两轮仍用准确率评价聚类，建议教师专门讲一次监督与无监督任务在评价方式上的差别。",
	},
	{
		Code:           "E14",
		Name:           "只看内部指标数值就下结论",
		KnowledgePoint: "内部指标的含义与局限、簇数选择",
		TaskTypes:      []string{TaskClustering},
		Groups: []KeywordGroup{
			{"轮廓系数", "silhouette", "惯性", "inertia", "sse", "肘部"},
			{"很好", "不错", "最优", "最好", "够用", "可接受", "直接用", "直接使用", "确定", "就选"},
		},
		Categories:      []string{CategoryInterpretation, CategoryBoundary},
		DiagnosisReason: "轮廓系数与惯性只描述几何结构（簇内紧凑、簇间分离），不携带业务含义；惯性还会随簇数增加而单调下降，因此不能只看一个数值就断定分群可用。需要结合簇数、特征处理与业务解释。",
		Hints: HintSet{
			Level1: "这个轮廓系数是在几类、哪些特征、有没有标准化的条件下算出来的？请先把这三个条件写出来，再判断这个数值能不能直接支撑结论。",
			Level2: "轮廓系数衡量簇内紧凑与簇间分离的相对程度（大致在 -1 到 1 之间，越接近 1 越好），但它不携带业务含义：几何上分得开的两群，在业务上可能是同一类对象。惯性会随簇数增加而单调下降，所以不能直接用它比较不同簇数。",
			Level3: "局部示例（聚类任务）：把簇数从 3 增到 5，惯性一定下降，但轮廓系数可能反而变小，说明“指标更好”与“簇数更多”不是同一件事。请对 2—6 个簇数分别记录轮廓系数与各簇规模，再选择既有业务解释、指标又不差的方案。",
		},
		NextStep:         "请给出你尝试过的簇数与各自的内部指标，说明特征是否标准化，并写出最终簇数的业务理由。",
		TransferItemIDs:  []string{},
		TeacherCondition: "若学生只报一个指标数值而不说明簇数与特征条件，建议教师安排一次“同一数据、不同簇数”的对比实验。",
	},
	{
		Code:           "E15",
		Name:           "先在全量数据上做预处理再划分（数据泄漏）",
		KnowledgePoint: "预处理与划分的先后顺序",
		TaskTypes:      []string{TaskDataPipeline},
		Exclude:        []string{"先划分", "先切分", "只在训练集", "仅在训练集", "训练集上拟合", "避免泄漏", "没有泄漏", "无泄漏"},
		Groups: []KeywordGroup{
			{"全部数据", "全量数据", "整个数据集", "所有数据", "全局", "整体数据"},
			{"再划分", "然后再", "之后划分", "划分", "切分", "训练集", "测试集"},
		},
		Categories:      []string{CategoryDesign, CategoryBoundary},
		DiagnosisReason: "标准化的均值与方差、缺失值的填充值都是从数据中学到的参数。如果在划分之前用全部数据估计这些参数，测试集的信息会通过参数进入训练过程，评估指标因此偏乐观，这就是数据泄漏。",
		Hints: HintSet{
			Level1: "请把流程的先后顺序写出来：标准化或缺失值填充用到的参数，是用哪一部分数据算出来的？是全部数据，还是只有训练集？",
			Level2: "标准化的均值/方差、缺失值的填充值都是“从数据中学到的参数”。若这些参数用包含测试集在内的全部数据算出，测试集的信息就通过参数进入了训练过程，评估结果会偏乐观，这就是数据泄漏。正确顺序是先划分训练集与测试集，只在训练集上拟合参数，再用同一组参数转换测试集。",
			Level3: "局部示例（预处理流程）：先 `scaler.fit_transform(X)` 再 `train_test_split(...)`，等于用测试集的数据算了均值与方差；改成先 `train_test_split` 得到训练/测试集，再 `scaler.fit(X_train)`，然后分别 `transform(X_train)` 与 `transform(X_test)`，评估才反映真实泛化。请按这个顺序改写你的代码，并对比改动前后的指标。",
		},
		NextStep:         "请写出当前流程的顺序，并改成“先划分、只在训练集上拟合、再转换测试集”，说明为什么这样能避免泄漏。",
		TransferItemIDs:  []string{},
		TeacherCondition: "若学生连续两轮仍认为“先整体标准化更稳定”，建议教师用一份小数据现场演示泄漏前后的指标差异。",
	},
	{
		Code:           "E16",
		Name:           "用目标变量或未来信息构造特征（标签泄漏）",
		KnowledgePoint: "特征在预测时刻是否已知",
		TaskTypes:      []string{TaskDataPipeline},
		Exclude:        []string{"没有使用目标", "不含目标变量", "未使用标签", "排除了目标", "避免泄漏", "删除了"},
		Groups: []KeywordGroup{
			{"目标变量", "标签", "结果变量", "未来信息", "未来数据", "事后", "最终结果", "真实值"},
			{"作为特征", "加入特征", "构造", "衍生", "参与训练", "输入特征", "放进特征", "加进"},
		},
		Categories:      []string{CategoryDesign, CategoryBoundary},
		DiagnosisReason: "如果特征由目标变量派生、或只有在结果发生之后才能观测到，模型在训练时就等于直接看到了答案的一部分，离线指标会虚高，而上线时这些特征根本拿不到，属于标签泄漏。",
		Hints: HintSet{
			Level1: "请把特征清单和预测目标放在一起看：哪一列是在“知道答案之后”才能得到的？如果预测的那一刻拿不到它，模型上线后还能用吗？",
			Level2: "特征如果由目标变量派生（例如用最终结果算出的字段），或只有在事件结束之后才能观测到（未来信息、事后数据），就会造成标签泄漏：训练时模型能直接看到答案的一部分，离线指标虚高，上线后这类特征拿不到。判断标准是：在做出预测的那一刻，这个特征的值是否已经确定？",
			Level3: "局部示例（特征审查）：某逾期预测任务把“催收次数”作为特征，而催收只发生在逾期之后，预测时刻该特征并不存在，属于未来信息泄漏；把“最终还款状态”的衍生字段作为特征，则等于把答案喂给模型。请对照你的特征清单逐列回答“预测时刻是否已知”，删掉不满足的列后重跑并对比指标。",
		},
		NextStep:         "请逐列说明每个特征在预测时刻是否已知，指出哪些列属于目标变量或未来信息，并说明处理方式。",
		TransferItemIDs:  []string{},
		TeacherCondition: "若学生无法判断哪些特征属于未来信息，建议教师用一次“预测时刻能拿到什么”的表格式审查演示。",
	},
	{
		Code:           "E17",
		Name:           "用测试集反复调参并当作泛化性能",
		KnowledgePoint: "训练集、验证集与测试集的职责",
		TaskTypes:      []string{TaskEvaluation},
		Exclude:        []string{"没有用测试集调参", "只在验证集上调参", "未使用测试集调参", "测试集只在最后"},
		Groups: []KeywordGroup{
			{"测试集"},
			{"反复", "调参", "调超参数", "根据测试集", "按测试结果", "不断调整", "挑模型", "选模型", "尝试了很多"},
		},
		Categories:      []string{CategoryDesign, CategoryBoundary},
		DiagnosisReason: "如果根据测试集的结果反复调整模型或超参数，测试集就已经参与了模型选择，它不再是没有见过的新数据，给出的分数会偏乐观。评估协议要求用验证集或交叉验证完成选择，测试集只在最后评估一次。",
		Hints: HintSet{
			Level1: "先把三份数据的职责分开：训练集、验证集、测试集各自用来做什么？你刚才是在哪一份数据上反复调参，又是用哪一份数据报告最终效果的？",
			Level2: "如果多次根据测试集的分数调整模型或超参数，测试集就已经参与了模型选择，它给出的分数会偏乐观，不能再代表没见过的新数据。常见做法是：在训练集上训练，用验证集或交叉验证选模型和调参，测试集只在最后评估一次。",
			Level3: "局部示例：某团队在测试集上把模型从 lr=0.1 调到 lr=0.01、再比较三种结构，测试集准确率从 0.78 提高到 0.91。这个 0.91 已经混入了“按测试集挑最好”的信息。更可信的流程是：用验证集完成这些选择，只在最后用一次测试集复核；若没有独立测试集，应使用嵌套交叉验证或重新留出一批从未看过的数据。",
		},
		NextStep:         "请分别说明你在训练集、验证集、测试集上各做了什么（训练、调参、最终评估），并给出一种让测试集只参与最终评估的方案。",
		TransferItemIDs:  []string{"EVAL-1"},
		TeacherCondition: "若学生连续两轮仍把测试集分数当作泛化性能，建议教师用一次实验记录表演示“验证集选模型、测试集最终评估”的流程。",
	},
	{
		Code:           "E18",
		Name:           "用单次划分结果断言模型稳定",
		KnowledgePoint: "交叉验证的用途与结果波动",
		TaskTypes:      []string{TaskEvaluation},
		Exclude:        []string{"交叉验证", "多次划分", "不同随机种子", "多次重复"},
		Groups: []KeywordGroup{
			{"只做了一次", "只划分了一次", "单次划分", "一次训练集", "某一次", "只跑了一次", "一次留出"},
			{"稳定", "可靠", "一定", "必然", "泛化", "证明", "所有数据", "换任何数据", "任何数据", "保持这个效果"},
		},
		Categories:      []string{CategoryDesign, CategoryBoundary},
		DiagnosisReason: "一次留出划分的结果会随划分方式与随机种子波动，只凭单次分数无法判断模型是否稳定，更不能断言换任何数据都能保持同样效果；需要重复划分或交叉验证并报告平均值与波动。",
		Hints: HintSet{
			Level1: "一次划分得到的测试集分数，换一个随机种子还会一样吗？你怎么知道这是模型的稳定表现，而不是这一次划分碰巧分得好？",
			Level2: "单次留出法的结果会随划分方式波动，尤其是数据量不大时。要判断稳定性，需要多次重复划分或做 K 折交叉验证，报告平均值与波动范围；同时说明是否使用了分层抽样保持类别比例。",
			Level3: "局部示例：同一模型在一次划分上测试集准确率 0.88，换 5 个随机种子后分别是 0.71、0.86、0.80、0.75、0.84。只看 0.88 会高估稳定性；应报告多次划分的均值与标准差（这里约 0.79±0.06），并在验证集上完成模型选择，测试集只做最终复核。",
		},
		NextStep:         "请报告至少一种重复评估方案（多次随机划分或 K 折交叉验证）下的均值与波动，并说明如何做分层抽样。",
		TransferItemIDs:  []string{"EVAL-1"},
		TeacherCondition: "若学生无法解释为什么单次划分不稳定，建议教师用同一模型换几个随机种子现场演示分数的波动。",
	},
	{
		Code:            "E19",
		Name:            "以训练集表现代替泛化表现",
		KnowledgePoint:  "训练集与验证集表现的差异",
		TaskTypes:       []string{TaskOptimization},
		Categories:      []string{CategoryInterpretation, CategoryBoundary},
		DiagnosisReason: "训练集只衡量模型对已见过样本的拟合程度，不能代表模型在没见过的数据上的泛化能力；只看训练集高分容易把过拟合误判为模型效果好。",
		Groups: []KeywordGroup{
			{"训练集", "训练准确率", "训练误差", "训练得分"},
			{"很高", "很好", "99%", "100%", "已经达到", "效果不错", "不需要验证集", "不用看验证集", "没问题"},
		},
		Hints: HintSet{
			Level1: "训练集准确率很高时，先别急着下结论：模型在没见过的验证集或测试集上表现如何？两者的差距告诉了你什么？",
			Level2: "训练集只衡量模型对已见过样本的拟合，不能代表泛化。把训练集和验证集的指标放在一起看：如果训练集很高而验证集明显更低，通常是过拟合信号；需要检查模型复杂度、训练轮数、数据量和正则化设置。",
			Level3: "局部示例：训练集 99%、验证集 72%，差距 27 个百分点，说明模型记住了训练样本但没有泛化。可以在固定验证集上比较：减小模型容量、加入 L2 正则化或 Dropout、使用早停、增加数据，每次只改一个因素，看验证集是否提升、训练验证差距是否缩小。",
		},
		NextStep:         "请同时报告训练集与验证集的指标及差距，并说明这个差距更支持过拟合还是欠拟合。",
		TransferItemIDs:  []string{"OPT-1"},
		TeacherCondition: "若学生仍认为训练集高分就足够，建议教师用训练集/验证集两条曲线讲解泛化差距。",
	},
	{
		Code:            "E20",
		Name:            "认为训练更久或模型更大泛化一定更好",
		KnowledgePoint:  "模型容量与数据规模的匹配",
		TaskTypes:       []string{TaskOptimization},
		Categories:      []string{CategoryConcept, CategoryDesign, CategoryBoundary},
		DiagnosisReason: "增加模型容量或训练轮数既可能提升拟合，也可能让过拟合更严重；泛化是否改善必须在固定验证集上做单变量对照，不能当作必然结论。",
		Groups: []KeywordGroup{
			{"训练轮数", "epoch", "训练更久", "继续训练", "增加层数", "层数更多", "模型更大", "模型更复杂", "容量更大"},
			{"一定", "必然", "越好", "更好", "提升泛化", "不会过拟合", "就一定能", "效果更好"},
		},
		Hints: HintSet{
			Level1: "验证集比训练集低，可能的原因不止一个：模型太小、训练轮数不够、过拟合、数据分布不同都有可能。你准备改变的因素，怎样证明它是原因？",
			Level2: "增加层数或训练轮数既可能提升拟合，也可能让模型更死记训练集；泛化是否变好只能用同一份验证集对照。正确做法是固定其它设置，每次只改一个因素，比较改动前后的训练集与验证集差距。",
			Level3: "局部示例：原模型训练集 78%、验证集 76%；把层数加倍、训练轮数加到 200 后变成训练集 99%、验证集 70%。这说明改动带来的是过拟合而不是泛化提升。请记录每次改动前后的两项指标，再决定是否保留。",
		},
		NextStep:         "请设计一个只改变单一因素的验证集对照实验，并预测什么结果会支持或推翻当前的改动。",
		TransferItemIDs:  []string{"OPT-1"},
		TeacherCondition: "若学生反复把“更复杂/训练更久”与“泛化更好”等同，建议教师用一次训练/验证差距曲线演示容量与过拟合的关系。",
	},
	{
		Code:           "E21",
		Name:           "把可视化降维图的簇间距离当作定量证据",
		KnowledgePoint: "t-SNE / UMAP 仅用于可视化",
		TaskTypes:      []string{TaskDimReduction},
		Exclude:        []string{"仅用于可视化", "不能当作距离", "不能作为定量", "只作探索"},
		Groups: []KeywordGroup{
			{"t-sne", "tsne", "umap", "可视化图", "散点图"},
			{"距离", "分得很开", "分离", "簇间", "证明", "说明", "一定"},
		},
		Categories:      []string{CategoryConcept, CategoryInterpretation, CategoryBoundary},
		DiagnosisReason: "t-SNE/UMAP 是为可视化设计的非线性降维，局部邻近关系之外的全局距离会被扭曲，并受参数与随机种子影响；图上的簇间距不能直接当作真实类别距离或分类效果的定量证据。",
		Hints: HintSet{
			Level1: "把数据降到二维后，图上点与点的位置是怎么算出来的？它和原始高维空间里的真实距离是一回事吗？",
			Level2: "t-SNE 主要保留局部邻近关系，为了可视化会扭曲全局距离；不同 perplexity、随机种子甚至坐标轴缩放都会改变图上的簇间距。因此图上的分离只能作为探索性线索，不能直接当作类别间真实距离或分类效果的定量证据。",
			Level3: "局部示例：同一个数据集换 perplexity=5 和 perplexity=50 画出的 t-SNE 图，簇间距离和形状都可能不同；若看图判断“类别分得很开”，结论并不可靠。要验证分类是否分得开，应回到原始特征空间用带标签的评估指标，或看下游任务在独立测试集上的表现。",
		},
		NextStep:         "请说明 t-SNE/UMAP 图的参数设置，并给出一个不依赖图形距离的定量验证方式。",
		TransferItemIDs:  []string{"DIM-1"},
		TeacherCondition: "若学生仍把可视化图当作距离证据，建议教师用不同 perplexity 的两张图对比展示全局距离的不可靠性。",
	},
	{
		Code:           "E22",
		Name:           "把累计方差解释率当作信息未丢失或效果保证",
		KnowledgePoint: "PCA 的方差最大化与主成分含义",
		TaskTypes:      []string{TaskDimReduction},
		Groups: []KeywordGroup{
			{"方差解释率", "解释方差", "累计方差", "方差贡献"},
			{"95%", "0.95", "完全", "没有丢", "说明", "一定", "保证", "足够", "最好"},
		},
		Categories:      []string{CategoryInterpretation, CategoryBoundary, CategoryDesign},
		DiagnosisReason: "方差解释率只描述主成分方向上的总方差占比，不区分方差来自特征尺度、噪声还是与任务相关的信号；且 PCA 对量纲敏感，未标准化时大数值特征会主导主成分，降维效果必须由下游验证集结果确认。",
		Hints: HintSet{
			Level1: "累计方差解释率 95% 衡量的是什么信息？它和“对当前预测任务有用的信息有没有保留下来”是同一个问题吗？",
			Level2: "方差解释率只描述主成分方向上数据的总方差占比，不区分这些方差来自特征尺度、噪声还是与任务有关的信号；而且 PCA 对特征量纲敏感，未标准化时大数值特征会主导主成分。降维后的效果要在下游任务上验证，并说明是否标准化与选择多少维。",
			Level3: "局部示例：年收入（元）与年龄（岁）不标准化直接做 PCA，第一主成分可能几乎等于年收入；即使累计方差解释率 99%，也不代表对任务最有用的信息都在里面。先做标准化，再比较不同维数在验证集上的任务指标，才能判断降维是否合适。",
		},
		NextStep:         "请说明 PCA 前是否标准化、保留了多少维，并用下游验证集结果说明降维是否保留了任务相关信息。",
		TransferItemIDs:  []string{"DIM-1"},
		TeacherCondition: "若学生无法区分“方差大”与“对任务有用”，建议教师用带噪声特征的数据演示方差解释率与下游指标不一致的情况。",
	},
	{
		Code:           "E23",
		Name:           "把注意力权重直接当作因果解释",
		KnowledgePoint: "上下文与注意力权重的作用边界",
		TaskTypes:      []string{TaskSequence},
		Groups: []KeywordGroup{
			{"注意力", "attention"},
			{"权重", "权重最高", "原因是", "真正原因", "因果", "证据", "证明", "因为", "决定"},
		},
		Categories:      []string{CategoryConcept, CategoryBoundary, CategoryInterpretation},
		DiagnosisReason: "注意力权重是模型内部某次前向计算的混合强度，不是因果效应，也不必然等于最终预测的决策依据；要验证某个词是否影响预测，需要用删除、替换等干预实验。",
		Hints: HintSet{
			Level1: "注意力权重是模型内部的一个数值，它高是否就等于这个词是预测的因果原因？你还需要什么证据来支持“是它导致的”？",
			Level2: "注意力权重反映的是这一次前向计算中各位置对表示的混合强度，受层数、头数、其它位置和输入分布影响；它既不是因果效应，也不一定与最终预测的决策依据一致，还可能受到填充位置或高频词的影响。要讨论依据，需要用消融或替换输入等干预实验来验证。",
			Level3: "局部示例：把注意力最高词替换成同义词后，如果预测概率几乎不变，就说明“注意力最高即原因”的说法站不住脚；更可靠的做法是做删除或替换该词的对照实验，观察预测变化，并把注意力只当作探索线索而不是因果证据。",
		},
		NextStep:         "请设计一个替换或删除关键词的干预实验，并说明什么结果才支持该词对预测有因果影响。",
		TransferItemIDs:  []string{"SEQ-1"},
		TeacherCondition: "若学生仍把注意力权重当作解释结论，建议教师用删除关键词前后预测变化的小实验澄清相关与因果。",
	},
	{
		Code:           "E24",
		Name:           "把 padding 位置一起算进损失或指标",
		KnowledgePoint: "序列补齐与 padding mask",
		TaskTypes:      []string{TaskSequence},
		Exclude:        []string{"使用 mask", "加了 mask", "排除 padding", "忽略 padding", "mask 掉"},
		Groups: []KeywordGroup{
			{"padding", "pad", "补齐", "填充", "补零"},
			{"损失", "loss", "准确率", "计算", "一起", "算进去", "没有mask", "未mask", "全部位置"},
		},
		Categories:      []string{CategoryDesign, CategoryConcept, CategoryInterpretation},
		DiagnosisReason: "padding 位置不是真实输入，却会参与平均：按全部位置计算损失或准确率会被填充比例稀释或抬高，不同 batch 的填充数量不同还会导致结果不可比；正确做法是用 mask 排除 padding 并说明评估口径。",
		Hints: HintSet{
			Level1: "短句被补齐到同一长度后，那些补齐位置在真实输入里存在吗？把它们算进损失或准确率，会怎样影响你看到的数值？",
			Level2: "padding 位置不是真实 token，却会参与平均：如果按全部位置算损失或准确率，短句会被大量填充位置稀释或抬高指标，不同 batch 的填充比例不同还会让结果不可比。正确做法是用 mask 把 padding 位置排除在损失、准确率与注意力之外，并同时报告序列级指标与长度分布。",
			Level3: "局部示例：一个 batch 里有 2 条长度 5 的句子和 1 条长度 20 的句子，补齐到 20 后共 60 个位置，其中 35 个是 padding。若把 padding 也算进准确率，分母会被放大；使用 mask 后只在 30 个真实位置上计算，比较才公平。请检查你的代码是否对 padding 做了 mask，并报告序列级结果。",
		},
		NextStep:         "请说明你的补齐长度、mask 使用位置以及损失/指标的计算口径，并给出排除 padding 后的结果。",
		TransferItemIDs:  []string{"SEQ-1"},
		TeacherCondition: "若学生反复忽略 padding 对指标的影响，建议教师用不同长度 batch 现场计算一次带 mask 与不带 mask 的差异。",
	},
}
