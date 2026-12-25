import { defineConfig, presetUno, presetIcons, transformerDirectives, transformerVariantGroup } from 'unocss'

/**
 * 颜色与尺寸一律指向 tokens.css 里的 CSS 变量：
 * 类名保持不变（bg-surface-raised 等），但真实取值只有一个来源。
 * alert / toast 三联色在这里声明，组件里只用类名，不写十六进制。
 */
const c = (name) => `var(--tb-${name})`

export default defineConfig({
  presets: [
    presetUno(),
    presetIcons({
      scale: 1.1,
      warn: true,
      extraProperties: { display: 'inline-block', 'vertical-align': 'middle' },
    }),
  ],
  transformers: [transformerDirectives(), transformerVariantGroup()],
  // 工具图标写在 registry.js 的数据里，该文件已加 @unocss-include 让扫描器提取；
  // 这里保留一份 safelist 兜底（老版本 dev server 热更新不稳时，重启后仍能命中）。
  safelist: ['i-lucide-download', 'i-lucide-rocket', 'i-lucide-image-plus', 'i-lucide-monitor-smartphone', 'i-lucide-panels-top-left'],
  theme: {
    colors: {
      surface: { base: c('surface-base'), raised: c('surface-raised'), sunken: c('surface-sunken'), hover: c('surface-hover'), line: c('line'), 'line-strong': c('line-strong') },
      ink: { 1: c('ink-1'), 2: c('ink-2'), 3: c('ink-3'), 4: c('ink-4') },
      accent: { DEFAULT: c('accent'), hover: c('accent-hover'), soft: c('accent-soft') },
      ok: { DEFAULT: c('ok'), soft: c('ok-soft'), line: c('ok-line') },
      warn: { DEFAULT: c('warn'), soft: c('warn-soft'), line: c('warn-line') },
      danger: { DEFAULT: c('danger'), soft: c('danger-soft'), line: c('danger-line') },
      scrim: c('scrim'),
    },
    fontFamily: {
      sans: '-apple-system, "SF Pro Text", "Segoe UI", "PingFang SC", "Microsoft YaHei", system-ui, sans-serif',
      mono: 'ui-monospace, SFMono-Regular, "JetBrains Mono", Menlo, Consolas, monospace',
    },
  },
  shortcuts: [
    ['card', `bg-surface-raised border border-surface-line rounded-[var(--tb-radius-md)]`],
    ['panel', 'card shadow-sm'],
    ['overlay-panel', 'card shadow-[var(--tb-shadow-overlay)]'],
    ['stack', 'flex flex-col gap-[var(--tb-space-3)]'],
    ['row', 'flex items-center gap-[var(--tb-space-2)]'],
    ['page-wide', 'mx-auto w-full max-w-[1040px] px-[clamp(16px,3vw,36px)] py-[var(--tb-space-5)]'],
    ['btn-base', `inline-flex items-center justify-center gap-1.5 h-[var(--tb-h-md)] px-[var(--tb-space-3)] rounded-[var(--tb-radius-sm)] text-[13px] font-500 select-none transition-[background-color,color,border-color,transform,box-shadow] duration-[var(--m-micro)] ease active:scale-[0.98] disabled:(opacity-45 cursor-not-allowed active:scale-100)`],
    ['btn-primary', 'btn-base bg-accent text-white hover:bg-accent-hover'],
    ['btn-plain', 'btn-base bg-surface-sunken text-ink-1 border border-surface-line hover:bg-surface-hover'],
    ['btn-ghost', 'btn-base text-ink-2 hover:bg-surface-sunken hover:text-ink-1'],
    ['btn-lg', 'btn-base h-[var(--tb-h-lg)] text-[14px]'],
    ['field', `h-[var(--tb-h-md)] px-[var(--tb-space-2)] rounded-[var(--tb-radius-sm)] border border-surface-line-strong bg-surface-raised text-[13px] text-ink-1 outline-none focus:(border-accent shadow-[var(--tb-focus)])`],
    ['label', 'text-[var(--tb-fs-secondary)] text-ink-3 font-500'],
    ['muted', 'text-[var(--tb-fs-secondary)] text-ink-3'],
    ['caption', 'text-[var(--tb-fs-caption)] text-ink-4'],
    ['title', 'text-[var(--tb-fs-title)] font-600 text-ink-1'],
    // 语义横幅三联：底色 / 边框 / 文字一个来源
    ['alert-ok', 'flex items-center gap-2 rounded-[var(--tb-radius-sm)] border border-ok-line bg-ok-soft px-3 py-2 text-12px text-ok'],
    ['alert-warn', 'flex items-center gap-2 rounded-[var(--tb-radius-sm)] border border-warn-line bg-warn-soft px-3 py-2 text-12px text-warn'],
    ['alert-danger', 'flex items-center gap-2 rounded-[var(--tb-radius-sm)] border border-danger-line bg-danger-soft px-3 py-2 text-12px text-danger'],
    // 开关：原生 checkbox 键盘可达，样式做成拨杆；实际控件在 Switch.vue 里组合
    ['switch-track', 'relative inline-flex h-5 w-9 flex-none items-center rounded-full bg-surface-line-strong transition-colors duration-[var(--m-micro)]'],
  ],
})
