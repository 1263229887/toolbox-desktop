<script setup>
import { computed, onBeforeUnmount, onMounted, ref, toRaw, useTemplateRef } from 'vue'
import AuthorWorks from './AuthorWorks.vue'
import Lightbox from '@/components/Lightbox.vue'
import ctx from '@/services/ctx'
import { toast } from '@/services/toast'
import ParseScanner from './ParseScanner.vue'

const props = defineProps({ ctx: { type: Object, default: null } })
const api = props.ctx || ctx

const input = ref('')
const inputEl = useTemplateRef('shareInput')
const fromClipboard = ref(false)
const stage = ref('idle')
const result = ref(null)
const error = ref('')
const selected = ref(new Set())
const saving = ref(false)
const progress = ref({ done: 0, total: 0, received: 0 })
const saveResult = ref(null)
const preview = ref(-1)
const parsingSeconds = ref(0)
const imgFailed = ref(new Set())

// 作者维度是次要路径：默认不占界面，点了才拉数据；展开时滚到面板顶部（以前渲染在结果底部点不到）
const authorPanel = ref(null)
const profileMode = ref(false)
const profileUrl = ref('')
const authorWrap = useTemplateRef('authorWrap')

let offProgress = null
let parseClock = null

const images = computed(() => (result.value?.items || []).filter((i) => i.type !== 'video'))
const videos = computed(() => (result.value?.items || []).filter((i) => i.type === 'video'))
// selected 存的是 items 下标：网格按过滤后的图序号循环时必须先映射回 items 下标，
// 否则带视频的结果里勾选会错位一格（视频在前时全错，图在前时碰巧对上）
const imageItemIndex = (imagePos) => result.value.items.indexOf(images.value[imagePos])
const previewItem = computed(() => (preview.value >= 0 ? images.value[preview.value] : null))
const canParse = computed(() => input.value.trim().length > 8 && stage.value !== 'parsing')
const authorName = computed(() => (typeof result.value?.author === 'string' ? result.value.author : result.value?.author?.nickname) || '')
const savePct = computed(() => (progress.value.total ? Math.round((progress.value.done / progress.value.total) * 100) : 0))

function openProfile() {
  const v = profileUrl.value.trim()
  if (!/MS4wLjAB|douyin\.com\/user\//.test(v)) {
    error.value = '这里要粘作者主页链接（douyin.com/user/MS4w…）。纯抖音号文本换不出作品列表，用户页要先过风控，解析接口也没有搜索端点。'
    return
  }
  error.value = ''
  authorPanel.value = { secUid: '', url: v, nickname: '' }
}

function startParsingClock() {
  parsingSeconds.value = 0
  clearInterval(parseClock)
  parseClock = setInterval(() => parsingSeconds.value++, 1000)
}

function stopParsingClock() {
  clearInterval(parseClock)
  parseClock = null
}

function openPreview(index) { preview.value = index }

function toggle(index) {
  const next = new Set(selected.value)
  next.has(index) ? next.delete(index) : next.add(index)
  selected.value = next
}

function selectAll() { selected.value = new Set(result.value.items.map((_, i) => i)) }
function clearSelection() { selected.value = new Set() }

// macOS 的原生播放器读取 wails:// 分段流会卡住。仅预览使用 X 的 HTTPS 地址，下载保留原代理。
function videoPreviewURL(url) {
  if (document.documentElement.dataset.platform === 'darwin' && url.startsWith('/proxy?')) {
    const target = new URLSearchParams(url.slice(7)).get('u')
    if (target?.startsWith('https://video.twimg.com/')) return target
  }
  return url
}

function videoFrameStyle(item) {
  const width = Number(item.width) || 9
  const height = Number(item.height) || 16
  return { '--media-ratio': `${width} / ${height}` }
}

// 三个平台共用一次「认不认作口令」的判定：剪贴板首读与任意位置粘贴必须同口径，
// X 链接常被包在分享文案里、且 url 里就是 status id，跟抖音/小红书一个待遇才不会漏认
function isShareText(text) {
  return /douyin\.com|xiaohongshu\.com|xhslink\.com|(?:x\.com|twitter\.com)\/(?:[A-Za-z0-9_]+\/)?status\/\d{5,}|t\.co\//.test(text || '')
}

function onImgError(url) {
  imgFailed.value = new Set(imgFailed.value).add(url)
}

function retryImg(url) {
  const next = new Set(imgFailed.value)
  next.delete(url)
  imgFailed.value = next
}

async function parse() {
  if (!canParse.value) return
  stage.value = 'parsing'
  error.value = ''
  result.value = null
  saveResult.value = null
  authorPanel.value = null
  selected.value = new Set()
  imgFailed.value = new Set()
  startParsingClock()
  try {
    const data = await api.call('douyin:parse', { text: input.value })
    result.value = data
    stage.value = 'done'
    selected.value = new Set(data.items.map((_, i) => i))

  } catch (e) {
    error.value = e.message
    stage.value = 'error'
  } finally {
    stopParsingClock()
  }
}

async function save() {
  if (!result.value || saving.value) return
  saving.value = true
  progress.value = { done: 0, total: selected.value.size, received: 0 }
  offProgress = api.on('media:progress', (p) => {
    if (p.phase === 'overall') progress.value = { done: p.done, total: p.total, received: progress.value.received }
    else if (p.phase === 'item') progress.value = { ...progress.value, received: p.received }
  })
  try {
    const items = result.value.items.filter((_i, index) => selected.value.has(index)).map((i) => toRaw(i))
    const data = await api.call('media:save', { items, folder: result.value.platform || 'douyin', title: result.value.title || result.value.id })
    saveResult.value = data
    if (data.failed?.length) {
      error.value = `${data.failed.length} 个文件下载失败：${data.failed[0].error}`
      toast(`下载完成，${data.failed.length} 个失败`, 'warn')
    } else {
      toast(`已保存 ${data.saved.length} 个文件`, 'ok')
    }
  } catch (e) {
    error.value = e.message
    toast('下载失败，详情见上方提示', 'danger')
  } finally {
    offProgress?.()
    offProgress = null
    saving.value = false
  }
}

async function reveal(target) { await api.call('shell:openPath', { target }).catch(() => {}) }

async function copyLinks() {
  const urls = result.value.items.filter((_i, index) => selected.value.has(index)).map((i) => i.url)
  try {
    await navigator.clipboard.writeText(urls.join('\n'))
    toast(`已复制 ${urls.length} 条直链`, 'ok')
  } catch {
    toast('复制失败，浏览器未授权剪贴板', 'danger')
  }
}

async function downloadOne(url) {
  if (!result.value) return
  const one = [{ ...toRaw(result.value.items.find((i) => i.url === url) || { url }) }]
  try {
    const data = await api.call('media:save', { items: one, folder: result.value.platform || 'douyin', title: result.value.title || result.value.id })
    saveResult.value = data
    toast('已保存这一张', 'ok')
  } catch (e) {
    toast(e.message, 'danger')
  }
}

function openAuthorFromResult() {
  authorPanel.value = { ...toRaw(result.value.author) }
}

onMounted(async () => {
  const text = await api.call('clipboard:readText').catch(() => '')
  if (!input.value && isShareText(text)) {
    input.value = text
    fromClipboard.value = true
    // 剪贴板里就是口令：直接解析，省一次点击（结果区会说明来源）
    parse()
  } else {
    inputEl.value?.focus()
  }
})

// 任意位置粘贴口令即填入并解析：只认链接形态，普通文字粘贴不抢
function onWindowPaste(e) {
  const text = (e.clipboardData?.getData('text') || '').trim()
  if (!text || !isShareText(text)) return
  const tag = e.target?.tagName || ''
  if (tag === 'INPUT' || tag === 'TEXTAREA') return // 输入框里粘贴走原生
  input.value = text
  fromClipboard.value = true
  parse()
}
window.addEventListener('paste', onWindowPaste)

onBeforeUnmount(() => {
  window.removeEventListener('paste', onWindowPaste)
  stopParsingClock()
  offProgress?.()
})
</script>

<template>
  <div class="parse-page flex min-h-full flex-col" :class="{ 'is-parsing': stage === 'parsing' }">
    <!-- 命令区与结果区共用同一条 1020 列。按钮收进输入条内部：旧版按钮是整列（标签+输入+说明字）的兄弟节点、贴整列底部对齐，才会被顶到比输入框低一截；收进条内后这个错位在结构上不可能再出现 -->
    <div class="parse-command-wrap">
      <div class="parse-command">
        <div class="parse-command-head">
          <label for="douyin-share">分享口令</label>
          <span class="parse-command-hint">按 Enter 开始，或在任意位置粘贴口令自动解析</span>
        </div>
        <div class="parse-input-row" :class="{ 'is-clipboard': fromClipboard }">
          <span class="i-lucide-link-2 size-4 flex-none text-ink-3" />
          <input
            id="douyin-share"
            ref="shareInput"
            v-model="input"
            type="text"
            placeholder="粘贴抖音、小红书或 X 的分享口令 / 链接"
            data-selectable
            autocomplete="off"
            @input="fromClipboard = false"
            @keydown.enter.prevent="parse"
          />
          <span v-if="fromClipboard" class="clipboard-hint"><span class="i-lucide-clipboard-check size-3" />已从剪贴板读取</span>
          <button
            v-if="input"
            class="flex-none rounded p-1 text-ink-4 transition-[color] duration-[var(--m-micro)] hover:text-ink-1"
            aria-label="清空输入"
            @click="input = ''; inputEl?.focus()"
          >
            <span class="i-lucide-x size-3.5" />
          </button>
          <button class="parse-action" :disabled="!canParse" @click="parse">
            <span v-if="stage === 'parsing'" class="i-lucide-loader-circle size-4 animate-spin" />
            <span v-else class="i-lucide-sparkles size-4" />
            <span class="parse-action-label">{{ stage === 'parsing' ? '正在解析' : '开始解析' }}</span>
          </button>
        </div>
      </div>

      <div class="author-entry">
        <button
          class="author-entry-toggle"
          :aria-expanded="profileMode"
          @click="profileMode = !profileMode"
        >
          <span :class="profileMode ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'" class="size-3.5" />
          按作者批量拉取作品
          <span class="author-entry-sub">粘贴作者主页链接后逐条勾选下载</span>
        </button>
        <template v-if="profileMode">
          <div class="row gap-2">
            <input v-model="profileUrl" class="field flex-1" placeholder="粘贴作者主页链接 douyin.com/user/MS4w…" data-selectable @keyup.enter="openProfile" />
            <button class="btn-plain" :disabled="profileUrl.trim().length < 12" @click="openProfile">拉取作品</button>
          </div>
          <p class="caption">只认主页链接。纯抖音号文本换不出作品列表，用户页要先过风控，解析接口也没有搜索端点。</p>
        </template>
      </div>

      <Transition name="tip">
        <div v-if="stage === 'error'" class="alert-danger"><span class="i-lucide-circle-alert size-4 flex-none" />{{ error }}</div>
        <div v-else-if="error" class="alert-warn">{{ error }}</div>
      </Transition>
    </div>

    <ParseScanner v-if="stage === 'parsing'" :seconds="parsingSeconds" />

    <div v-else-if="result" class="result-scroll min-h-0 flex-1 overflow-y-auto">
      <!-- 标题先行：平台/类型/数量只是一行普通元信息，不再压在标题上面当小标题 -->
      <div class="result-head">
        <div class="min-w-0 flex-1">
          <h2 class="result-title">{{ result.title || '解析完成' }}</h2>
          <p class="result-meta tabular"><span class="result-platform">{{ result.platform === 'xiaohongshu' ? '小红书' : result.platform === 'twitter' ? 'X' : '抖音' }}</span><span aria-hidden="true">·</span>{{ result.kind === 'video' ? '视频' : '图文' }}<span v-if="images.length"><span aria-hidden="true">·</span>{{ images.length }} 张图片</span><span v-if="videos.length"><span aria-hidden="true">·</span>1 个视频</span><span v-if="authorName"><span aria-hidden="true">·</span>@{{ authorName }}</span></p>
        </div>
        <div class="result-actions">
          <button v-if="result.author?.secUid" class="btn-ghost" :disabled="!!authorPanel" @click="openAuthorFromResult">
            <span class="i-lucide-clapperboard size-3.5" />查看 TA 的其他作品
          </button>
          <button class="btn-ghost" @click="copyLinks"><span class="i-lucide-copy size-3.5" />复制直链</button>
        </div>
      </div>

      <div v-if="saving" class="result-progress" role="status">
        <div class="h-1.5 flex-1 overflow-hidden rounded-full bg-surface-sunken">
          <div class="h-full rounded-full bg-accent transition-[width] duration-[var(--m-move)]" :style="{ width: `${savePct}%` }" />
        </div>
        <span class="caption tabular">{{ progress.done }} / {{ progress.total }} · {{ savePct }}%</span>
      </div>

      <ul v-if="images.length" class="result-grid">
        <li v-for="(item, index) in images" :key="item.url" class="relative">
          <button
            class="block w-full overflow-hidden rounded-md border bg-surface-sunken transition-[border-color,box-shadow] duration-[var(--m-micro)]"
            :class="selected.has(imageItemIndex(index)) ? 'border-accent shadow-[0_0_0_2px_var(--tb-accent-soft)]' : 'border-surface-line hover:border-surface-line-strong'"
            :aria-label="`预览第 ${index + 1} 张`"
            @click="openPreview(index)"
          >
            <span v-if="!imgFailed.has(item.url)" class="block">
              <img :src="item.url" loading="lazy" class="result-img" :alt="`第 ${index + 1} 张`" @error="onImgError(item.url)" />
            </span>
            <span v-else class="result-img-failed">
              <span class="i-lucide-image-off size-5" />
              <span class="caption">加载失败</span>
            </span>
          </button>
          <span class="tabular absolute left-1.5 top-1.5 rounded bg-black/60 px-1.5 text-[11px] text-white">{{ index + 1 }}</span>
          <button
            v-if="!imgFailed.has(item.url)"
            class="absolute right-1.5 top-1.5 flex size-5 items-center justify-center rounded-full border transition-[background-color,color,border-color] duration-[var(--m-micro)]"
            :class="selected.has(imageItemIndex(index)) ? 'border-accent bg-accent text-white' : 'border-white/70 bg-black/35 text-transparent hover:bg-black/60'"
            :title="selected.has(imageItemIndex(index)) ? '取消选择' : '选入下载'"
            :aria-label="selected.has(imageItemIndex(index)) ? '取消选择' : '选入下载'"
            :aria-pressed="selected.has(imageItemIndex(index))"
            @click.stop="toggle(imageItemIndex(index))"
          >
            <span class="i-lucide-check size-3" />
          </button>
          <button
            v-else
            class="btn-plain absolute bottom-1.5 right-1.5 h-6 px-2 text-[11px]"
            @click.stop="retryImg(item.url)"
          >
            重试
          </button>
        </li>
      </ul>

      <div v-for="item in videos" :key="item.url" class="video-result">
        <div class="video-stage" :style="videoFrameStyle(item)">
          <img v-if="result.cover && !item.previewReady" :src="result.cover" class="video-cover" alt="" />
          <div v-if="!item.previewReady || item.previewFailed" class="video-pending">
            <span v-if="!item.previewFailed" class="video-pending-orbit"><span /></span>
            <span>{{ item.previewFailed ? '预览暂不可用' : '正在准备预览' }}</span>
          </div>
          <video v-show="!item.previewFailed" :src="videoPreviewURL(item.url)" playsinline :poster="result.cover || undefined" controls preload="metadata" class="video-player" :class="{ ready: item.previewReady }" @loadedmetadata="item.previewReady = true" @error="item.previewFailed = true" />
        </div>
        <div class="video-info">
          <span class="video-label"><span class="i-lucide-badge-check size-3.5" />解析完成</span>
          <h3>清晰视频已就绪</h3>
          <p class="muted tabular">{{ item.width || '—' }}×{{ item.height || '—' }}<span v-if="item.sizeBytes"> · {{ (item.sizeBytes / 1048576).toFixed(1) }} MB</span></p>
          <p v-if="item.previewFailed" class="muted mt-2">当前网络无法加载预览，下载不受影响。</p>
          <label class="video-select"><input type="checkbox" :checked="selected.has(result.items.indexOf(item))" @change="toggle(result.items.indexOf(item))" />包含在下载中</label>
        </div>
      </div>

      <!-- 下载是结果区唯一主操作：吸在结果区底部成卡，长结果时「看完再下」也始终在手边 -->
      <div class="result-actions-bar">
        <div class="selection-row">
          <button class="btn-plain" :disabled="saving" @click="selectAll">全选</button>
          <button class="btn-plain" :disabled="saving" @click="clearSelection">清空</button>
          <span class="muted tabular">已选 {{ selected.size }} 项，共 {{ result.items.length }} 个文件</span>
          <span class="flex-1" />
          <span v-if="saving" class="caption tabular">{{ progress.done }} / {{ progress.total }}</span>
          <button class="btn-primary" :disabled="saving || !selected.size" @click="save">
            <span v-if="saving" class="i-lucide-loader-2 size-4 animate-spin" />
            <span v-else class="i-lucide-download size-4" />
            {{ saving ? '下载中' : `下载已选 ${selected.size}` }}
          </button>
        </div>
      </div>

      <Transition name="tip">
        <div v-if="saveResult" class="alert-ok mt-3 max-w-[1020px] mx-auto">
          <span class="i-lucide-check-circle size-4 flex-none" />
          <span class="data-selectable truncate">已保存 {{ saveResult.saved.length }} 个文件到 {{ saveResult.dir }}</span>
          <button class="btn-ghost ml-auto h-6 text-[12px]" @click="reveal(saveResult.dir)">打开目录</button>
        </div>
      </Transition>

      <div v-if="authorPanel" ref="authorWrap" class="mt-4 scroll-mt-4">
        <AuthorWorks :api="api" :source="authorPanel" @close="authorPanel = null" />
      </div>
    </div>

    <div v-else-if="!authorPanel" class="parse-empty">
      <span class="empty-mark"><span class="i-lucide-wand-sparkles size-5" /></span>
      <p>解析结果会显示在这里</p>
      <span class="empty-sub">粘贴抖音、小红书或 X 的分享口令，取回可下载的清晰内容</span>
    </div>

    <div v-else class="min-h-0 flex-1 overflow-y-auto py-1 px-[clamp(16px,3vw,30px)]">
      <div class="mx-auto max-w-[1020px]">
        <AuthorWorks :api="api" :source="authorPanel" @close="authorPanel = null" />
      </div>
    </div>

    <Lightbox
      v-if="previewItem"
      :images="images"
      :index="preview"
      :title="result.title || ''"
      selectable
      :selected="selected.has(imageItemIndex(preview))"
      :on-download-one="downloadOne"
      @update:index="preview = $event"
      @toggle="toggle(imageItemIndex(preview))"
      @close="preview = -1"
    />
  </div>
</template>

<style scoped>
/* 内容列：命令区、结果区、空态共用同一条 1020 列（与工具页外壳 1040 与首页同口径），
   不再出现「白带 1500 宽、内容 1020 宽」的双列错位。列宽只在这里定义一次。 */
.parse-page { --parse-col: 1020px; min-width: 0; }
/* 普通工具页的顶栏 56px，上下各 20px 内边距。 */
.parse-page.is-parsing { height: calc(100vh - 96px); }
.parse-command-wrap { flex: none; border-bottom: 1px solid var(--tb-line); padding: 16px clamp(16px, 3vw, 30px) 14px; }
.parse-command { max-width: var(--parse-col); margin: 0 auto; }
.parse-command-head { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; margin-bottom: 6px; }
.parse-command-head label { color: var(--tb-ink-2); font-size: var(--tb-fs-secondary); font-weight: 600; }
.parse-command-hint { color: var(--tb-ink-4); font-size: var(--tb-fs-caption); }
.parse-input-row { display: flex; height: 46px; align-items: center; gap: 9px; border: 1px solid var(--tb-line-strong); border-radius: var(--tb-radius-sm); padding: 4px 4px 4px 12px; background: var(--tb-surface-raised); transition: border-color var(--m-standard), box-shadow var(--m-standard); }
.parse-input-row:hover { border-color: var(--tb-ink-4); }
.parse-input-row:focus-within { border-color: var(--tb-accent); box-shadow: var(--tb-focus); }
.parse-input-row input { min-width: 0; flex: 1; font-size: var(--tb-fs-body); }
.parse-input-row input:focus-visible { outline: none; }
.parse-input-row input::placeholder { color: var(--tb-ink-4); }
.clipboard-hint { display: inline-flex; align-items: center; gap: 4px; flex: none; color: var(--tb-accent); font-size: var(--tb-fs-secondary); white-space: nowrap; }
/* 主按钮嵌在输入条内：高度 36（条高 46 减上下各 4px 内距），与输入框严格同心，禁用态仍留可见底色，不再贴整列底对齐 */
.parse-action { display: inline-flex; height: 36px; flex: none; align-items: center; justify-content: center; gap: 7px; padding: 0 16px; border-radius: 4px; color: #fff; background: var(--tb-accent); font-size: var(--tb-fs-secondary); font-weight: 650; transition: background-color var(--m-micro), transform var(--m-micro); }
.parse-action:hover:not(:disabled) { background: var(--tb-accent-hover); }
.parse-action:active:not(:disabled) { transform: scale(0.985); }
.parse-action:disabled { opacity: 0.45; cursor: default; }

/* 作者批量是次路径：折叠时只占一行文字入口，不再用整段次级输入框抢主口令的视觉 */
.author-entry { max-width: var(--parse-col); margin: 10px auto 0; }
.author-entry-toggle { display: flex; width: 100%; align-items: center; gap: 6px; padding: 4px 0; color: var(--tb-ink-2); font-size: var(--tb-fs-secondary); font-weight: 600; text-align: left; transition: color var(--m-micro); }
.author-entry-toggle:hover { color: var(--tb-ink-1); }
.author-entry-sub { margin-left: 2px; color: var(--tb-ink-4); font-size: var(--tb-fs-caption); font-weight: 400; }
.author-entry .row { margin-top: 8px; }
.author-entry .caption { display: block; margin-top: 6px; }
.parse-command-wrap .alert-danger,
.parse-command-wrap .alert-warn { max-width: var(--parse-col); margin: 10px auto 0; }

.result-scroll { padding: 20px clamp(16px, 3vw, 30px) 28px; }
.result-head { display: flex; align-items: flex-start; gap: 18px; max-width: var(--parse-col); margin: 0 auto; padding-bottom: 14px; border-bottom: 1px solid var(--tb-line); }
.result-meta { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; margin-top: 3px; color: var(--tb-ink-3); font-size: var(--tb-fs-caption); }
.result-platform { color: var(--tb-accent); font-weight: 700; }
.result-title { color: var(--tb-ink-1); font-size: var(--tb-fs-body); font-weight: 650; letter-spacing: -0.01em; line-height: 1.45; overflow-wrap: anywhere; }
.result-actions { display: flex; flex: none; align-items: center; gap: 8px; padding-top: 2px; }
.result-progress { display: flex; max-width: var(--parse-col); align-items: center; gap: 12px; margin: 12px auto 0; }
/* 下载操作吸在结果区底部成卡：长结果往下滚时「看完再下」也始终在手边；
   外层只管吸底留白，卡面本身有白底+边框+圆角，不再是一条裸在页面上的文字行 */
.result-actions-bar {
  position: sticky;
  bottom: 0;
  max-width: var(--parse-col);
  margin: 16px auto 0;
  padding-bottom: 2px;
}
.selection-row {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 10px 12px;
  border: 1px solid var(--tb-line);
  border-radius: var(--tb-radius-md);
  background: var(--tb-surface-raised);
}
.result-scroll > ul, .result-scroll > .video-result, .result-scroll > .alert-ok { max-width: var(--parse-col); margin-left: auto; margin-right: auto; }
/* 按自然比例排：列宽固定、高度跟随图片本身（object-contain 不裁切），横图不再被裁成 3:4 */
.result-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 12px; align-items: start; }
.result-img { display: block; width: 100%; height: auto; }
.result-img-failed { display: flex; aspect-ratio: 4 / 3; flex-direction: column; align-items: center; justify-content: center; gap: 6px; color: var(--tb-ink-4); }
.video-result { display: flex; align-items: center; gap: clamp(20px, 4vw, 46px); border: 1px solid var(--tb-line); border-radius: var(--tb-radius-md); padding: 18px; background: var(--tb-surface-raised); }
.video-stage { position: relative; height: min(300px, 46vh); width: auto; max-width: 46%; aspect-ratio: var(--media-ratio); flex: none; overflow: hidden; border: 1px solid var(--tb-line); border-radius: var(--tb-radius-sm); background: #111827; }
.video-cover, .video-player { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
.video-cover { filter: saturate(.9) brightness(.72); }
.video-player { z-index: 2; opacity: 0; transition: opacity 220ms var(--m-enter); }
.video-player.ready { opacity: 1; }
.video-pending { position: absolute; inset: 0; z-index: 1; display: flex; align-items: center; justify-content: center; flex-direction: column; gap: 10px; color: rgba(255,255,255,.82); background: linear-gradient(180deg, rgba(16,24,40,.18), rgba(16,24,40,.55)); font-size: 11px; }
.video-pending-orbit { display: grid; width: 34px; height: 34px; place-items: center; border: 1px solid rgba(255,255,255,.38); border-radius: 50%; animation: parse-orbit 1.8s linear infinite; }
.video-pending-orbit span { width: 5px; height: 5px; border-radius: 50%; background: white; box-shadow: 0 0 10px white; transform: translateY(-11px); }
.video-info { min-width: 0; flex: 1; }
.video-label { display: inline-flex; align-items: center; gap: 5px; color: var(--tb-accent); font-size: 12px; font-weight: 600; }
.video-info h3 { margin-top: 8px; font-size: var(--tb-fs-body); font-weight: 650; letter-spacing: -.01em; }
.video-info p { margin-top: 5px; }
.video-select { display: flex; align-items: center; gap: 7px; margin-top: 18px; color: var(--tb-ink-2); font-size: 12px; }
.video-select input { accent-color: var(--tb-accent); }
/* 空态上对齐紧跟命令区：旧版垂直居中会在命令区下方留近半屏空白，结果还没出现先看到空洞 */
.parse-empty { display: flex; flex-direction: column; align-items: center; color: var(--tb-ink-3); padding: 28px clamp(16px, 3vw, 30px) 40px; }
.empty-mark { display: grid; width: 48px; height: 48px; place-items: center; border: 1px solid var(--tb-line); border-radius: var(--tb-radius-md); color: var(--tb-accent); background: var(--tb-surface-raised); }
.parse-empty p { margin-top: 13px; color: var(--tb-ink-2); font-size: var(--tb-fs-body); font-weight: 600; text-align: center; }
.empty-sub { margin-top: 3px; color: var(--tb-ink-4); font-size: var(--tb-fs-caption); text-align: center; }
.tip-enter-active, .tip-leave-active { transition: opacity var(--m-micro) var(--m-enter), transform var(--m-micro) var(--m-enter); }
.tip-enter-from, .tip-leave-to { opacity: 0; transform: translateY(2px); }

@keyframes parse-orbit { to { transform: rotate(360deg); } }
@media (max-width: 720px) {
  .clipboard-hint { display: none; }
  .parse-command-hint { display: none; }
  .author-entry-sub { display: none; }
  .video-result { align-items: stretch; flex-direction: column; }
  .video-stage { height: min(260px, 42vh); max-width: 100%; align-self: center; }
  .result-head { align-items: flex-start; flex-direction: column; }
  .result-actions { width: 100%; margin-left: 0; }
  .result-actions .btn-primary { margin-left: auto; }
  .selection-row { flex-wrap: wrap; }
  .selection-row .btn-primary { margin-left: auto; }
  .result-grid { grid-template-columns: repeat(auto-fill, minmax(140px, 1fr)); }
}

@media (max-width: 520px) {
  .parse-action { padding: 0 12px; }
  .parse-action-label { display: none; }
}

@media (prefers-reduced-motion: reduce) {
  .video-pending-orbit { animation: none; }
}
</style>
