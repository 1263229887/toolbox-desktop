/**
 * 工具的统一入口。Wails 宿主没有 preload 那张通道白名单，所有能力都经 Go 侧
 * Bridge.Invoke 按通道名转发：返回 { ok, data | error }，call 把失败转成异常方便上层 await。
 * 事件按同名通道订阅（media:progress / douyin:batch-progress / update:status）。
 *
 * 错误文本在这里归一：Wails 调用失败时抛出的 message 可能是 JSON 包着的 Go 错误，
 * 以前每个页面各写一遍解析（打包页有、其他页面没有），现收敛到这一层。
 */
import { Events } from '@wailsio/runtime'
import { Invoke } from '../../bindings/toolbox/bridge'

export function errText(e) {
  const raw = e?.message || String(e)
  try {
    const j = JSON.parse(raw)
    return j.message || j.error || raw
  } catch {
    return raw
  }
}

export const ctx = {
  invoke: (channel, payload) =>
    Invoke(channel, payload === undefined ? '' : JSON.stringify(payload)).then((raw) => JSON.parse(raw)),
  on: (channel, listener) => Events.On(channel, (e) => listener(e.data)),
  async call(channel, payload) {
    const res = await ctx.invoke(channel, payload).catch((e) => {
      throw new Error(errText(e))
    })
    if (!res || res.ok !== true) throw new Error(errText(res?.error || `调用 ${channel} 失败`))
    return res.data
  },
}

export default ctx
