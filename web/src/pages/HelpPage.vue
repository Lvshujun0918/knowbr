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
      <h1 class="page-title">使用说明</h1>
      <p class="page-lead">怎么加载预置案例、走完一轮学习，以及这套系统能看到什么、看不到什么。</p>
    </header>

    <div class="card">
      <h2 class="card__title">快速上手</h2>
      <ol class="list list--ordered">
        <li>进入<RouterLink to="/submit">提交实验材料</RouterLink>页面，点击「加载演示案例」。</li>
        <li>选择一个案例（推荐「类别极不平衡的三分类任务」核心演示），点击「填入此案例」，所有字段会自动填好。</li>
        <li>也可以在首页点击「体验演示案例」，直接带着核心案例进入提交页。</li>
        <li>演示案例的数据是人工构造的教学数据，页面中会以「模拟案例」标签明确标注。</li>
      </ol>
    </div>

    <div class="card">
      <h2 class="card__title">走完一轮：诊断、辅导、迁移、反馈</h2>
      <ol class="list list--ordered">
        <li><strong>提交材料</strong>：填写实验信息，「学生自己的实验解释」为必填；混淆矩阵可按表格填写或粘贴文本，系统会实时校验并计算指标。</li>
        <li><strong>学习诊断</strong>：点击「开始诊断」，查看主要问题、引用的证据、诊断理由与掌握情况。</li>
        <li><strong>分层辅导</strong>：先「给我一级提示」（只给观察方向），需要时再升级到二级提示或局部示例；用自己的话重新解释并提交，系统会反馈是否有所修正。</li>
        <li><strong>迁移测试</strong>：进入后阅读新情境题，先独立作答并提交，再查看各维度评分与理由，之后才能查看参考答案。</li>
        <li><strong>学习反馈</strong>：点击「完成本次学习」，查看结构化反馈，可复制或导出为 Markdown / TXT。</li>
      </ol>
    </div>

    <div class="card">
      <h2 class="card__title">当前运行模式</h2>
      <p v-if="meta" class="help-mode">
        <ModeBadge :mode="meta.mode" />
      </p>
      <p v-if="meta" class="help-mode-notice">{{ meta.mode.notice }}</p>
      <p v-else class="help-mode-notice">正在获取运行模式…</p>
    </div>

    <div class="card">
      <h2 class="card__title">已经实现的</h2>
      <ul class="list">
        <li>提交实验材料（10 个字段），系统先检查材料是否完整。</li>
        <li>混淆矩阵可以表格填写或粘贴文本，实时校验后由程序算出准确率、逐类召回率、精确率、F1，以及宏平均和加权平均 F1。</li>
        <li>诊断按证据下结论：七类问题、典型误区、陈述与证据的矛盾都能识别。</li>
        <li>三级分层提示；学生写下新解释后给出是否修正的反馈；连续两轮没进展就提示教师介入。</li>
        <li>智能体先跑检查工具再决定动作：证据是否齐备、指标怎么算、提示与修正走到哪一步、本机历史里有没有反复出现的误区。计划和工具结果都摆在界面上，证据不够时它会拒给具体示例。</li>
        <li>迁移测试换新情境出题，先作答后评分，作答前拿不到参考答案。</li>
        <li>学习反馈与教师摘要可以复制，也可以导出 Markdown 或 TXT。</li>
        <li>教师视图：记录摘要、共性问题、按任务类型的统计（记录数、平均最高提示等级、迁移得分率、教师介入与已复核数），每条记录可以由教师复核：标「诊断成立／部分成立／诊断不成立」并写备注，机器诊断原样保留。</li>
        <li>学习记录存在服务端 SQLite，支持查看详情、删除单条和清空；教师视图只统计本机记录。</li>
        <li>首页显示的任务类型、规则条数和案例数跟规则库同源（走 <code>/api/meta</code>），改了规则首页就跟着变。</li>
        <li><code>make check</code> 一条命令跑完后端 vet/test/build 和前端单元测试、类型检查、打包，CI 跑同一套。</li>
        <li>十个预置案例覆盖分类指标、模型结构、训练稳定性、环境排障、回归、聚类和数据预处理，不依赖外部服务也能演示。</li>
      </ul>
    </div>

    <div class="card">
      <h2 class="card__title">还没实现的</h2>
      <ul class="list">
        <li>真实班级管理、账号体系与学生身份管理（本期为单机演示系统）。</li>
        <li>执行学生提交的代码（系统只阅读你粘贴的代码文本，不会运行它）。</li>
        <li>PDF、Word、图片等文件上传与解析（本期仅支持文本输入）。</li>
        <li>未配置大模型 API Key 时，没有大模型自然语言生成，全部内容由内置规则模板产生（功能不缺失）。</li>
        <li>跨课程模块的知识库（首期仅聚焦机器学习分类实验）。</li>
      </ul>
    </div>

    <div class="card">
      <h2 class="card__title">已知的限制</h2>
      <ul class="list">
        <li>规则模式下，诊断基于关键词与内置规则，可能误判或漏判；结论应结合教师判断使用。</li>
        <li>迁移测试评分为关键词覆盖的规则化反馈，不代表正式考试成绩或学习成效测量。</li>
        <li>学习记录保存在本机服务端 SQLite 数据库中，清理数据库即丢失；教师统计仅来自这些记录，不能外推为班级整体情况。</li>
        <li>智能体的“长期记忆”是按本机记录归并的：系统不收集姓名与学号，无法确认这些记录是否属于同一名学生，因此记忆只在单机演示场景下作为参考；提示与决策仍由确定性策略引擎计算，不是自由生成的判断。</li>
        <li>演示案例数据为人工构造，仅用于教学演示。</li>
      </ul>
    </div>

    <div class="card">
      <h2 class="card__title">系统怎么说话</h2>
      <ul class="list">
        <li v-for="(line, i) in meta?.honesty ?? []" :key="i">{{ line }}</li>
      </ul>
    </div>
  </div>
</template>
