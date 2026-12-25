/**
 * 全站唯一的轻反馈出口：右下角 toast。
 *
 * 以前没有 toast，复制、保存这类动作只能靠页面顶部横幅，
 * 改底部字段时根本看不到。现在统一走这里：2.5 秒自动退场，
 * 需要用户处理的结果（失败详情）才留在页面内横幅里。
 */
import { ref } from 'vue'

let seq = 0
const items = ref([])

export function useToasts() {
  return { items }
}

export function toast(message, tone = 'ok', ms = 2600) {
  const id = ++seq
  items.value = [...items.value, { id, message, tone }]
  if (ms > 0) setTimeout(() => dismissToast(id), ms)
}

export function dismissToast(id) {
  items.value = items.value.filter((t) => t.id !== id)
}
