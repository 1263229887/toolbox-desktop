package com.toolbox.mobile.data

import org.json.JSONArray
import org.json.JSONObject

/** 与桌面端 transfer.go 对话流同形：text | file；from 为 pc | phone。 */
data class TransferMessage(
    val id: String,
    val kind: String,
    val from: String,
    val text: String,
    val name: String,
    val size: Long,
    val mime: String,
    val preview: String,
    val time: Long,
)

object TransferModels {
    fun parseMessages(raw: String): List<TransferMessage> {
        val out = ArrayList<TransferMessage>()
        try {
            val arr = JSONArray(raw)
            for (i in 0 until arr.length()) {
                val it = arr.optJSONObject(i) ?: continue
                out.add(
                    TransferMessage(
                        id = it.optString("id"),
                        kind = it.optString("kind", "text"),
                        from = it.optString("from", "pc"),
                        text = it.optString("text", ""),
                        name = it.optString("name", ""),
                        size = it.optLong("size", 0),
                        mime = it.optString("mime", ""),
                        preview = it.optString("preview", ""),
                        time = it.optLong("time", 0),
                    )
                )
            }
        } catch (_: Exception) {
        }
        return out
    }

    /** 规范化电脑上扫出来的快传链接：取 http(s) 一段，补尾部斜杠。 */
    fun normalizeLink(raw: String): String? {
        val m = Regex("https?://\\S+").find(raw.trim()) ?: return null
        var s = m.value
        if (!s.endsWith("/")) s += "/"
        return s
    }

    fun fmtSize(n: Long): String = when {
        n < 1024 -> "$n B"
        n < 1024 * 1024 -> String.format("%.1f KB", n / 1024.0)
        n < 1024L * 1024 * 1024 -> String.format("%.1f MB", n / 1048576.0)
        else -> String.format("%.1f GB", n / 1073741824.0)
    }

    /**
     * 上传前的文件名清洗：只留纯文件名、去掉路径分隔与冒号、去掉前导点。
     * 服务端按文件名后缀决定图片/视频预览，所以相册取回的 `content://` 路径必须补上带后缀的展示名。
     */
    fun safeName(raw: String, fallback: String): String {
        var name = raw.trim().replace('\\', '/')
        val cut = name.lastIndexOf('/')
        if (cut >= 0) name = name.substring(cut + 1)
        name = name.replace(":", "_")
        while (name.startsWith(".")) name = name.substring(1)
        return name.ifBlank { fallback }
    }
}
