/* @unocss-include 工具图标只以字符串形式写在本文件里，UnoCSS 默认只扫 .vue，
   不加这句开发态不会生成对应图标 CSS（工具行只剩空框）。新增工具图标不必再改 uno.config.js。 */
/**
 * 内置工具清单。曾经这里还合并按需下载的插件（plugins:list / 市场清单），
 * 2026-12 起收敛为单工具客户端，插件体系已整体移除，只剩内置项。
 */
export const BUILTIN_TOOLS = [
  {
    id: 'douyin-parse',
    name: '在线解析',
    summary: '粘贴抖音 / 小红书 / X 分享口令，取回无水印原图与视频',
    icon: 'i-lucide-download',
    category: '媒体',
    source: 'builtin',
    status: 'ready',
    capabilities: ['douyin:parse', 'media:save', 'shell:openPath', 'clipboard:readText'],
    loader: () => import('@/tools/douyin/Index.vue'),
  },
  {
    id: 'pack-release',
    name: '打包发布',
    summary: '通关宝前台与后管 · 发布测试包或交付生产包',
    icon: 'i-lucide-rocket',
    category: '发布',
    // 撑满可用高度：页面本身不滚动，只让终端区域内部滚动
    full: true,
    source: 'builtin',
    status: 'ready',
    capabilities: [],
    loader: () => import('@/tools/pack-release/Index.vue'),
  },
  {
    id: 'imagegen',
    name: 'AI 生图',
    summary: '用文字生成图片，或导入参考图继续编辑',
    icon: 'i-lucide-image-plus',
    category: '创作',
    // 生图页同样满高：左控制台自滚、右画布自滚，页面本身不滚动
    full: true,
    source: 'builtin',
    status: 'ready',
    capabilities: ['imagegen:generate', 'imagegen:list', 'imagegen:models', 'imagegen:save', 'imagegen:delete', 'shell:openPath', 'clipboard:readText'],
    loader: () => import('@/tools/imagegen/Index.vue'),
  },
  {
    id: 'transfer',
    name: '局域网快传',
    summary: '同一网络下，手机扫码与电脑对话式互发文字与文件',
    icon: 'i-lucide-monitor-smartphone',
    category: '传输',
    // 对话流满高：消息区自滚，输入框钉在卡片底部
    full: true,
    source: 'builtin',
    status: 'ready',
    capabilities: ['transfer:addresses', 'transfer:start', 'transfer:pick', 'transfer:send', 'transfer:state', 'transfer:remove', 'transfer:stop', 'shell:openPath'],
    loader: () => import('@/tools/transfer/Index.vue'),
  },
  {
    id: 'workspace',
    name: '个人启动台',
    summary: '分组管理应用与书签，一键打开或退出',
    icon: 'i-lucide-panels-top-left',
    category: '效率',
    source: 'builtin',
    status: 'ready',
    capabilities: ['workspace:apps', 'workspace:action'],
    loader: () => import('@/tools/workspace/Index.vue'),
  },
]

export function useTools() {
  const byId = (id) => BUILTIN_TOOLS.find((t) => t.id === id)
  return { tools: BUILTIN_TOOLS, byId }
}
