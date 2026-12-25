<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import ctx from '@/services/ctx'

/**
 * 休息倒计时窗口（全屏覆盖）：只挂这一个组件，不装路由、不跑主外壳。
 * 时间以 Go 侧下发的 endsAt 为准，窗口由 Go 在到点时关闭。
 * 进度环用 rAF 逐帧驱动（剩余量平滑消退），数字每秒跳一格、等宽防抖。
 * 本页自带暗色（休息语境），不引用外壳语义色，外壳深色模式不影响它。
 */
const COPY = {
  eye: { label: '远眺休息', hint: '看至少 6 米外的远处，让眼睛放松' },
  stand: { label: '起身活动', hint: '离开座位走一走，活动肩颈与腰背' },
}

const RING_R = 45.5
const RING_C = 2 * Math.PI * RING_R

const state = ref(null)
const nowMs = ref(Date.now())
let raf = 0

onMounted(async () => {
  state.value = await ctx.call('eyecare:state').catch(() => null)
  const loop = () => {
    nowMs.value = Date.now()
    raf = requestAnimationFrame(loop)
  }
  raf = requestAnimationFrame(loop)
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  cancelAnimationFrame(raf)
  window.removeEventListener('keydown', onKeydown)
})

function onKeydown(e) {
  if (e.key === 'Escape') skip()
}

const active = computed(() => state.value?.active)
const copy = computed(() => COPY[active.value?.kind] || COPY.eye)

const remainMs = computed(() => (active.value ? Math.max(0, active.value.endsAt - nowMs.value) : 0))
const remainSec = computed(() => Math.ceil(remainMs.value / 1000))

const timeText = computed(() => {
  const m = Math.floor(remainSec.value / 60)
  const s = remainSec.value % 60
  return `${m}:${String(s).padStart(2, '0')}`
})

// 环从满画到空：dashoffset 随剩余量增长，起笔在 12 点方向顺时针消退
const ringOffset = computed(() => {
  if (!active.value || !active.value.total) return RING_C
  const frac = Math.min(1, Math.max(0, remainMs.value / (active.value.total * 1000)))
  return RING_C * (1 - frac)
})

async function skip() {
  await ctx.call('eyecare:skip').catch(() => {})
}
</script>

<template>
  <div class="break-screen" :class="`kind-${active?.kind || 'eye'}`">
    <div class="break-stage">
      <div class="break-ring-wrap">
        <svg class="break-ring" viewBox="0 0 100 100" aria-hidden="true">
          <circle class="break-ring-track" cx="50" cy="50" :r="RING_R" />
          <circle
            class="break-ring-fill"
            cx="50"
            cy="50"
            :r="RING_R"
            :stroke-dasharray="RING_C"
            :stroke-dashoffset="ringOffset"
          />
        </svg>
        <div class="break-ring-center">
          <div class="break-time tabular">{{ active ? timeText : '' }}</div>
          <div class="break-label">{{ copy.label }}</div>
        </div>
      </div>
      <p class="break-hint">{{ copy.hint }}</p>
    </div>

    <button class="break-skip no-drag" @click="skip">跳过本次<span class="kbd">esc</span></button>
  </div>
</template>

<style scoped>
/* 休息屏：安静的深色底 + 居中环形进度，两种提醒用不同色相但同样的克制。 */
.break-screen {
  --tint: rgba(110, 231, 183, 0.45);
  --glow: rgba(110, 231, 183, 0.05);
  --bg-top: #101b16;
  --bg-bottom: #0a110e;
  position: fixed;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  background:
    radial-gradient(58% 42% at 50% 40%, var(--glow), transparent 72%),
    linear-gradient(180deg, var(--bg-top), var(--bg-bottom) 82%);
  color: rgba(255, 255, 255, 0.92);
  overflow: hidden;
}

.kind-stand {
  --tint: rgba(245, 194, 107, 0.45);
  --glow: rgba(245, 194, 107, 0.05);
  --bg-top: #1a150c;
  --bg-bottom: #100d07;
}

@keyframes break-in {
  from {
    opacity: 0;
    transform: scale(0.96);
  }
  to {
    opacity: 1;
    transform: scale(1);
  }
}

/* 入场：一次性淡入 + 轻微呼吸放大，用的是外壳统一的入场曲线 */
.break-stage {
  display: flex;
  flex-direction: column;
  align-items: center;
  animation: break-in 420ms cubic-bezier(0.215, 0.61, 0.355, 1) both;
}

.break-ring-wrap {
  position: relative;
  width: min(46vmin, 560px);
  aspect-ratio: 1;
}

.break-ring {
  display: block;
  width: 100%;
  height: 100%;
  transform: rotate(-90deg);
}

.break-ring-track,
.break-ring-fill {
  fill: none;
  stroke-width: 4.5;
  stroke-linecap: round;
}

.break-ring-track {
  stroke: rgba(255, 255, 255, 0.07);
}

.break-ring-fill {
  stroke: var(--tint);
}

.break-ring-center {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
}

.break-time {
  font-size: clamp(64px, 13.5vmin, 148px);
  font-weight: 200;
  line-height: 1;
  letter-spacing: 0.01em;
}

.break-label {
  margin-top: 10px;
  font-size: 12px;
  font-weight: 500;
  letter-spacing: 0.3em;
  margin-right: -0.3em; /* 抵消最后一个字的字距，让文字视觉居中 */
  color: rgba(255, 255, 255, 0.55);
}

.break-hint {
  margin-top: 32px;
  max-width: 30em;
  font-size: clamp(15px, 2.2vmin, 19px);
  text-align: center;
  color: rgba(255, 255, 255, 0.66);
}

/* 跳过是逃生口不是主操作：居中的低调胶囊，按下有 0.97 缩放反馈 */
.break-skip {
  position: fixed;
  bottom: 44px;
  left: 0;
  right: 0;
  margin: 0 auto;
  width: fit-content;
  display: inline-flex;
  align-items: center;
  padding: 7px 16px;
  border-radius: 999px;
  border: 1px solid rgba(255, 255, 255, 0.16);
  background: rgba(255, 255, 255, 0.04);
  font-size: 13px;
  color: rgba(255, 255, 255, 0.72);
  transition:
    background-color 150ms ease,
    border-color 150ms ease,
    opacity 420ms cubic-bezier(0.215, 0.61, 0.355, 1);
  opacity: 0;
  animation: break-in 420ms 120ms cubic-bezier(0.215, 0.61, 0.355, 1) both;
}

.break-skip:hover {
  background: rgba(255, 255, 255, 0.09);
  border-color: rgba(255, 255, 255, 0.28);
}

.break-skip:active {
  transform: scale(0.97);
}

.kbd {
  margin-left: 8px;
  padding: 1px 6px;
  border-radius: 5px;
  border: 1px solid rgba(255, 255, 255, 0.14);
  font-size: 10px;
  line-height: 1.4;
  color: rgba(255, 255, 255, 0.4);
}

/* 减弱动态效果：入场动画去掉，只留即显 */
@media (prefers-reduced-motion: reduce) {
  .break-stage,
  .break-skip {
    animation: none;
    opacity: 1;
  }
}
</style>
