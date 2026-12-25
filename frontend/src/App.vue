<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import ctx from '@/services/ctx'
import { BUILTIN_TOOLS } from '@/tools/registry'
import CommandPalette from '@/components/CommandPalette.vue'
import ToastHost from '@/components/ToastHost.vue'
import AndroidShare from '@/components/AndroidShare.vue'
import { openAndroidShare } from '@/services/androidShare'
import { toast } from '@/services/toast'
import { themeLabel, themeMode } from '@/services/theme'

const route = useRoute()
const router = useRouter()

const appInfo = ref(null)
const update = ref({ state: 'idle', message: '' })
const paletteOpen = ref(false)
const sidebarCollapsed = ref(localStorage.getItem('toolbox-sidebar') === 'collapsed')

// 顶部只放工作台入口；设置沉到侧栏底部（桌面应用惯例），更新动作也收回设置页
const nav = [{ to: '/', label: '全部工具', icon: 'i-lucide-layout-grid' }]


const title = computed(() => route.meta?.title || '工具箱')
// ⌘K 既是打开面板、又是默认聚焦搜索框的快捷键：首页搜索框在面板打开时由面板接管
const paletteItems = computed(() => [
  ...BUILTIN_TOOLS.filter((t) => t.status === 'ready').map((t) => ({
    id: `tool:${t.id}`,
    label: `打开「${t.name}」`,
    hint: t.category,
    icon: t.icon,
    to: { name: 'tool', params: { id: t.id } },
  })),
  { id: 'nav:home', label: '回到全部工具', hint: '工作台', icon: 'i-lucide-layout-grid', to: '/' },
  { id: 'nav:settings', label: '打开设置', hint: '设置', icon: 'i-lucide-settings', to: '/settings' },
  { id: 'action:android', label: '手机版安装包', hint: '扫码下载', icon: 'i-lucide-qr-code', action: 'android' },
  { id: 'action:check-update', label: '检查更新', hint: '更新', icon: 'i-lucide-refresh-cw', action: 'check-update' },
])


function checkUpdateNow() {
  // 检查结果走 update:status 事件，设置页「更新」一节就地反馈；侧栏只在有新版本时给设置行留个圆点
  ctx.call('update:check').catch(() => toast('检查更新失败，请稍后再试', 'danger'))
}

function toggleSidebar() {
  sidebarCollapsed.value = !sidebarCollapsed.value
  try {
    localStorage.setItem('toolbox-sidebar', sidebarCollapsed.value ? 'collapsed' : 'expanded')
  } catch {}
}

function onGlobalKey(e) {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    paletteOpen.value = true
  }
  // ⌘1 / ⌘2 切工具：只在工具页数量内生效，数字键不抢输入（输入框里先写完字再切）
  if ((e.metaKey || e.ctrlKey) && /^[1-9]$/.test(e.key)) {
    const tag = e.target?.tagName || ''
    if (/^(input|textarea|select)$/i.test(tag)) return
    const idx = Number(e.key) - 1
    const tool = BUILTIN_TOOLS.filter((t) => t.status === 'ready')[idx]
    if (tool) {
      e.preventDefault()
      router.push({ name: 'tool', params: { id: tool.id } })
    }
  }
}

onMounted(async () => {
  appInfo.value = await ctx.call('app:info').catch(() => null)
  ctx.on('update:status', (payload) => (update.value = payload))
  const settings = await ctx.call('settings:get').catch(() => null)
  // 只在启动后静默查一次；失败不打扰用户，状态留在提示条里等他自己看
  if (settings?.autoCheckUpdate) ctx.call('update:check').catch(() => {})
  window.addEventListener('keydown', onGlobalKey)
})

onBeforeUnmount(() => window.removeEventListener('keydown', onGlobalKey))

function goTool(tool) {
  if (tool.status !== 'ready') return
  router.push({ name: 'tool', params: { id: tool.id } })
}

const themeModeLabel = computed(() => themeLabel())
</script>

<template>
  <div class="app-shell flex h-full text-ink-1">
    <aside
      data-chrome
      class="app-sidebar flex-none flex flex-col border-r border-surface-line"
      :class="{ 'is-collapsed': sidebarCollapsed }"
    >
      <div class="drag titlebar-reserve sidebar-brand flex h-16 items-center gap-3 px-4">
        <img src="./assets/toolbox.png" class="size-8 flex-none" alt="" draggable="false" />
        <span class="sidebar-wordmark min-w-0 flex-1">
          <span class="block text-[13px] font-700 tracking-[-0.01em]">工具箱</span>
          <span class="block text-[11px] text-ink-3">个人工作台</span>
        </span>
        <button
          class="sidebar-collapse-btn no-drag flex-none"
          :class="sidebarCollapsed ? 'sidebar-collapse-collapsed' : ''"
          :title="sidebarCollapsed ? '展开侧栏' : '折叠侧栏'"
          :aria-label="sidebarCollapsed ? '展开侧栏' : '折叠侧栏'"
          :aria-expanded="!sidebarCollapsed"
          @click="toggleSidebar"
        >
          <span :class="sidebarCollapsed ? 'i-lucide-chevrons-right' : 'i-lucide-chevrons-left'" class="size-4" />
        </button>
      </div>

      <nav class="px-3 py-4">
        <RouterLink
          v-for="item in nav"
          :key="item.to"
          :to="item.to"
          class="sidebar-nav-link flex h-10 items-center gap-3 rounded-lg px-3 text-[13px] text-ink-2 transition-[background-color,color] duration-[var(--m-micro)] hover:bg-surface-sunken hover:text-ink-1"
          :class="route.path === item.to ? 'bg-accent-soft text-accent font-600 hover:bg-accent-soft hover:text-accent' : ''"
          :title="sidebarCollapsed ? item.label : undefined"
        >
          <span :class="[item.icon, 'size-4 flex-none']" />
          <span class="sidebar-nav-label">{{ item.label }}</span>
        </RouterLink>
        <button
          class="sidebar-nav-link sidebar-phone-entry no-drag flex h-10 w-full items-center gap-3 rounded-lg px-3 text-left text-[13px] text-ink-2 transition-[background-color,color] duration-[var(--m-micro)] hover:bg-surface-sunken hover:text-ink-1"
          :title="sidebarCollapsed ? '手机版安装包：扫码下载' : '手机扫码下载安卓安装包'"
          @click="openAndroidShare"
        >
          <span class="i-lucide-smartphone size-4 flex-none" />
          <span class="sidebar-nav-label">手机版</span>
          <span v-if="!sidebarCollapsed" class="sidebar-phone-badge ml-auto">扫码</span>
        </button>
      </nav>

      <div class="mt-1 flex-1 overflow-y-auto px-3 pb-3">
        <div class="sidebar-section-label sidebar-nav-label px-3 py-2 text-[12px] font-600 text-ink-3">已安装工具</div>
        <button
          v-for="(tool, idx) in BUILTIN_TOOLS"
          :key="tool.id"
          class="sidebar-tool no-drag flex h-9 w-full items-center gap-3 rounded-lg px-3 text-left text-[12px] transition-[background-color,color] duration-[var(--m-micro)]"
          :class="[
            route.params.id === tool.id ? 'bg-surface-sunken text-ink-1 font-500' : 'text-ink-2 hover:bg-surface-sunken hover:text-ink-1',
            tool.status !== 'ready' ? 'opacity-40 cursor-default' : '',
          ]"
          :disabled="tool.status !== 'ready'"
          :title="sidebarCollapsed ? tool.name : undefined"
          @click="goTool(tool)"
        >
          <span :class="[tool.icon, 'size-4 flex-none text-accent']" />
          <span class="sidebar-tool-name truncate">{{ tool.name }}</span>
          <span v-if="!sidebarCollapsed" class="ml-auto text-[11px] tabular text-ink-4">⌘{{ idx + 1 }}</span>
        </button>
      </div>

      <footer class="flex-none border-t border-surface-line px-3 py-3">
        <RouterLink
          to="/settings"
          class="sidebar-nav-link sidebar-settings-link flex h-9 items-center gap-3 rounded-lg px-3 text-[12px] text-ink-2 transition-[background-color,color] duration-[var(--m-micro)] hover:bg-surface-sunken hover:text-ink-1"
          :class="route.path === '/settings' ? 'bg-accent-soft text-accent font-600 hover:bg-accent-soft hover:text-accent' : ''"
          :title="sidebarCollapsed ? '设置' : undefined"
        >
          <span class="i-lucide-settings size-4 flex-none" />
          <span class="sidebar-nav-label">设置</span>
          <span v-if="update.state === 'available'" class="sidebar-update-dot" aria-label="有新版本" />
        </RouterLink>
        <div class="sidebar-bottom-row">
          <span class="sidebar-footer-copy caption no-drag truncate" :title="`v${appInfo?.version || '0.1.0'} · ${appInfo?.platform || ''}`">
            <template v-if="!sidebarCollapsed">v{{ appInfo?.version || '0.1.0' }}<span class="mx-1 text-line-strong">·</span><span class="uppercase">{{ appInfo?.platform }}</span></template>
            <template v-else>v{{ (appInfo?.version || '0.1.0').split('.')[0] }}</template>
          </span>
        </div>
      </footer>
    </aside>

    <main class="app-main flex min-w-0 flex-1 flex-col">
      <header data-chrome class="drag flex h-14 flex-none items-center gap-3 border-b border-surface-line/80 bg-surface-base/85 px-[clamp(16px,3vw,36px)] backdrop-blur-sm">
        <nav class="flex min-w-0 items-center gap-1.5 text-[12px]" aria-label="面包屑">
          <RouterLink to="/" class="flex-none text-ink-3 transition-[color] duration-[var(--m-micro)] hover:text-ink-1" :class="route.name === 'home' ? 'font-600 text-ink-1' : ''">工作台</RouterLink>
          <template v-if="route.name === 'tool' || route.name === 'settings'">
            <span class="text-ink-4">/</span>
            <span class="truncate font-600 text-ink-1">{{ title }}</span>
          </template>
        </nav>
        <span class="no-drag ml-auto flex items-center gap-2">
          <button
            class="btn-ghost h-8 text-[12px]"
            :title="`外观：${themeModeLabel}（点击切换）`"
            @click="themeMode = themeMode === 'auto' ? 'light' : themeMode === 'light' ? 'dark' : 'auto'"
          >
            <span :class="themeMode === 'dark' ? 'i-lucide-moon' : themeMode === 'light' ? 'i-lucide-sun' : 'i-lucide-monitor'" class="size-3.5" />
            <span class="hidden md:inline">{{ themeModeLabel }}</span>
          </button>
          <button class="btn-ghost h-8 text-[12px]" title="⌘K" @click="paletteOpen = true">
            <span class="i-lucide-command size-3.5" />命令<span class="ml-1 rounded border border-surface-line bg-surface-sunken px-1 text-[11px] tabular text-ink-3">⌘K</span>
          </button>
          <RouterLink v-if="route.name !== 'home'" to="/" class="btn-ghost h-8 text-[12px]">
            <span class="i-lucide-arrow-left size-3.5" />返回
          </RouterLink>
        </span>
      </header>

      <div class="app-content min-h-0 flex-1">
        <RouterView v-slot="{ Component }">
          <Transition name="view" mode="out-in">
            <KeepAlive :max="3">
              <component :is="Component" :key="route.name" />
            </KeepAlive>
          </Transition>
        </RouterView>
      </div>
    </main>

    <CommandPalette v-model:open="paletteOpen" :items="paletteItems" @check-update="checkUpdateNow" @android="openAndroidShare" />
    <AndroidShare />
    <ToastHost />
  </div>
</template>

<style scoped>
.sidebar-phone-badge {
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--tb-accent-soft);
  color: var(--tb-accent);
  font-size: 10px;
  font-weight: 600;
  line-height: 1.5;
}

/* 切工具是高频动作，只做 4px 位移 + 淡入；出场比入场快两成，避免等它 */
.view-enter-active {
  transition:
    opacity var(--m-micro) var(--m-enter),
    transform var(--m-micro) var(--m-enter);
}

.view-leave-active {
  transition:
    opacity 90ms var(--m-enter),
    transform 90ms var(--m-enter);
}

.view-enter-from,
.view-leave-to {
  opacity: 0;
  transform: translateY(var(--m-shift));
}

.tip-enter-active,
.tip-leave-active {
  transition:
    opacity var(--m-micro) var(--m-enter),
    transform var(--m-micro) var(--m-enter);
}

.tip-enter-from,
.tip-leave-to {
  opacity: 0;
  transform: translateY(2px);
}
</style>
