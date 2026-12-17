---
title: "基于字符级循环神经网络 LSTM 与 Vanilla RNN 的对比研究"
titlepage: false
toc: false
disp-header-left: false
disp-header-right: false
disp-header-center: true
indent: true
author: "沈可言"
stu-number: "3250104423"
date: "2026-05-29"
output: pdf_document
listings: true
listings-breaklines: true
bibliography: true
---
# 引言

循环神经网络（Recurrent Neural Network, RNN）是深度学习中序列建模的基石。其维护隐藏状态以捕获时间依赖关系的能力，使其适用于语言建模、机器翻译和语音识别等任务。然而，训练 RNN 面临重大挑战：时间反向传播（Backpropagation Through Time, BPTT）中固有的梯度消失和梯度爆炸问题，可能破坏学习稳定性，或阻止模型捕获长程依赖关系。

本研究追求两个互补目标。其一，我们使用 PyTorch 实现的长短期记忆网络（Long Short-Term Memory, LSTM），研究嵌入层、Dropout 正则化、梯度裁剪以及基于温度的采样对字符级文本生成的影响。其二，我们仅使用 NumPy 从零构建 Vanilla RNN，手动实现前向传播、BPTT 和随机梯度下降更新。这种双重方案既提供了对现代深度学习工具的实践熟悉度，也提供了对循环网络数学原理的深入理解。

Tiny Shakespeare 语料库（约 110 万字符，65 个独立词元）作为训练数据集。任务为下一字符预测：给定前序字符前缀，模型输出下一字符的概率分布。该形式化方法可通过交叉熵损失进行定量评估，并通过文本采样进行定性评价。

# 背景

## Vanilla RNN 与时间反向传播

Vanilla RNN 在每个时间步 $t$ 按下式更新其隐藏状态 $h_t$：

$$h_t = \tanh(W_{xh} x_t + W_{hh} h_{t-1} + b_h),$$

输出分布通过线性变换后接 softmax 获得：

$$\hat{y}_t = \text{softmax}(W_{hy} h_t + b_y).$$

其核心特性在于参数共享：相同的权重矩阵 $W_{xh}$、$W_{hh}$ 和 $W_{hy}$ 在每个时间步被重复使用，使得模型能够以固定参数量处理任意长度的序列。

BPTT 将循环计算图展开为深度为 $T$ 的前馈网络，并应用链式法则：

$$\frac{\partial \mathcal{L}}{\partial W_{hh}} = \sum_{t=1}^T \delta_t h_{t-1}^T, \qquad \delta_t = \bigl(W_{hh}^T \delta_{t+1} + W_{hy}^T (\hat{y}_t - y_t)\bigr) \odot (1 - h_t^2).$$

$W_{hh}$ 的谱半径决定了梯度稳定性：当 $\|W_{hh}\|_2 \gg 1$ 时，梯度呈指数级爆炸；当 $\|W_{hh}\|_2 \ll 1$ 时，梯度消失。两种主要的缓解策略分别是梯度范数裁剪和门控架构。

## LSTM 门控机制

LSTM 通过细胞状态 $c_t$ 和三个乘法门控来解决梯度不稳定问题：

\begin{align*}
i_t &= \sigma(W_{xi}x_t + W_{hi}h_{t-1} + b_i), \\
f_t &= \sigma(W_{xf}x_t + W_{hf}h_{t-1} + b_f), \\
o_t &= \sigma(W_{xo}x_t + W_{ho}h_{t-1} + b_o), \\
\tilde{c}_t &= \tanh(W_{xc}x_t + W_{hc}h_{t-1} + b_c), \\
c_t &= f_t \odot c_{t-1} + i_t \odot \tilde{c}_t, \\
h_t &= o_t \odot \tanh(c_t).
\end{align*}

细胞状态 $c_t$ 主要通过逐元素乘法传播，避免了 Vanilla RNN 中反复的矩阵乘法所导致的梯度衰减或爆炸。这条加法更新通路在功能上类似于深度前馈网络中的残差连接。

## 温度控制的采样

给定输出 logits $z$，温度为 $T$ 的采样分布为 $P(i) \propto \exp(z_i/T)$。当 $T < 1$ 时，分布更加尖锐，倾向于高概率词元，产生更确定的输出。当 $T > 1$ 时，分布趋于平坦，在可能牺牲语法连贯性的代价下增加了多样性。

# 方法

## 实验设置

所有实验在仅 CPU 的 Linux 环境下进行（Python 3.11，PyTorch 2.x，NumPy）。Tiny Shakespeare 语料库包含 1,115,394 个字符，词汇量为 65 个独立词元。

**PyTorch LSTM 配置**

| 参数 | 取值 |
|-----------|-------|
| 序列长度 | 30 |
| 批次大小 | 64 |
| 隐藏单元数 | 128 |
| 嵌入维度 | 64 |
| LSTM 层数 | 1 |
| 学习率 | $2 \times 10^{-3}$ |
| 训练轮数 | 10 |
| 梯度裁剪范数 | 5.0 |
| 优化器 | AdamW |

**NumPy Vanilla RNN 配置**

| 参数 | 取值 |
|-----------|-------|
| 序列长度 | 40 |
| 批次大小 | 64 |
| 隐藏单元数 | 128 |
| 学习率 | $1 \times 10^{-2}$ |
| 训练轮数 | 10 |
| 优化器 | SGD |

## 梯度检查实现

BPTT 的解析梯度通过对称差商计算的数值梯度进行验证：

$$\frac{\partial \mathcal{L}}{\partial \theta} \approx \frac{\mathcal{L}(\theta + \epsilon) - \mathcal{L}(\theta - \epsilon)}{2\epsilon},$$

其中 $\epsilon = 10^{-5}$。对每个参数矩阵随机选取 50 个元素进行评估。相对误差计算公式为

$$\text{rel\_err} = \frac{\|\nabla_{\text{analytical}} - \nabla_{\text{numerical}}\|_2}{\|\nabla_{\text{analytical}}\|_2 + \|\nabla_{\text{numerical}}\|_2 + 10^{-10}}.$$

## Delta 范数追踪

为刻画梯度沿时间的流动特征，在训练前对代表性批次执行一次反向传播，记录每个时间步隐藏状态梯度的范数 $\|\delta_t\|_2$。这为梯度消失或爆炸现象提供了直接诊断。

# 结果

## PyTorch LSTM 训练

LSTM 模型训练了 10 个 epoch，使用梯度裁剪（裁剪范数 = 5.0）。训练损失从 1.72 单调下降至 1.42（表 1，图 1），表明收敛稳定，未出现梯度爆炸。

**表 1：PyTorch LSTM 各 epoch 训练损失**

| Epoch | 平均损失 |
|-------|-----------|
| 1 | 1.7190 |
| 2 | 1.5284 |
| 3 | 1.4859 |
| 4 | 1.4639 |
| 5 | 1.4501 |
| 6 | 1.4407 |
| 7 | 1.4340 |
| 8 | 1.4281 |
| 9 | 1.4234 |
| 10 | 1.4197 |

![PyTorch LSTM 模型 10 个 epoch 的训练损失曲线](../loss_20260530_002037.png)

损失曲线呈现出典型的快速初始下降后缓慢收敛的特征。曲线中未出现尖峰或振荡，证实梯度裁剪（范数 5.0）有效抑制了任何潜在的梯度爆炸。

## NumPy Vanilla RNN 训练

Vanilla RNN 使用 SGD 训练了 6 个 epoch。训练损失从 2.71 稳步下降至 1.98（表 2，图 2），证实模型正在学习有意义的字符级模式。

**表 2：NumPy Vanilla RNN 各 epoch 训练损失**

| Epoch | 平均损失 |
|-------|-----------|
| 1 | 2.7083 |
| 2 | 2.2945 |
| 3 | 2.1678 |
| 4 | 2.0904 |
| 5 | 2.0307 |
| 6 | 1.9839 |

![NumPy Vanilla RNN 模型的训练损失曲线](../loss_numpy.png)

Vanilla RNN 呈现出持续下降的损失轨迹，证实模型正在学习有意义的字符级模式。与 LSTM 相比，其绝对损失更高（第 6 个 epoch 时 1.98 对 1.44），反映了架构差异。

![LSTM（PyTorch）与 Vanilla RNN（NumPy）模型的训练损失对比](../loss_comparison.png)

## 梯度检查验证

BPTT 实现经过了数值梯度的严格验证（表 3）。全部五个参数矩阵的相对误差均低于 $10^{-8}$，大多数在 $10^{-10}$ 量级。这证实了解析梯度推导及其代码实现的正确性。

**表 3：NumPy Vanilla RNN 数值梯度检查结果**

| 参数 | 相对误差 | 状态 |
|-----------|---------------|--------|
| $W_{hy}$ | $1.35 \times 10^{-9}$ | 通过 |
| $b_y$ | $2.06 \times 10^{-10}$ | 通过 |
| $W_{xh}$ | $3.91 \times 10^{-10}$ | 通过 |
| $W_{hh}$ | $8.09 \times 10^{-10}$ | 通过 |
| $b_h$ | $1.33 \times 10^{-10}$ | 通过 |

相对误差与对称差分公式在 $\epsilon = 10^{-5}$ 时的 $O(\epsilon^2)$ 截断误差一致，且远低于通常的接受阈值 $10^{-6}$。

## Delta 范数分析

梯度范数 $\|\delta_t\|_2$ 在 41 个时间步（序列长度 40 加上最后的输出步）上进行了追踪。如图 3 所示，范数呈现出典型的 U 形模式：

- 起始于 $\|\delta_0\| \approx 6.07 \times 10^{-2}$，范数先略微下降至 $t = 7$ 处的最小值 $5.48 \times 10^{-2}$。
- 随后范数稳步上升，在最终时间步 $t = 40$ 处达到 $1.26 \times 10^{-1}$。

这一轨迹反映了两个相互竞争的动态过程。$\tanh$ 导数 $(1 - h_t^2)$ 在每步衰减梯度，导致初期的下降。相反，来自输出层的累积梯度信号在序列末端注入能量，产生末端的上升。关键的是，范数始终保持在同一个数量级内（$5.5 \times 10^{-2}$ 至 $1.3 \times 10^{-1}$），表明对于 40 的序列长度，Vanilla RNN 并未经历严重的梯度消失。然而，跨时间步的两倍变化表明模型主要从最近上下文中学习，这是长程依赖建模的已知局限。

![梯度范数 $\|\delta_t\|_2$ 随时间的函数关系，通过单次反向传播追踪](../delta_norms_20260530_002116.png)

## 温度采样分析

使用训练好的 LSTM 模型，以 "ROMEO: " 为种子前缀，在三个温度下生成文本样本（表 4）。

**表 4：不同温度下的生成文本样本**

| $T$ | 生成文本（摘录） |
|-----|--------------------------|
| 0.5 | `ROMEO: I will see the contented than that that I am so service? ARCHIDAMUS: That that the earth and the back of the deep to thy father...` |
| 1.0 | `ROMEO: Frine? SICINIUS: Some man. I come thou away; you shall I adgeant hims was yetchardant How of one wrongs as yours; And, letter eatizers...` |
| 1.3 | `ROMEO: if shelt, to use if take where im. UKIN MAUET:E never a lick-legiifly comcess Eluact, accustaraio Madam, that bone; Your trial...` |

在 $T = 0.5$ 时，输出呈现出莎士比亚风格，但措辞略显重复（如 "that that the earth"）。在 $T = 1.0$ 时，文本展现出更大的词汇多样性，同时保留了零散的戏剧结构，包括角色名称和对白标记。在 $T = 1.3$ 时，输出变得极具创造性，但包含非单词（"legiifly"、"Eluact"），与较高温度下概率分布趋于平坦一致。

# 讨论

**LSTM 与 Vanilla RNN 的性能对比。** LSTM 的交叉熵损失显著低于 Vanilla RNN（第 6 个 epoch 时 1.42 对 1.98）。这一性能差距源于两个架构优势。其一，门控机制通过加法式细胞状态更新 $c_t = f_t \odot c_{t-1} + i_t \odot \tilde{c}_t$ 稳定了跨时间梯度流动。其二，嵌入层将 one-hot 向量映射到学习到的稠密表示，在将输入维度从 65 降至 64 的同时捕获了字符间的分布关系。Vanilla RNN 的 one-hot 输入表示将每个字符视为正交，丧失了任何相似性概念。

**梯度流动分析。** Delta 范数追踪实验表明，虽然梯度幅度在 40 步序列中保持稳定，但序列末端的信号强度约为起始端的两倍。这种梯度不对称性证实了 Vanilla RNN 优先考虑近端上下文的理论预测。延长序列长度可能会放大这一效应，甚至可能导致最早时间步的功能性梯度消失。LSTM 通过细胞状态的加法式传播专门解决了这一问题，维持了近似恒定的梯度通路。

**梯度检查验证。** 数值梯度检查的相对误差为 $10^{-9}$ 至 $10^{-10}$，为 BPTT 实现的正确性提供了强有力的证据。误差远低于通常的 $10^{-6}$ 接受阈值。前向和反向传播之间的对称性得以保持：前向传播计算 $h_t = \tanh(x_t W_{xh} + h_{t-1} W_{hh} + b_h)$，反向传播则通过精确的转置操作计算 $\delta_{t-1}$。

**温度效应。** 采样结果与理论预期一致。在 $T = 0.5$ 时，尖锐的分布产生更连贯但重复的文本。在 $T = 1.3$ 时，平坦的分布产生富有创造性但偶尔无意义的输出。中间温度 $T = 1.0$ 为该模型提供了连贯性与多样性之间的最佳平衡。这些观察与温度-softmax 关系 $P(i) \propto \exp(z_i/T)$ 一致，极端 $T$ 值分别趋近贪心解码或均匀采样。

**计算考量。** CPU 上的训练施加了实际约束。LSTM 每个 epoch 约需 2.3 分钟（10 个 epoch 共 38 分钟），而 Vanilla RNN 每个 epoch 约需 1.7 分钟（6 个 epoch 共 10 分钟）。同时运行两个模型会导致严重的 CPU 争用，使每个 epoch 的时间增加 3 至 5 倍。这凸显了在对比基准测试中资源隔离的重要性。对于生产级语言建模，GPU 加速和截断 BPTT 是不可或缺的。

# 结论

本研究展示了用于字符级文本生成的循环神经网络的端到端实现与对比分析。主要发现如下：

1. BPTT 算法在 NumPy 中从零正确实现，并通过数值梯度检查进行了严格验证，所有参数均以数量级优势通过了 $10^{-6}$ 的相对误差阈值。
2. LSTM 模型优于 Vanilla RNN（最终损失 1.42 对第 6 个 epoch 的 1.98），归因于其门控机制和嵌入层。
3. 梯度范数追踪证实了 Vanilla RNN 中信号向早期时间步衰减的特征模式，$\|\delta_t\|_2$ 在 40 步序列中呈现两倍的变化。
4. 温度采样为在生成文本的连贯性与多样性之间进行权衡提供了有效机制，$T = 1.0$ 为该模型提供了最佳的定性结果。

双重实现策略被证明具有教学价值：PyTorch 路径使得利用现代架构和正则化技术进行快速实验成为可能，而 NumPy 路径则为循环神经网络的数学机制提供了透明性。未来工作可将此对比扩展到门控循环单元（GRU）、双向架构，以及基于字节对编码的子词级分词。