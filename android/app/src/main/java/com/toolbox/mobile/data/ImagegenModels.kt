package com.toolbox.mobile.data

import kotlin.math.max
import kotlin.math.roundToInt
import kotlin.math.sqrt

/** 与桌面端 frontend/src/tools/imagegen/presets.js 同一份口径。 */
object ImagegenPresets {
    data class Ratio(val id: String, val w: Int, val h: Int)
    data class Option(val value: String, val label: String)
    data class Style(val id: String, val label: String, val suffix: String)
    data class SizeInfo(val width: Int, val height: Int, val size: String)
    data class TryPrompt(val label: String, val prompt: String)

    val ratios = listOf(
        Ratio("1:1", 1, 1), Ratio("4:3", 4, 3), Ratio("3:4", 3, 4),
        Ratio("16:9", 16, 9), Ratio("9:16", 9, 16), Ratio("3:2", 3, 2),
        Ratio("2:3", 2, 3), Ratio("21:9", 21, 9),
    )
    val resolutions = listOf("1K", "2K", "4K")
    val qualities = listOf(
        Option("auto", "自动"), Option("low", "低（快）"),
        Option("medium", "中"), Option("high", "高（慢）"),
    )
    val formats = listOf(Option("png", "PNG"), Option("jpeg", "JPEG"), Option("webp", "WEBP"))
    val backgrounds = listOf(Option("auto", "自动"), Option("opaque", "不透明"), Option("transparent", "透明"))

    val modelHints = mapOf(
        "gpt-image-2.6-flare" to "快，日常出图先用它",
        "gpt-image-2.6-sunburst" to "更精细，编辑与一致性更强",
        "gpt-image-2.5-flare" to "上一代快速版",
        "gpt-image-2.5-sunburst" to "上一代精细版",
        "gpt-image-2" to "基础版",
    )

    val styles = listOf(
        Style("photo", "真实摄影", "，真实摄影质感，自然光线，细节丰富"),
        Style("product", "产品图", "，电商产品图，纯净背景，突出主体质感"),
        Style("poster", "海报字", "，海报设计，文字排版清晰，构图完整"),
        Style("illustration", "插画", "，扁平插画风，线条干净，配色明快"),
        Style("anime", "动漫", "，日系动漫风，色彩鲜明，线条流畅"),
        Style("logo", "Logo", "，简约 Logo 设计，纯色背景，图形居中"),
        Style("ui", "界面稿", "，UI 界面设计稿，布局规整，信息层级清楚"),
        Style("infographic", "信息图", "，信息图排版，数据与图标分区清楚"),
    )

    val editSuggestions = listOf(
        "把背景换成窗边的自然光场景，其余保持不变",
        "去掉画面里的文字和水印，其余保持不变",
        "换成极简产品图风格，纯白背景",
        "把画面改成夜晚氛围，灯光柔和",
        "保持构图不变，换成水彩插画风",
    )

    val tryPrompts = listOf(
        TryPrompt("朋克柴犬", "一只戴墨镜的柴犬，站在都市霓虹街道，电影感光线"),
        TryPrompt("产品图", "极简产品图：一只陶瓷水杯放在纯白背景上，柔和阴影"),
        TryPrompt("信息图", "一张信息图海报：用图标和短句介绍四季养生要点"),
    )

    private fun round16(v: Double): Int {
        val scaled = 16.0 * (v / 16.0).roundToInt()
        return if (scaled < 16.0) 16 else scaled.toInt()
    }

    fun resolutionPixels(id: String): Int = when (id) {
        "2K" -> 4194304
        "4K" -> 8294400
        else -> 1048576
    }

    /** 宽高为 16 的倍数、最长边 ≤3840、总像素 ≤8294400。 */
    fun computeSize(ratioId: String, resId: String): SizeInfo {
        val r = ratios.firstOrNull { it.id == ratioId } ?: ratios[0]
        val target = resolutionPixels(resId).toDouble()
        val aspect = r.w.toDouble() / r.h.toDouble()
        var w = sqrt(target * aspect)
        var h = w / aspect
        val longest = max(w, h)
        if (longest > 3840.0) {
            val s = 3840.0 / longest
            w *= s
            h *= s
        }
        var wi = round16(w)
        var hi = round16(h)
        while (wi * hi > 8294400 || max(wi, hi) > 3840) {
            if (wi >= hi) wi -= 16 else hi -= 16
        }
        return SizeInfo(wi, hi, "${wi}x${hi}")
    }

    fun optionLabel(list: List<Option>, value: String): String =
        list.firstOrNull { it.value == value }?.label ?: value
}
