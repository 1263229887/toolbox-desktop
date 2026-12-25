<script setup>
/**
 * 「手机版」弹层：电脑和手机在同一局域网时，起一个临时 HTTP 服务给安卓安装包，
 * 弹层里给二维码，手机扫码进落地页点「下载安装包」即可。
 *
 * 服务只在弹层打开期间存在：关弹层就停（桌面端退出也由 Go 侧 OnShutdown 兜底关掉），
 * 每次打开都换一个随机口令前缀，旧链接立刻失效。安装包从数据目录/android 或仓库
 * android/dist 找最新的 toolbox-android-*.apk，也可以在弹层里「导入安装包」。
 */
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Clipboard } from '@wailsio/runtime'
import ctx from '@/services/ctx'
import { toast } from '@/services/toast'
import { androidShareOpen } from '@/services/androidShare'

const state = ref(null) // { active, link, qr, ip, apk, addresses }
const loading = ref(false)
const picking = ref(false)
const error = ref('')
let restoreFocus = null

const active = computed(() => !!state.value?.active)
const addresses = computed(() => state.value?.addresses || [])
const apk = computed(() => state.value?.apk || null)
const link = computed(() => state.value?.link || '')
const qr = computed(() => state.value?.qr || '')
const ip = computed(() => state.value?.ip || '')

function fmtSize(n) {
  if (!n) return ''
  if (n < 1048576) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1048576).toFixed(1)} MB`
}

function apkLine(a) {
  if (!a) return ''
  const ver = a.version ? `v${a.version} · ` : ''
  return `${ver}${fmtSize(a.size)} · ${a.name}`
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    state.value = await ctx.call('android:state')
  } catch (e) {
    error.value = e.message || '读取安装包状态失败'
  } finally {
    loading.value = false
  }
}

async function openShare(ipValue) {
  if (!ipValue) {
    error.value = '没有可用的局域网地址，请连接 Wi-Fi 或有线网络后重试'
    return
  }
  error.value = ''
  try {
    state.value = { ...(state.value || {}), ...(await ctx.call('android:open', { ip: ipValue })) }
  } catch (e) {
    error.value = e.message || '开启分享失败'
  }
}

async function stopShare() {
  try {
    await ctx.call('android:stop')
  } catch {}
  state.value = { ...(state.value || {}), active: false, link: '', qr: '', ip: '' }
}

async function pickApk() {
  if (picking.value) return
  picking.value = true
  error.value = ''
  try {
    const res = await ctx.call('android:pick')
    if (res?.picked === false) return
    if (res?.active) {
      state.value = { ...(state.value || {}), ...res }
      toast('已导入并切换安装包', 'ok')
      return
    }
    // 没在分享中：只刷新安装包信息
    await load()
    toast('已导入安装包', 'ok')
  } catch (e) {
    error.value = e.message || '导入安装包失败'
  } finally {
    picking.value = false
  }
}

async function copyLink() {
  if (!link.value) return
  try {
    await Clipboard.SetText(link.value)
    toast('下载地址已复制', 'ok')
  } catch {
    error.value = '复制失败，请选中地址手动复制'
  }
}

async function close() {
  if (active.value) await stopShare()
  androidShareOpen.value = false
}

function onKeydown(e) {
  if (!androidShareOpen.value) return
  if (e.key === 'Escape') {
    e.preventDefault()
    close()
  }
}

watch(
  androidShareOpen,
  async (open) => {
    if (open) {
      restoreFocus = document.activeElement
      await load()
      // 有安装包且只有一个局域网 IP 时自动开；多网卡让用户点一下选哪个地址
      const list = state.value?.addresses || []
      if (state.value?.apk && list.length === 1 && !state.value?.active) {
        await openShare(list[0])
      }
    } else {
      if (state.value?.active) await stopShare()
      state.value = null
      error.value = ''
      if (restoreFocus && typeof restoreFocus.focus === 'function') restoreFocus.focus()
    }
  },
)

window.addEventListener('keydown', onKeydown)
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  if (active.value) stopShare().catch(() => {})
})
</script>

<template>
  <Teleport to="body">
    <Transition name="ash">
      <div v-if="androidShareOpen" class="ash-backdrop" data-chrome @click.self="close">
        <div class="ash-panel" role="dialog" aria-modal="true" aria-label="手机版安装包">
          <header class="ash-head">
            <div class="min-w-0 flex-1">
              <h2>手机版</h2>
              <p class="caption">手机扫二维码，浏览器里点一下就能下载安装</p>
            </div>
            <button class="ash-icon-btn" aria-label="关闭" @click="close">
              <span class="i-lucide-x size-4" />
            </button>
          </header>

          <div v-if="loading && !state" class="ash-empty muted">正在读取安装包…</div>

          <template v-else>
            <!-- 没有安装包 -->
            <div v-if="!apk" class="ash-empty">
              <span class="i-lucide-package-open ash-empty-icon" />
              <p class="ash-empty-title">还没找到安卓安装包</p>
              <p class="muted">点下面导入一个 .apk，或把它放到数据目录的 <code>android/</code> 下。</p>
              <button class="btn-plain mt-3" :disabled="picking" @click="pickApk">
                <span v-if="picking" class="i-lucide-loader-circle size-3.5 animate-spin" />
                <span v-else class="i-lucide-upload size-3.5" />
                导入安装包
              </button>
            </div>

            <!-- 有安装包但没在分享：选 IP 开启 -->
            <div v-else-if="!active" class="ash-body">
              <div class="ash-apk-row">
                <span class="i-lucide-smartphone ash-apk-icon" />
                <div class="min-w-0 flex-1">
                  <div class="ash-apk-name truncate">{{ apk.name }}</div>
                  <div class="caption">{{ apkLine(apk) }}</div>
                </div>
                <button class="btn-ghost h-7 flex-none text-[12px]" :disabled="picking" @click="pickApk">换一个</button>
              </div>
              <template v-if="addresses.length">
                <p class="label mt-4 mb-2 block">{{ addresses.length > 1 ? '选择手机能访问的局域网地址' : '局域网地址' }}</p>
                <div class="ash-ip-list">
                  <button
                    v-for="addr in addresses"
                    :key="addr"
                    class="ash-ip-row"
                    @click="openShare(addr)"
                  >
                    <span class="i-lucide-wifi size-4 flex-none text-accent" />
                    <span class="min-w-0 flex-1 text-left tabular">{{ addr }}</span>
                    <span class="caption flex-none">生成二维码</span>
                    <span class="i-lucide-chevron-right size-4 flex-none text-ink-4" />
                  </button>
                </div>
              </template>
              <div v-else class="alert-warn mt-3">
                <span class="i-lucide-wifi-off size-4 flex-none" />
                <span>没有找到局域网地址，请确认电脑连了 Wi-Fi 或有线网络。</span>
              </div>
            </div>

            <!-- 分享中：二维码 + 地址 -->
            <div v-else class="ash-body">
              <div class="ash-qr-wrap">
                <img class="ash-qr" :src="qr" alt="手机版下载二维码" draggable="false" />
              </div>
              <p class="ash-hint">用手机相机或浏览器扫码，打开后点「下载安装包」</p>
              <div class="ash-link-row">
                <code class="ash-link tabular" data-selectable>{{ link }}</code>
                <button class="btn-ghost h-7 flex-none text-[12px]" @click="copyLink">
                  <span class="i-lucide-copy size-3.5" />复制
                </button>
              </div>
              <div class="ash-apk-row ash-apk-row-mt">
                <span class="i-lucide-smartphone ash-apk-icon" />
                <div class="min-w-0 flex-1">
                  <div class="ash-apk-name truncate">{{ apk.name }}</div>
                  <div class="caption">{{ apkLine(apk) }} · 经 {{ ip }}</div>
                </div>
                <button class="btn-ghost h-7 flex-none text-[12px]" :disabled="picking" @click="pickApk">换一个</button>
              </div>
              <p class="ash-note caption">
                只在弹层打开期间可访问，关掉即失效；手机和电脑要在同一个 Wi-Fi。首次安装需在系统设置里允许浏览器「安装未知应用」。
              </p>
            </div>

            <p v-if="error" class="ash-error" role="alert">{{ error }}</p>
          </template>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.ash-backdrop {
  position: fixed;
  inset: 0;
  z-index: 86;
  display: flex;
  justify-content: center;
  align-items: flex-start;
  padding-top: 12vh;
  background: rgba(8, 10, 14, 0.45);
  backdrop-filter: blur(2px);
}

.ash-panel {
  width: min(440px, calc(100vw - 48px));
  max-height: 76vh;
  overflow-y: auto;
  border: 1px solid var(--tb-line);
  border-radius: var(--tb-radius-lg);
  background: var(--tb-surface-raised);
  box-shadow: var(--tb-shadow-overlay);
}

.ash-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 16px 16px 12px;
  border-bottom: 1px solid var(--tb-line);
}

.ash-head h2 {
  font-size: 15px;
  font-weight: 700;
  color: var(--tb-ink-1);
}

.ash-head p {
  margin-top: 2px;
}

.ash-icon-btn {
  display: grid;
  flex: none;
  width: 28px;
  height: 28px;
  place-items: center;
  border-radius: 6px;
  color: var(--tb-ink-3);
  transition: background-color var(--m-micro), color var(--m-micro);
}

.ash-icon-btn:hover {
  background: var(--tb-surface-sunken);
  color: var(--tb-ink-1);
}

.ash-body {
  padding: 14px 16px 16px;
}

.ash-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 28px 20px 24px;
  text-align: center;
}

.ash-empty-icon {
  font-size: 28px;
  color: var(--tb-ink-4);
}

.ash-empty-title {
  margin-top: 10px;
  font-size: 13px;
  font-weight: 600;
  color: var(--tb-ink-1);
}

.ash-empty p.muted {
  margin-top: 4px;
  line-height: 1.65;
}

.ash-empty code {
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--tb-surface-sunken);
  font-size: 12px;
}

.ash-apk-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border: 1px solid var(--tb-line);
  border-radius: var(--tb-radius-sm);
  background: var(--tb-surface-sunken);
}

.ash-apk-row-mt {
  margin-top: 12px;
}

.ash-apk-icon {
  font-size: 18px;
  color: var(--tb-accent);
}

.ash-apk-name {
  font-size: 13px;
  font-weight: 600;
  color: var(--tb-ink-1);
}

.ash-ip-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ash-ip-row {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 8px;
  height: 40px;
  padding: 0 10px;
  border: 1px solid var(--tb-line);
  border-radius: var(--tb-radius-sm);
  background: var(--tb-surface-raised);
  font-size: 13px;
  color: var(--tb-ink-1);
  transition: border-color var(--m-micro), background-color var(--m-micro);
}

.ash-ip-row:hover {
  border-color: var(--tb-accent);
  background: var(--tb-accent-soft);
}

.ash-qr-wrap {
  display: flex;
  justify-content: center;
}

.ash-qr {
  width: 196px;
  height: 196px;
  padding: 10px;
  border: 1px solid var(--tb-line);
  border-radius: var(--tb-radius-md);
  background: #fff;
  image-rendering: pixelated;
}

.ash-hint {
  margin-top: 10px;
  text-align: center;
  font-size: 12px;
  color: var(--tb-ink-2);
}

.ash-link-row {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 10px;
  padding: 6px 6px 6px 10px;
  border: 1px solid var(--tb-line);
  border-radius: var(--tb-radius-sm);
  background: var(--tb-surface-sunken);
}

.ash-link {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12px;
  color: var(--tb-ink-2);
}

.ash-note {
  margin-top: 12px;
  line-height: 1.65;
}

.ash-error {
  margin: 0 16px 14px;
  padding: 8px 10px;
  border: 1px solid var(--tb-danger-line);
  border-radius: var(--tb-radius-sm);
  background: var(--tb-danger-soft);
  font-size: 12px;
  color: var(--tb-danger);
}

.ash-enter-active,
.ash-leave-active {
  transition: opacity var(--m-micro) var(--m-enter);
}

.ash-enter-active .ash-panel,
.ash-leave-active .ash-panel {
  transition: transform var(--m-micro) var(--m-enter);
}

.ash-enter-from,
.ash-leave-to {
  opacity: 0;
}

.ash-enter-from .ash-panel,
.ash-leave-to .ash-panel {
  transform: translateY(var(--m-shift)) scale(0.985);
}
</style>
