<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import ctx from '@/services/ctx'
import { toast } from '@/services/toast'

const storageKey = 'toolbox-workspace-v1'
const uid = () => Array.from(crypto.getRandomValues(new Uint32Array(3))).join('-')
const groups = ref(JSON.parse(localStorage.getItem(storageKey) || 'null') || [{ id: uid(), name: '常用', items: [] }])
const groupID = ref(groups.value[0]?.id || '')
const group = computed(() => groups.value.find(g => g.id === groupID.value))
const query = ref('')
const visibleGroups = computed(() => {
  const q = query.value.trim().toLowerCase()
  return groups.value.filter(g => !q || g === group.value || g.name.toLowerCase().includes(q)
    || g.items.some(i => (i.name + ' ' + i.target).toLowerCase().includes(q)))
})
const selected = ref([])
const items = computed(() => {
  const q = query.value.trim().toLowerCase()
  return groups.value.flatMap(g => {
    if (group.value && group.value !== g) return []
    return g.items.filter(i => [g.name, i.name, i.target].some(s => s.toLowerCase().includes(q)))
      .map(i => ({ ...i, group: g.id, groupName: g.name }))
  })
})
const batch = computed(() => selected.value.length ? items.value.filter(i => selected.value.includes(i.id)) : items.value)
const busy = ref(false)
const feedback = ref({})
const issues = ref([])
const mac = document.documentElement.dataset.platform === 'darwin'
const apps = ref([])
const icons = computed(() => new Map(apps.value.map(a => [a.path, a.icon])))
const loading = ref(false)
const dialog = ref(null)
const mode = ref('')
const draft = ref({})
const appQuery = ref('')
const chosen = ref([])
const quitting = ref([])
const running = ref(new Set())
const appTargets = computed(() => [...new Set(groups.value.flatMap(g => g.items.filter(i => i.kind === 'app').map(i => i.target)))])
const runningCount = computed(() => items.value.filter(i => i.kind === 'app' && running.value.has(i.target)).length)
const titles = { group: '新建分组', rename: '重命名分组', bookmark: '添加书签', apps: '添加应用', edit: '编辑启动项', remove: '移除启动项', delete: '删除分组', quit: '退出与关闭' }
const available = computed(() => apps.value.filter(a => (a.name + ' ' + a.path).toLowerCase().includes(appQuery.value.trim().toLowerCase())))
const destination = computed(() => groups.value.find(g => g.id === draft.value.group))
const exists = path => destination.value?.items.some(i => i.target === path)
const validation = ref('')

watch([groupID, query], () => { selected.value = []; issues.value = [] })
watch(groups, value => {
  try { localStorage.setItem(storageKey, JSON.stringify(value)) }
  catch { toast('本地存储空间不足，更改未保存', 'danger') }
}, { deep: true })

async function loadApps() {
  loading.value = true
  try {
    const list = await ctx.call('workspace:apps') || []
    apps.value = list.map(a => ({ ...a, name: a.name.replace(/\.app$/i, '') })).sort((a,b) => a.name.localeCompare(b.name, 'zh-CN'))
    if (!mac && list.length) {
      show('apps')
      chosen.value = list.map(a => a.path).filter(p => !exists(p))
    }
  } catch (e) { toast(e.message, 'danger') }
  finally { loading.value = false }
}

let runTimer = null
let runSeq = 0
async function pollRunning() {
  const targets = appTargets.value
  if (!targets.length) { running.value = new Set(); return }
  const seq = ++runSeq
  try {
    const list = await ctx.call('workspace:running', { targets })
    // 只认最后一次轮询的结果：慢请求晚回来时不能把新状态盖掉
    if (seq === runSeq) running.value = new Set(list || [])
  } catch { /* 探测失败保持上次状态，不弹错误打扰 */ }
}
function startPolling() {
  stopPolling()
  pollRunning()
  runTimer = setInterval(pollRunning, 3000)
}
function stopPolling() {
  if (runTimer) { clearInterval(runTimer); runTimer = null }
}

onMounted(() => { if (mac) loadApps(); startPolling() })
onBeforeUnmount(stopPolling)

async function show(type, item) {
  mode.value = type
  validation.value = ''
  draft.value = { name: type === 'rename' ? group.value.name : '', target: '', group: group.value?.id || groups.value[0]?.id, ...item }
  appQuery.value = ''
  chosen.value = []
  await nextTick()
  dialog.value.showModal()
  dialog.value.querySelector('input')?.focus()
}

function submit() {
  const d = draft.value
  const name = d.name.trim()
  const dest = destination.value
  const fail = text => { validation.value = text }
  switch (mode.value) {
    case 'group':
    case 'rename':
      if (!name) return fail('请输入分组名称')
      if (groups.value.some(g => g.name === name && (mode.value === 'group' || g !== group.value))) return fail('已存在同名分组')
      if (mode.value === 'rename') group.value.name = name
      else {
        const id = uid()
        groups.value.push({ id, name, items: [] })
        groupID.value = id
      }
      break
    case 'delete':
      groups.value = groups.value.filter(g => g !== group.value)
      groupID.value = groups.value[0]?.id || ''
      break
    case 'remove':
    case 'edit':
    case 'bookmark': {
      const source = groups.value.find(g => g.items.some(i => i.id === d.id))
      if (mode.value === 'remove') {
        source.items = source.items.filter(i => i.id !== d.id)
        break
      }
      const kind = d.kind || 'bookmark'
      let target = d.target.trim()
      let label = name
      if (kind === 'bookmark') {
        try {
          const url = new URL(target.includes('://') ? target : 'https://' + target)
          if (!target || !['https:', 'http:'].includes(url.protocol) || url.username || url.password) throw Error()
          target = url.href
          label ||= url.hostname
        } catch { return fail('请输入有效的网址，如 https://example.com') }
      }
      if (!label || !target) return fail('请输入名称并选择应用')
      if (dest.items.some(i => i.target === target && i.id !== d.id)) return fail('此分组已包含该启动项')
      const value = { id: d.id || uid(), name: label, kind, target }
      if (source === dest) Object.assign(source.items.find(i => i.id === d.id), value)
      else {
        if (source) source.items = source.items.filter(i => i.id !== d.id)
        dest.items.push(value)
      }
      groupID.value = dest.id
      break
    }
    case 'apps': {
      const additions = apps.value.filter(a => chosen.value.includes(a.path) && !exists(a.path))
      if (!additions.length) return fail('请选择尚未添加的应用')
      dest.items.push(...additions.map(a => ({ id: uid(), kind: 'app', name: a.name, target: a.path })))
      groupID.value = dest.id
      break
    }
    case 'quit':
      dialog.value.close()
      run(quitting.value, true)
      return
  }
  selected.value = []
  query.value = ''
  dialog.value.close()
}

function confirmQuit(list) {
  quitting.value = list
  show('quit')
}

async function run(list, close = false) {
  if (busy.value) return
  busy.value = true
  issues.value = []
  feedback.value = {}
  let completed = 0
  for (const item of list) {
    feedback.value[item.id] = '处理中'
    try {
      const status = await ctx.call('workspace:action', { id: item.id, kind: item.kind, target: item.target, close })
      feedback.value[item.id] = status
      completed++
    } catch (e) {
      feedback.value[item.id] = '操作失败'
      issues.value.push(item.name + ' · ' + e.message)
    }
  }
  busy.value = false
  if (list.length > 1) toast('已处理 ' + completed + ' / ' + list.length + ' 项', issues.value.length ? 'danger' : 'ok')
  // 打开/退出后马上刷新运行状态，不等下一轮 3 秒轮询，界面反馈跟手
  pollRunning()
}
</script>

<template>
  <div class="workspace">
    <header class="flex flex-wrap items-center gap-3 mb-5">
      <h1 class="text-[22px] font-700 tracking-tight mr-auto">个人启动台</h1>
      <label class="search row">
        <i class="i-lucide-search size-4 text-ink-3" />
        <input v-model="query" class="min-w-0 flex-1" placeholder="搜索分组、应用、网址" />
        <button v-if="query" aria-label="清空搜索" @click="query = ''"><i class="i-lucide-x size-4" /></button>
      </label>
      <button class="btn-plain btn-lg" @click="show('group')"><i class="i-lucide-folder-plus size-4" />新建分组</button>
    </header>
    <nav class="rail">
      <button :class="{ active: !group }" @click="groupID = ''"><i class="i-lucide-layout-grid size-4" />全部</button>
      <button v-for="g in visibleGroups" :key="g.id" :class="{ active: group === g }" @click="groupID = g.id">
        <i :class="group === g ? 'i-lucide-folder-open' : 'i-lucide-folder'" class="size-4" />
        <span class="truncate max-w-40">{{ g.name }}</span>
        <span v-if="g.items.some(i => i.kind === 'app' && running.has(i.target))" class="rail-live" :title="'有应用正在运行'"></span>
        <small class="tabular">{{ g.items.length }}</small>
      </button>
    </nav>
    <section class="card overflow-hidden">
      <div class="toolbar">
        <h2 class="truncate max-w-44 text-[16px] font-650">{{ group?.name || '全部启动项' }}</h2>
        <template v-if="group">
          <button class="icon" title="重命名分组" @click="show('rename')"><i class="i-lucide-pencil" /></button>
          <button class="icon danger" title="删除分组" :disabled="busy" @click="show('delete')"><i class="i-lucide-trash-2" /></button>
        </template>
        <span v-if="runningCount" class="live-chip" :title="'当前有 ' + runningCount + ' 个应用正在运行'">
          <span class="live-dot"></span>运行中 {{ runningCount }}
        </span>
        <div v-if="groups.length" class="row ml-auto">
          <button class="btn-plain" :disabled="busy" @click="show('bookmark')"><i class="i-lucide-bookmark-plus size-4" />添加书签</button>
          <button class="btn-plain" :class="{ 'add-primary': !items.length }" :disabled="busy" @click="mac ? show('apps') : loadApps()"><i class="i-lucide-plus size-4" />添加应用</button>
        </div>
      </div>
      <div v-if="issues.length" class="alert-danger mx-4 mb-3 flex-col items-start break-all"><p v-for="msg in issues" :key="msg">{{ msg }}</p></div>
      <template v-if="items.length">
        <div class="batch row">
          <label class="row mr-auto">
            <input type="checkbox" :checked="selected.length === items.length" :indeterminate="selected.length > 0 && selected.length < items.length"
              @change="selected = $event.target.checked ? items.map(i => i.id) : []" />
            {{ selected.length ? '已选 ' + selected.length + ' 项' : '共 ' + items.length + ' 项' }}
          </label>
          <button class="btn-ghost danger" :disabled="busy" @click="confirmQuit(batch)"><i class="i-lucide-power size-4" />退出{{ selected.length ? '所选' : query ? '匹配项' : '全部' }}</button>
          <button class="btn-primary" :disabled="busy" @click="run(batch)"><i class="i-lucide-play size-4" />打开{{ selected.length ? '所选' : query ? '匹配项' : '全部' }}</button>
        </div>
        <ul>
          <li v-for="item in items" :key="item.id" class="entry"
            :class="item.kind === 'app' ? (running.has(item.target) ? 'is-running' : 'is-idle') : ''">
            <input v-model="selected" type="checkbox" :value="item.id" :aria-label="'选择' + item.name" />
            <button class="row min-w-0 flex-1 text-left gap-3" :title="item.target" :disabled="busy" @click="run([item])">
              <span class="icon-wrap">
                <img v-if="icons.get(item.target)" :src="'data:image/png;base64,' + icons.get(item.target)" class="size-9 flex-none app-icon" alt="" />
                <span v-else class="mark"><i :class="item.kind === 'app' ? 'i-lucide-app-window' : 'i-lucide-bookmark'" class="size-5" /></span>
                <span v-if="item.kind === 'app' && running.has(item.target)" class="live-dot icon-live" :title="'运行中'"></span>
              </span>
              <span class="min-w-0">
                <span class="name-row">
                  <b class="block truncate font-600">{{ item.name }}</b>
                  <span v-if="item.kind === 'app'" class="state" :class="running.has(item.target) ? 'on' : 'off'">{{ running.has(item.target) ? '运行中' : '未运行' }}</span>
                </span>
                <span class="block truncate muted mt-1">{{ !group ? item.groupName + ' · ' : '' }}{{ item.kind === 'app' ? '应用' : item.target }}</span>
              </span>
            </button>
            <small class="text-ink-3">{{ feedback[item.id] }}</small>
            <div class="row gap-1">
              <button class="icon" title="打开" :disabled="busy" @click="run([item])"><i class="i-lucide-arrow-up-right" /></button>
              <button class="icon" :title="item.kind === 'app' ? '退出应用' : '关闭关联标签页'" :disabled="busy" @click="confirmQuit([item])"><i class="i-lucide-power" /></button>
              <button class="icon" title="编辑" :disabled="busy" @click="show('edit', item)"><i class="i-lucide-pencil" /></button>
              <button class="icon danger" title="移除" :disabled="busy" @click="show('remove', item)"><i class="i-lucide-trash-2" /></button>
            </div>
          </li>
        </ul>
      </template>
      <div v-else class="empty">
        <div class="art"><i class="i-lucide-bookmark" /><i class="i-lucide-panels-top-left" /><i class="i-lucide-app-window" /></div>
        <h3 class="font-600 text-[16px]">{{ query ? '没有匹配的启动项' : groups.length ? '把一起用的应用和网页放在一组' : '创建第一个分组' }}</h3>
        <p class="muted mt-2">{{ query ? '切换到「全部」或试试其他关键词' : groups.length ? '例如把编辑器、浏览器书签和项目文档放进「开发」，一键打开。' : '点击右上方「新建分组」开始。' }}</p>
      </div>
    </section>
    <p class="muted mt-4 leading-relaxed">{{ mac ? '书签使用 Chrome 打开，关闭书签只影响本次启动台会话创建的标签页。' : '书签使用默认浏览器打开，关联标签页关闭仅支持 macOS 版 Chrome。' }} 应用运行状态每 3 秒自动刷新。</p>

    <dialog ref="dialog" class="editor" :class="{ wide: mode === 'apps' }">
      <form @submit.prevent="submit">
        <div class="row mb-4">
          <h2 class="text-[16px] font-650 mr-auto">{{ titles[mode] }}</h2>
          <button type="button" class="icon" title="取消" @click="dialog.close()"><i class="i-lucide-x" /></button>
        </div>
        <div class="stack">
          <template v-if="['group','rename','edit','bookmark'].includes(mode)">
            <label class="stack gap-1.5">名称
              <input v-model="draft.name" class="field" maxlength="80" :placeholder="mode === 'bookmark' ? '留空使用网站域名' : '输入名称'" />
            </label>
            <label v-if="mode === 'bookmark' || draft.kind === 'bookmark'" class="stack gap-1.5">网址
              <input v-model="draft.target" class="field" placeholder="https://example.com" autocapitalize="off" />
            </label>
            <label v-if="draft.kind === 'app' && mac" class="stack gap-1.5">应用
              <select v-model="draft.target" class="field">
                <option v-if="!icons.has(draft.target)" :value="draft.target">{{ draft.target }}</option>
                <option v-for="a in apps" :key="a.path" :value="a.path">{{ a.name }}</option>
              </select>
            </label>
          </template>
          <label v-if="['edit','bookmark','apps'].includes(mode)" class="stack gap-1.5">所在分组
            <select v-model="draft.group" class="field" @change="chosen = []"><option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option></select>
          </label>
          <template v-if="mode === 'apps'">
            <input v-model="appQuery" class="field" placeholder="搜索已安装的应用" />
            <div class="picker">
              <label v-for="a in available" :key="a.path" :class="{ chosen: chosen.includes(a.path), added: exists(a.path) }" :title="a.path">
                <img v-if="a.icon" :src="'data:image/png;base64,' + a.icon" class="size-8 flex-none" alt="" />
                <span class="truncate flex-1">{{ a.name }}</span>
                <small v-if="exists(a.path)">已添加</small>
                <input v-else v-model="chosen" type="checkbox" :value="a.path" />
              </label>
              <p v-if="!available.length" class="muted p-3">{{ loading ? '正在读取应用…' : '没有匹配的应用' }}</p>
            </div>
          </template>
          <p v-if="mode === 'delete'">删除「{{ group?.name }}」及其中 {{ group?.items.length }} 个启动项？不会卸载应用或关闭网页。</p>
          <p v-if="mode === 'remove'">从分组中移除「{{ draft.name }}」？不会卸载应用或关闭网页。</p>
          <template v-if="mode === 'quit'">
            <p>确认退出或关闭以下 {{ quitting.length }} 项？</p>
            <p class="muted break-all max-h-32 overflow-y-auto">{{ quitting.map(i => i.name).join('、') }}</p>
            <p class="alert-warn">应用将整体退出，包括它的其他窗口。请先保存工作。书签只关闭启动台打开的关联标签页。</p>
          </template>
          <p v-if="validation" class="text-danger" role="alert">{{ validation }}</p>
        </div>
        <footer class="row justify-end mt-5">
          <button type="button" class="btn-ghost btn-lg" @click="dialog.close()">取消</button>
          <button class="btn-primary btn-lg" :class="{ destructive: ['quit','delete','remove'].includes(mode) }" :disabled="mode === 'apps' && !chosen.length">
            {{ mode === 'apps' ? '添加所选 (' + chosen.length + ')' : ({ quit: '确认退出', delete: '删除分组', remove: '确认移除', group: '创建' })[mode] || '保存' }}
          </button>
        </footer>
      </form>
    </dialog>
  </div>
</template>

<style scoped>
.workspace { margin: 8px auto; max-width: 944px; container-type: inline-size; }
.search { height: 34px; width: min(240px, 45%); padding: 0 10px; border-radius: var(--tb-radius-sm); background: var(--tb-surface-raised); border: 1px solid var(--tb-line); }
.search:focus-within { box-shadow: var(--tb-focus); }
.rail { display: flex; overflow-x: auto; gap: 4px; padding: 2px 0 14px; }
.rail button { display: flex; flex: none; align-items: center; gap: 8px; border-radius: var(--tb-radius-sm); color: var(--tb-ink-2); padding: 8px 12px; }
.rail button:hover, .icon:hover { background: var(--tb-surface-hover); }
.rail .active { color: var(--tb-accent); background: var(--tb-accent-soft); font-weight: 650; }
.toolbar, .entry { display: flex; align-items: center; gap: 6px; padding: 18px 20px; flex-wrap: wrap; }
.icon { display: grid; place-items: center; width: 28px; height: 28px; color: var(--tb-ink-3); border-radius: var(--tb-radius-sm); font-size: 14px; }
.danger:hover { background: var(--tb-danger-soft); color: var(--tb-danger); }
.batch { padding: 10px 20px; color: var(--tb-ink-2); background: var(--tb-nav); border-top: 1px solid var(--tb-line); }
.entry { gap: 14px; border-top: 1px solid var(--tb-line); padding-block: 14px; }
.entry:hover { background: var(--tb-nav); }
.entry:has(input:checked) { background: var(--tb-accent-soft); }
/* 运行中：左侧蓝色强调条 + 全彩图标与更实的名字；未运行：图标与整行做减淡处理 */
.entry.is-running { box-shadow: inset 3px 0 0 var(--tb-accent); background: color-mix(in srgb, var(--tb-accent-soft) 42%, var(--tb-surface-raised)); }
.entry.is-running:hover { background: color-mix(in srgb, var(--tb-accent-soft) 60%, var(--tb-surface-raised)); }
.entry.is-idle .app-icon { filter: grayscale(1); opacity: .52; transition: filter var(--m-micro), opacity var(--m-micro); }
.entry.is-idle:hover .app-icon { filter: none; opacity: .9; }
.entry.is-idle .name-row b { color: var(--tb-ink-2); font-weight: 500; }
.entry.is-idle .mark { opacity: .6; }
.name-row { display: flex; align-items: center; gap: 8px; min-width: 0; }
.state { flex: none; font-size: var(--tb-fs-caption); line-height: 1; padding: 3px 6px; border-radius: 999px; font-weight: 500; letter-spacing: .01em; }
.state.on { color: var(--tb-accent); background: var(--tb-accent-soft); }
.state.off { color: var(--tb-ink-3); background: var(--tb-surface-sunken); }
.icon-wrap { position: relative; display: inline-flex; flex: none; }
.live-dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: var(--tb-accent); }
.icon-live { position: absolute; right: -3px; bottom: -2px; width: 12px; height: 12px; border: 2px solid var(--tb-surface-raised); box-decoration-break: clone; }
.entry.is-running .icon-live { border-color: color-mix(in srgb, var(--tb-accent-soft) 45%, var(--tb-surface-raised)); }
.rail-live { width: 6px; height: 6px; border-radius: 50%; background: var(--tb-accent); flex: none; }
.live-chip { display: inline-flex; align-items: center; gap: 6px; height: 24px; padding: 0 9px; border-radius: 999px; font-size: var(--tb-fs-caption); font-weight: 600; color: var(--tb-accent); background: var(--tb-accent-soft); }
@media (prefers-reduced-motion: reduce) {
  .entry.is-idle .app-icon { transition: none; }
}
input[type=checkbox] { accent-color: var(--tb-accent); width: 15px; height: 15px; cursor: pointer; flex: none; }
.mark { display: grid; place-items: center; background: var(--tb-accent-soft); color: var(--tb-accent); width: 36px; height: 36px; border-radius: 10px; flex: none; }
.empty {
  padding: 68px 20px 92px;
  text-align: center;
  background: radial-gradient(ellipse 48% 65% at 50% 35%, color-mix(in srgb, var(--tb-accent-soft) 60%, transparent), transparent);
}
.art { display: flex; justify-content: center; align-items: center; margin-bottom: 28px; }
.art i { font-size: 42px; color: var(--tb-accent); }
.art i:first-child { transform: translateY(10px) rotate(-18deg); opacity: .55; }
.art i:last-child { transform: translateY(10px) rotate(18deg); opacity: .55; }
.editor { padding: 22px; margin: auto; width: min(400px,92vw); color: var(--tb-ink-1); background: var(--tb-surface-raised); border: 1px solid var(--tb-line); border-radius: var(--tb-radius-lg); box-shadow: var(--tb-shadow-overlay); }
.editor::backdrop { background: rgba(10, 20, 42, .38); backdrop-filter: blur(3px); }
.editor.wide { width: min(640px, 90vw); }
.editor .field { border-style: solid; height: 34px; width: 100%; }
.picker { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: 4px; max-height: 42vh; overflow-y: auto; }
.picker label { display: flex; align-items: center; padding: 8px; gap: 8px; cursor: pointer; border-radius: var(--tb-radius-sm); }
.picker label:hover { background: var(--tb-nav); }
.picker .chosen { background: var(--tb-accent-soft); }
.picker .added { opacity: .55; cursor: default; }
.add-primary { color: white; background: var(--tb-accent); }
.add-primary:hover { background: var(--tb-accent-hover); }
.destructive, .destructive:hover { background: var(--tb-danger); color: white; }
.editor p { overflow-wrap: anywhere; }
@container (max-width: 560px) {
  .toolbar, .batch, .entry { padding-inline: 12px; }
  .entry { gap: 8px; }
  .search { width: 100%; order: 3; }
}
</style>
