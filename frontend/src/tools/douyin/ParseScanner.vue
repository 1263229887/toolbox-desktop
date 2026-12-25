<script setup>
defineProps({ seconds: Number })

const tracks = [
  'M0 40 H184 L224 80 H319',
  'M0 68 H124 L156 100 H309',
  'M0 120 H304',
  'M0 160 H164 L184 140 H310',
  'M0 200 H140 L180 160 H320',
]
</script>

<template>
  <div class="scanner" role="status">
    <svg viewBox="0 0 800 240" fill="none" aria-hidden="true">
      <defs>
        <linearGradient id="trace" gradientUnits="userSpaceOnUse" x2="320">
          <stop stop-color="#387bff" stop-opacity="0" />
          <stop offset="1" stop-color="#52efff" />
        </linearGradient>
        <radialGradient id="plasma">
          <stop stop-color="#fff" />
          <stop offset=".22" stop-color="#72faff" />
          <stop offset=".5" stop-color="#168bff" />
          <stop offset="1" stop-color="#1156ff" stop-opacity="0" />
        </radialGradient>
      </defs>
      <g v-for="side in [1, -1]" :key="side" :transform="side === 1 ? '' : 'translate(800 0) scale(-1 1)'">
        <g v-for="(d, i) in tracks" :key="d">
          <path :d="d" stroke="url(#trace)" opacity=".32" />
          <path :d="d" class="packet" stroke="url(#trace)" stroke-width="2" :style="{ animationDelay: '-' + (i * .47 + side * .16 + 1) + 's' }" />
        </g>
      </g>
      <g transform="translate(400 120)">
        <circle r="100" stroke="#6cbaff" stroke-dasharray="1 4.236" stroke-width="6" opacity=".65" />
        <circle r="89" stroke="#489aff" stroke-width="2" stroke-dasharray="108 12 8 12" class="orbit" />
        <circle r="76" stroke="#2362bc" />
        <circle r="76" stroke="#73ffff" stroke-width="4" stroke-dasharray="48 111.17" class="orbit reverse" />
        <circle r="62" stroke="#4d99ff" stroke-width="7" stroke-dasharray="2 3.412" opacity=".5" />
        <circle r="51" fill="url(#plasma)" class="pulse" />
        <g class="orbit">
          <ellipse v-for="angle in [0, 60, 120]" :key="angle" rx="47" ry="19" :transform="'rotate(' + angle + ')'" stroke="#9dfaff" />
        </g>
      </g>
    </svg>
    <p>正在解析媒体</p>
    <span aria-hidden="true">已用时 {{ seconds }} 秒</span>
  </div>
</template>

<style scoped>
.scanner {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  flex: 1;
  min-height: 180px;
  container-type: size;
  overflow: hidden;
  background: radial-gradient(ellipse at 50% 44%, #0e386f, #071832 38%, #040d1d 78%);
}
.scanner::before {
  content: '';
  position: absolute;
  inset: 0;
  background: radial-gradient(#609aea44 1px, transparent 1px) center / 20px 20px;
  mask-image: radial-gradient(ellipse, black, transparent 80%);
}
svg { height: min(74cqh, 84cqw, 100cqh - 64px); width: auto; aspect-ratio: 10 / 3; max-width: none; flex: none; }
.packet { stroke-dasharray: 32 360; animation: flow 1.7s linear infinite; }
.orbit { animation: spin 9s linear infinite; }
.reverse { animation: spin 3s linear infinite reverse; filter: drop-shadow(0 0 5px #00deff); }
.pulse { animation: breathe 1.7s ease-in-out infinite; }
p { color: #edfbff; font-size: 16px; font-weight: 600; letter-spacing: .16em; margin-top: 12px; }
span { color: #87caff; font-size: 12px; font-variant-numeric: tabular-nums; margin-top: 6px; }
@keyframes flow { to { stroke-dashoffset: -392; } }
@keyframes spin { to { transform: rotate(360deg); } }
@keyframes breathe { 50% { transform: scale(.72); opacity: .7; } }
@media (prefers-reduced-motion: reduce) {
  .packet, .orbit, .pulse { animation: none; }
}
</style>
