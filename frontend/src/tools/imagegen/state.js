/**
 * 生图画廊状态：服务端落盘是真源，这里只管当次会话的展示与复用。
 * 服务端列表按修改时间倒序返回；新生成项直接前插，不再全量拉一遍。
 */
import { ref } from 'vue'

export const gallery = ref([])
export const galleryLoaded = ref(false)

export function thumbOf(item) {
  return item.thumb || item.url
}

export function metaLine(item) {
  const parts = []
  if (item.width && item.height) parts.push(`${item.width}×${item.height}`)
  else if (item.size) parts.push(item.size)
  if (item.bytes) parts.push(`${(item.bytes / 1048576).toFixed(1)} MB`)
  if (item.format) parts.push(String(item.format).toUpperCase())
  if (item.model) parts.push(item.model)
  return parts.join(' · ')
}

export function prependItems(items) {
  const byId = new Map(gallery.value.map((g) => [g.id, g]))
  for (const item of items) byId.set(item.id, item)
  // 新项在最前，同 id 不重复
  const fresh = items.filter((it) => it.id)
  const freshIds = new Set(fresh.map((it) => it.id))
  gallery.value = [...fresh, ...gallery.value.filter((g) => !freshIds.has(g.id))]
  void byId
}

export function removeItem(id) {
  gallery.value = gallery.value.filter((g) => g.id !== id)
}

export function findItem(id) {
  return gallery.value.find((g) => g.id === id) || null
}
