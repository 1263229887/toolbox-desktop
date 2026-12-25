<script setup>
/**
 * 开关：外观对齐设计令牌，键盘与读屏走原生 checkbox（switch 语义）。
 * 显式 disabled 与全站一致：禁用即置灰，不偷偷变成只读。
 */
const model = defineModel({ type: Boolean, default: false })
const props = defineProps({ disabled: { type: Boolean, default: false } })
</script>

<template>
  <label class="switch-wrap" :class="{ 'is-disabled': props.disabled }">
    <input v-model="model" type="checkbox" role="switch" class="switch-input" :disabled="props.disabled" />
    <span class="switch-ui" aria-hidden="true"><span class="switch-knob" /></span>
    <slot />
  </label>
</template>

<style scoped>
.switch-wrap {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  font-size: 12px;
  color: var(--tb-ink-1);
  user-select: none;
}

.switch-wrap.is-disabled {
  opacity: 0.45;
  cursor: default;
}

/* 原生控件只留键盘焦点，不参与视觉（外观全由下面的拨杆承担） */
.switch-input {
  position: absolute;
  width: 1px;
  height: 1px;
  opacity: 0;
}

.switch-ui {
  position: relative;
  display: inline-flex;
  width: 36px;
  height: 20px;
  flex: none;
  align-items: center;
  padding: 2px;
  border-radius: 999px;
  background: var(--tb-line-strong);
  transition: background-color var(--m-micro);
}

.switch-knob {
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: #fff;
  box-shadow: 0 1px 3px rgba(16, 22, 30, 0.25);
  transition: transform var(--m-micro) var(--m-enter);
}

.switch-wrap:has(.switch-input:checked) .switch-ui {
  background: var(--tb-accent);
}

.switch-wrap:has(.switch-input:checked) .switch-knob {
  transform: translateX(16px);
}

.switch-wrap:has(.switch-input:focus-visible) .switch-ui {
  box-shadow: var(--tb-focus);
}
</style>
