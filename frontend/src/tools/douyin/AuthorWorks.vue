<script setup>
import { computed, onBeforeUnmount, onMounted, ref, toRaw, watch } from 'vue'
import Lightbox from '@/components/Lightbox.vue'
import { toast } from '@/services/toast'

const props = defineProps({
  api: { type: Object, required: true },
  // { secUid?, url?, nickname? } —— 主页链接或裸 sec_uid 都能认
  source: { type: Object, default: null },
})
const emit = defineEmits(['close'])

// 列表在页面流内展开（不再 max-h 嵌套滚动困住滚轮）；操作栏吸在面板底部常驻
const phase = ref('loading')
const error = ref('')
const posts = ref([])
const checked = ref(new Set())
const cursor = ref('')
const hasMore = ref(false)
const loadingMore = ref(false)
const listError = ref('')
const nickname = ref('')

// 预览是「先看再勾」的主路径：点行进灯箱，在灯箱里就能改勾选
const previewIdx = ref(-1)
const previewPost = computed(() => posts.value[previewIdx.value] || null)
const videoFailed = ref({})
const imgFailed = ref({})

const queue = ref({ running: false, stopping: false, done: 0, total: 0, dir: '', saved: [], failed: [] })
const states = ref({})
let offProgress = null

const selected = computed(() => posts.value.filter((p) => checked.value.has(p.id)))
const selectedBytes = computed(() => selected.value.reduce((n, p) => n + (p.sizeBytes || 0), 0))
const pctOf = (s) => (s?.pct ? Math.min(99, s.pct) : 0)

// 灯箱的图组：视频走 Lightbox 的多图切换占位，纯视频条目没有图时回落到封面
const previewImages = computed(() => {
  const post = previewPost.value
  if (!post) return []
  const imgs = (post.items || []).filter((i) => i.type !== 'video')
  if (imgs.length) return imgs
  return post.cover ? [{ url: post.cover }] : []
})
const previewVideo = computed(() => (previewPost.value?.items || []).find((i) => i.type === 'video'))

function inputValue() {
  return props.source?.secUid || props.source?.url || ''
}

function setState(id, patch) {
  states.value = { ...states.value, [id]: { ...(states.value[id] || {}), ...patch } }
}

function onProgress(p) {
  const id = p.id || posts.value[p.index]?.id
  if (!id) return
  if (p.phase === 'file') {
    const pct = p.total ? Math.round((p.received / p.total) * 100) : 0
    setState(id, { state: 'downloading', file: p.file, pct })
  } else if (p.phase === 'post') {
    setState(id, { state: p.state, file: p.file || states.value[id]?.file, fileIndex: p.fileIndex, fileTotal: p.fileTotal, waitSec: p.waitSec ?? 0, error: p.error ?? states.value[id]?.error ?? '' })
  } else if (p.phase === 'overall') {
    queue.value = { ...queue.value, done: p.done, total: p.total }
    setState(id, { state: p.state, error: p.error || '', pct: p.state === 'done' ? 100 : states.value[id]?.pct })
  }
}

async function load(append = false) {
  if (!inputValue()) {
    phase.value = 'error'
    error.value = '没有拿到作者标识'
    return
  }
  if (append) loadingMore.value = true
  else phase.value = 'loading'
  error.value = ''
  listError.value = ''
  try {
    const data = await props.api.call('douyin:author-posts', { input: toRaw(inputValue()), count: 20, cursor: append ? cursor.value : '' })
    const list = data.items || []
    posts.value = append ? [...posts.value, ...list] : list
    cursor.value = data.cursor || ''
    hasMore.value = !!data.hasMore
    if (!append) {
      checked.value = new Set()
      states.value = {}
      previewIdx.value = -1
      phase.value = 'list'
      if (data.nickname) nickname.value = data.nickname
    }
    if (!posts.value.length && !append) {
      phase.value = 'error'
      error.value = '这个作者没有可展示的作品（可能设了隐私或被限流）'
    }
  } catch (e) {
    // 翻页失败不该把已经拿到的列表清掉，只在按钮旁边报一句话
    if (append) listError.value = e.message
    else {
      error.value = e.message
      phase.value = 'error'
    }
  } finally {
    loadingMore.value = false
  }
}

function toggle(id) {
  const next = new Set(checked.value)
  next.has(id) ? next.delete(id) : next.add(id)
  checked.value = next
}

function toggleAll() {
  checked.value = checked.value.size === posts.value.length ? new Set() : new Set(posts.value.map((p) => p.id))
}

function stateLabel(s) {
  if (!s) return '排队中'
  if (s.state === 'cooling') return `上游限流，冷却 ${s.waitSec || 60} 秒后继续`
  if (s.state === 'retrying') return '直链过期，重新解析…'
  if (s.state === 'fetching') return '正在取直链…'
  if (s.state === 'downloading') return `下载中 ${pctOf(s)}%${s.fileTotal > 1 ? `（${s.fileIndex}/${s.fileTotal}）` : ''}`
  if (s.state === 'failed') return '失败'
  return '排队中'
}

// 上游给的 created_at 是 ISO 字符串（实测 "2026-05-31T08:25:00Z"），
// 但也兼容 unix 秒/毫秒，防它哪天改回数字
function fmtDate(v) {
  if (!v) return ''
  const n = Number(v)
  const d = Number.isFinite(n) && n > 0 ? new Date(n > 1e11 ? n : n * 1000) : new Date(v)
  if (!d.getTime()) return ''
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

function fmtSize(n) {
  if (!n) return ''
  return n > 1048576 ? `${(n / 1048576).toFixed(1)}MB` : `${Math.round(n / 1024)}KB`
}

function fmtCount(n) {
  n = Number(n) || 0
  if (n >= 100000) return `${Math.round(n / 10000)}w`
  if (n >= 10000) return `${(n / 10000).toFixed(1)}w`
  return String(n)
}

function statsOf(p) {
  const s = p.stats || {}
  const parts = []
  if (s.digg_count) parts.push(`赞 ${fmtCount(s.digg_count)}`)
  if (s.comment_count) parts.push(`评 ${fmtCount(s.comment_count)}`)
  if (s.collect_count) parts.push(`藏 ${fmtCount(s.collect_count)}`)
  return parts.join(' · ')
}

function metaOf(p) {
  const bits = [fmtDate(p.createdAt)]
  if (p.kind === 'video') bits.push(p.durationMs ? `${Math.round(p.durationMs / 1000)}s` : '视频')
  else bits.push(p.items.length ? `${p.items.length} 张` : '待解析')
  if (p.sizeBytes) bits.push(fmtSize(p.sizeBytes))
  const st = statsOf(p)
  if (st) bits.push(st)
  return bits.filter(Boolean).join(' · ')
}

function openPreview(i) {
  if (!posts.value[i]) return
  document.activeElement?.blur?.()
  previewIdx.value = i
}

function closePreview() {
  previewIdx.value = -1
}

function stepPost(delta) {
  const n = posts.value.length
  if (previewIdx.value < 0 || n < 2) return
  previewIdx.value = (previewIdx.value + delta + n) % n
}

async function start() {
  if (!selected.value.length || queue.value.running) return
  offProgress?.()
  offProgress = props.api.on('douyin:batch-progress', onProgress)
  states.value = {}
  queue.value = { running: true, stopping: false, done: 0, total: selected.value.length, dir: '', saved: [], failed: [] }
  try {
    const payload = selected.value.map((p) => toRaw(p))
    const data = await props.api.call('douyin:batch-save', { posts: payload, author: nickname.value || '作者作品' })
    queue.value = { ...queue.value, running: false, dir: data.dir, saved: data.saved || [], failed: data.failed || [], stopping: false }
    if (data.stopped) toast('已停止，未下载的部分可以再来一次', 'warn')
    else if (data.failed?.length) toast(`下载完成，${data.failed.length} 条失败`, 'warn')
    else toast(`已下载 ${data.saved?.length || 0} 个文件`, 'ok')
  } catch (e) {
    queue.value = { ...queue.value, running: false }
    error.value = e.message
  } finally {
    offProgress?.()
    offProgress = null
  }
}

async function stop() {
  if (!queue.value.running) return
  queue.value = { ...queue.value, stopping: true }
  await props.api.call('douyin:batch-stop', {})
}

async function openDir() {
  if (queue.value.dir) await props.api.call('shell:openPath', { target: queue.value.dir })
}

async function retryFailed() {
  const ids = new Set((queue.value.failed || []).map((f) => f.id))
  if (!ids.size) return
  checked.value = ids
  await start()
}

function onImgError(url) {
  imgFailed.value = { ...imgFailed.value, [url]: true }
}

watch(() => props.source, () => {
  nickname.value = props.source?.nickname || ''
  load()
}, { immediate: true })

// 灯箱键盘由 Lightbox 收口（视频预览走自定义层时的方向键在这里）
function onWindowKey(e) {
  if (previewIdx.value < 0 || !previewVideo.value) return
  if (e.isComposing) return
  const tag = e.target?.tagName || ''
  if (e.key !== 'Escape' && /^(input|textarea|select)$/i.test(tag)) return
  if (e.key === 'Escape') closePreview()
  else if (e.key === 'ArrowRight') stepPost(1)
  else if (e.key === 'ArrowLeft') stepPost(-1)
}

onMounted(() => window.addEventListener('keydown', onWindowKey))
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onWindowKey)
  offProgress?.()
})
</script>

<template>
  <section class="card author-panel p-4">
    <div class="row justify-between">
      <div class="row min-w-0">
        <span class="title truncate">{{ nickname || 'TA 的作品' }}</span>
        <span v-if="phase === 'list'" class="muted shrink-0">共取到 {{ posts.length }} 条{{ hasMore ? '（还有更多）' : '' }}</span>
      </div>
      <button class="btn-ghost h-7 px-2" @click="emit('close')"><span class="i-lucide-x size-4" />收起</button>
    </div>

    <p v-if="phase === 'loading'" class="muted row"><span class="i-lucide-loader-2 size-4 animate-spin" />正在拉取作品列表…</p>

    <template v-if="phase === 'list'">
      <ul class="author-list">
        <li
          v-for="(p, i) in posts"
          :key="p.id"
          class="group row cursor-pointer gap-2 rounded-md border border-transparent px-1.5 py-1.5 transition-[background-color,border-color] duration-[var(--m-micro)] hover:border-surface-line hover:bg-surface-sunken"
          :class="checked.has(p.id) ? 'bg-accent-soft' : ''"
          :title="p.title"
          @click="openPreview(i)"
        >
          <span class="shrink-0" @click.stop>
            <input type="checkbox" :checked="checked.has(p.id)" :disabled="queue.running" @change="toggle(p.id)" />
          </span>
          <img v-if="p.cover && !imgFailed['cover:' + p.id]" :src="p.cover" loading="lazy" alt="" class="size-11 shrink-0 rounded border border-surface-line bg-surface-sunken object-cover" @error="onImgError('cover:' + p.id)" />
          <span v-else class="grid size-11 shrink-0 place-items-center rounded border border-surface-line bg-surface-sunken text-ink-4"><span class="i-lucide-image size-4" /></span>
          <div class="min-w-0 flex-1">
            <p class="truncate text-[13px]">{{ p.title || '（无标题）' }}</p>
            <p class="caption truncate">{{ metaOf(p) }}</p>
            <p v-if="states[p.id] && states[p.id].state !== 'done'" class="caption truncate" :class="states[p.id].state === 'failed' ? 'text-danger' : 'text-accent'">{{ stateLabel(states[p.id]) }}</p>
            <p v-else-if="states[p.id]?.state === 'done'" class="caption truncate text-ok">已完成</p>
            <p v-if="states[p.id]?.error && states[p.id].state === 'failed'" class="caption truncate text-danger">{{ states[p.id].error }}</p>
          </div>
          <span class="flex size-7 flex-none items-center justify-center rounded-md text-ink-3 opacity-0 transition-opacity duration-[var(--m-micro)] group-hover:opacity-100" title="预览（点击行也可以）">
            <span class="i-lucide-eye size-4" />
          </span>
        </li>
      </ul>

      <p v-if="listError" class="alert-danger mt-2">{{ listError }}</p>

      <div v-if="queue.total" class="author-progress">
        <div class="h-1 overflow-hidden rounded-full bg-surface-sunken">
          <div class="h-full rounded-full bg-accent transition-[width] duration-[var(--m-move)]" :style="{ width: `${Math.round(queue.done / queue.total * 100)}%` }" />
        </div>
        <div class="row justify-between">
          <span class="caption">{{ queue.running ? `队列进行中 ${queue.done} / ${queue.total}` : `完成 ${queue.done} / ${queue.total}，落地 ${queue.saved.length} 个文件` }}</span>
          <div class="row">
            <button v-if="queue.failed.length && !queue.running" class="btn-ghost h-6 px-2 text-[12px]" @click="retryFailed">重试失败 {{ queue.failed.length }}</button>
            <button v-if="queue.dir && !queue.running" class="btn-ghost h-6 px-2 text-[12px]" @click="openDir"><span class="i-lucide-folder-open size-3.5" />打开目录</button>
          </div>
        </div>
        <p v-if="queue.failed.length && !queue.running" class="caption text-danger">{{ queue.failed.length }} 条失败：{{ queue.failed[0].error }}</p>
      </div>

      <p class="caption mt-2">列表里的直链只有约 3 小时有效期，所以队列是一条下完再进下一条；中途关掉软件，下次要重新拉列表。</p>
    </template>

    <p v-if="phase === 'error'" class="alert-danger">{{ error }}</p>

    <!-- 操作栏吸在面板底部：滚动列表时下载入口始终在手边 -->
    <div v-if="phase === 'list'" class="author-actions">
      <label class="row cursor-pointer select-none" @click.stop>
        <input type="checkbox" :checked="checked.size === posts.length && posts.length > 0" @change="toggleAll" />
        <span class="text-[13px]">全选</span>
      </label>
      <span class="caption">已选 {{ selected.length }}{{ selectedBytes ? ` · 约 ${fmtSize(selectedBytes)}` : '' }} · 点作品可以预览</span>
      <span class="flex-1" />
      <button v-if="hasMore" class="btn-plain shrink-0" :disabled="loadingMore" @click="load(true)">
        <span v-if="loadingMore" class="i-lucide-loader-2 size-4 animate-spin" />再加载 20 条
      </button>
      <button v-if="queue.running" class="btn-plain" @click="stop">
        <span class="i-lucide-square size-3.5" />{{ queue.stopping ? '正在停止…' : '停止' }}
      </button>
      <button class="btn-primary" :disabled="!selected.length || queue.running" @click="start">
        <span v-if="queue.running" class="i-lucide-loader-2 size-4 animate-spin" />
        下载已选 {{ selected.length }}
      </button>
    </div>

    <!-- 纯图 / 封面预览走共用 Lightbox；视频条目保留原播放层（控件不可移植进图灯箱） -->
    <Lightbox
      v-if="previewPost && !previewVideo"
      :images="previewImages"
      :index="0"
      :title="previewPost.title || ''"
      selectable
      :selected="checked.has(previewPost.id)"
      @update:index="previewIdx = $event"
      @toggle="toggle(previewPost.id)"
      @close="closePreview"
    />

    <Teleport to="body">
      <Transition name="viewer">
        <div v-if="previewPost && previewVideo" class="fixed inset-0 z-50 flex flex-col bg-scrim" data-chrome role="dialog" aria-modal="true" @click.self="closePreview">
          <div class="flex min-h-11 flex-none items-center gap-3 px-4 py-2 text-[12px] text-white/75">
            <label class="row flex-none cursor-pointer select-none gap-1.5" @click.stop>
              <input type="checkbox" :checked="checked.has(previewPost.id)" :disabled="queue.running" @change="toggle(previewPost.id)" />
              <span :class="checked.has(previewPost.id) ? 'font-600 text-white' : ''">选入下载</span>
            </label>
            <div class="min-w-0 flex-1">
              <p class="truncate text-white/90">{{ previewPost.title || '（无标题）' }}</p>
              <p class="truncate text-white/50">{{ metaOf(previewPost) }}</p>
            </div>
            <span class="tabular flex-none">{{ previewIdx + 1 }} / {{ posts.length }}</span>
            <button class="btn-ghost h-7 flex-none text-white/80 hover:bg-white/10 hover:text-white" @click="closePreview">关闭<span class="ml-1 rounded border border-white/20 px-1 text-[11px]">Esc</span></button>
          </div>

          <div class="relative flex min-h-0 flex-1 items-center justify-center px-4 pb-4">
            <video
              v-if="!videoFailed[previewPost.id]"
              :src="previewVideo.url"
              :poster="previewPost.cover || undefined"
              controls
              preload="metadata"
              playsinline
              class="max-h-full max-w-full rounded-md bg-black"
              @error="videoFailed[previewPost.id] = true"
            />
            <div v-else class="stack items-center gap-2 text-center text-[13px] text-white/80">
              <span class="i-lucide-video-off size-6" />
              <p>视频预览加载失败（直链可能已过期）</p>
              <p class="text-[11px] text-white/50">重新拉取列表可刷新直链；下载不受影响。</p>
            </div>

            <button v-if="posts.length > 1" class="lb-nav left-3" aria-label="上一条（←）" @click="stepPost(-1)"><span class="i-lucide-chevron-left size-5" /></button>
            <button v-if="posts.length > 1" class="lb-nav right-3" aria-label="下一条（→）" @click="stepPost(1)"><span class="i-lucide-chevron-right size-5" /></button>
          </div>
        </div>
      </Transition>
    </Teleport>
  </section>
</template>

<style scoped>
.author-panel { position: relative; }
.author-list { display: flex; flex-direction: column; gap: 2px; margin-top: 8px; }
.author-progress { display: flex; flex-direction: column; gap: 4px; margin-top: 12px; }
.author-actions {
  position: sticky;
  bottom: 0;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin: 12px -16px -16px;
  padding: 10px 16px;
  border-top: 1px solid var(--tb-line);
  border-radius: 0 0 var(--tb-radius-md) var(--tb-radius-md);
  background: color-mix(in srgb, var(--tb-surface-raised) 92%, transparent);
  backdrop-filter: blur(8px);
}
.lb-nav {
  position: absolute;
  top: 50%;
  display: grid;
  width: 36px;
  height: 36px;
  place-items: center;
  border-radius: 50%;
  background: var(--tb-scrim-raised);
  color: #fff;
  transform: translateY(-50%);
  transition: background-color var(--m-micro);
}
.lb-nav:hover { background: var(--tb-scrim-raised-hover); }
.viewer-enter-active,
.viewer-leave-active {
  transition: opacity var(--m-micro) var(--m-enter), transform var(--m-micro) var(--m-enter);
}
.viewer-enter-from,
.viewer-leave-to {
  opacity: 0;
  transform: scale(0.994);
}
</style>
