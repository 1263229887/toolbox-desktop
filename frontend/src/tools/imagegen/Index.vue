<script setup>
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import Lightbox from '@/components/Lightbox.vue'
import ctx from '@/services/ctx'
import { toast } from '@/services/toast'
import { BACKGROUNDS, EDIT_SUGGESTIONS, FORMATS, MODEL_HINTS, QUALITIES, RATIOS, STYLE_PRESETS, computeSize } from './presets'
import { gallery, galleryLoaded, metaLine, prependItems, removeItem, thumbOf } from './state'

const props = defineProps({ ctx: { type: Object, default: null } })
const api = props.ctx || ctx

// ---- 连接与模型 ----
const settings = ref(null)
const models = ref([])
const modelsState = ref('idle') // idle | loading | ready | error
const modelTouched = ref(false)

// ---- 创作参数（偏好走本地，不经 Go 设置） ----
const Prefs_KEY = 'toolbox-imagegen-prefs'
function loadPrefs() {
  try {
    return JSON.parse(localStorage.getItem(Prefs_KEY) || '{}') || {}
  } catch {
    return {}
  }
}
const prefs = loadPrefs()
const promptInput = useTemplateRef('promptInput')
const canvas = useTemplateRef('canvas')
const prompt = ref(prefs.prompt || '')
const ratio = ref(prefs.ratio || '1:1')
const resolution = ref(prefs.resolution || '1K')
const quality = ref(prefs.quality || 'low')
const format = ref(prefs.background === 'transparent' && prefs.format === 'jpeg' ? 'png' : prefs.format || 'png')
const background = ref(prefs.background || 'auto')
const quantity = ref(Number(prefs.quantity) || 1)
const model = ref(prefs.model || '')

const sizeInfo = computed(() => computeSize(ratio.value, resolution.value))
const isConfigured = computed(() => Boolean(settings.value?.imagegenBaseUrl && settings.value?.imagegenApiKey))
const modelHint = computed(() => MODEL_HINTS[model.value] || '')

// ---- 参考图（图生图）----
const refs = ref([]) // [{ id, name, previewUrl, dataUrl, bytes }]
const refInput = useTemplateRef('refInput')
const dragOver = ref(false)
const REF_MAX = 4
const REF_BYTES = 10 * 1024 * 1024
const hasRefs = computed(() => refs.value.length > 0)

function savePrefs() {
  try {
    localStorage.setItem(Prefs_KEY, JSON.stringify({
      prompt: prompt.value, ratio: ratio.value, resolution: resolution.value,
      quality: quality.value, format: format.value, background: background.value,
      quantity: quantity.value, model: model.value,
    }))
  } catch {}
}

// ---- 生成 ----
const generating = ref(false)
const showAnimation = ref(false)
const genSeconds = ref(0)
const genError = ref('')
const pendingCount = ref(0)
let genClock = null

const canGenerate = computed(() => !generating.value && prompt.value.trim().length > 0)

// ---- 画廊与灯箱 ----
const historyOpen = ref(false)
const selected = ref(0)
const current = computed(() => gallery.value[selected.value] || gallery.value[0])
const previewIdx = ref(-1)
const previewItem = computed(() => (previewIdx.value >= 0 ? gallery.value[previewIdx.value] : null))
const lightboxImages = computed(() => gallery.value.map((g) => ({ url: g.url, id: g.id })))

// ---- 弹层小菜单（另存/删除/以此作参考）----
const menuFor = ref(null) // item id
const confirmDeleteId = ref(null)
let confirmTimer = null

function applyStyle(suffix) {
  const base = prompt.value.trim()
  prompt.value = base ? `${base}${suffix}` : suffix.replace(/^，/, '')
  savePrefs()
}

function applySuggestion(text) {
  prompt.value = text
  savePrefs()
}

async function loadSettings() {
  settings.value = await api.call('settings:get').catch(() => null)
  const savedModel = settings.value?.imagegenModel || ''
  if (!modelTouched.value && savedModel) model.value = savedModel
  if (!model.value && savedModel) model.value = savedModel
}

async function loadModels(force = false) {
  if (!isConfigured.value) {
    modelsState.value = 'idle'
    return
  }
  if (modelsState.value === 'ready' && !force) return
  modelsState.value = 'loading'
  try {
    const data = await api.call('imagegen:models')
    models.value = data.models || []
    if (data.current && !modelTouched.value) model.value = data.current
    if (!model.value && models.value.length) model.value = models.value[0]
    if (model.value === 'gpt-image-2.6-flare' && models.value.includes('gpt-image-2.6-flare')) {
      // 默认就用 flare，不必动
    }
    modelsState.value = 'ready'
    savePrefs()
  } catch (e) {
    modelsState.value = 'error'
    toast(e.message || '获取模型列表失败', 'danger')
  }
}

async function loadGallery() {
  try {
    const data = await api.call('imagegen:list')
    gallery.value = data.items || []
  } catch {
    gallery.value = []
  }
  galleryLoaded.value = true
}

function onModelChange(v) {
  modelTouched.value = true
  model.value = v
  savePrefs()
  // 模型选择只影响下一次请求，不触发任何已生成结果的变化
  api.call('settings:set', { imagegenModel: v }).catch(() => {})
}

// ---- 参考图处理 ----
function fileToDataUrl(file) {
  return new Promise((resolve, reject) => {
    const r = new FileReader()
    r.onload = () => resolve(String(r.result || ''))
    r.onerror = () => reject(new Error('读取参考图失败'))
    r.readAsDataURL(file)
  })
}

async function addRefFiles(fileList) {
  const files = [...fileList]
  if (!files.length) return toast('未收到图片文件，请复制图片后粘贴', 'warn')
  const room = REF_MAX - refs.value.length
  if (room <= 0) {
    toast(`最多 ${REF_MAX} 张参考图`, 'warn')
    return
  }
  const picked = files.slice(0, room)
  for (const file of picked) {
    if (file.size > REF_BYTES) {
      toast(`「${file.name}」超过 10MB，已跳过`, 'warn')
      continue
    }
    const dataUrl = await fileToDataUrl(file).catch(() => '')
    if (!dataUrl) {
      toast('读取参考图失败，请尝试复制后粘贴', 'warn')
      continue
    }
    const payload = dataUrl.split(',')[1] || ''
    const header = atob(payload.slice(0, 16))
    const type = header.startsWith('\xff\xd8\xff') ? 'jpeg'
      : header.startsWith('\x89PNG') ? 'png'
      : header.startsWith('RIFF') && header.slice(8) === 'WEBP' ? 'webp' : ''
    if (!type) {
      toast('无法识别图片内容，请导出为 JPG、PNG 或 WebP', 'warn')
      continue
    }
    addReference({ name: file.name, dataUrl: `data:image/${type};base64,${payload}` })
  }
  if (files.length > room) toast(`最多 ${REF_MAX} 张参考图，已取前 ${room} 张`, 'warn')
}

function addReference({ error, name, dataUrl }) {
  if (error) return toast(error, 'warn')
  if (refs.value.length >= REF_MAX) return toast(`最多 ${REF_MAX} 张参考图`, 'warn')
  refs.value.push({ id: Math.random().toString(36), name, previewUrl: dataUrl, dataUrl })
}

function onPaste(e) {
  const files = [...(e.clipboardData?.files || [])].filter(file => file.type.startsWith('image/'))
  if (!files.length) return
  e.preventDefault()
  addRefFiles(files)
}

function removeRef(id) {
  refs.value = refs.value.filter((r) => r.id !== id)
}

function onRefInput(e) {
  addRefFiles(e.target.files || [])
  e.target.value = ''
}

function onDrop(e) {
  dragOver.value = false
  addRefFiles(e.dataTransfer?.files || [])
}

function onDragOver(e) {
  e.preventDefault()
  dragOver.value = true
}

function onDragLeave() {
  dragOver.value = false
}

// 把一张已生成图设为参考图：拉原图转 data URL（同源本地地址，可直接 fetch）
async function useAsReference(item) {
  menuFor.value = null
  if (refs.value.length >= REF_MAX) {
    toast(`最多 ${REF_MAX} 张参考图`, 'warn')
    return
  }
  try {
    const blob = await fetch(item.url).then((r) => r.blob())
    if (blob.size > REF_BYTES) {
      toast('这张图超过 10MB，无法作参考图', 'warn')
      return
    }
    const dataUrl = await fileToDataUrl(blob)
    refs.value.push({
      id: `gen-${item.id}-${Date.now()}`,
      name: item.id,
      previewUrl: dataUrl,
      dataUrl,
      bytes: blob.size,
    })
    promptInput.value?.focus()
    toast('已设为参考图，写好指令后重新生成', 'ok')
  } catch {
    toast('读取这张图失败，无法设为参考图', 'danger')
  }
}

// ---- 生成主流程 ----
function startClock() {
  genSeconds.value = 0
  clearInterval(genClock)
  genClock = setInterval(() => { genSeconds.value++ }, 1000)
}
function stopClock() {
  clearInterval(genClock)
  genClock = null
}

async function generate() {
  if (!canGenerate.value) return
  if (!isConfigured.value) {
    genError.value = '还没配置生图服务：请先到「设置 → AI 生图」填写访问地址与 API 密钥'
    return
  }
  showAnimation.value = true
  canvas.value?.scrollIntoView({ block: 'nearest' })
  generating.value = true
  genError.value = ''
  pendingCount.value = quantity.value
  startClock()
  savePrefs()
  try {
    const request = {
      model: model.value || 'gpt-image-2.6-flare',
      prompt: prompt.value.trim(),
      size: sizeInfo.value.size,
      quality: quality.value,
      outputFormat: format.value,
      background: background.value,
      quantity: quantity.value,
      images: refs.value.map((r) => ({ name: r.name, data: r.dataUrl })),
    }
    const data = await api.call('imagegen:generate', request)
    const items = (data.items || []).map((it) => ({
      ...it,
      prompt: request.prompt,
      model: request.model,
      format: request.outputFormat,
      size: request.size,
      quality: request.quality,
      createdAt: it.createdAt || Date.now(),
    }))
    prependItems(items)
    selected.value = 0
    historyOpen.value = false
    canvas.value?.scrollIntoView({ block: 'nearest' })
    toast(`已生成 ${items.length} 张`, 'ok')
  } catch (e) {
    genError.value = e.message || '生成失败'
  } finally {
    generating.value = false
    showAnimation.value = false
    pendingCount.value = 0
    stopClock()
  }
}

// ---- 画廊操作 ----

function openPreview(index) {
  previewIdx.value = index
}

function reusePrompt(item) {
  prompt.value = item.prompt
  promptInput.value?.focus()
  menuFor.value = null
  savePrefs()
  toast('提示词已回填到左侧，调整后重新生成', 'ok')
}

async function saveOne(item) {
  menuFor.value = null
  try {
    const data = await api.call('imagegen:save', { name: item.id })
    if (data?.saved) toast(`已保存到 ${data.path}`, 'ok')
  } catch (e) {
    toast(e.message || '保存失败', 'danger')
  }
}

async function downloadOne(url) {
  // 灯箱的「下载这张」：本地原图直接触发浏览器下载
  const item = gallery.value.find((g) => g.url === url)
  if (item) return saveOne(item)
  const a = document.createElement('a')
  a.href = url
  a.download = ''
  a.click()
}

async function removeOne(item) {
  // 宿主 WebView 没有 window.confirm（调用即无反应），两次点击确认：第一次只进待确认态
  if (confirmDeleteId.value !== item.id) {
    confirmDeleteId.value = item.id
    clearTimeout(confirmTimer)
    confirmTimer = setTimeout(() => { confirmDeleteId.value = null }, 5000)
    return
  }
  confirmDeleteId.value = null
  clearTimeout(confirmTimer)
  menuFor.value = null
  try {
    await api.call('imagegen:delete', { name: item.id })
    removeItem(item.id)
    selected.value = Math.min(selected.value, Math.max(0, gallery.value.length - 1))
    if (previewIdx.value >= gallery.value.length) previewIdx.value = -1
    toast('已删除', 'ok')
  } catch (e) {
    toast(e.message || '删除失败', 'danger')
  }
}

function toggleMenu(id, e) {
  e?.stopPropagation()
  menuFor.value = menuFor.value === id ? null : id
}

function onDocClick() {
  menuFor.value = null
}

function formatTime(ts) {
  if (!ts) return ''
  const d = new Date(ts)
  const pad = (n) => String(n).padStart(2, '0')
  return `${d.getMonth() + 1}月${d.getDate()}日 ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

let offDrop
onMounted(async () => {
  offDrop = api.on('imagegen:drop', addReference)
  document.addEventListener('paste', onPaste)
  document.addEventListener('click', onDocClick)
  await loadSettings()
  if (!model.value) model.value = settings.value?.imagegenModel || 'gpt-image-2.6-flare'
  loadModels()
  loadGallery()
})

onBeforeUnmount(() => {
  offDrop?.()
  document.removeEventListener('paste', onPaste)
  document.removeEventListener('click', onDocClick)
  stopClock()
})
</script>

<template>
  <div id="imagegen-drop" data-file-drop-target class="imggen-page" @dragover="onDragOver" @dragleave="onDragLeave" @drop.prevent="onDrop">
    <!-- 左：控制台 -->
    <aside class="console">
      <div class="console-scroll">
        <section class="ctl-block">
          <div class="ctl-head">
            <span class="ctl-title">图片描述</span>
            <span v-if="hasRefs" class="ctl-mode">参考图编辑</span>
            <span v-else class="ctl-mode is-plain">文本生图</span>
          </div>
          <textarea
            ref="promptInput"
            v-model="prompt"
            class="prompt-box"
            rows="3"
            :placeholder="hasRefs ? '描述要修改的部分，以及希望保留的细节' : '描述主体、场景和光线…'"
            data-selectable
            @input="savePrefs"
            @keydown.ctrl.enter.prevent="generate"
            @keydown.meta.enter.prevent="generate"
          />
          <details>
            <summary><span class="i-lucide-palette size-4" />添加风格<span class="caption ml-auto">{{ prompt.length }} 字</span></summary>
            <div class="style-row" aria-label="风格预设">
              <button
                v-for="s in STYLE_PRESETS"
                :key="s.id"
                type="button"
                class="style-chip"
                :title="`把「${s.label}」拼到提示词后面`"
                @click="applyStyle(s.suffix)"
              >{{ s.label }}</button>
            </div>
          </details>
          <div v-if="hasRefs" class="suggest-row">
            <span class="caption flex-none">常用改法</span>
            <button
              v-for="(t, i) in EDIT_SUGGESTIONS"
              :key="i"
              type="button"
              class="suggest-chip"
              @click="applySuggestion(t)"
            >{{ t }}</button>
          </div>
          <button
            type="button"
            class="ref-drop"
            :class="{ 'is-over': dragOver }"
            aria-label="添加参考图"
            @click="refInput?.click()"
            title="PNG / JPG / WEBP，每张最多 10 MB"
          >
            <span class="i-lucide-image-plus size-5" />
            <span class="ref-drop-text">拖入、粘贴或添加参考图</span>
            <span class="caption ml-auto">{{ refs.length }} / {{ REF_MAX }}</span>
          </button>
          <input ref="refInput" type="file" accept="image/png,image/jpeg,image/webp" multiple class="hidden" @change="onRefInput" />
          <ul v-if="refs.length" class="ref-list">
            <li v-for="r in refs" :key="r.id" class="ref-item">
              <img :src="r.previewUrl" :alt="r.name" />
              <span class="ref-name" :title="r.name">{{ r.name }}</span>
              <button type="button" class="ref-del" :aria-label="`移除 ${r.name}`" @click.stop="removeRef(r.id)">
                <span class="i-lucide-x size-3.5" />
              </button>
            </li>
          </ul>
        </section>

        <section class="ctl-block">
          <div class="ctl-head">
            <span class="ctl-title">模型</span>
            <button
              v-if="isConfigured"
              type="button"
              class="mini-link"
              :disabled="modelsState === 'loading'"
              @click="loadModels(true)"
            >
              <span v-if="modelsState === 'loading'" class="i-lucide-loader-circle size-3 animate-spin" />
              <span v-else class="i-lucide-refresh-cw size-3" />
              刷新
            </button>
          </div>
          <template v-if="!isConfigured">
            <div class="config-alert">
              <span class="i-lucide-key-round size-4 flex-none" />
              <span>还没配置生图服务。去<a href="#/settings">设置 → AI 生图</a>填地址与密钥，再回来出图。</span>
            </div>
          </template>
          <template v-else>
            <select aria-label="生图模型" class="model-select" :value="model" :disabled="modelsState === 'loading'" @change="onModelChange($event.target.value)">
              <option v-for="m in models" :key="m" :value="m">{{ m }}</option>
              <option v-if="!models.includes(model)" :value="model">{{ model || 'gpt-image-2.6-flare' }}</option>
            </select>
            <p v-if="modelHint" class="caption mt-1">{{ modelHint }}</p>
            <p v-else-if="modelsState === 'error'" class="caption mt-1 text-danger">模型列表获取失败，仍可用当前模型出图；点「刷新」重试。</p>
          </template>
        </section>

        <section class="ctl-block">
          <div class="ctl-head"><span class="ctl-title">比例</span><span class="caption tabular">{{ sizeInfo.size }}</span></div>
          <div class="seg-grid seg-ratio" role="radiogroup" aria-label="比例">
            <button
              v-for="r in RATIOS"
              :key="r.id"
              type="button"
              class="seg-btn"
              :class="{ 'is-on': ratio === r.id }"
              :aria-checked="ratio === r.id"
              role="radio"
              @click="ratio = r.id; savePrefs()"
            >
              <span class="shape" :style="{ width: 14 * r.w / Math.max(r.w, r.h) + 'px', height: 14 * r.h / Math.max(r.w, r.h) + 'px' }" />
              {{ r.label }}
            </button>
          </div>
          <div class="setting">
            <span>清晰度</span>
            <div class="choices">
              <button v-for="res in ['1K', '2K', '4K']" :key="res" :aria-pressed="resolution === res" @click="resolution = res; savePrefs()">{{ res }}</button>
            </div>
          </div>
          <div class="setting">
            <span>数量</span>
            <div class="choices">
              <button v-for="n in 4" :key="n" :aria-pressed="quantity === n" @click="quantity = n; savePrefs()">{{ n }}</button>
            </div>
          </div>
        </section>

        <details class="output" @toggle="$event.target.open && $event.target.scrollIntoView({ block: 'nearest' })">
          <summary>输出设置<span class="caption ml-auto">{{ QUALITIES.find(q => q.value === quality)?.label }} · {{ format.toUpperCase() }} · {{ BACKGROUNDS.find(b => b.value === background)?.label }}</span></summary>
          <div class="setting">
            <span>质量</span>
            <div class="choices">
              <button v-for="q in QUALITIES" :key="q.value" :aria-pressed="quality === q.value" @click="quality = q.value; savePrefs()">{{ q.label }}</button>
            </div>
          </div>
          <div class="setting">
            <span>格式</span>
            <div class="choices">
              <button v-for="f in FORMATS" :key="f.value" :disabled="f.value === 'jpeg' && background === 'transparent'" :aria-pressed="format === f.value" @click="format = f.value; savePrefs()">{{ f.label }}</button>
            </div>
          </div>
          <div class="setting">
            <span>背景</span>
            <div class="choices">
              <button v-for="b in BACKGROUNDS" :key="b.value" :aria-pressed="background === b.value" @click="background = b.value; if (background === 'transparent' && format === 'jpeg') format = 'png'; savePrefs()">{{ b.label }}</button>
            </div>
          </div>
          <p v-if="background === 'transparent'" class="caption mt-2">透明背景仅支持 PNG 和 WEBP</p>
        </details>
      </div>

      <div class="console-foot">
        <Transition name="tip">
          <div v-if="genError" class="alert-danger gen-error" role="alert">
            <span class="i-lucide-circle-alert size-4 flex-none" />
            <span class="min-w-0 data-selectable">{{ genError }}</span>
          </div>
        </Transition>
        <button class="gen-btn" :class="{ working: generating }" :disabled="!canGenerate" @click="generate">
          <span v-if="generating" class="i-lucide-loader-circle size-4 animate-spin" />
          <span v-else class="i-lucide-sparkles size-4" />
          <span>{{ generating ? `生成中 · 已等待 ${genSeconds} 秒` : (hasRefs ? '参考图生成' : '生成图片') + ' · ' + quantity + ' 张' }}</span>
        </button>
        <p class="caption text-center">{{ sizeInfo.size }} · {{ format.toUpperCase() }}　⌘ / Ctrl + Enter</p>
      </div>
    </aside>

    <!-- 右：画布 -->
    <section ref="canvas" class="canvas">
      <div class="canvas-head" :class="{ working: generating }">
        <span class="canvas-title">{{ generating && (showAnimation || !gallery.length) ? '生成中' : historyOpen ? '生成历史' : selected ? '作品预览' : '最新结果' }}</span>
        <template v-if="gallery.length > 1 && !historyOpen && !(generating && showAnimation)">
          <button class="g-act" aria-label="上一张" :disabled="!selected" @click="selected--"><span class="i-lucide-chevron-left size-4" /></button>
          <span class="caption tabular">{{ selected + 1 }} / {{ gallery.length }}</span>
          <button class="g-act" aria-label="下一张" :disabled="selected >= gallery.length - 1" @click="selected++"><span class="i-lucide-chevron-right size-4" /></button>
        </template>
        <span class="flex-1" />
        <button v-if="generating && gallery.length" class="g-act gen-live" :title="showAnimation ? '返回预览' : '查看生成动画'" :aria-pressed="showAnimation" @click="showAnimation = !showAnimation; historyOpen = false">
          <span class="pulse" aria-hidden="true"><i v-for="n in 5" :key="n" :style="{ animationDelay: -n * 0.24 + 's' }" /></span>
          {{ showAnimation ? '返回预览' : '生成中 · ' + genSeconds + ' 秒' }}
        </button>
        <button v-if="gallery.length" class="g-act history" @click="historyOpen = showAnimation || !historyOpen; showAnimation = false">
          <span class="i-lucide-history size-4" />{{ historyOpen && !showAnimation ? '返回大图' : '历史记录' }}
        </button>
      </div>

      <div class="canvas-scroll">
        <div v-if="generating && (showAnimation || !gallery.length)" class="canvas-empty waiting" role="status">
          <div class="gen-stage" aria-hidden="true">
            <svg viewBox="-150 -150 300 300">
              <defs>
                <linearGradient id="orbit-color" x2="1" y2="1">
                  <stop stop-color="#57fff1" />
                  <stop offset=".52" stop-color="#59b7ff" stop-opacity=".26" />
                  <stop offset="1" stop-color="#aa85ff" />
                </linearGradient>
              </defs>
              <g class="orbits" fill="none" stroke="url(#orbit-color)">
                <g v-for="n in 3" :key="n" :transform="'rotate(' + n * 120 + ')'">
                  <path v-for="i in 24" :key="i" stroke-width=".75"
                    :d="`M 0 -48 C ${68 + i * 3} -48 ${75.57 + i * 1.5} ${82.89 + i * 2.598} 41.57 24`" />
                </g>
              </g>
              <g class="inner" fill="none" stroke="url(#orbit-color)" stroke-width=".65">
                <ellipse v-for="n in 18" :key="n" rx="70" ry="34" :transform="'rotate(' + n * 10 + ')'" />
              </g>
              <g class="particles" fill="#a5fff8">
                <circle v-for="n in 120" :key="n" :cx="66 + n * 19 % 80" cy="0" :r=".25 + n % 6 * .15" :opacity="1 - n % 7 / 9" :transform="'rotate(' + n * 137.5 + ')'" />
              </g>
              <g class="comets" fill="none" stroke-linecap="round">
                <path d="M -114 0 A 114 114 0 0 1 -57 -98.73" stroke="url(#orbit-color)" />
                <circle cx="-114" r="1.8" fill="#abfff9" />
                <path d="M 114 0 A 114 114 0 0 1 57 98.73" stroke="url(#orbit-color)" />
                <circle cx="114" r="1.8" fill="#cebaff" />
              </g>
            </svg>
          </div>
          <p class="canvas-empty-title">正在生成 {{ pendingCount }} 张图片</p>
          <p class="caption tabular" aria-live="off">已等待 {{ genSeconds }} 秒</p>
        </div>

        <div v-else-if="!gallery.length" class="canvas-empty">
          <span class="empty-mark"><span class="i-lucide-image-plus size-5" /></span>
          <p class="canvas-empty-title">从一段描述开始</p>
          <p class="caption">也可以把图片拖到这里，描述你想改的地方</p>
          <div class="empty-suggest">
            <span class="caption">试试</span>
            <button type="button" class="suggest-chip" @click="applySuggestion('一只戴墨镜的柴犬，站在都市霓虹街道，电影感光线')">朋克柴犬</button>
            <button type="button" class="suggest-chip" @click="applySuggestion('极简产品图：一只陶瓷水杯放在纯白背景上，柔和阴影')">产品图</button>
            <button type="button" class="suggest-chip" @click="applySuggestion('一张信息图海报：用图标和短句介绍四季养生要点')">信息图</button>
          </div>
        </div>

        <ul v-else-if="historyOpen" class="gallery-grid">
          <li v-for="(item, idx) in gallery" :key="item.id">
            <button class="g-thumb" :title="item.prompt || item.id" @click="selected = idx; historyOpen = false">
              <img :src="thumbOf(item)" :alt="item.prompt || item.id" loading="lazy" />
              <span v-if="item.createdAt" class="g-prompt">{{ formatTime(item.createdAt) }}</span>
            </button>
          </li>
        </ul>
        <div v-else class="result">
            <button class="full-image" aria-label="放大查看" @click="openPreview(selected)">
              <img :src="current.url" :alt="current.prompt || current.id" />
            </button>
            <div class="g-meta">
              <span class="caption tabular truncate" :title="metaLine(current)">{{ metaLine(current) }}</span>
              <span v-if="current.createdAt" class="caption tabular flex-none">{{ formatTime(current.createdAt) }}</span>
            </div>
            <div class="g-actions">
              <button type="button" class="g-act" title="以此作参考图再改一版" @click.stop="useAsReference(current)">
                <span class="i-lucide-copy size-3.5" />作参考
              </button>
              <button type="button" class="g-act" :disabled="!current.prompt" :title="current.prompt || '这张图没有保存提示词'" @click.stop="reusePrompt(current)">
                <span class="i-lucide-rotate-ccw size-3.5" />复用提示词
              </button>
              <button class="g-act ml-auto" @click="saveOne(current)"><span class="i-lucide-download size-3.5" />另存为</button>
              <span class="relative">
                <button
                  type="button"
                  class="g-act g-act-icon"
                  aria-label="更多操作"
                  :aria-expanded="menuFor === current.id"
                  @click.stop="toggleMenu(current.id, $event)"
                >
                  <span class="i-lucide-ellipsis size-4" />
                </button>
                <span v-if="menuFor === current.id" class="g-menu" role="menu" @click.stop>
                  <button type="button" role="menuitem" :class="{ 'is-danger': confirmDeleteId === current.id }" @click="removeOne(current)">
                    <span class="i-lucide-trash-2 size-3.5" />{{ confirmDeleteId === current.id ? '再点一次确认删除' : '删除' }}
                  </button>
                </span>
              </span>
            </div>
        </div>
      </div>
    </section>

    <Lightbox
      v-if="previewItem"
      :images="lightboxImages"
      :index="previewIdx"
      :title="previewItem.prompt || previewItem.id"
      :on-download-one="downloadOne"
      @update:index="previewIdx = $event"
      @close="previewIdx = -1"
    />
  </div>
</template>

<style scoped>
/* 布局：左控制台定宽、右画布深色竞技场。
   画布深色是功能豁免（与终端、休息屏同理）：图片本身就是内容，
   浅色底会让白图边缘消失、彩图发飘；文字与控件仍走外壳语义色，
   只有画布舞台用固定暗面令牌，两套主题下都不变。 */
.imggen-page {
  --console-w: clamp(286px, 27vw, 332px);
  display: flex;
  height: 100%;
  min-height: 0;
  gap: 0;
  border: 1px solid var(--tb-line);
  border-radius: var(--tb-radius-md);
  overflow: hidden;
  background: var(--tb-surface-raised);
}
.console {
  display: flex;
  width: var(--console-w);
  flex: none;
  flex-direction: column;
  min-height: 0;
  border-right: 1px solid var(--tb-line);
  background: var(--tb-surface-raised);
}
.console-scroll {
  min-height: 0;
  flex: 1;
  overflow-y: auto;
  padding: 16px 16px 8px;
}
.ctl-block { padding-bottom: 12px; margin-bottom: 12px; border-bottom: 1px solid var(--tb-line); }
.ctl-block:last-child { border-bottom: none; margin-bottom: 4px; }
.ctl-head { display: flex; align-items: center; gap: 8px; margin-bottom: 10px; }
.ctl-title { font-size: var(--tb-fs-secondary); font-weight: 600; color: var(--tb-ink-2); }
.ctl-mode { font-size: var(--tb-fs-caption); color: var(--tb-accent); font-weight: 600; }
.ctl-mode.is-plain { color: var(--tb-ink-4); font-weight: 500; }
summary, .setting { display: flex; align-items: center; gap: 8px; font-size: 12px; color: var(--tb-ink-2); }
summary { cursor: pointer; min-height: 32px; font-weight: 600; }
summary::-webkit-details-marker { display: none; }
summary::after { content: ''; width: 6px; height: 6px; border: solid currentColor; border-width: 0 1.5px 1.5px 0; transform: rotate(45deg); margin: 0 4px 3px; }
details[open] summary::after { transform: rotate(225deg); margin-top: 6px; }
.output { padding-bottom: 10px; }
.setting { margin-top: 10px; }
.setting > span { width: 40px; }
.choices { display: flex; flex: 1; padding: 3px; border-radius: 8px; background: var(--tb-surface-sunken); }
.choices button { flex: 1; height: 26px; border-radius: 6px; font-size: 11px; white-space: nowrap; }
.choices button:hover, summary:hover { color: var(--tb-accent); }
.choices button:disabled { opacity: .4; cursor: not-allowed; }
.choices [aria-pressed=true] { background: var(--tb-surface-raised); color: var(--tb-accent); font-weight: 650; box-shadow: 0 1px 4px #12223a24; }
.model-select {
  appearance: none;
  -webkit-appearance: none;
  width: 100%;
  height: 35px;
  padding: 0 30px 0 10px;
  border: 1px solid var(--tb-line);
  border-radius: 8px;
  font-size: 13px;
  color: var(--tb-ink-1);
  background: var(--tb-surface-sunken) url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='16' height='16' viewBox='0 0 16 16'%3E%3Cpath d='M4 6l4 4 4-4' fill='none' stroke='%23808ca0' stroke-width='1.6' stroke-linecap='round'/%3E%3C/svg%3E") no-repeat right 10px center;
}
.model-select:hover { border-color: var(--tb-accent); }
.shape { border: 1.3px solid currentColor; border-radius: 2px; }
.mini-link { display: inline-flex; align-items: center; gap: 4px; margin-left: auto; font-size: var(--tb-fs-caption); color: var(--tb-ink-3); transition: color var(--m-micro); }
.mini-link:hover:not(:disabled) { color: var(--tb-accent); }
.mini-link:disabled { opacity: .5; }

.prompt-box {
  width: 100%;
  resize: vertical;
  min-height: 84px;
  padding: 10px 11px;
  border: 1px solid var(--tb-line-strong);
  border-radius: var(--tb-radius-sm);
  background: var(--tb-surface-raised);
  font-size: var(--tb-fs-body);
  line-height: 1.6;
  color: var(--tb-ink-1);
  transition: border-color var(--m-standard), box-shadow var(--m-standard);
}
.prompt-box:hover { border-color: var(--tb-ink-4); }
.prompt-box:focus { border-color: var(--tb-accent); box-shadow: var(--tb-focus); outline: none; }
.prompt-box::placeholder { color: var(--tb-ink-4); }
.style-row { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 10px; }
.style-chip, .suggest-chip {
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--tb-line);
  border-radius: 999px;
  background: var(--tb-surface-raised);
  font-size: var(--tb-fs-caption);
  color: var(--tb-ink-2);
  transition: border-color var(--m-micro), color var(--m-micro), background-color var(--m-micro);
}
.style-chip:hover, .suggest-chip:hover { border-color: var(--tb-accent); color: var(--tb-accent); background: var(--tb-accent-soft); }
.suggest-row { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-top: 10px; }
.empty-suggest { display: flex; flex-wrap: wrap; align-items: center; justify-content: center; gap: 6px; margin-top: 14px; }

.ref-drop {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 8px;
  margin-top: 8px;
  padding: 10px;
  background: var(--tb-surface-sunken);
  border: 1px dashed var(--tb-line-strong);
  border-radius: var(--tb-radius-sm);
  color: var(--tb-ink-3);
  cursor: pointer;
  transition: border-color var(--m-micro), background-color var(--m-micro), color var(--m-micro);
}
.file-drop-target-active .ref-drop, .ref-drop:hover, .ref-drop.is-over { border-color: var(--tb-accent); color: var(--tb-accent); background: var(--tb-accent-soft); }
.ref-drop:focus-visible { outline: 1px solid var(--tb-accent); outline-offset: 2px; }
.ref-drop-text { font-size: var(--tb-fs-secondary); font-weight: 600; }
.ref-list { display: flex; flex-direction: column; gap: 6px; margin-top: 10px; }
.ref-item { position: relative; display: flex; align-items: center; gap: 8px; padding: 6px 8px; border: 1px solid var(--tb-line); border-radius: var(--tb-radius-sm); background: var(--tb-surface-sunken); }
.ref-item img { width: 36px; height: 36px; flex: none; object-fit: cover; border-radius: 4px; border: 1px solid var(--tb-line); }
.ref-name { min-width: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--tb-fs-caption); color: var(--tb-ink-2); }
.ref-del { display: grid; width: 24px; height: 24px; flex: none; place-items: center; border-radius: 5px; color: var(--tb-ink-4); }
.ref-del:hover { color: var(--tb-danger); background: var(--tb-surface-hover); }

.config-alert {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 10px 11px;
  border: 1px solid var(--tb-warn-line);
  border-radius: var(--tb-radius-sm);
  background: var(--tb-warn-soft);
  font-size: var(--tb-fs-secondary);
  line-height: 1.55;
  color: var(--tb-warn);
}
.config-alert a { color: var(--tb-accent); font-weight: 600; text-decoration: underline; text-underline-offset: 2px; }

.seg-grid { display: grid; gap: 6px; }
.seg-ratio { grid-template-columns: repeat(4, 1fr); }
.seg-btn {
  display: flex; align-items: center; justify-content: center; gap: 5px;
  height: 32px;
  border: 1px solid var(--tb-line);
  border-radius: var(--tb-radius-sm);
  background: var(--tb-surface-raised);
  font-size: var(--tb-fs-secondary);
  font-variant-numeric: tabular-nums;
  color: var(--tb-ink-2);
  transition: border-color var(--m-micro), background-color var(--m-micro), color var(--m-micro);
}
.seg-btn:hover { border-color: var(--tb-line-strong); color: var(--tb-ink-1); }
.seg-btn.is-on { border-color: var(--tb-accent); background: var(--tb-accent-soft); color: var(--tb-accent); font-weight: 600; }

.console-foot { flex: none; padding: 12px 16px 14px; border-top: 1px solid var(--tb-line); background: var(--tb-surface-raised); }
.gen-btn {
  display: flex;
  width: 100%;
  height: var(--tb-h-lg);
  align-items: center;
  justify-content: center;
  gap: 8px;
  border-radius: var(--tb-radius-sm);
  background: var(--tb-accent);
  color: #fff;
  font-size: var(--tb-fs-body);
  font-weight: 650;
  transition: background-color var(--m-micro), transform var(--m-micro);
}
.gen-btn:hover:not(:disabled) { background: var(--tb-accent-hover); }
.gen-btn:active:not(:disabled) { transform: scale(0.99); }
.gen-btn:disabled { opacity: .45; cursor: default; }
.console-foot .caption { margin-top: 8px; }
.gen-error { margin-bottom: 10px; align-items: flex-start; }

/* 画布：固定暗面，不随外壳主题变（图片舞台与终端同口径） */
.canvas {
  display: flex;
  min-width: 0;
  flex: 1;
  flex-direction: column;
  min-height: 0;
  background: radial-gradient(ellipse at top left, #102e40, transparent 55%), #080e19;
  color: #e8edf5;
}
.canvas-head {
  display: flex;
  flex: none;
  align-items: center;
  gap: 10px;
  padding: 12px 16px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.09);
}
.canvas-title { font-size: var(--tb-fs-secondary); font-weight: 600; }
.canvas-head .caption { color: rgba(232, 237, 245, 0.55); }
.g-act.gen-live { color: #73f4e4; font-variant-numeric: tabular-nums; }
.canvas-scroll { min-height: 0; flex: 1; overflow-y: auto; padding: 16px; }
.canvas-scroll::-webkit-scrollbar { width: 8px; }
.canvas-scroll::-webkit-scrollbar-thumb { background: rgba(255, 255, 255, 0.18); border: none; }

.gallery-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(144px, 1fr));
  gap: 14px;
  align-items: start;
}
.canvas-head { flex-wrap: wrap; padding: 8px 14px; gap: 5px; }
.canvas-title { color: #65e4dc; margin-right: 6px; }
.history { background: #ffffff0d; border: 1px solid #ffffff1a; }
.g-act:disabled { opacity: .3; }
.result { display: flex; flex-direction: column; height: 100%; }
.full-image { flex: 1; min-height: 0; cursor: zoom-in; }
.full-image img { width: 100%; height: 100%; object-fit: contain; }
.result .g-actions { flex-wrap: wrap; padding: 6px 0 0; }
.g-thumb {
  position: relative;
  display: block;
  width: 100%;
  overflow: hidden;
  border-radius: var(--tb-radius-md);
  background: rgba(255, 255, 255, 0.03);
}
.g-thumb img { display: block; width: 100%; aspect-ratio: 1; object-fit: cover; }
.g-prompt {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  padding: 18px 10px 8px;
  background: linear-gradient(180deg, transparent, rgba(5, 8, 14, 0.78));
  color: rgba(255, 255, 255, 0.92);
  font-size: var(--tb-fs-caption);
  line-height: 1.45;
  text-align: left;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.g-meta { display: flex; align-items: center; gap: 8px; padding: 8px 10px 2px; }
.g-meta .caption { color: rgba(232, 237, 245, 0.55); }
.g-actions { display: flex; align-items: center; gap: 4px; padding: 4px 8px 8px; }
.g-act {
  display: inline-flex;
  height: 26px;
  align-items: center;
  gap: 5px;
  padding: 0 8px;
  border-radius: 6px;
  font-size: var(--tb-fs-caption);
  color: rgba(232, 237, 245, 0.75);
  transition: background-color var(--m-micro), color var(--m-micro);
}
.g-act:hover { background: rgba(255, 255, 255, 0.09); color: #fff; }
.g-act-icon { width: 26px; padding: 0; justify-content: center; }
.g-menu {
  position: absolute;
  right: 0;
  bottom: calc(100% + 6px);
  z-index: 20;
  display: flex;
  min-width: 132px;
  flex-direction: column;
  padding: 4px;
  border: 1px solid rgba(255, 255, 255, 0.14);
  border-radius: var(--tb-radius-sm);
  background: #1c2431;
  box-shadow: 0 14px 36px rgba(0, 0, 0, 0.45);
}
.g-menu button {
  display: flex;
  height: 30px;
  align-items: center;
  gap: 7px;
  padding: 0 9px;
  border-radius: 5px;
  font-size: var(--tb-fs-secondary);
  color: #e8edf5;
  text-align: left;
}
.g-menu button:hover { background: rgba(255, 255, 255, 0.09); }
.g-menu button.is-danger { color: #ff8a80; background: rgba(197, 56, 48, 0.18); }

.canvas-empty {
  display: flex;
  min-height: 320px;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 32px 16px;
  text-align: center;
}
.canvas-empty .caption { color: rgba(232, 237, 245, 0.55); margin-top: 4px; }
.canvas-empty-title { margin-top: 12px; font-size: var(--tb-fs-body); font-weight: 650; color: #e8edf5; }
.empty-mark { display: grid; width: 48px; height: 48px; place-items: center; border: 1px solid rgba(255, 255, 255, 0.16); border-radius: var(--tb-radius-md); color: #7d97ff; background: rgba(255, 255, 255, 0.05); }
.waiting { height: 100%; min-height: 0; padding: 0; }
.gen-stage {
  width: min(100%, 54vh, 490px);
  aspect-ratio: 1;
  max-height: 78%;
  position: relative;
}
.gen-stage::before {
  content: '';
  position: absolute;
  inset: 0;
  background: radial-gradient(closest-side, transparent 18%, #4457ff30 32%, #11b9ed20 50%, transparent 85%);
  animation: breathe 3s ease-in-out infinite alternate;
}
.gen-stage svg { position: absolute; inset: 0; width: 100%; height: 100%; }
.orbits { animation: orbit 14s linear infinite; }
.inner { animation: orbit 10s linear infinite reverse; }
.particles { animation: orbit 42s linear infinite reverse; }
.comets { animation: orbit 5s linear infinite reverse; filter: drop-shadow(0 0 3px #66edff); }
.working { position: relative; overflow: hidden; }
.gen-btn.working { opacity: 1; background: linear-gradient(105deg, #176c88, #4456bf); }
.working::after {
  content: '';
  position: absolute;
  pointer-events: none;
  inset: auto 0 0;
  height: 2px;
  background: linear-gradient(90deg, transparent, #578aff, #73fff1, transparent);
  animation: sweep 2.8s ease-in-out infinite;
}
.gen-btn.working::after { height: 100%; opacity: .2; }
.pulse { display: flex; gap: 2px; align-items: center; }
.pulse i { width: 2px; height: 14px; border-radius: 2px; background: currentColor; animation: wave .75s ease-in-out infinite alternate; }
@keyframes wave { from { transform: scaleY(.25); } to { transform: scaleY(1); } }
@keyframes orbit { to { transform: rotate(360deg); } }
@keyframes breathe { to { transform: scale(1.25); opacity: .6; } }
@keyframes sweep { from { transform: translateX(-100%); } to { transform: translateX(100%); } }

.tip-enter-active, .tip-leave-active { transition: opacity var(--m-micro) var(--m-enter), transform var(--m-micro) var(--m-enter); }
.tip-enter-from, .tip-leave-to { opacity: 0; transform: translateY(2px); }
@media (max-width: 760px) {
  .imggen-page { flex-direction: column; overflow-y: auto; }
  .console { width: 100%; flex: none; border-right: none; border-bottom: 1px solid var(--tb-line); }
  .console-scroll { overflow: visible; }
  .canvas { order: -1; min-height: 55vh; flex: none; height: 55vh; }
  .gallery-grid { grid-template-columns: repeat(auto-fill, minmax(160px, 1fr)); }
}
@media (max-width: 560px) {
  .seg-ratio { grid-template-columns: repeat(4, 1fr); }
  .gallery-grid { grid-template-columns: repeat(2, 1fr); }
}
@media (prefers-reduced-motion: reduce) {
  .orbits, .inner, .comets, .particles, .gen-stage::before, .working::after, .pulse i, .working .animate-spin { animation: none; }
}
</style>
