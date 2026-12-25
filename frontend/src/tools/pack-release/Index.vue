<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import ctx, { errText } from '@/services/ctx'
import { toast } from '@/services/toast'
import * as api from '../../../bindings/toolbox/launcherservice'
import { clearLog, lastResult, logLines, logVersion, running, status } from './state'

const current = ref('web')
const prodBase = ref('')
const confirmRelease = ref(false)
const busy = ref(false)
const notice = ref('')
const logEl = ref(null)
const now = ref(Date.now())
const stickToBottom = ref(true)
let ticker = null
let confirmTimer = null

const projects = computed(() => status.value?.projects || [])
const project = computed(() => projects.value.find((p) => p.id === current.value) || null)
const hereRunning = computed(() => !!running.value && running.value.project === current.value)
const disabled = computed(() => busy.value || !!running.value || !project.value?.dirExists)

const outcome = computed(() => {
  if (hereRunning.value) {
    const sec = Math.max(0, Math.round((now.value - running.value.startedAt) / 1000))
    return { tone: 'running', text: `进行中：${running.value.title} · 已用 ${sec} 秒` }
  }
  if (lastResult.value) {
    const r = lastResult.value
    if (r.state === 'done') return { tone: 'ok', text: `${r.title} · 完成，用时 ${r.seconds} 秒` }
    if (r.state === 'stopped') return { tone: 'warn', text: `${r.title} · 已停止` }
    return { tone: 'danger', text: `${r.title} · 失败：${r.error || ''}` }
  }
  return null
})

const sizeText = (zip) => (zip?.exists ? `${(zip.size / 1048576).toFixed(2)} MB · ${zip.modTime}` : '暂无')

async function refresh() {
  try {
    status.value = await api.Status()
    prodBase.value = status.value.prodUploadBase
  } catch (e) {
    notice.value = errText(e)
  }
}

async function act(action) {
  if (disabled.value) return
  busy.value = true
  notice.value = ''
  confirmRelease.value = false
  clearTimeout(confirmTimer)
  try {
    await api.Run(current.value, action)
  } catch (e) {
    notice.value = errText(e)
  } finally {
    busy.value = false
  }
}

// 生产包会同名覆盖交付站上的文件、运维直接拿去发版，所以点两次才算确认；
// 确认态 5 秒自动解除，长按误点不会直接发出去
function releaseProd() {
  if (!confirmRelease.value) {
    confirmRelease.value = true
    clearTimeout(confirmTimer)
    confirmTimer = setTimeout(() => (confirmRelease.value = false), 5000)
    return
  }
  clearTimeout(confirmTimer)
  act('prod-release')
}

async function stop() {
  try {
    await api.Stop()
  } catch (e) {
    notice.value = errText(e)
  }
}

async function changeDir() {
  try {
    const dir = await ctx.call('dialog:pickFolder', { defaultPath: project.value?.dir })
    if (!dir) return
    status.value = await api.SetProjectDir(current.value, dir)
  } catch (e) {
    notice.value = errText(e)
  }
}

async function saveBase() {
  try {
    await api.SetProdBase(prodBase.value)
    notice.value = ''
    toast('交付站地址已保存', 'ok')
  } catch (e) {
    notice.value = errText(e)
  }
}

// 有新输出就平滑滚到最新一行：原生 smooth 滚动，连续输出时每次调用会直接改目标位置，不会排队。
// 用户往上翻看历史时暂停追底，浮出「回到最新」按钮（与日志区内部滚动的既有偏好一致）。
const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches

function isNearBottom(el) {
  return el.scrollHeight - el.scrollTop - el.clientHeight < 48
}

function onLogScroll() {
  const el = logEl.value
  if (!el) return
  stickToBottom.value = isNearBottom(el)
}

async function scrollToLatest() {
  await nextTick()
  const el = logEl.value
  if (!el || !stickToBottom.value) return
  el.scrollTo({ top: el.scrollHeight, behavior: reducedMotion ? 'auto' : 'smooth' })
}

function jumpToLatest() {
  stickToBottom.value = true
  scrollToLatest()
}

// 注意监听的是版本号：直接 watch 装数组的 ref，push 不会触发回调
watch(logVersion, scrollToLatest)

// 行级配色：步骤标题、命令、带标签的日志、成功/失败各有颜色
function parts(line) {
  if (line.startsWith('$ ')) return { tag: '$', rest: line.slice(1) }
  const m = line.match(/^\[([\w:.-]+)\]\s?(.*)$/)
  if (m) return { tag: `[${m[1]}]`, rest: m[2] }
  return { tag: '', rest: line }
}

function toneOf(line) {
  if (/^── .* ──$/.test(line)) return 'is-step'
  if (line.startsWith('✓') || /构建成功|打包完成|校验一致/.test(line)) return 'is-ok'
  if (line.startsWith('✗') || /失败|错误|不一致/.test(line)) return 'is-err'
  if (line.startsWith('$ ')) return 'is-cmd'
  return /^\[[\w:.-]+\]/.test(line) ? 'is-tagged' : ''
}

async function copyLog() {
  try {
    await navigator.clipboard.writeText(logLines.value.join('\n'))
    toast(`已复制 ${logLines.value.length} 行日志`, 'ok')
  } catch {
    toast('复制失败，浏览器未授权剪贴板', 'danger')
  }
}

watch(running, (v) => {
  if (v && !ticker) ticker = setInterval(() => (now.value = Date.now()), 1000)
  if (!v && ticker) clearInterval(ticker)
  now.value = Date.now()
})

watch(current, () => {
  confirmRelease.value = false
  clearTimeout(confirmTimer)
})

onMounted(async () => {
  await refresh()
  // 进页面时已有的历史输出直接落到底部，最新的一条可见
  stickToBottom.value = true
  await scrollToLatest()
})
onBeforeUnmount(() => {
  if (ticker) clearInterval(ticker)
  clearTimeout(confirmTimer)
})
</script>

<template>
  <div class="flex h-full flex-col gap-3">
    <div class="flex flex-wrap items-center gap-3">
      <div class="seg" role="tablist" aria-label="项目">
        <button v-for="p in projects" :key="p.id" class="seg-item" :class="{ 'is-on': p.id === current }" role="tab" :aria-selected="p.id === current" @click="current = p.id">{{ p.name }}</button>
      </div>
      <div class="min-w-0 flex flex-1 items-center justify-end gap-2 text-[12px] text-ink-3">
        <span v-if="project" class="truncate" data-selectable>{{ project.dir }}</span>
        <button v-if="project && !project.dirExists" class="link" @click="changeDir">目录不存在，重新选择</button>
        <button v-else class="link" :disabled="!!running" @click="changeDir">更换目录</button>
      </div>
    </div>

    <div v-if="project && !project.dirExists" class="banner is-danger">
      <span class="i-lucide-folder-x size-4 flex-none" />
      <span>项目目录不存在，请先重新选择目录。</span>
    </div>
    <div v-else-if="notice" class="banner is-danger">
      <span class="i-lucide-circle-alert size-4 flex-none" />
      <span class="min-w-0 flex-1 break-all" data-selectable>{{ notice }}</span>
      <button class="i-lucide-x size-3.5 flex-none" aria-label="关闭提示" @click="notice = ''" />
    </div>

    <div class="grid gap-3 lg:grid-cols-2">
      <section v-for="env in ['test', 'prod']" :key="env" class="card flex flex-col gap-3 p-4">
        <div class="flex items-center gap-2">
          <span class="text-[13px] font-650 text-ink-1">{{ env === 'test' ? '测试环境' : '生产环境' }}</span>
          <span class="caption">{{ env === 'test' ? '打包后直接发到测试服务器' : '打包后交给运维发版' }}</span>
        </div>
        <p class="text-[12px] leading-5 text-ink-2">
          {{ env === 'test'
            ? '打包测试包 → 上传到测试服务器 → 备份并替换站点 → 校验。失败时服务器上的旧站点保持不变。'
            : '打包生产包 → 上传到运维交付站 → 回传校验。同名覆盖旧包，发版由运维处理。' }}
        </p>

        <template v-if="env === 'test'">
          <div class="flex flex-wrap items-end gap-2">
            <button class="btn-primary" :disabled="disabled || hereRunning" @click="act('test-release')">打包并发到测试</button>
            <button class="btn-plain" :disabled="disabled || hereRunning" @click="act('test-build')">只打包测试包</button>
          </div>
          <div v-if="project && !project.hasDeploySecrets" class="banner is-warn">
            <span class="i-lucide-key-round size-4 flex-none" />
            <span>项目目录里没有 .deploy-secrets，发测试前需要先在里面配置服务器密码。</span>
          </div>
          <div class="caption tabular">现有测试包：{{ sizeText(project?.testZip) }}</div>
        </template>

        <template v-else>
          <div class="flex flex-wrap items-end gap-2">
            <button class="btn-primary" :disabled="disabled || hereRunning" @click="releaseProd">
              {{ confirmRelease ? '再点一次确认上传' : '打包并上传生产包' }}
            </button>
            <button class="btn-plain" :disabled="disabled || hereRunning || confirmRelease" @click="act('prod-build')">只打包生产包</button>
            <button class="btn-plain" :disabled="disabled || hereRunning || confirmRelease || !project?.prodZip?.exists" @click="act('prod-upload')">上传现有生产包</button>
          </div>
          <div v-if="confirmRelease" class="banner is-warn">
            <span class="i-lucide-triangle-alert size-4 flex-none" />
            <span class="flex-1">生产包会覆盖交付站上的同名文件，运维可能直接拿去发版。确认请再点一次（5 秒内有效），或点其他操作取消。</span>
          </div>
          <div class="caption tabular">现有生产包：{{ sizeText(project?.prodZip) }}</div>
          <label class="flex items-center gap-2 text-[12px] text-ink-2">
            <span class="flex-none">交付站地址</span>
            <input v-model="prodBase" class="field min-w-0 flex-1" data-selectable placeholder="http://…:18888" @change="saveBase" />
          </label>
        </template>
      </section>
    </div>

    <section class="term-shell relative flex min-h-0 flex-1 flex-col overflow-hidden" aria-label="运行输出">
      <header class="term-bar flex h-10 flex-none items-center gap-2.5 px-3">
        <span class="state-dot" :class="`is-${outcome?.tone || 'idle'}`" />
        <span class="term-label flex-none">TERMINAL</span>
        <span class="min-w-0 flex-1 truncate text-[12px]" :class="outcome ? `tone-${outcome.tone}` : 'tone-idle'" data-selectable>
          {{ outcome ? outcome.text : '等待运行 · 输出会实时显示在这里' }}
        </span>
        <button v-if="hereRunning" class="term-ghost is-stop" @click="stop"><span class="i-lucide-square size-3" />停止</button>
        <button class="term-icon i-lucide-copy" aria-label="复制日志" title="复制日志" @click="copyLog" />
        <button class="term-icon i-lucide-eraser" aria-label="清空输出" title="清空输出" @click="clearLog" />
      </header>
      <div ref="logEl" class="term-body min-h-0 flex-1 overflow-y-auto" @scroll="onLogScroll">
        <div v-if="!logLines.length" class="term-empty">
          <span>NO OUTPUT</span>
          <span>还没有运行记录</span>
        </div>
        <div v-for="(line, i) in logLines" :key="i" class="term-line" :class="toneOf(line)" data-selectable>
          <span v-if="parts(line).tag" class="term-mark">{{ parts(line).tag }}</span>{{ parts(line).rest }}
        </div>
        <span v-if="hereRunning" class="term-line is-cursor" aria-hidden="true">▌</span>
      </div>
      <button v-if="!stickToBottom && (logLines.length || hereRunning)" class="term-jump" @click="jumpToLatest">
        <span class="i-lucide-arrow-down size-3.5" />回到最新
      </button>
      <span class="term-scan" aria-hidden="true" />
    </section>
  </div>
</template>

<style scoped>
.seg { display: inline-flex; border: 1px solid var(--tb-line-strong); border-radius: 8px; padding: 2px; background: var(--tb-surface-sunken); }
.seg-item { height: 26px; padding: 0 12px; border-radius: 6px; color: var(--tb-ink-2); font-size: 12px; font-weight: 500; transition: background-color var(--m-micro), color var(--m-micro); }
.seg-item:hover { color: var(--tb-ink-1); }
.seg-item.is-on { background: var(--tb-surface-raised); color: var(--tb-ink-1); box-shadow: 0 1px 2px rgba(23, 34, 55, 0.12); }
.link { flex: none; color: var(--tb-accent); font-size: 12px; }
.link:disabled { color: var(--tb-ink-4); cursor: default; }

.banner { display: flex; align-items: flex-start; gap: 7px; border: 1px solid transparent; border-radius: var(--tb-radius-sm); padding: 8px 10px; font-size: 12px; line-height: 18px; }
.banner.is-danger { border-color: var(--tb-danger-line); background: var(--tb-danger-soft); color: var(--tb-danger); }
.banner.is-warn { border-color: var(--tb-warn-line); background: var(--tb-warn-soft); color: var(--tb-warn); }

/* ---- 终端：暗色科技风，整块是页面里唯一的滚动区域（保持原体系，外壳主题切换不影响这里） ---- */
.term-shell {
  --term-cyan: #38e1ff;
  --term-line: rgba(56, 225, 255, 0.28);
  border: 1px solid var(--term-line);
  border-radius: var(--tb-radius-md);
  background:
    radial-gradient(120% 90% at 0% 0%, rgba(56, 225, 255, 0.09), transparent 55%),
    radial-gradient(90% 70% at 100% 100%, rgba(124, 92, 255, 0.09), transparent 60%),
    #060b15;
  box-shadow: 0 18px 40px rgba(3, 8, 20, 0.28);
}
/* 四角取景框 */
.term-shell::before,
.term-shell::after {
  position: absolute;
  z-index: 3;
  width: 16px;
  height: 16px;
  border: 0 solid var(--term-cyan);
  content: '';
  pointer-events: none;
  filter: drop-shadow(0 0 3px rgba(56, 225, 255, 0.7));
}
.term-shell::before { top: -1px; left: -1px; border-width: 2px 0 0 2px; border-top-left-radius: var(--tb-radius-md); }
.term-shell::after { right: -1px; bottom: -1px; border-width: 0 2px 2px 0; border-bottom-right-radius: var(--tb-radius-md); }

.term-bar {
  border-bottom: 1px solid rgba(56, 225, 255, 0.18);
  background: linear-gradient(90deg, rgba(56, 225, 255, 0.12), rgba(124, 92, 255, 0.07) 45%, transparent);
}
.term-label { color: var(--term-cyan); font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 10px; font-weight: 700; letter-spacing: 0.2em; opacity: 0.85; }
.tone-running { color: #8fe9ff; }
.tone-ok { color: #5cf0b8; }
.tone-warn { color: #ffcf70; }
.tone-danger { color: #ff7a95; }
.tone-idle { color: #5b7a99; }

.state-dot { width: 8px; height: 8px; flex: none; border-radius: 50%; background: #3b4d66; transition: background-color var(--m-standard), box-shadow var(--m-standard); }
.state-dot.is-ok { background: #28f0a8; box-shadow: 0 0 8px #28f0a8; }
.state-dot.is-warn { background: #ffb020; box-shadow: 0 0 8px #ffb020; }
.state-dot.is-danger { background: #ff3b6b; box-shadow: 0 0 8px #ff3b6b; }
.state-dot.is-running { background: var(--term-cyan); box-shadow: 0 0 10px var(--term-cyan); animation: pulse 1.2s ease-in-out infinite; }
@keyframes pulse { 50% { opacity: 0.35; } }

.term-ghost { display: inline-flex; height: 24px; flex: none; align-items: center; gap: 5px; padding: 0 8px; border: 1px solid rgba(56, 225, 255, 0.32); border-radius: 5px; color: #8fe9ff; background: rgba(56, 225, 255, 0.06); font-size: 12px; transition: background-color var(--m-micro), border-color var(--m-micro); }
.term-ghost:hover { border-color: rgba(56, 225, 255, 0.7); background: rgba(56, 225, 255, 0.16); }
.term-ghost.is-stop { border-color: rgba(255, 59, 107, 0.42); color: #ff7a95; background: rgba(255, 59, 107, 0.08); }
.term-ghost.is-stop:hover { border-color: rgba(255, 59, 107, 0.8); background: rgba(255, 59, 107, 0.18); }
.term-icon { flex: none; color: #4f6f8f; transition: color var(--m-micro); }
.term-icon:hover { color: #8fe9ff; }

.term-jump {
  position: absolute;
  right: 14px;
  bottom: 14px;
  z-index: 4;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 26px;
  padding: 0 10px;
  border: 1px solid rgba(56, 225, 255, 0.45);
  border-radius: 999px;
  background: rgba(6, 11, 21, 0.88);
  color: #8fe9ff;
  font-size: 11px;
  backdrop-filter: blur(4px);
  transition: background-color var(--m-micro), border-color var(--m-micro);
}

.term-jump:hover { border-color: rgba(56, 225, 255, 0.8); background: rgba(20, 40, 60, 0.92); }

/* 终端正文：内部滚动；滚动条与文字之间留出空道 */
.term-body {
  position: relative;
  padding: 10px 20px 14px 14px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
  line-height: 20px;
  color: #a9bcd8;
  word-break: break-all;
  white-space: pre-wrap;
  scrollbar-gutter: stable;
  overscroll-behavior: contain;
}
/* 长日志防卡顿：屏外行跳过布局（高度仍由行高决定，不闪烁） */
.term-line { min-height: 20px; border-radius: 3px; content-visibility: auto; contain-intrinsic-size: auto 20px; }
.term-mark { margin-right: 6px; }
.term-line.is-step { margin: 6px 0 2px; color: var(--term-cyan); font-weight: 600; letter-spacing: 0.02em; text-shadow: 0 0 10px rgba(56, 225, 255, 0.45); }
.term-line.is-cmd { color: #d7e6ff; }
.term-line.is-cmd .term-mark { color: #7c5cff; }
.term-line.is-tagged { color: #8fa6c6; }
.term-line.is-tagged .term-mark { color: var(--term-cyan); opacity: 0.8; }
.term-line.is-ok { color: #5cf0b8; text-shadow: 0 0 8px rgba(40, 240, 168, 0.35); }
.term-line.is-err { color: #ff7a95; text-shadow: 0 0 8px rgba(255, 59, 107, 0.4); }
.term-line.is-cursor { display: inline-block; width: 8px; height: 16px; margin-top: 2px; color: var(--term-cyan); text-shadow: 0 0 6px var(--term-cyan); animation: blink 1.1s steps(2, jump-none) infinite; }
@keyframes blink { 50% { opacity: 0; } }

.term-empty { display: flex; height: 100%; min-height: 96px; align-items: center; justify-content: center; flex-direction: column; gap: 6px; color: #3f5773; font-size: 12px; }
.term-empty span:first-child { font-size: 10px; font-weight: 700; letter-spacing: 0.3em; }

/* 扫描线与顶部辉光：不随内容滚动，也不接收事件 */
.term-scan {
  position: absolute;
  z-index: 2;
  inset: 40px 0 0;
  pointer-events: none;
  background: linear-gradient(180deg, rgba(56, 225, 255, 0.06), transparent 22%);
}

/* 终端专用滚动条：窄轨 + 发光滑块 */
.term-body::-webkit-scrollbar { width: 10px; height: 10px; }
.term-body::-webkit-scrollbar-track { background: rgba(10, 20, 36, 0.9); border-left: 1px solid rgba(56, 225, 255, 0.1); }
.term-body::-webkit-scrollbar-thumb { border: 3px solid transparent; border-radius: 6px; background: linear-gradient(180deg, #14506b, #38e1ff 55%, #7c5cff); background-clip: content-box; }
.term-body::-webkit-scrollbar-thumb:hover { background: linear-gradient(180deg, #1d7a9c, #6df0ff 55%, #9b84ff); background-clip: content-box; }
.term-body::-webkit-scrollbar-corner { background: transparent; }

@media (prefers-reduced-motion: reduce) {
  .state-dot.is-running, .term-line.is-cursor { animation: none; }
}
</style>
