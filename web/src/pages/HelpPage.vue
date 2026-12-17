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
      <p class="page-lead">怎么上传实验报告、走完一轮学习，以及这套系统能看到什么、看不到什么。</p>
    </header>

    <div class="card">
      <h2 class="card__title title-with-icon">
        <span class="title-icon"><UIcon name="i-lucide-lightbulb" /></span>
        快速上手
      </h2>
      <ol class="list list--ordered">
        <li>进入<RouterLink to="/app">上传材料</RouterLink>页面，选择报告文件并上传解析。</li>
        <li>支持 PDF、Word、图片、Markdown、LaTeX（.tex）、TXT、IPYNB、DOCX；上传前请自行去掉姓名、学号等个人信息。</li>
        <li>解析完成后先查看证据卡与报告原文预览，再点击「确认并进入对话」。</li>
        <li>在对话页的首条回复里写下自己对该报告结果的理解，系统会给出诊断与追问。</li>
      </ol>
    </div>

    <div class="card">
      <h2 class="card__title title-with-icon">
        <span class="title-icon"><UIcon name="i-lucide-workflow" /></span>
        走完一轮：诊断、辅导、迁移、反馈
      </h2>
      <ol class="list list--ordered">
        <li><strong>上传材料</strong>：上传报告文件，系统解析成通用证据卡并显示报告原文预览。</li>
        <li><strong>学习诊断</strong>：在对话中写下自己的理解，查看诊断卡、逐条主张与证据边界。</li>
        <li><strong>分层辅导</strong>：在对话中获取三级提示，提交修正后的解释并查看反馈。</li>
        <li><strong>迁移测试</strong>：进入迁移测试后先独立作答，再查看逐维评分与参考答案。</li>
        <li><strong>学习反馈</strong>：点击「完成本次学习」，查看学习摘要，可导出 Markdown / TXT。</li>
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
