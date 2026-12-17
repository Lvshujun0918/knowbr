package services

import (
	"fmt"
	"strings"
	"sync"

	"knowbr/server/internal/content"
)

// TaskProfile 聚合一个任务类型的扩展配置：识别信号、可选证据、可用工具/动作、
// 任务专属提示约束与评测样例。新增任务类型时主要添加内容数据并注册 Profile，
// 不需要改智能体决策、工具注册或执行编排。
type TaskProfile struct {
	Code           string
	Label          string
	Signals        []string
	Evidence       []content.EvidenceSpec // 为空时使用 content.TaskType 的必需证据定义
	AllowedTools   []string               // 为空表示允许全部已注册工具
	AllowedActions []string               // 为空表示允许全部策略动作
	PromptNote     string
	EvalDemoIDs    []string
}

// EvidenceSpecs 返回该任务的必需/可选证据定义。
func (p TaskProfile) EvidenceSpecs() []content.EvidenceSpec {
	if len(p.Evidence) > 0 {
		return p.Evidence
	}
	return content.TaskTypeOrDefault(p.Code).Evidence
}

var taskProfileRegistry = struct {
	sync.RWMutex
	order []string
	items map[string]TaskProfile
}{items: map[string]TaskProfile{}}

// RegisterTaskProfile 注册任务类型 Profile；重复注册返回错误，避免扩展覆盖既有限制。
func RegisterTaskProfile(p TaskProfile) error {
	if strings.TrimSpace(p.Code) == "" {
		return fmt.Errorf("任务 Profile 缺少代码")
	}
	if p.Label == "" {
		if tt, ok := content.TaskTypeByCode(p.Code); ok {
			p.Label = tt.Label
		}
	}
	taskProfileRegistry.Lock()
	defer taskProfileRegistry.Unlock()
	if _, exists := taskProfileRegistry.items[p.Code]; exists {
		return fmt.Errorf("任务 Profile %s 已经注册", p.Code)
	}
	taskProfileRegistry.items[p.Code] = p
	taskProfileRegistry.order = append(taskProfileRegistry.order, p.Code)
	return nil
}

// TaskProfileByCode 按任务类型读取 Profile。
func TaskProfileByCode(code string) (TaskProfile, bool) {
	taskProfileRegistry.RLock()
	defer taskProfileRegistry.RUnlock()
	p, ok := taskProfileRegistry.items[code]
	return p, ok
}

// AllTaskProfiles 按注册顺序返回全部任务 Profile。
func AllTaskProfiles() []TaskProfile {
	taskProfileRegistry.RLock()
	defer taskProfileRegistry.RUnlock()
	out := make([]TaskProfile, 0, len(taskProfileRegistry.order))
	for _, code := range taskProfileRegistry.order {
		out = append(out, taskProfileRegistry.items[code])
	}
	return out
}

func taskPromptNote(taskType string) string {
	p, ok := TaskProfileByCode(taskType)
	if !ok {
		return ""
	}
	return p.PromptNote
}

// ToolsAllowedForTask 判断某工具是否允许用于该任务类型；未配置白名单时默认全部允许。
func ToolsAllowedForTask(taskType, toolName string) bool {
	p, ok := TaskProfileByCode(taskType)
	if !ok || len(p.AllowedTools) == 0 {
		return true
	}
	for _, name := range p.AllowedTools {
		if name == toolName {
			return true
		}
	}
	return false
}

// ActionsAllowedForTask 判断某动作是否允许用于该任务类型；未配置白名单时默认全部允许。
func ActionsAllowedForTask(taskType, action string) bool {
	p, ok := TaskProfileByCode(taskType)
	if !ok || len(p.AllowedActions) == 0 {
		return true
	}
	for _, code := range p.AllowedActions {
		if code == action {
			return true
		}
	}
	return false
}

func taskTypeOfInput(in AgentInput) string {
	if in.TaskType != "" {
		return in.TaskType
	}
	return in.Diagnosis.TaskType
}

func filterToolsByTask(taskType string, tools []AgentTool) []AgentTool {
	out := make([]AgentTool, 0, len(tools))
	for _, t := range tools {
		if ToolsAllowedForTask(taskType, t.Spec().Name) {
			out = append(out, t)
		}
	}
	return out
}

func init() {
	profiles := []TaskProfile{
		{
			Code: content.TaskCodeEnv, Label: "环境与代码排障",
			Signals: []string{
				"报错", "traceback", "modulenotfounderror", "importerror", "no module named",
				"cannot import", "运行失败", "跑不起来", "闪退", "依赖冲突", "版本冲突", "环境",
			},
			EvalDemoIDs: []string{"case-env-error"},
		},
		{
			Code: content.TaskTraining, Label: "训练稳定性与优化",
			Signals: []string{
				"loss", "损失", "梯度", "grad_norm", "gradient", "nan", "inf", "梯度裁剪", "clip",
				"裁剪", "学习率", "收敛", "发散", "爆炸", "rnn", "lstm", "gru", "训练不稳定", "优化器",
				"训练", "稳定性",
			},
			EvalDemoIDs: []string{"case-rnn-instability"},
		},
		{
			Code: content.TaskArchitecture, Label: "模型结构与容量",
			Signals: []string{
				"cnn", "卷积", "mlp", "全连接", "隐藏层", "层数", "参数量", "网络结构", "池化",
				"感受野", "权重共享", "局部连接", "过拟合", "容量", "结构差异", "推理耗时", "参数量",
			},
			EvalDemoIDs: []string{"case-mlp-cnn"},
		},
		{
			Code: content.TaskClassification, Label: "分类指标与类别不平衡",
			Signals: []string{
				"准确率", "accuracy", "混淆矩阵", "召回", "精确", "f1", "分类", "类别", "样本",
				"precision", "recall", "不平衡",
			},
			EvalDemoIDs: []string{"case-imbalance", "case-accuracy-only", "case-misread-matrix"},
		},
		{
			Code: content.TaskRegression, Label: "回归任务与误差指标",
			Signals: []string{
				"回归", "预测值", "房价", "成交量", "气温", "用电量", "mae", "mse", "rmse", "r2", "r²",
				"决定系数", "均方误差", "平均绝对误差", "残差", "拟合优度", "目标变量", "连续值",
			},
			EvalDemoIDs: []string{"case-regression"},
		},
		{
			Code: content.TaskClustering, Label: "聚类任务与簇质量评估",
			Signals: []string{
				"聚类", "kmeans", "k-means", "k均值", "轮廓系数", "silhouette", "惯性", "inertia",
				"肘部", "无监督", "dbscan", "层次聚类", "分群", "簇",
			},
			EvalDemoIDs: []string{"case-clustering"},
		},
		{
			Code: content.TaskDataPipeline, Label: "数据预处理与数据泄漏",
			Signals: []string{
				"数据泄漏", "泄漏", "leakage", "预处理", "缺失值", "填充", "插补", "特征工程",
				"特征构造", "数据清洗", "异常值", "pipeline", "先划分", "标准化", "归一化", "量纲", "特征清单",
			},
			EvalDemoIDs: []string{"case-leakage"},
		},
		{
			Code: content.TaskEvaluation, Label: "评估协议与交叉验证",
			Signals: []string{
				"评估协议", "交叉验证", "验证集", "测试集", "留出法", "k折", "k 折", "划分",
				"调参", "测试集准确率", "单次划分", "模型选择", "基线", "随机种子", "n折",
			},
			EvalDemoIDs: []string{"case-eval-leak"},
		},
		{
			Code: content.TaskOptimization, Label: "过拟合与泛化（正则化）",
			Signals: []string{
				"过拟合", "欠拟合", "正则化", "权重衰减", "dropout", "早停", "泛化",
				"模型容量", "训练轮数", "数据增强", "训练集与验证集", "验证损失", "层数",
			},
			EvalDemoIDs: []string{"case-overfit"},
		},
		{
			Code: content.TaskDimReduction, Label: "降维与特征提取",
			Signals: []string{
				"降维", "pca", "主成分", "t-sne", "tsne", "umap", "方差解释率", "解释方差",
				"特征提取", "散点图", "perplexity",
			},
			EvalDemoIDs: []string{"case-pca"},
		},
		{
			Code: content.TaskSequence, Label: "序列与文本建模",
			Signals: []string{
				"序列", "文本分类", "注意力", "attention", "padding", "补齐", "mask",
				"词表", "分词", "transformer", "lstm", "rnn", "token", "词元",
			},
			EvalDemoIDs: []string{"case-sequence-mask"},
		},
		{
			Code: content.TaskGeneric, Label: "未识别到明确任务类型",
			EvalDemoIDs: []string{},
		},
	}
	for _, p := range profiles {
		if err := RegisterTaskProfile(p); err != nil {
			panic(err)
		}
	}
}
