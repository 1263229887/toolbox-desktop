<script setup>
import { dismissToast, useToasts } from '@/services/toast'

const { items } = useToasts()

const ICON = {
  ok: 'i-lucide-circle-check',
  warn: 'i-lucide-triangle-alert',
  danger: 'i-lucide-circle-alert',
  info: 'i-lucide-info',
}
</script>

<template>
  <Teleport to="body">
    <div class="toast-host" data-chrome aria-live="polite">
      <TransitionGroup name="toast" tag="div">
        <div v-for="t in items" :key="t.id" class="toast-item" :class="`tone-${t.tone}`">
          <span :class="[ICON[t.tone] || ICON.info, 'size-4 flex-none']" />
          <span class="min-w-0 flex-1 truncate" :title="t.message">{{ t.message }}</span>
          <button class="toast-close" :aria-label="关闭提示" @click="dismissToast(t.id)">
            <span class="i-lucide-x size-3.5" />
          </button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>

<style scoped>
.toast-host {
  position: fixed;
  right: 16px;
  bottom: 16px;
  z-index: 90;
  display: flex;
  flex-direction: column;
  gap: 8px;
  pointer-events: none;
}

.toast-item {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 220px;
  max-width: 360px;
  padding: 9px 10px 9px 12px;
  border: 1px solid var(--tb-line);
  border-radius: var(--tb-radius-md);
  background: var(--tb-surface-raised);
  box-shadow: var(--tb-shadow-toast);
  font-size: 12px;
  color: var(--tb-ink-1);
  pointer-events: auto;
}

.toast-item.tone-ok > span:first-child { color: var(--tb-ok); }
.toast-item.tone-warn > span:first-child { color: var(--tb-warn); }
.toast-item.tone-danger > span:first-child { color: var(--tb-danger); }
.toast-item.tone-info > span:first-child { color: var(--tb-accent); }

.toast-close {
  display: grid;
  flex: none;
  width: 22px;
  height: 22px;
  place-items: center;
  border-radius: 5px;
  color: var(--tb-ink-4);
  transition: background-color var(--m-micro), color var(--m-micro);
}

.toast-close:hover {
  background: var(--tb-surface-sunken);
  color: var(--tb-ink-1);
}

.toast-enter-active,
.toast-leave-active {
  transition: opacity var(--m-micro) var(--m-enter), transform var(--m-micro) var(--m-enter);
}

.toast-enter-from,
.toast-leave-to {
  opacity: 0;
  transform: translateY(4px);
}
</style>
