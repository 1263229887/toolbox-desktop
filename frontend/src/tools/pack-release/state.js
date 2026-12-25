/**
 * 启动器的跨页面状态：日志和运行态放在模块级，
 * 切到别的页面再回来时输出不丢。事件订阅同样只挂一次。
 */
import { ref } from 'vue'
import { Events } from '@wailsio/runtime'

export const status = ref(null)
export const logLines = ref([])
export const running = ref(null)
export const lastResult = ref(null)
// 日志内容的版本号：往数组里 push 不会触发 watch(ref(数组))，界面靠它得知「有新行了」
export const logVersion = ref(0)

const MAX_LINES = 2000

Events.On('run:line', (e) => {
  logLines.value.push(e.data.text)
  if (logLines.value.length > MAX_LINES) logLines.value.splice(0, logLines.value.length - MAX_LINES)
  logVersion.value++
})

Events.On('run:status', (e) => {
  const p = e.data
  if (p.state === 'running') {
    running.value = { id: p.id, project: p.project, title: p.title, startedAt: Date.now() }
    lastResult.value = null
    return
  }
  if (running.value && running.value.id !== p.id) return
  running.value = null
  lastResult.value = p
})

export function clearLog() {
  logLines.value = []
  logVersion.value++
}
