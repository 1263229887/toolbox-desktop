/**
 * 生图参数口径集中在一处：比例清单、清晰度像素数、尺寸计算与风格预设。
 * 尺寸规则与上游一致：宽高须为 16 的倍数、最长边 ≤3840、总像素 ≤8294400、宽高比 ≤3:1。
 */

export const RATIOS = [
  { id: '1:1', label: '1:1', w: 1, h: 1 },
  { id: '4:3', label: '4:3', w: 4, h: 3 },
  { id: '3:4', label: '3:4', w: 3, h: 4 },
  { id: '16:9', label: '16:9', w: 16, h: 9 },
  { id: '9:16', label: '9:16', w: 9, h: 16 },
  { id: '3:2', label: '3:2', w: 3, h: 2 },
  { id: '2:3', label: '2:3', w: 2, h: 3 },
  { id: '21:9', label: '21:9', w: 21, h: 9 },
]

export const RESOLUTIONS = {
  '1K': 1048576,
  '2K': 4194304,
  '4K': 8294400,
}

export const QUALITIES = [
  { value: 'auto', label: '自动' },
  { value: 'low', label: '低（快）' },
  { value: 'medium', label: '中' },
  { value: 'high', label: '高（慢）' },
]

export const FORMATS = [
  { value: 'png', label: 'PNG' },
  { value: 'jpeg', label: 'JPEG' },
  { value: 'webp', label: 'WEBP' },
]

export const BACKGROUNDS = [
  { value: 'auto', label: '自动' },
  { value: 'opaque', label: '不透明' },
  { value: 'transparent', label: '透明' },
]

export const MODEL_HINTS = {
  'gpt-image-2.6-flare': '快，日常出图先用它',
  'gpt-image-2.6-sunburst': '更精细，编辑与一致性更强',
  'gpt-image-2.5-flare': '上一代快速版',
  'gpt-image-2.5-sunburst': '上一代精细版',
  'gpt-image-2': '基础版',
}

function round16(v) {
  return Math.max(16, 16 * Math.round(v / 16))
}

/** 按比例 + 目标像素数算出满足上游约束的 size 字符串与宽高。 */
export function computeSize(ratioId, resId) {
  const ratio = RATIOS.find((r) => r.id === ratioId) || RATIOS[0]
  const targetPx = RESOLUTIONS[resId] || RESOLUTIONS['1K']
  const aspect = ratio.w / ratio.h
  let w = Math.sqrt(targetPx * aspect)
  let h = w / aspect
  // 最长边封顶 3840 后等比回缩，再对齐到 16 的倍数
  const longest = Math.max(w, h)
  if (longest > 3840) {
    const s = 3840 / longest
    w *= s
    h *= s
  }
  w = round16(w)
  h = round16(h)
  while (w * h > 8294400 || Math.max(w, h) > 3840) {
    if (w >= h) w -= 16
    else h -= 16
  }
  return { width: w, height: h, size: `${w}x${h}` }
}

/**
 * 风格预设：点一下把风格后缀拼到提示词后面，不改用户原话。
 * 只做「拼后缀」这一件事：改写、扩写留给用户自己在文本框里完成。
 */
export const STYLE_PRESETS = [
  { id: 'photo', label: '真实摄影', suffix: '，真实摄影质感，自然光线，细节丰富' },
  { id: 'product', label: '产品图', suffix: '，电商产品图，纯净背景，突出主体质感' },
  { id: 'poster', label: '海报字', suffix: '，海报设计，文字排版清晰，构图完整' },
  { id: 'illustration', label: '插画', suffix: '，扁平插画风，线条干净，配色明快' },
  { id: 'anime', label: '动漫', suffix: '，日系动漫风，色彩鲜明，线条流畅' },
  { id: 'logo', label: 'Logo', suffix: '，简约 Logo 设计，纯色背景，图形居中' },
  { id: 'ui', label: '界面稿', suffix: '，UI 界面设计稿，布局规整，信息层级清楚' },
  { id: 'infographic', label: '信息图', suffix: '，信息图排版，数据与图标分区清楚' },
]

/** 参考图编辑的常用指令一键填入：只填文本，不自动发送。 */
export const EDIT_SUGGESTIONS = [
  '把背景换成窗边的自然光场景，其余保持不变',
  '去掉画面里的文字和水印，其余保持不变',
  '换成极简产品图风格，纯白背景',
  '把画面改成夜晚氛围，灯光柔和',
  '保持构图不变，换成水彩插画风',
]
