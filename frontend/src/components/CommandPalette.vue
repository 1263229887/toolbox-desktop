<script setup>
/**
 * ⌘K 命令面板：跳工具 / 跳设置 / 检查更新。
 * 键盘在这里收口：↑↓ 选择、Enter 执行、Esc 关闭；打开时把焦点还给触发前的输入框。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'

const props = defineProps({
  open: { type: Boolean, default: false },
  items: { type: Array, default: () => [] },
  onCheckUpdate: { type: Function, default: null },
})
const emit = defineEmits(['update:open', 'check-update', 'android'])

const router = useRouter()
const query = ref('')
const activeIdx = ref(0)
const inputEl = ref(null)
const listEl = ref(null)
let restoreFocus = null

const filtered = computed(() => {
  const kw = query.value.trim().toLowerCase()
  if (!kw) return props.items
  return props.items.filter((it) => it.label.toLowerCase().includes(kw) || (it.hint || '').toLowerCase().includes(kw))
})

function close() {
  emit('update:open', false)
}

function run(item) {
  if (!item) return
  close()
  if (item.action === 'check-update') {
    emit('check-update')
    props.onCheckUpdate?.()
    return
  }
  if (item.action === 'android') {
    emit('android')
    return
  }
  if (item.to) router.push(item.to)
}

function onKeydown(e) {
  if (!props.open) return
  if (e.key === 'Escape') {
    e.preventDefault()
    close()
  } else if (e.key === 'ArrowDown') {
    e.preventDefault()
    activeIdx.value = Math.min(activeIdx.value + 1, Math.max(filtered.value.length - 1, 0))
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    activeIdx.value = Math.max(activeIdx.value - 1, 0)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    run(filtered.value[activeIdx.value])
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
})

watch(
  () => props.open,
  (open) => {
    if (open) {
      restoreFocus = document.activeElement
      query.value = ''
      activeIdx.value = 0
      nextTick(() => inputEl.value?.focus())
    } else if (restoreFocus && typeof restoreFocus.focus === 'function') {
      restoreFocus.focus()
    }
  },
)
</script>

<template>
  <Teleport to="body">
    <Transition name="pal">
      <div v-if="open" class="pal-backdrop" data-chrome @click.self="close">
        <div class="pal-panel" role="dialog" aria-modal="true" aria-label="命令面板">
          <div class="pal-input-row">
            <span class="i-lucide-command size-4 text-ink-3" />
            <input
              ref="inputEl"
              v-model="query"
              class="pal-input"
              placeholder="跳转工具、设置，或检查更新…"
              data-selectable
              autocomplete="off"
            />
            <span class="pal-kbd">esc</span>
          </div>
          <div ref="listEl" class="pal-list" role="listbox">
            <button
              v-for="(item, i) in filtered"
              :key="item.id"
              class="pal-item"
              :class="{ 'is-active': i === activeIdx }"
              role="option"
              :aria-selected="i === activeIdx"
              @mouseenter="activeIdx = i"
              @click="run(item)"
            >
              <span :class="[item.icon, 'size-4 flex-none text-accent']" />
              <span class="min-w-0 flex-1 truncate text-left">{{ item.label }}</span>
              <span v-if="item.hint" class="caption flex-none">{{ item.hint }}</span>
            </button>
            <p v-if="!filtered.length" class="muted px-3 py-4 text-center">没有匹配的命令</p>
          </div>
          <div class="pal-foot caption">
            <span><span class="pal-kbd">↑↓</span> 选择</span>
            <span><span class="pal-kbd">↵</span> 执行</span>
            <span><span class="pal-kbd">esc</span> 关闭</span>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.pal-backdrop {
  position: fixed;
  inset: 0;
  z-index: 85;
  display: flex;
  justify-content: center;
  padding-top: 12vh;
  background: rgba(8, 10, 14, 0.45);
  backdrop-filter: blur(2px);
}

.pal-panel {
  width: min(560px, calc(100vw - 48px));
  height: fit-content;
  overflow: hidden;
  border: 1px solid var(--tb-line);
  border-radius: var(--tb-radius-lg);
  background: var(--tb-surface-raised);
  box-shadow: var(--tb-shadow-overlay);
}

.pal-input-row {
  display: flex;
  align-items: center;
  gap: 10px;
  height: 48px;
  padding: 0 14px;
  border-bottom: 1px solid var(--tb-line);
}

.pal-input {
  min-width: 0;
  flex: 1;
  font-size: 14px;
  color: var(--tb-ink-1);
}

/* 输入框聚焦只靠光标位置表达；全局已压掉它的硬描边，这里再兜一层避免个别内核回退 */
.pal-input:focus-visible { outline: none; }

.pal-input::placeholder {
  color: var(--tb-ink-4);
}

.pal-kbd {
  padding: 1px 6px;
  border: 1px solid var(--tb-line);
  border-radius: 4px;
  background: var(--tb-surface-sunken);
  font-size: 11px;
  color: var(--tb-ink-4);
  white-space: nowrap;
}

.pal-list {
  max-height: 320px;
  overflow-y: auto;
  padding: 6px;
}

.pal-item {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 10px;
  height: 36px;
  padding: 0 10px;
  border-radius: 6px;
  font-size: 13px;
  color: var(--tb-ink-1);
  transition: background-color var(--m-micro);
}

.pal-item.is-active {
  background: var(--tb-accent-soft);
}

.pal-foot {
  display: flex;
  gap: 16px;
  padding: 8px 14px;
  border-top: 1px solid var(--tb-line);
  color: var(--tb-ink-4);
}

.pal-enter-active,
.pal-leave-active {
  transition: opacity var(--m-micro) var(--m-enter);
}

.pal-enter-active .pal-panel,
.pal-leave-active .pal-panel {
  transition: transform var(--m-micro) var(--m-enter);
}

.pal-enter-from,
.pal-leave-to {
  opacity: 0;
}

.pal-enter-from .pal-panel,
.pal-leave-to .pal-panel {
  transform: translateY(-4px);
}

@media (prefers-reduced-motion: reduce) {
  .pal-enter-from .pal-panel,
  .pal-leave-to .pal-panel {
    transform: none;
  }
}
</style>
