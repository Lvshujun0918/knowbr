import { createApp } from 'vue'
import ui from '@nuxt/ui/vue-plugin'
import '@fontsource-variable/outfit'
import '@fontsource-variable/inter'
import '@fontsource-variable/jetbrains-mono'
import 'katex/dist/katex.min.css'
import App from './App.vue'
import { router } from './router'
import './styles/tailwind.css'
import './styles/tokens.css'
import './styles/base.css'
import './styles/components.css'

createApp(App).use(router).use(ui).mount('#app')
