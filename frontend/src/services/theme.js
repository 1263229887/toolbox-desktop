/**
 * 外壳主题（浅 / 深）。颜色全在 tokens.css 的语义变量里切换，
 * 这里只负责三态偏好（自动跟随系统 / 浅 / 深）与持久化。
 *
 * 自动 = 不写 data-theme（用标记色但不套用）时的默认浅色由
 * tokens.css :root 提供；选了浅或深才显式打标记。
 * 选择存在 localStorage，首帧脚本（index.html）会在挂载前先定。
 */
import { ref, watch } from 'vue'

const KEY = 'toolbox-theme'
const stored = (() => {
  try {
    return localStorage.getItem(KEY)
  } catch {
    return null
  }
})()

export const themeMode = ref(stored === 'light' || stored === 'dark' || stored === 'auto' ? stored : 'auto')

export function effectiveTheme() {
  if (themeMode.value === 'light') return 'light'
  if (themeMode.value === 'dark') return 'dark'
  return matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

function apply(mode) {
  const dark = mode === 'dark' || (mode === 'auto' && matchMedia('(prefers-color-scheme: dark)').matches)
  if (dark) document.documentElement.dataset.theme = 'dark'
  else delete document.documentElement.dataset.theme
}

apply(themeMode.value)

watch(themeMode, (mode) => {
  try {
    localStorage.setItem(KEY, mode)
  } catch {}
  apply(mode)
})

if (typeof matchMedia !== 'undefined') {
  matchMedia('(prefers-color-scheme: dark)').addEventListener?.('change', () => {
    if (themeMode.value === 'auto') apply('auto')
  })
}

export function cycleTheme() {
  themeMode.value = themeMode.value === 'auto' ? 'light' : themeMode.value === 'light' ? 'dark' : 'auto'
}

export function themeLabel() {
  return themeMode.value === 'auto' ? '跟随系统' : themeMode.value === 'light' ? '浅色' : '深色'
}
