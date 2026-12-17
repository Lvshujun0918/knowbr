import { createRouter, createWebHistory } from 'vue-router'

const HomePage = () => import('../pages/HomePage.vue')
const SubmitPage = () => import('../pages/SubmitPage.vue')
const SessionPage = () => import('../pages/SessionPage.vue')
const RecordsPage = () => import('../pages/RecordsPage.vue')
const TeacherPage = () => import('../pages/TeacherPage.vue')
const HelpPage = () => import('../pages/HelpPage.vue')
const UploadPage = () => import('../pages/UploadPage.vue')
const ChatPage = () => import('../pages/ChatPage.vue')

/** 站点名称；页面标题统一为「页面名 · 知行桥」。 */
export const SITE_TITLE = '知行桥'
const SITE_DESCRIPTION = '知行桥 · 人工智能基础课程教学衔接智能体'

declare module 'vue-router' {
  interface RouteMeta {
    /** 该路由的页面标题（用于 document.title）。 */
    title?: string
  }
}

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'home', component: HomePage, meta: { title: '首页' } },
    { path: '/app', name: 'upload', component: UploadPage, meta: { title: '上传报告材料' } },
    { path: '/chat/:id', name: 'chat', component: ChatPage, props: true, meta: { title: '对话学习' } },
    { path: '/submit', name: 'submit', component: SubmitPage, meta: { title: '旧版提交实验材料' } },
    { path: '/session/:id', name: 'session', component: SessionPage, props: true, meta: { title: '学习会话' } },
    { path: '/records', name: 'records', component: RecordsPage, meta: { title: '学习记录' } },
    { path: '/teacher', name: 'teacher', component: TeacherPage, meta: { title: '教师视图' } },
    { path: '/help', name: 'help', component: HelpPage, meta: { title: '使用说明' } },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
  scrollBehavior: () => ({ top: 0 }),
})

// 每个页面设置自己的标题：浏览器标签、历史记录与读屏软件都靠它识别当前页面。
router.afterEach((to) => {
  const page = typeof to.meta.title === 'string' ? to.meta.title : ''
  document.title = page ? `${page} · ${SITE_TITLE}` : SITE_DESCRIPTION
})
