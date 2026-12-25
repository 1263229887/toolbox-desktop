import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import UnoCSS from 'unocss/vite'
import wails from '@wailsio/runtime/plugins/vite'

// 绑定目录名 = Go module 名；前端 import '../bindings/<module>/...'
const BINDINGS = './bindings'

const root = fileURLToPath(new URL('.', import.meta.url))

export default defineConfig({
  // wails 插件要先于其他插件处理 Events/Call 的类型化引用
  plugins: [wails(BINDINGS), vue(), UnoCSS()],
  resolve: { alias: { '@': `${root}src` } },
  server: {
    host: '127.0.0.1',
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
})
