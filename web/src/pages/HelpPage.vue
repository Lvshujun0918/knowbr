<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { RouterLink } from 'vue-router'
import { appState, ensureMeta } from '../state'
import ModeBadge from '../components/ModeBadge.vue'

const meta = computed(() => appState.meta)

onMounted(() => {
  void ensureMeta()
})
</script>

<template>
  <div class="page page--narrow">
    <header class="page-head">
      <h1 class="page-title">
        <span class="page-title__icon"><UIcon name="i-lucide-book-open" /></span>
        使用说明
      </h1>
      <p class="page-lead">怎么加载预置案例、走完一轮学习，以及这套系统能看到什么、看不到什么。</p>
    </header>

    <div class="card">
      <h2 class="card__title title-with-icon">
        <span class="title-icon"><UIcon name="i-lucide-lightbulb" /></span>
        快速上手
      </h2>
      <ol class="list list--ordered">
        <li>进入<RouterLink to="/submit">提交实验材料</RouterLink>页面，点击「加载演示案例」。</li>
        <li>选择一个案例（推荐「类别极不平衡的三分类任务」核心演示），点击「填入此案例」，所有字段会自动填好。</li>
        <li>也可以在首页点击「体验演示案例」，直接带着核心案例进入提交页。</li>
        <li>演示案例的数据是人工构造的教学数据，页面中会以「模拟案例」标签明确标注。</li>
      </ol>
    </div>

    <div class="card">
      <h2 class="card__title title-with-icon">
        <span class="title-icon"><UIcon name="i-lucide-workflow" /></span>
        走完一轮：诊断、辅导、迁移、反馈
      </h2>
      <ol class="list list--ordered">
        <li><strong>提交材料</strong>：填写实验信息，「学生自己的实验解释」为必填；混淆矩阵可按表格填写或粘贴文本，系统会实时校验并计算指标。</li>
        <li><strong>学习诊断</strong>：点击「开始诊断」，查看主要问题、引用的证据、诊断理由与掌握情况。</li>
        <li><strong>分层辅导</strong>：先「给我一级提示」（只给观察方向），需要时再升级到二级提示或局部示例；用自己的话重新解释并提交，系统会反馈是否有所修正。</li>
        <li><strong>迁移测试</strong>：进入后阅读新情境题，先独立作答并提交，再查看各维度评分与理由，之后才能查看参考答案。</li>
        <li><strong>学习反馈</strong>：点击「完成本次学习」，查看结构化反馈，可复制或导出为 Markdown / TXT。</li>
      </ol>
    </div>

    <div class="card">
      <h2 class="card__title title-with-icon">
        <span class="title-icon"><UIcon name="i-lucide-activity" /></span>
        当前运行模式
      </h2>
      <p v-if="meta" class="help-mode">
        <ModeBadge :mode="meta.mode" />
      </p>
      <p v-if="meta" class="help-mode-notice">{{ meta.mode.notice }}</p>
      <p v-else class="help-mode-notice">正在获取运行模式…</p>
    </div>
  </div>
</template>
