/**
 * 「手机版安装包」弹层的开关状态：侧栏、设置页、命令面板都能唤起同一个弹层。
 * 状态放在模块级 ref 里，App.vue 挂一份 <AndroidShare> 即可。
 */
import { ref } from 'vue'

export const androidShareOpen = ref(false)

export function openAndroidShare() {
  androidShareOpen.value = true
}
