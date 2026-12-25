<script setup>
import { computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, useTemplateRef } from 'vue'
import { Clipboard } from '@wailsio/runtime'
import Lightbox from '@/components/Lightbox.vue'
import ctx from '@/services/ctx'
import { toast } from '@/services/toast'

const MAX_TEXT = 4000
const addresses = ref([])
const ip = ref('')
const session = ref(null)
const state = ref({})
const busy = ref(false)
const error = ref('')
const draft = ref('')
const sending = ref(false)
const streamEl = useTemplateRef('stream')
const draftEl = useTemplateRef('draft')
let timer
let active = true

const messages = computed(() => state.value.messages || [])
const canSend = computed(() => !!session.value && !sending.value && !!draft.value.trim())
// 图片灯箱：只收可预览的图片消息，点缩略图打开，←/→ 在同一条对话的视频与图片间切换
const lightboxImages = computed(() => messages.value
  .filter((m) => m.kind === 'file' && m.preview === 'image')
  .map((m) => ({ url: fileURL(m, true), alt: m.name, title: m.name })))
const lightboxIndex = ref(-1)
const lightboxOpen = computed(() => lightboxIndex.value >= 0 && lightboxImages.value.length > 0)

function fileURL(m, inline = false) {
  const q = new URLSearchParams({ id: m.id })
  if (inline) q.set('inline', '1')
  return `/transfer?${q}`
}

function openImage(m) {
  const idx = lightboxImages.value.findIndex((i) => i.url === fileURL(m, true))
  if (idx >= 0) lightboxIndex.value = idx
}

function size(n) {
  if (n < 1024) return n + ' B'
  if (n < 1048576) return (n / 1024).toFixed(1) + ' KB'
  if (n < 1073741824) return (n / 1048576).toFixed(1) + ' MB'
  return (n / 1073741824).toFixed(1) + ' GB'
}

function time(ms) {
  const d = new Date(ms)
  return String(d.getHours()).padStart(2, '0') + ':' + String(d.getMinutes()).padStart(2, '0')
}

function nearBottom() {
  const el = streamEl.value
  if (!el) return true
  return el.scrollHeight - el.scrollTop - el.clientHeight < 80
}

function scrollBottom() {
  const el = streamEl.value
  if (el) el.scrollTop = el.scrollHeight
}

function resizeDraft() {
  const el = draftEl.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = Math.min(el.scrollHeight, 120) + 'px'
}

async function refresh() {
  try {
    addresses.value = await ctx.call('transfer:addresses') || []
    ip.value = addresses.value[0] || ''
    error.value = ip.value ? '' : '没有找到局域网地址，请连接 Wi-Fi 或有线网络后刷新。'
  } catch (e) { error.value = e.message }
}

async function update(action = 'state', id, { forceScroll = false } = {}) {
  const link = session.value?.link
  if (!link) return
  try {
    const next = await ctx.call('transfer:' + action, { link, id })
    if (session.value?.link !== link) return
    const prev = state.value
    const stick = forceScroll || nearBottom()
    const prevReceived = new Set((prev.received || []).map((f) => f.id))
    const arrived = (next.received || []).filter((f) => !prevReceived.has(f.id))
    const prevShared = new Set((prev.shared || []).map((f) => f.id))
    const added = (next.shared || []).filter((f) => !prevShared.has(f.id))
    state.value = next
    if (arrived.length) toast('已收到 ' + arrived.at(-1).name)
    if (action !== 'state') error.value = ''
    if (stick || added.length) {
      await nextTick()
      scrollBottom()
    }
  } catch (e) {
    if (session.value?.link === link) error.value = e.message
  }
}

async function start() {
  busy.value = true
  error.value = ''
  try {
    session.value = await ctx.call('transfer:start', { ip: ip.value })
    if (!active) return stop()
    await update('state', undefined, { forceScroll: true })
    timer = setInterval(() => update(), 1600)
  } catch (e) { error.value = e.message }
  finally { busy.value = false }
}

async function stop() {
  clearInterval(timer)
  const link = session.value?.link
  session.value = null
  state.value = {}
  draft.value = ''
  error.value = ''
  if (link) await ctx.call('transfer:stop', { link }).catch(e => toast(e.message, 'danger'))
}

async function send() {
  const text = draft.value.trim()
  if (!text || !session.value || sending.value) return
  if (text.length > MAX_TEXT) {
    toast(`单条文字最多 ${MAX_TEXT} 字`, 'warn')
    return
  }
  sending.value = true
  try {
    const next = await ctx.call('transfer:send', { link: session.value.link, text })
    draft.value = ''
    resizeDraft()
    state.value = next
    await nextTick()
    scrollBottom()
    draftEl.value?.focus()
  } catch (e) {
    toast(e.message, 'danger')
  } finally {
    sending.value = false
  }
}

function onDraftKeydown(e) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    send()
  }
}

async function copyLink() {
  try {
    await Clipboard.SetText(session.value.link)
    toast('传输链接已复制')
  } catch { error.value = '请选中链接手动复制。' }
}

function openDir() {
  if (!session.value?.dir) return
  ctx.call('shell:openPath', { target: session.value.dir }).catch(e => toast(e.message, 'danger'))
}

function leave() { active = false; stop() }
onMounted(() => {
  refresh()
  window.addEventListener('pagehide', leave)
})
onActivated(() => { active = true })
onDeactivated(leave)
onBeforeUnmount(() => {
  window.removeEventListener('pagehide', leave)
  leave()
})
</script>

<template>
  <div class="transfer">
    <div class="flex items-center gap-3">
      <h1 class="text-[22px] font-700 tracking-tight">局域网快传</h1>
      <span v-if="session" class="row text-xs" :class="state.online ? 'text-ok' : 'text-ink-3'">
        <i class="size-2 rounded-full bg-current" />{{ state.online ? '设备在线' : '等待扫码' }}
      </span>
      <button v-if="session" class="btn-plain ml-auto" @click="stop"><i class="i-lucide-square size-3" />结束快传</button>
    </div>
    <p v-if="error" class="alert-danger">{{ error }}</p>

    <div class="layout">
      <section class="card side">
        <div class="side-visual">
          <div v-if="!session" class="signal">
            <i class="i-lucide-monitor size-17" />
            <i class="i-lucide-smartphone phone" />
            <i class="i-lucide-wifi wifi" />
          </div>
          <img v-else class="qr" :src="session.qr" alt="本次快传二维码" />
        </div>
        <div class="side-body">
          <h2 class="text-[15px] font-650">{{ session ? '用手机相机扫码' : '手机与电脑互传' }}</h2>
          <p class="muted side-desc">连接同一个局域网，无需安装手机 App</p>
          <template v-if="!session">
            <div class="row mt-4 w-full">
              <select v-model="ip" class="field flex-1 min-w-0" aria-label="局域网地址">
                <option v-for="addr in addresses" :key="addr">{{ addr }}</option>
              </select>
              <button class="btn-ghost px-2" title="刷新网络" @click="refresh"><i class="i-lucide-refresh-cw size-4" /></button>
            </div>
            <button class="btn-primary btn-lg w-full mt-3" :disabled="!ip || busy" @click="start">
              <i class="i-lucide-qr-code size-4" />{{ busy ? '正在开启' : '开启快传' }}
            </button>
          </template>
          <template v-else>
            <button class="btn-plain w-full mt-4" @click="copyLink"><i class="i-lucide-copy size-4" />复制传输链接</button>
            <p class="muted link-text" data-selectable :title="session.link">{{ session.link }}</p>
          </template>
        </div>
      </section>

      <section class="card chat">
        <div class="chat-head">
          <i class="i-lucide-messages-square size-4 text-accent" />
          <span class="text-[13px] font-600">对话</span>
          <span class="caption tabular">{{ messages.length }} 条</span>
          <button class="btn-ghost ml-auto h-7 px-2 text-[12px]" :disabled="!session" @click="openDir">
            <i class="i-lucide-folder-open size-3.5" />打开目录
          </button>
        </div>

        <div ref="stream" class="stream">
          <div v-if="!messages.length" class="empty">
            <span class="empty-mark"><i :class="session ? 'i-lucide-messages-square' : 'i-lucide-monitor-smartphone'" class="size-6" /></span>
            <strong>{{ session ? '和手机对话' : '开启快传后开始对话' }}</strong>
            <p class="muted">
              {{ session
                ? '在下方输入文字发送，或点回形针发文件；手机发来的文字与文件也会出现在这里。'
                : '手机扫码后，文字与文件都会出现在这条时间线上。' }}
            </p>
          </div>
          <template v-else>
            <div v-for="m in messages" :key="m.id" class="msg" :class="[m.from === 'pc' ? 'is-pc' : 'is-phone', m.kind, m.preview || '']">
              <template v-if="m.kind === 'text'">
                <div class="bubble text" data-selectable>{{ m.text }}</div>
              </template>
              <template v-else-if="m.preview === 'image'">
                <button class="bubble media image" :title="`预览 ${m.name}`" @click="openImage(m)">
                  <img :src="fileURL(m, true)" :alt="m.name" loading="lazy" />
                  <span class="media-tip"><i class="i-lucide-maximize-2 size-3" />点击预览</span>
                </button>
              </template>
              <template v-else-if="m.preview === 'video'">
                <div class="bubble media video">
                  <video :src="fileURL(m, true)" controls preload="metadata" playsinline />
                </div>
              </template>
              <template v-else-if="m.preview === 'audio'">
                <div class="bubble media audio">
                  <div class="audio-head"><i class="i-lucide-music size-4 flex-none text-accent" /><span class="file-name" :title="m.name">{{ m.name }}</span></div>
                  <audio :src="fileURL(m, true)" controls preload="metadata" />
                </div>
              </template>
              <div v-else class="bubble file">
                <i class="i-lucide-file-text size-5 flex-none text-accent" />
                <div class="min-w-0 flex-1">
                  <div class="file-name" :title="m.name">{{ m.name }}</div>
                  <div class="file-sub tabular">{{ size(m.size) }} · {{ m.from === 'pc' ? '等待手机下载' : '已保存到电脑' }}</div>
                </div>
                <button v-if="m.from === 'pc'" class="file-x" title="停止分享此文件" aria-label="停止分享此文件" @click="update('remove', m.id)">
                  <i class="i-lucide-x size-3.5" />
                </button>
                <i v-else class="i-lucide-check-check size-4 flex-none text-ok" />
              </div>
              <div class="msg-meta">
                <span v-if="m.kind === 'file' && m.preview" class="tabular">{{ size(m.size) }} · </span>{{ m.from === 'pc' ? '电脑' : '手机' }} · {{ time(m.time) }}
                <a v-if="m.kind === 'file' && m.from === 'pc'" class="meta-act" :href="fileURL(m)" :download="m.name"><i class="i-lucide-download size-3" />下载</a>
              </div>
            </div>
          </template>
        </div>

        <footer class="composer">
          <div class="composer-box">
            <textarea
              ref="draft"
              v-model="draft"
              rows="1"
              :maxlength="MAX_TEXT"
              :disabled="!session"
              :placeholder="session ? '输入文字发给手机…' : '开启快传后可发送文字与文件'"
              data-selectable
              @input="resizeDraft"
              @keydown="onDraftKeydown"
            />
            <button class="composer-btn" title="发送文件" aria-label="发送文件" :disabled="!session" @click="update('pick')">
              <i class="i-lucide-paperclip size-4" />
            </button>
            <button class="composer-btn send-btn" title="发送" aria-label="发送" :disabled="!canSend" @click="send">
              <i class="i-lucide-arrow-up size-4" />
            </button>
          </div>
          <div class="composer-hint caption">
            <span>Enter 发送 · Shift + Enter 换行</span>
            <span v-if="draft.length" class="tabular">{{ draft.length }} / {{ MAX_TEXT }}</span>
          </div>
        </footer>
      </section>
    </div>

    <p class="muted flex items-start gap-2 leading-relaxed flex-none">
      <i class="i-lucide-shield-check size-4 flex-none" />仅在可信网络使用。持有链接的设备可收发文字与文件，传输未经加密。离开此页或结束快传会中断传输并使链接失效。
    </p>

    <Lightbox
      v-if="lightboxOpen"
      :images="lightboxImages"
      :index="lightboxIndex"
      :title="lightboxImages[lightboxIndex]?.title || ''"
      @update:index="lightboxIndex = $event"
      @close="lightboxIndex = -1"
    />
  </div>
</template>

<style scoped>
.transfer {
  display: flex;
  flex-direction: column;
  gap: var(--tb-space-3);
  height: 100%;
  min-height: 0;
  width: 100%;
  max-width: 1100px;
  margin: 0 auto;
  container-type: inline-size;
}
.layout {
  display: grid;
  grid-template-columns: minmax(248px, 280px) minmax(0, 1fr);
  gap: var(--tb-space-4);
  flex: 1;
  min-height: 0;
}
.side {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: var(--tb-space-5);
  min-height: 0;
  overflow-y: auto;
}
.side-visual { width: 196px; height: 196px; flex: none; display: grid; place-items: center; }
.signal, .qr { width: 196px; height: 196px; border-radius: var(--tb-radius-md); }
.qr { border: 1px solid var(--tb-line); image-rendering: pixelated; }
.signal {
  display: grid; place-items: center; position: relative;
  color: var(--tb-accent);
  background: repeating-radial-gradient(circle, transparent 0 22px, var(--tb-accent-soft) 23px 24px);
  mask-image: radial-gradient(circle, black 58%, transparent 72%);
}
.phone { position: absolute; width: 36px; height: 44px; left: 124px; top: 95px; }
.wifi { position: absolute; top: 80px; width: 24px; height: 24px; }
.side-body { display: flex; flex-direction: column; align-items: center; width: 100%; margin-top: var(--tb-space-3); text-align: center; }
.side-desc { margin-top: var(--tb-space-1); font-size: 12px; }
.link-text {
  margin-top: var(--tb-space-2);
  width: 100%;
  font-size: 11px;
  line-height: 1.5;
  word-break: break-all;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.chat { display: flex; flex-direction: column; min-height: 0; min-width: 0; }
.chat-head {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--tb-space-2);
  padding: 8px 12px 8px 16px;
  border-bottom: 1px solid var(--tb-line);
}
.stream {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 16px 20px;
}
.empty {
  margin: auto;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  max-width: 320px;
  padding: 20px;
  text-align: center;
}
.empty strong { font-size: 13px; font-weight: 600; color: var(--tb-ink-1); }
.empty p { font-size: 12px; line-height: 1.6; }
.empty-mark {
  display: grid; width: 48px; height: 48px; place-items: center;
  border-radius: var(--tb-radius-md);
  color: var(--tb-accent);
  background: var(--tb-accent-soft);
}

.msg { display: flex; flex-direction: column; max-width: min(78%, 560px); min-width: 0; }
.msg.is-pc { align-self: flex-end; align-items: flex-end; }
.msg.is-phone { align-self: flex-start; align-items: flex-start; }
.bubble {
  max-width: 100%;
  min-width: 0;
  padding: 9px 12px;
  border-radius: 12px;
  font-size: 13px;
  line-height: 1.6;
}
.bubble.text { white-space: pre-wrap; overflow-wrap: anywhere; }
.is-pc .bubble.text { color: #fff; background: var(--tb-accent); border-bottom-right-radius: 4px; }
.is-phone .bubble.text { color: var(--tb-ink-1); background: var(--tb-surface-sunken); border-bottom-left-radius: 4px; }
.bubble.file {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 210px;
  border: 1px solid var(--tb-line);
  background: var(--tb-surface-raised);
  border-radius: 12px;
}
.is-pc .bubble.file { border-bottom-right-radius: 4px; }
.is-phone .bubble.file { border-bottom-left-radius: 4px; }
.bubble.media {
  padding: 0;
  border: 1px solid var(--tb-line);
  background: var(--tb-surface-sunken);
  border-radius: 12px;
  overflow: hidden;
  line-height: 0;
}
.is-pc .bubble.media { border-bottom-right-radius: 4px; }
.is-phone .bubble.media { border-bottom-left-radius: 4px; }
.bubble.media.image { position: relative; display: block; padding: 0; cursor: zoom-in; }
.bubble.media.image img {
  display: block;
  max-width: 240px;
  max-height: 240px;
  width: auto;
  height: auto;
  object-fit: contain;
}
.media-tip {
  position: absolute;
  right: 6px;
  bottom: 6px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 22px;
  padding: 0 7px;
  border-radius: 999px;
  background: rgba(8, 10, 14, 0.62);
  color: #fff;
  font-size: 11px;
  line-height: 1;
  opacity: 0;
  transition: opacity var(--m-micro);
  pointer-events: none;
}
.bubble.media.image:hover .media-tip,
.bubble.media.image:focus-visible .media-tip { opacity: 1; }
.bubble.media.video video {
  display: block;
  max-width: 280px;
  max-height: 320px;
  width: auto;
  height: auto;
  background: #000;
}
.bubble.media.audio {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 248px;
  max-width: 100%;
  padding: 10px 12px;
  background: var(--tb-surface-raised);
  line-height: 1.4;
}
.audio-head { display: flex; align-items: center; gap: 8px; min-width: 0; }
.bubble.media.audio audio { width: 100%; height: 32px; }
.meta-act {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  margin-left: 8px;
  color: var(--tb-ink-3);
  transition: color var(--m-micro);
}
.meta-act:hover { color: var(--tb-accent); }
.file-name {
  font-size: 13px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--tb-ink-1);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.file-sub { margin-top: 2px; font-size: 11px; color: var(--tb-ink-3); }
.file-x {
  display: grid; width: 24px; height: 24px; flex: none; place-items: center;
  border-radius: 6px; color: var(--tb-ink-4);
  transition: background-color var(--m-micro), color var(--m-micro);
}
.file-x:hover { color: var(--tb-danger); background: var(--tb-danger-soft); }
.msg-meta { margin-top: 4px; font-size: 11px; color: var(--tb-ink-4); }

.composer { flex: none; padding: 12px 16px 12px; border-top: 1px solid var(--tb-line); }
.composer-box {
  display: flex;
  align-items: flex-end;
  gap: 6px;
  padding: 6px 6px 6px 12px;
  border: 1px solid var(--tb-line-strong);
  border-radius: var(--tb-radius-md);
  background: var(--tb-surface-raised);
  transition: border-color var(--m-standard), box-shadow var(--m-standard);
}
.composer-box:focus-within { border-color: var(--tb-accent); box-shadow: var(--tb-focus); }
.composer-box textarea {
  flex: 1;
  min-width: 0;
  padding: 5px 0;
  border: none;
  outline: none;
  resize: none;
  background: transparent;
  color: var(--tb-ink-1);
  font-family: inherit;
  font-size: 13px;
  line-height: 1.55;
  max-height: 120px;
}
.composer-box textarea::placeholder { color: var(--tb-ink-4); }
.composer-box textarea:disabled { cursor: default; }
.composer-btn {
  display: grid; width: 30px; height: 30px; flex: none; place-items: center;
  border-radius: 8px;
  color: var(--tb-ink-3);
  transition: background-color var(--m-micro), color var(--m-micro), opacity var(--m-micro);
}
.composer-btn:hover:not(:disabled) { background: var(--tb-surface-sunken); color: var(--tb-ink-1); }
.composer-btn:disabled { opacity: 0.4; cursor: not-allowed; }
.send-btn { color: #fff; background: var(--tb-accent); }
.send-btn:hover:not(:disabled) { color: #fff; background: var(--tb-accent-hover); }
.composer-hint { display: flex; justify-content: space-between; gap: 12px; margin-top: 6px; }

@container (max-width: 660px) {
  .layout { grid-template-columns: 1fr; grid-template-rows: auto minmax(0, 1fr); }
  .side { flex-direction: row; align-items: center; gap: 14px; padding: 14px; overflow: visible; }
  .side-visual { width: 132px; height: 132px; overflow: hidden; }
  .signal, .qr { width: 132px; height: 132px; }
  .signal { transform: scale(0.673); transform-origin: top left; width: 196px; height: 196px; }
  .side-body { align-items: flex-start; text-align: left; margin-top: 0; min-width: 0; flex: 1; }
  .side-body .mt-4 { margin-top: 10px; }
  .side-body .mt-3 { margin-top: 8px; }
  .stream { padding: 14px 14px; }
  .msg { max-width: 88%; }
  .composer { padding: 10px 12px; }
}
</style>
