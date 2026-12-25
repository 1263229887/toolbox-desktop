import { createApp } from 'vue'
import App from './App.vue'
import BreakView from './views/BreakView.vue'
import router from './router'
import './styles/tokens.css'
import '@/services/theme'
import './styles/reset.css'
import 'virtual:uno.css'
import './styles/base.css'

const ua = navigator.userAgent
document.documentElement.dataset.platform = /Mac|iPhone|iPad/.test(ua) ? 'darwin' : /Windows/.test(ua) ? 'win32' : 'linux'

// 休息窗口复用同一份产物：按 hash 只挂倒计时页，不装路由也不跑主外壳的启动逻辑（更新检查等）
const isBreakWindow = window.location.hash.startsWith('#/break')
const instance = createApp(isBreakWindow ? BreakView : App)
if (!isBreakWindow) instance.use(router)
instance.mount('#app')

// 渲染层的报错在终端里看不见，等于没测：未捕获的异常统一转给 Go 日志
const reportError = (message) => import('./services/ctx.js').then((m) => m.default.invoke('log:error', { message })).catch(() => {})
window.addEventListener('error', (e) => reportError(`${e.message} (${(e.filename || '').split('/').pop()}:${e.lineno})`))
window.addEventListener('unhandledrejection', (e) => reportError(`unhandled rejection: ${e.reason?.message || e.reason}`))
