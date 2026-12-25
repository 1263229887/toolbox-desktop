<script setup>
/**
 * 全站唯一的灯箱实现：图片组 + 上下条切换 + 选中回调；单图预览传 images 长度 1 即可。
 * 键盘在这里统一收口（Esc 关、←/→ 切、空格切换选中、+/- 缩放、0 适应窗口、1 原始大小），调用页不要再自己监听。
 * 焦点陷在灯箱内，关闭后还给打开前的元素；单图下载走 openSrc 回调。
 *
 * 大图预览：
 *  - 舞台可滚动：长图（如手机长截图）默认铺满宽度，直接上下滑动就能看完；放大后拖动/滚轮/滚动条均可平移；
 *  - Ctrl/⌘ + 滚轮（触控板双指捏合）以指针位置为中心缩放，双击在适应视图与 1:1 间切换；
 *  - 顶栏提供 − / 百分比 / + / 1:1，点百分比回到「整图适应窗口」。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps({
  // [{ url, alt? }]
  images: { type: Array, default: () => [] },
  index: { type: Number, default: 0 },
  title: { type: String, default: '' },
  // 是否显示「选入下载」：图文有明确选中态时传 true；纯预览（如作者作品视频）传 false
  selectable: { type: Boolean, default: false },
  selected: { type: Boolean, default: false },
  // 任意一项加载失败时回调父级（父级负责占位与重试提示）
  onError: { type: Function, default: null },
  onDownloadOne: { type: Function, default: null },
})
const emit = defineEmits(['update:index', 'close', 'toggle'])

const MAX_ZOOM = 8
const PAD = 32 // 画布四周各 16px 留白，算适应比例时扣掉

const root = ref(null)
const stageEl = ref(null)
const imgEl = ref(null)
const failed = ref(new Set())

// 缩放状态：natural 是图片原始像素尺寸，viewport 是滚动舞台的可见尺寸（不含滚动条）
const natural = ref({ w: 0, h: 0 })
const viewport = ref({ w: 0, h: 0 })
const mode = ref('fit') // fit：整图适应窗口 | width：长图铺满宽度、可上下滑 | manual：手动缩放
const manualZoom = ref(1)
const ready = ref(false)
let restoreFocus = null
let resizeObserver = null
let drag = null

const current = computed(() => props.images[Math.min(Math.max(props.index, 0), Math.max(props.images.length - 1, 0))] || null)
const hasMany = computed(() => props.images.length > 1)

// 整图适应窗口（小图不放大，保持 100%）
const fitZoom = computed(() => {
  const { w, h } = natural.value
  const { w: vw, h: vh } = viewport.value
  if (!w || !h || !vw || !vh) return 1
  return Math.min(1, Math.max(1, vw - PAD) / w, Math.max(1, vh - PAD) / h)
})

// 铺满宽度：长截图默认用这一档，不用先放大就能上下滑着看
const widthZoom = computed(() => {
  const { w } = natural.value
  const { w: vw } = viewport.value
  if (!w || !vw) return 1
  return Math.min(1, Math.max(1, vw - PAD) / w)
})

// 只有明显偏长（高/宽 ≥ 1.6）且按宽铺开后确实比整图适应大不少，才默认走「铺满宽度」
const isLongImage = computed(() => {
  const { w, h } = natural.value
  return w > 0 && h / w >= 1.6 && widthZoom.value > fitZoom.value * 1.05
})

const scale = computed(() => {
  if (mode.value === 'fit') return fitZoom.value
  if (mode.value === 'width') return widthZoom.value
  return manualZoom.value
})
const minZoom = computed(() => Math.max(0.02, Math.min(fitZoom.value, 1) * 0.5))

const displaySize = computed(() => {
  const { w, h } = natural.value
  if (!w || !h) return null
  return { w: Math.max(1, Math.floor(w * scale.value)), h: Math.max(1, Math.floor(h * scale.value)) }
})
const imgStyle = computed(() => (displaySize.value ? { width: `${displaySize.value.w}px`, height: `${displaySize.value.h}px` } : {}))
const zoomPercent = computed(() => Math.round(scale.value * 100))
const canScroll = computed(() => {
  const d = displaySize.value
  const v = viewport.value
  if (!d || !v.w || !v.h) return false
  return d.w + PAD > v.w + 1 || d.h + PAD > v.h + 1
})
const zoomable = computed(() => !!current.value && !failed.value.has(current.value.url) && natural.value.w > 0)

function step(delta) {
  const n = props.images.length
  if (n < 2) return
  emit('update:index', (props.index + delta + n) % n)
}

function measure() {
  const stage = stageEl.value
  if (stage) viewport.value = { w: stage.clientWidth, h: stage.clientHeight }
}

function resetForNewImage() {
  natural.value = { w: 0, h: 0 }
  ready.value = false
  mode.value = 'fit'
  manualZoom.value = 1
  nextTick(measure)
}

async function applyZoom(nextZoom, anchor) {
  const stage = stageEl.value
  const img = imgEl.value
  if (!stage || !img || !natural.value.w) return
  const before = img.getBoundingClientRect()
  if (!before.width) return
  const next = Math.min(MAX_ZOOM, Math.max(minZoom.value, nextZoom))
  const stageRect = stage.getBoundingClientRect()
  const cx = anchor ? anchor.x : stageRect.left + stage.clientWidth / 2
  const cy = anchor ? anchor.y : stageRect.top + stage.clientHeight / 2
  // 记录缩放前指针落在图片上的相对位置，缩放后把同一点摆回指针下方
  const fx = (cx - before.left) / before.width
  const fy = (cy - before.top) / before.height
  mode.value = 'manual'
  manualZoom.value = next
  await nextTick()
  const after = img.getBoundingClientRect()
  if (!after.width) return
  stage.scrollLeft += after.left - (cx - fx * after.width)
  stage.scrollTop += after.top - (cy - fy * after.height)
}

function zoomIn(anchor) { applyZoom(scale.value * 1.25, anchor) }
function zoomOut(anchor) { applyZoom(scale.value / 1.25, anchor) }
function actualSize(anchor) { applyZoom(1, anchor) }

function fitWindow() {
  mode.value = 'fit'
  manualZoom.value = 1
  nextTick(() => {
    const st = stageEl.value
    if (st) { st.scrollLeft = 0; st.scrollTop = 0 }
  })
}

function toggleZoom(e) {
  if (!zoomable.value) return
  if (mode.value !== 'manual') {
    // 整图适应下已接近原始大小的小图，双击放大到 2 倍，免得点了没反应
    const target = fitZoom.value < 0.999 ? 1 : 2
    applyZoom(target, { x: e.clientX, y: e.clientY })
  } else {
    fitWindow()
  }
}

function onImgLoad(e) {
  const img = e.target
  natural.value = { w: img.naturalWidth, h: img.naturalHeight }
  ready.value = true
  // 长截图默认铺满宽度可上下滑，普通图片整图适应
  mode.value = isLongImage.value ? 'width' : 'fit'
  manualZoom.value = 1
  nextTick(() => {
    measure()
    const st = stageEl.value
    if (st) { st.scrollLeft = 0; st.scrollTop = 0 }
  })
}

function onImgError(url) {
  natural.value = { w: 0, h: 0 }
  ready.value = false
  failed.value = new Set(failed.value).add(url)
  props.onError?.(url)
}

function retry() {
  failed.value = new Set()
}

// Ctrl/⌘ + 滚轮（含触控板双指捏合）缩放；普通滚轮交给浏览器做原生上下/左右滚动
function onWheel(e) {
  if (!zoomable.value) return
  if (!(e.ctrlKey || e.metaKey)) return
  e.preventDefault()
  const factor = Math.exp(-e.deltaY * 0.0015)
  applyZoom(scale.value * factor, { x: e.clientX, y: e.clientY })
}

function onPointerDown(e) {
  if (e.button !== 0) return
  if (e.target?.closest?.('button, a')) return
  const stage = stageEl.value
  if (!stage || !canScroll.value) return
  drag = { x: e.clientX, y: e.clientY, left: stage.scrollLeft, top: stage.scrollTop, pointerId: e.pointerId }
  stage.setPointerCapture?.(e.pointerId)
}

function onPointerMove(e) {
  if (!drag || e.pointerId !== drag.pointerId) return
  const stage = stageEl.value
  if (!stage) return
  stage.scrollLeft = drag.left - (e.clientX - drag.x)
  stage.scrollTop = drag.top - (e.clientY - drag.y)
}

function onPointerUp(e) {
  if (!drag) return
  const stage = stageEl.value
  if (stage?.hasPointerCapture?.(e.pointerId)) stage.releasePointerCapture(e.pointerId)
  drag = null
}

function onKeydown(e) {
  if (e.isComposing) return
  const tag = e.target?.tagName || ''
  // 输入类元素里方向键是移动光标的，不抢；空格同理（会触发聚焦按钮）
  if (/^(input|textarea|select)$/i.test(tag)) {
    if (e.key === 'Escape') close()
    return
  }
  if (e.key === 'Escape') close()
  else if (e.key === 'ArrowRight') step(1)
  else if (e.key === 'ArrowLeft') step(-1)
  else if (e.key === ' ' && props.selectable) {
    e.preventDefault()
    emit('toggle')
  } else if (e.key === '+' || e.key === '=') {
    e.preventDefault()
    zoomIn()
  } else if (e.key === '-' || e.key === '_') {
    e.preventDefault()
    zoomOut()
  } else if (e.key === '0') {
    e.preventDefault()
    fitWindow()
  } else if (e.key === '1') {
    e.preventDefault()
    actualSize()
  }
}

function close() {
  emit('close')
}

watch(() => current.value?.url, resetForNewImage)

onMounted(() => {
  restoreFocus = document.activeElement
  window.addEventListener('keydown', onKeydown)
  const stage = stageEl.value
  stage?.addEventListener('wheel', onWheel, { passive: false })
  nextTick(measure)
  if (typeof ResizeObserver !== 'undefined' && stage) {
    resizeObserver = new ResizeObserver(measure)
    resizeObserver.observe(stage)
  }
  nextTick(() => root.value?.querySelector('button')?.focus())
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  resizeObserver?.disconnect()
  stageEl.value?.removeEventListener('wheel', onWheel)
  if (restoreFocus && typeof restoreFocus.focus === 'function') restoreFocus.focus()
})
</script>

<template>
  <Teleport to="body">
    <Transition name="viewer">
      <div
        ref="root"
        class="lightbox"
        role="dialog"
        aria-modal="true"
        :aria-label="title || '图片预览'"
        data-chrome
        @click.self="close"
      >
        <div class="lightbox-bar">
          <span class="tabular flex-none">{{ index + 1 }} / {{ images.length }}</span>
          <span class="min-w-0 flex-1 truncate" :title="title">{{ title }}</span>
          <div v-if="zoomable" class="lb-zoom">
            <button class="lb-btn lb-icon" title="缩小（-）" aria-label="缩小" @click="zoomOut()">
              <span class="i-lucide-zoom-out size-4" />
            </button>
            <button class="lb-btn lb-pct tabular" title="整图适应窗口（0）" aria-label="整图适应窗口" @click="fitWindow">
              {{ zoomPercent }}%
            </button>
            <button class="lb-btn lb-icon" title="放大（+）" aria-label="放大" @click="zoomIn()">
              <span class="i-lucide-zoom-in size-4" />
            </button>
            <button class="lb-btn lb-1x tabular" title="原始大小（1）" aria-label="原始大小" @click="actualSize()">
              1:1
            </button>
          </div>
          <button v-if="selectable" class="lb-btn" @click="emit('toggle')">
            {{ selected ? '取消选择' : '选入下载' }}<span class="lb-kbd">空格</span>
          </button>
          <button v-if="onDownloadOne && current" class="lb-btn" @click="onDownloadOne(current.url)">
            下载这张
          </button>
          <button class="lb-btn" @click="close">关闭<span class="lb-kbd">Esc</span></button>
        </div>

        <div class="lightbox-body">
          <div
            ref="stageEl"
            class="lightbox-stage"
            :class="{ 'is-pannable': canScroll }"
            @pointerdown="onPointerDown"
            @pointermove="onPointerMove"
            @pointerup="onPointerUp"
            @pointercancel="onPointerUp"
            @dblclick="toggleZoom"
          >
            <div class="lb-canvas">
              <div v-if="current && !failed.has(current.url)" class="lightbox-img-wrap">
                <img
                  :key="current.url"
                  ref="imgEl"
                  :src="current.url"
                  class="lightbox-img"
                  :class="{ 'is-ready': ready }"
                  :style="imgStyle"
                  :alt="current.alt || `第 ${index + 1} 张`"
                  draggable="false"
                  @load="onImgLoad"
                  @error="onImgError(current.url)"
                />
              </div>
              <div v-else class="lightbox-failed">
                <span class="i-lucide-image-off size-7" />
                <p>图片加载失败</p>
                <button class="lb-btn" @click="retry">重新加载</button>
              </div>
            </div>
          </div>

          <button
            v-if="hasMany"
            class="lb-nav left-3"
            aria-label="上一张（←）"
            @click="step(-1)"
          >
            <span class="i-lucide-chevron-left size-5" />
          </button>
          <button
            v-if="hasMany"
            class="lb-nav right-3"
            aria-label="下一张（→）"
            @click="step(1)"
          >
            <span class="i-lucide-chevron-right size-5" />
          </button>
        </div>

        <div v-if="hasMany" class="lightbox-thumbs" role="tablist" aria-label="图片列表">
          <button
            v-for="(img, i) in images"
            :key="img.url + i"
            class="lb-thumb"
            :class="{ 'is-on': i === index }"
            :aria-selected="i === index"
            :aria-label="`第 ${i + 1} 张`"
            @click="emit('update:index', i)"
          >
            <img :src="img.url" loading="lazy" :alt="img.alt || ''" @error="onImgError(img.url)" />
          </button>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.lightbox {
  position: fixed;
  inset: 0;
  z-index: 80;
  display: flex;
  flex-direction: column;
  background: var(--tb-scrim);
  color: rgba(255, 255, 255, 0.85);
}

.lightbox-bar {
  display: flex;
  min-height: 44px;
  flex: none;
  align-items: center;
  gap: 8px;
  padding: 8px 16px;
  font-size: 12px;
}

.lb-zoom {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 2px;
  margin-right: 4px;
  padding: 2px;
  border-radius: 8px;
  background: var(--tb-scrim-raised);
}

.lb-zoom .lb-btn {
  height: 24px;
  padding: 0 7px;
}

.lb-icon {
  width: 26px;
  padding: 0 !important;
  justify-content: center;
}

.lb-pct {
  min-width: 46px;
  justify-content: center;
}

.lb-1x {
  font-variant-numeric: tabular-nums;
}

/* 舞台是滚动容器；用 flex + canvas margin:auto，图小则居中、图大则从左上开始滚动可达 */
.lightbox-body {
  position: relative;
  display: flex;
  flex: 1;
  min-height: 0;
  flex-direction: column;
}

.lightbox-stage {
  display: flex;
  flex: 1;
  min-height: 0;
  overflow: auto;
  overscroll-behavior: contain;
  user-select: none;
  scrollbar-color: rgba(255, 255, 255, 0.28) transparent;
  touch-action: pan-x pan-y;
}

.lightbox-stage::-webkit-scrollbar {
  width: 10px;
  height: 10px;
}

.lightbox-stage::-webkit-scrollbar-thumb {
  border: 2px solid transparent;
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.28);
  background-clip: padding-box;
}

.lightbox-stage::-webkit-scrollbar-thumb:hover {
  background: rgba(255, 255, 255, 0.45);
  background-clip: padding-box;
}

.lightbox-stage.is-pannable { cursor: grab; }
.lightbox-stage.is-pannable:active { cursor: grabbing; }

.lb-canvas {
  display: flex;
  flex: none;
  margin: auto;
  padding: 16px;
  box-sizing: border-box;
}

.lightbox-img-wrap {
  display: flex;
  min-width: 0;
  min-height: 0;
  align-items: center;
  justify-content: center;
}

.lightbox-img {
  display: block;
  max-width: none;
  max-height: none;
  border-radius: 6px;
  user-select: none;
  -webkit-user-drag: none;
  opacity: 0;
  transition: opacity var(--m-micro);
}

.lightbox-img.is-ready { opacity: 1; }

/* 加载完成前不占尺寸，避免超大原图在适应计算前撑开滚动条闪一下 */
.lightbox-img:not(.is-ready) {
  width: 0 !important;
  height: 0 !important;
}

.lightbox-failed {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  color: rgba(255, 255, 255, 0.75);
  font-size: 13px;
  text-align: center;
}

.lb-btn {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 6px;
  height: 28px;
  padding: 0 10px;
  border-radius: 6px;
  color: rgba(255, 255, 255, 0.8);
  font-size: 12px;
  transition: background-color var(--m-micro), color var(--m-micro);
}

.lb-btn:hover {
  background: var(--tb-scrim-raised);
  color: #fff;
}

.lb-kbd {
  padding: 1px 5px;
  border: 1px solid rgba(255, 255, 255, 0.2);
  border-radius: 4px;
  font-size: 11px;
  color: rgba(255, 255, 255, 0.5);
}

.lb-nav {
  position: absolute;
  top: 50%;
  z-index: 2;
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

.lb-nav:hover {
  background: var(--tb-scrim-raised-hover);
}

.lightbox-thumbs {
  display: flex;
  flex: none;
  gap: 8px;
  justify-content: center;
  overflow-x: auto;
  padding: 4px 16px 14px;
}

.lb-thumb {
  width: 52px;
  height: 52px;
  flex: none;
  overflow: hidden;
  border: 2px solid transparent;
  border-radius: 6px;
  opacity: 0.65;
  transition: opacity var(--m-micro), border-color var(--m-micro);
}

.lb-thumb:hover {
  opacity: 0.9;
}

.lb-thumb.is-on {
  border-color: #fff;
  opacity: 1;
}

.lb-thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.viewer-enter-active,
.viewer-leave-active {
  transition: opacity var(--m-micro) var(--m-enter), transform var(--m-micro) var(--m-enter);
}

.viewer-enter-from,
.viewer-leave-to {
  opacity: 0;
  transform: scale(0.994);
}

@media (prefers-reduced-motion: reduce) {
  .viewer-enter-from,
  .viewer-leave-to {
    transform: none;
  }
}
</style>
