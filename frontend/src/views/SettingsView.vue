<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import ctx from '@/services/ctx'
import Switch from '@/components/Switch.vue'
import { toast } from '@/services/toast'
import { themeLabel, themeMode } from '@/services/theme'
import { openAndroidShare } from '@/services/androidShare'

const api = ctx
const settings = ref(null)
const appInfo = ref(null)
const focusAppError = ref('')
const showToken = ref(false)
const showImageKey = ref(false)
const numErrors = ref({})
const updateStatus = ref({ state: 'idle', message: '' })
const androidInfo = ref(null)

const STRATEGIES = [
  { value: 'auto', label: '自动（推荐）' },
  { value: 'seo', label: '仅 SEO 直连（只支持图文）' },
  { value: 'demoApi', label: '仅解析接口' },
  { value: 'nologo', label: '仅备用接口' },
]

const SECTIONS = [
  { id: 'download', label: '下载' },
  { id: 'parse', label: '在线解析' },
  { id: 'imagegen', label: 'AI 生图' },
  { id: 'eyecare', label: '护眼提醒' },
  { id: 'phone', label: '手机版' },
  { id: 'update', label: '更新' },
  { id: 'about', label: '关于' },
]
const activeSection = ref('download')
let spyObserver = null

onMounted(async () => {
  settings.value = await api.call('settings:get')
  appInfo.value = await api.call('app:info')
  androidInfo.value = await api.call('android:state').catch(() => null)
  // 更新结果订阅：检查/下载状态在本节就地显示（侧栏只留一行小字提醒）
  api.on('update:status', (payload) => (updateStatus.value = payload))
  // 锚点滚动监听：滚到哪节、哪节在导航里亮起来
  spyObserver = new IntersectionObserver(
    (entries) => {
      for (const en of entries) if (en.isIntersecting) activeSection.value = en.target.id
    },
    { rootMargin: '-20% 0px -70% 0px' },
  )
  for (const s of SECTIONS) {
    const el = document.getElementById(`settings-${s.id}`)
    if (el) spyObserver.observe(el)
  }
})

onBeforeUnmount(() => spyObserver?.disconnect())

function scrollToSection(id) {
  activeSection.value = id
  document.getElementById(`settings-${id}`)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

async function patch(next, message = '已保存') {
  settings.value = await api.call('settings:set', next)
  if (message) toast(message, 'ok')
}

// 数字字段：非法值不静默还原，行内红字说明原因；Go 侧另有下限兜底
async function patchNumber(key, event, min, unit) {
  const raw = Number(event.target.value)
  numErrors.value = { ...numErrors.value, [key]: '' }
  if (!Number.isFinite(raw) || raw < min) {
    numErrors.value = { ...numErrors.value, [key]: `至少填 ${min} ${unit}` }
    event.target.value = settings.value[key]
    return
  }
  await patch({ [key]: raw }, '已保存')
}

async function previewBreak() {
  const ok = await api.call('eyecare:preview')
  if (!ok) toast('已有提醒在进行，等它结束再预览', 'warn')
}

async function patchFocusApp(event) {
  focusAppError.value = ''
  await patch({ eyeCareFocusApp: event.target.value.trim() }, '休息结束后切换的应用已更新')
}

// 测试 = 立刻真的把应用切到前台一次，切不动就把原因带回来
async function testFocusApp() {
  focusAppError.value = ''
  const name = (settings.value?.eyeCareFocusApp || '').trim()
  if (!name) {
    focusAppError.value = '先填应用名再测试'
    return
  }
  try {
    await api.call('eyecare:testFocusApp', { name })
    toast(`已把「${name}」切到前台`, 'ok')
  } catch (e) {
    focusAppError.value = e.message || '切换失败'
  }
}

async function pickFolder() {
  const dir = await api.call('dialog:pickFolder', { defaultPath: settings.value.downloadDir })
  if (dir) await patch({ downloadDir: dir }, '下载目录已更新')
}

// 宿主 WebView 不一定弹得出原生确认框，确认做在界面里：第一次点只是进入待确认，5 秒不过自动解除
const confirmingReset = ref(false)
let resetTimer = null
function resetAll() {
  if (!confirmingReset.value) {
    confirmingReset.value = true
    clearTimeout(resetTimer)
    resetTimer = setTimeout(() => (confirmingReset.value = false), 5000)
    return
  }
  clearTimeout(resetTimer)
  confirmingReset.value = false
  api.call('settings:reset').then((next) => {
    settings.value = next
    toast('已恢复默认', 'ok')
  })
}

const themeHint = computed(() => themeLabel())
</script>

<template>
  <div class="settings-layout page-wide" style="max-width: 920px">
    <nav class="settings-nav" aria-label="设置分组">
      <button
        v-for="s in SECTIONS"
        :key="s.id"
        class="settings-nav-item"
        :class="{ 'is-on': activeSection === s.id }"
        @click="scrollToSection(s.id)"
      >
        {{ s.label }}
      </button>
      <div class="settings-nav-theme">
        <button
          class="settings-nav-item settings-theme-btn"
          :title="`外观：${themeHint}（点击切换）`"
          @click="themeMode = themeMode === 'auto' ? 'light' : themeMode === 'light' ? 'dark' : 'auto'"
        >
          <span :class="themeMode === 'dark' ? 'i-lucide-moon' : themeMode === 'light' ? 'i-lucide-sun' : 'i-lucide-monitor'" class="size-3.5 flex-none" />
          <span class="truncate">外观 · {{ themeHint }}</span>
        </button>
      </div>
    </nav>

    <div v-if="settings" class="min-w-0 flex-1 space-y-4">
      <section id="settings-download" class="card p-4 scroll-mt-4">
        <div class="label mb-3">下载</div>
        <div class="flex items-center gap-2">
          <span class="field flex min-w-0 flex-1 items-center truncate" data-selectable>{{ settings.downloadDir }}</span>
          <button class="btn-plain flex-none" @click="pickFolder">选择目录</button>
        </div>
        <p class="muted mt-2">解析结果都落在这个目录下的日期子目录里。</p>
      </section>

      <section id="settings-parse" class="card p-4 scroll-mt-4">
        <div class="label mb-2">在线解析</div>
        <details class="settings-note">
          <summary>链路策略说明</summary>
          <p>
            图文走 SEO 直连：不经过任何第三方，但只覆盖图文作品。视频必须走解析接口，因为视频页面里不含直链。
            备用接口按次计费，只在填了 token 时启用。改动立即对新一次解析生效，已解析出的结果不受影响。
            小红书与 X 不走下面这套策略：小红书用移动端页面直取；X 先走官方 syndication 接口，被拒时自动退到 fxtwitter 备用源，都是平台直连，策略切换不影响它们。
          </p>
        </details>
        <label class="mb-3 mt-3 block">
          <span class="label mb-1 block">链路策略</span>
          <select class="field w-full" :value="settings.parseStrategy" @change="patch({ parseStrategy: $event.target.value }, '解析策略已更新')">
            <option v-for="s in STRATEGIES" :key="s.value" :value="s.value">{{ s.label }}</option>
          </select>
        </label>
        <label class="mb-3 block">
          <span class="label mb-1 block">解析接口地址</span>
          <input class="field w-full" :value="settings.demoApiHost" data-selectable @change="patch({ demoApiHost: $event.target.value })" />
        </label>
        <div class="grid grid-cols-2 gap-3">
          <label class="block">
            <span class="label mb-1 block">备用接口地址</span>
            <input class="field w-full" :value="settings.nologoEndpoint" data-selectable @change="patch({ nologoEndpoint: $event.target.value })" />
          </label>
          <label class="block">
            <span class="label mb-1 block">备用接口 token</span>
            <span class="flex items-center gap-1">
              <input
                class="field min-w-0 flex-1"
                :value="settings.nologoToken"
                :type="showToken ? 'text' : 'password'"
                autocomplete="off"
                @change="patch({ nologoToken: $event.target.value }, 'token 已更新')"
              />
              <button type="button" class="token-eye" :aria-label="showToken ? '隐藏 token' : '显示 token'" @click="showToken = !showToken">
                <span :class="showToken ? 'i-lucide-eye-off' : 'i-lucide-eye'" class="size-4" />
              </button>
            </span>
          </label>
        </div>
      </section>

      <section id="settings-imagegen" class="card p-4 scroll-mt-4">
        <div class="label mb-2">AI 生图</div>
        <details class="settings-note">
          <summary>连接说明</summary>
          <p>
            默认走图片工坊的公开代理（你填的 /v1 地址会被归一到站点根再调 /api）。换官方 OpenAI 地址需另行适配，本页按工坊口径工作。
            密钥只落本机凭证文件，不进普通设置与安装包；改动立即对下一次生成生效。
          </p>
        </details>
        <label class="mb-3 mt-3 block">
          <span class="label mb-1 block">服务地址</span>
          <input class="field w-full" :value="settings.imagegenBaseUrl" data-selectable @change="patch({ imagegenBaseUrl: $event.target.value }, '服务地址已更新')" />
        </label>
        <div class="grid grid-cols-2 gap-3">
          <label class="block">
            <span class="label mb-1 block">API 密钥</span>
            <span class="flex items-center gap-1">
              <input
                class="field min-w-0 flex-1"
                :value="settings.imagegenApiKey"
                :type="showImageKey ? 'text' : 'password'"
                autocomplete="off"
                placeholder="sk-…"
                @change="patch({ imagegenApiKey: $event.target.value }, '密钥已更新')"
              />
              <button type="button" class="token-eye" :aria-label="showImageKey ? '隐藏密钥' : '显示密钥'" @click="showImageKey = !showImageKey">
                <span :class="showImageKey ? 'i-lucide-eye-off' : 'i-lucide-eye'" class="size-4" />
              </button>
            </span>
          </label>
          <label class="block">
            <span class="label mb-1 block">默认模型</span>
            <input class="field w-full" :value="settings.imagegenModel" data-selectable placeholder="gpt-image-2.6-flare" @change="patch({ imagegenModel: $event.target.value }, '默认模型已更新')" />
          </label>
        </div>
        <p class="muted mt-2">模型在「AI 生图」工具页里点「刷新」在线拉取，选中的模型会记为默认。</p>
      </section>

      <section id="settings-eyecare" class="card p-4 scroll-mt-4">
        <div class="label mb-2">护眼提醒</div>
        <details class="settings-note">
          <summary>提醒如何工作</summary>
          <p>
            到点后进入全屏倒计时提醒离开屏幕：远眺提醒看至少 6 米外的远处，起身提醒离开座位活动。
            两种提醒撞在一起时以起身活动为准；计时只在正常使用电脑时累计，休息与休眠期间不走表。
          </p>
        </details>
        <Switch v-model="settings.eyeCareEnabled" class="mt-3" @update:model-value="patch({ eyeCareEnabled: $event }, $event ? '护眼提醒已开启' : '护眼提醒已关闭')">
          开启护眼提醒
        </Switch>
        <div class="mt-3 grid grid-cols-2 gap-3">
          <label class="block">
            <span class="label mb-1 block">远眺间隔（分钟）</span>
            <input type="number" class="field w-full" min="1" :value="settings.eyeCareInterval" @change="patchNumber('eyeCareInterval', $event, 1, '分钟')" />
            <span v-if="numErrors.eyeCareInterval" class="num-error">{{ numErrors.eyeCareInterval }}</span>
          </label>
          <label class="block">
            <span class="label mb-1 block">远眺休息（秒）</span>
            <input type="number" class="field w-full" min="5" :value="settings.eyeCareRest" @change="patchNumber('eyeCareRest', $event, 5, '秒')" />
            <span v-if="numErrors.eyeCareRest" class="num-error">{{ numErrors.eyeCareRest }}</span>
          </label>
          <label class="block">
            <span class="label mb-1 block">起身间隔（分钟）</span>
            <input type="number" class="field w-full" min="1" :value="settings.standUpInterval" @change="patchNumber('standUpInterval', $event, 1, '分钟')" />
            <span v-if="numErrors.standUpInterval" class="num-error">{{ numErrors.standUpInterval }}</span>
          </label>
          <label class="block">
            <span class="label mb-1 block">起身休息（分钟）</span>
            <input type="number" class="field w-full" min="1" :value="settings.standUpRest" @change="patchNumber('standUpRest', $event, 1, '分钟')" />
            <span v-if="numErrors.standUpRest" class="num-error">{{ numErrors.standUpRest }}</span>
          </label>
        </div>
        <div v-if="settings.eyeCareEnabled" class="mt-3 block">
          <span class="label mb-1 block">休息结束后切到应用（仅 macOS）</span>
          <div class="flex items-center gap-2">
            <input class="field w-full" placeholder="留空则自动回到休息前的应用" :value="settings.eyeCareFocusApp" data-selectable @change="patchFocusApp" />
            <button class="btn-plain flex-none" @click="testFocusApp">测试</button>
          </div>
          <p class="muted mt-1">填 macOS 应用名（如 Visual Studio Code、微信）。休息结束时把它调到前台，没在运行会直接启动；「测试」会立即切换一次。</p>
          <p v-if="focusAppError" class="mt-1 text-[12px] text-danger">{{ focusAppError }}</p>
        </div>
        <div v-if="settings.eyeCareEnabled" class="mt-3 flex items-center gap-2">
          <button class="btn-plain" @click="previewBreak">立即预览一次远眺提醒</button>
          <span class="muted">全屏倒计时，点「跳过本次」或按 esc 退出</span>
        </div>
      </section>

      <section id="settings-phone" class="card p-4 scroll-mt-4">
        <div class="label mb-2">手机版（Android）</div>
        <p class="muted">手机和电脑在同一 Wi-Fi 时，点一下生成二维码，手机浏览器扫码即可下载安装包；不经过公网。</p>
        <div v-if="androidInfo?.apk" class="mt-3 flex items-center gap-2 text-[12px] text-ink-2" data-selectable>
          <span class="i-lucide-smartphone size-4 flex-none text-accent" />
          <span class="min-w-0 flex-1 truncate">{{ androidInfo.apk.name }}</span>
          <span v-if="androidInfo.apk.version" class="caption flex-none tabular">v{{ androidInfo.apk.version }}</span>
        </div>
        <p v-else class="mt-3 text-[12px] text-warn">还没找到安卓安装包：弹层里可以导入 .apk，或把安装包放到数据目录的 android/ 下。</p>
        <div class="mt-3 flex flex-wrap items-center gap-2">
          <button class="btn-primary" @click="openAndroidShare">
            <span class="i-lucide-qr-code size-3.5" />显示二维码
          </button>
        </div>
      </section>

      <section id="settings-update" class="card p-4 scroll-mt-4">
        <div class="label mb-3">更新</div>
        <Switch v-model="settings.autoCheckUpdate" @update:model-value="patch({ autoCheckUpdate: $event }, '启动时自动检查已更新')">
          启动时自动检查更新
        </Switch>
        <p class="muted mt-2">更新发布在 GitHub Releases；发现新版本后可到发布页下载安装包。</p>
        <div class="mt-3 flex flex-wrap items-center gap-2">
          <button class="btn-plain" :disabled="updateStatus.state === 'checking'" @click="api.call('update:check')">
            <span v-if="updateStatus.state === 'checking'" class="i-lucide-loader-circle size-3.5 animate-spin" />
            {{ updateStatus.state === 'checking' ? '检查中…' : '立即检查' }}
          </button>
          <button v-if="updateStatus.state === 'available'" class="btn-primary" @click="api.call('update:download')">下载新版本</button>
          <button v-if="updateStatus.state === 'error'" class="btn-ghost" @click="api.call('update:releasePage')">
            打开下载页<span class="caption ml-1">(403) 多半是缓存，大概率过会儿能打开</span>
          </button>
        </div>
        <p v-if="updateStatus.state === 'error' && updateStatus.message" class="mt-2 text-[12px] text-danger" data-selectable>{{ updateStatus.message }}</p>
        <p v-else-if="updateStatus.state === 'up-to-date'" class="mt-2 text-[12px] text-ok">已是最新版本</p>
        <p v-else-if="updateStatus.state !== 'idle' && updateStatus.message" class="mt-2 text-[12px] text-ink-2" data-selectable>{{ updateStatus.message }}</p>
      </section>

      <section id="settings-about" class="card p-4 scroll-mt-4">
        <div class="label mb-2">关于</div>
        <ul v-if="appInfo" class="muted tabular space-y-1" data-selectable>
          <li>版本 {{ appInfo.version }} · Go {{ appInfo.goVersion }} · {{ appInfo.platform }}</li>
          <li class="break-all">数据目录 {{ appInfo.userData }}</li>
        </ul>
        <div class="mt-3 flex flex-wrap items-center gap-2">
          <button class="btn-plain" :class="confirmingReset ? 'border-warn-line bg-warn-soft text-warn' : ''" @click="resetAll">
            {{ confirmingReset ? '再点一次确认恢复（5 秒内有效）' : '恢复默认设置' }}
          </button>
          <span v-if="confirmingReset" class="text-[12px] text-warn">会清掉解析接口地址和备用 token</span>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.settings-layout {
  display: flex;
  gap: 20px;
  align-items: flex-start;
}

.settings-nav {
  position: sticky;
  top: 20px;
  display: flex;
  width: 148px;
  flex: none;
  flex-direction: column;
  gap: 2px;
}

.settings-nav-item {
  height: 30px;
  padding: 0 10px;
  border-radius: 6px;
  text-align: left;
  font-size: 12px;
  color: var(--tb-ink-2);
  transition: background-color var(--m-micro), color var(--m-micro);
}

.settings-nav-item:hover {
  background: var(--tb-surface-sunken);
  color: var(--tb-ink-1);
}

.settings-nav-item.is-on {
  background: var(--tb-accent-soft);
  color: var(--tb-accent);
  font-weight: 600;
}

.settings-nav-theme {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-top: 16px;
  padding-top: 12px;
  border-top: 1px solid var(--tb-line);
}

.settings-theme-btn {
  display: flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
}

.settings-theme-hint {
  padding: 0 10px;
  white-space: nowrap;
}

.settings-note {
  border: 1px solid var(--tb-line);
  border-radius: var(--tb-radius-sm);
  background: var(--tb-surface-sunken);
  padding: 8px 12px;
  font-size: 12px;
  color: var(--tb-ink-2);
}

.settings-note summary {
  cursor: pointer;
  font-weight: 600;
  color: var(--tb-ink-3);
  list-style: none;
}

.settings-note summary::-webkit-details-marker { display: none; }
.settings-note p { margin-top: 8px; line-height: 1.7; }

.token-eye {
  display: grid;
  flex: none;
  width: 28px;
  height: 28px;
  place-items: center;
  border-radius: 6px;
  color: var(--tb-ink-4);
  transition: background-color var(--m-micro), color var(--m-micro);
}

.token-eye:hover { background: var(--tb-surface-sunken); color: var(--tb-ink-1); }

.num-error {
  display: block;
  margin-top: 4px;
  font-size: 11px;
  color: var(--tb-danger);
}

@media (max-width: 720px) {
  .settings-layout { flex-direction: column; }
  .settings-nav { position: static; width: 100%; flex-direction: row; flex-wrap: wrap; }
  .settings-nav-theme { margin-top: 0; padding-top: 0; border-top: none; margin-left: auto; align-items: flex-end; }
  .settings-theme-btn { width: auto; }
}
</style>
