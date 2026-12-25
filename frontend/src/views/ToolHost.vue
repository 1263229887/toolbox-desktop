<script setup>
import { defineAsyncComponent, markRaw, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useTools } from '@/tools/registry'

const route = useRoute()
const { byId } = useTools()

// 组件定义必须 markRaw/shallowRef：放进 ref() 会被做成 reactive，事件和状态会失灵
const view = shallowRef(null)
// 当前工具的描述：根元素按它决定是普通布局还是满高布局
const tool = ref(null)
const error = ref('')
const loading = ref(false)

async function resolve(id) {
  loading.value = true
  error.value = ''
  view.value = null
  try {
    const found = byId(id)
    if (!found) {
      error.value = `没有 id 为 ${id} 的工具`
      return
    }
    // tool 必须先赋值再渲染：根元素按它决定是普通布局还是满高布局
    tool.value = found
    route.meta.title = found.name
    view.value = markRaw(defineAsyncComponent(found.loader))
  } catch (e) {
    error.value = `加载失败：${e.message}`
  } finally {
    loading.value = false
  }
}

watch(() => route.params.id, (id) => resolve(id), { immediate: true })
</script>

<template>
  <!-- 满高布局按视口算（减掉 56px 顶栏）：外壳 .app-content 是 flex 子项，WebKit 不会把它的拉伸高度当成
       子元素百分比高度的依据，写 h-full 会退化成内容高度、把页面撑出滚动条 -->
  <div :class="tool?.full ? 'flex h-[calc(100vh-56px)] flex-col px-5 py-4' : 'mx-auto max-w-[1040px] px-5 py-5'">
    <p v-if="loading" class="muted">加载中…</p>
    <div v-else-if="error" class="card alert-danger p-4">
      {{ error }}
    </div>
    <component v-else-if="view" :is="view" />
  </div>
</template>
