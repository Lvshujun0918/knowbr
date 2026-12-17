package api

import (
	"strings"
	"testing"
)

func TestLatexToMarkdown(t *testing.T) {
	src := `\documentclass[12pt]{article}
\usepackage{amsmath}
\title{卷积网络图像分类实验报告}
\author{实验组}
\date{2026年12月}
\begin{document}
\maketitle
\section{实验目标}
完成三分类任务并判断模型能否交付。
\section{数据与方法}
总样本数 $N = 1000$，各类样本 $N_A = 900$、$N_B = 90$、$N_C = 10$。
\begin{equation}
\mathcal{L} = -\frac{1}{N}\sum_{i=1}^{N} y_i \log \hat{y}_i
\end{equation}
\begin{itemize}
\item 优化器：Adam，学习率 $10^{-3}$
\item 批量大小：32
\end{itemize}
\section{实验结果}
\begin{table}[htbp]
\centering
\caption{不同卷积核大小的结果}
\begin{tabular}{lccc}
\toprule
模型 & 准确率 & 宏平均 F1 & 耗时 \\
\midrule
CNN-3x3 & 90.0\% & 0.316 & 42s \\
CNN-5x5 & 88.5\% & 0.302 & 51s \\
\bottomrule
\end{tabular}
\end{table}
\section{局限}
样本量较少，结论只在当前调查范围内成立。
\end{document}`
	md := latexToMarkdown(src)
	for _, want := range []string{
		"# 卷积网络图像分类实验报告",
		"## 实验目标",
		"$$",
		`\frac{1}{N}`,
		"$N = 1000$",
		"- 优化器：Adam，学习率 $10^{-3}$",
		"| 模型 | 准确率 | 宏平均 F1 | 耗时 |",
		"| CNN-3x3 | 90.0% | 0.316 | 42s |",
		"## 局限",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("latexToMarkdown 缺少 %q\n%s", want, md)
		}
	}
	if strings.Contains(md, `\section`) || strings.Contains(md, `\begin{tabular}`) {
		t.Errorf("不应保留未转换的 LaTeX 结构\n%s", md)
	}
}
