<script setup>
import { computed, onMounted, ref, useTemplateRef } from 'vue'
import { useRouter } from 'vue-router'
import { useTools } from '@/tools/registry'

const router = useRouter()
const { tools } = useTools()
const keyword = ref('')
const searchEl = useTemplateRef('search')

const rows = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  const match = (t) => !kw || t.name.toLowerCase().includes(kw) || t.summary.toLowerCase().includes(kw)
  const list = tools.filter(match)
  const grouped = new Map()
  for (const tool of tools) {
    const arr = grouped.get(tool.category) || []
    arr.push(tool)
    grouped.set(tool.category, arr)
  }
  const multiGroup = [...grouped.values()].some((g) => g.length > 1)
  if (!multiGroup) return list.map((tool) => ({ tool, group: '', showGroup: false }))
  const out = []
  for (const [category, items] of grouped) {
    const vis = items.filter(match)
    vis.forEach((tool, i) => out.push({ tool, group: category, showGroup: i === 0 }))
  }
  return out
})

function shortcutOf(tool) {
  const idx = tools.filter((t) => t.status === 'ready').findIndex((t) => t.id === tool.id)
  return idx >= 0 ? `⌘${idx + 1}` : ''
}

function open(tool) {
  if (tool.status !== 'ready') return
  router.push({ name: 'tool', params: { id: tool.id } })
}

// 首页挂载即聚焦搜索：个人工具打开就该能打字，不必先点一下（⌘K 由 App 层命令面板接管）
onMounted(() => searchEl.value?.focus())
</script>

<template>
  <div class="home-page">
    <div class="home-head">
      <h1>全部工具</h1>
      <div class="home-search">
        <span class="i-lucide-search home-search-icon size-4 flex-none" />
        <input ref="search" v-model="keyword" placeholder="搜索工具" data-selectable autocomplete="off" />
        <kbd v-show="!keyword" title="打开命令面板（跳转工具 / 设置 / 检查更新）">⌘K</kbd>
      </div>
    </div>

    <ul class="home-list">
      <template v-for="row in rows" :key="row.tool.id">
        <li v-if="row.showGroup" class="home-group-label">{{ row.group }}</li>
        <li :class="['tool-enter', row.tool.id]">
          <button
            class="home-row group"
            :class="row.tool.status === 'ready' ? '' : 'is-disabled'"
            :disabled="row.tool.status !== 'ready'"
            @click="open(row.tool)"
          >
            <span class="home-row-icon"><span :class="[row.tool.icon, 'size-5']" /></span>
            <span class="min-w-0 flex-1">
              <span class="home-row-name">{{ row.tool.name }}</span>
              <span class="home-row-summary">{{ row.tool.summary }}</span>
            </span>
            <span v-if="row.tool.status !== 'ready'" class="caption flex-none">即将推出</span>
            <span v-else-if="shortcutOf(row.tool)" class="home-row-key tabular">{{ shortcutOf(row.tool) }}</span>
            <span class="home-row-arrow i-lucide-arrow-up-right size-4 flex-none" />
          </button>
        </li>
      </template>
    </ul>

    <p v-if="!rows.length" class="home-empty muted">没有匹配的工具，换个关键词试试</p>
  </div>
</template>

<style scoped>
.home-page { width: 100%; max-width: 900px; margin: 0 auto; padding: 28px clamp(20px, 3.5vw, 40px) 40px; }
.home-head { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 16px; }
.home-head h1 { font-size: 26px; font-weight: 700; letter-spacing: -0.03em; line-height: 1.15; color: var(--tb-ink-1); }
.home-search {
  display: flex; width: min(310px, 100%); align-items: center; gap: 8px;
  height: 38px; padding: 0 8px 0 12px;
  border: 1px solid var(--tb-line); border-radius: var(--tb-radius-md);
  background: var(--tb-surface-raised);
  transition: border-color var(--m-standard), box-shadow var(--m-standard);
}
.home-search:focus-within { border-color: var(--tb-accent); box-shadow: var(--tb-focus); }
.home-search-icon { color: var(--tb-ink-4); transition: color var(--m-micro); }
.home-search:focus-within .home-search-icon { color: var(--tb-accent); }
.home-search input { min-width: 0; flex: 1; color: var(--tb-ink-1); font-size: 13px; }
.home-search input:focus-visible { outline: none; }
.home-search input::placeholder { color: var(--tb-ink-4); }
.home-search kbd { flex: none; border-radius: 5px; padding: 3px 7px; color: var(--tb-ink-3); background: var(--tb-surface-sunken); font-size: 11px; font-weight: 600; font-variant-numeric: tabular-nums; white-space: nowrap; }

.home-list { display: grid; gap: 12px; margin-top: 24px; }
.home-group-label { padding: 6px 12px 0; font-size: 12px; font-weight: 600; color: var(--tb-ink-3); }
.home-row {
  position: relative;
  display: flex; width: 100%; align-items: center; gap: 16px;
  padding: 20px;
  border: 1px solid var(--tb-line);
  background: var(--tb-surface-raised);
  border-radius: var(--tb-radius-md);
  text-align: left;
  transition: background-color var(--m-micro);
}
.home-row:hover:not(:disabled) { border-color: var(--tb-accent); }
.home-row.is-disabled { opacity: 0.55; cursor: default; }
.home-row-icon {
  display: grid; width: 44px; height: 44px; flex: none; place-items: center;
  border: 1px solid var(--tb-line); border-radius: var(--tb-radius-sm);
  color: var(--tb-ink-3); background: var(--tb-surface-sunken);
  transition: color var(--m-micro), background-color var(--m-micro), border-color var(--m-micro);
}
.home-row:hover:not(:disabled) .home-row-icon { color: var(--tb-accent); background: var(--tb-accent-soft); border-color: transparent; }
.douyin-parse .home-row-icon { color: #139b91; background: #139b9114; }
.pack-release .home-row-icon { color: #5388ec; background: #5388ec14; }
.imagegen .home-row-icon { color: #a374e5; background: #a374e514; }
.transfer .home-row-icon { color: #16849e; background: #16849e14; }
.workspace .home-row-icon { color: #c47925; background: #c4792514; }
.home-row-name { display: block; font-size: 14px; font-weight: 600; letter-spacing: -0.01em; color: var(--tb-ink-1); }
.home-row-summary { display: block; margin-top: 4px; font-size: 12px; line-height: 1.55; color: var(--tb-ink-2); display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.home-row-key { flex: none; font-size: 11px; color: var(--tb-ink-4); }
.home-row-arrow { color: var(--tb-ink-4); transition: transform var(--m-micro) var(--m-enter), color var(--m-micro); }
.home-row:hover:not(:disabled) .home-row-arrow { color: var(--tb-accent); transform: translate(2px, -2px); }
.home-empty { padding: 40px 0; text-align: center; }
.tool-enter { animation: tool-in var(--m-standard) var(--m-enter) backwards; }
@keyframes tool-in { from { opacity: 0; transform: translateY(var(--m-shift)); } }

@media (max-width: 560px) {
  .home-page { padding-top: 20px; }
  .home-search { width: 100%; }
  .home-row { gap: 12px; padding: 16px 12px; }
  .home-group-label { padding-left: 8px; padding-right: 8px; }
}
@media (prefers-reduced-motion: reduce) {
  .tool-enter { animation: none; }
  .home-row-arrow { transition: none; }
  .home-row:hover:not(:disabled) .home-row-arrow { transform: none; }
}
</style>
