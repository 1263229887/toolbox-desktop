package com.toolbox.mobile.net

import android.util.Base64
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.util.concurrent.TimeUnit

/** 简单 JSON over OkHttp 工具；局域网与工坊接口都直接用它，避免引第三方序列化库。 */
object Http {
    val client: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(60, TimeUnit.SECONDS)
        .writeTimeout(60, TimeUnit.SECONDS)
        .build()

    val imageClient: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(8, TimeUnit.MINUTES)
        .writeTimeout(8, TimeUnit.MINUTES)
        .callTimeout(9, TimeUnit.MINUTES)
        .build()

    class HttpError(val code: Int, message: String) : IOException(message)

    fun getJson(url: String, headers: Map<String, String> = emptyMap()): String {
        val req = Request.Builder().url(url).apply {
            headers.forEach { (k, v) -> header(k, v) }
        }.get().build()
        client.newCall(req).execute().use { res ->
            val body = res.body?.string() ?: ""
            if (!res.isSuccessful) throw HttpError(res.code, body.take(200))
            return body
        }
    }

    fun postJsonBody(url: String, body: String, contentType: String, headers: Map<String, String> = emptyMap()): Pair<Int, String> {
        val req = Request.Builder().url(url).apply {
            headers.forEach { (k, v) -> header(k, v) }
        }.post(body.toRequestBody(contentType.toMediaTypeOrNull())).build()
        client.newCall(req).execute().use { res ->
            return res.code to (res.body?.string() ?: "")
        }
    }

    /** 取上游错误信息：优先 error / error.message / message，其次 HTTP 码。 */
    fun errorText(body: String?, code: Int): String {
        if (!body.isNullOrBlank()) {
            try {
                val obj = JSONObject(body)
                val err = obj.opt("error")
                if (err is String && err.isNotBlank()) return err
                if (err is JSONObject) {
                    val m = err.optString("message", "")
                    if (m.isNotBlank()) return m
                }
                val m = obj.optString("message", "")
                if (m.isNotBlank()) return m
            } catch (_: Exception) {
            }
        }
        return "请求失败（HTTP $code）"
    }

    fun dataUrlToBytes(dataUrl: String): Pair<String, ByteArray>? {
        val idx = dataUrl.indexOf(',')
        if (!dataUrl.startsWith("data:") || idx < 0) return null
        val meta = dataUrl.substring(5, idx)
        if (!meta.contains("base64")) return null
        val mime = meta.substringBefore(';').ifBlank { "image/png" }
        val bytes = try {
            Base64.decode(dataUrl.substring(idx + 1), Base64.DEFAULT)
        } catch (_: Exception) {
            return null
        }
        return mime to bytes
    }

    fun readBytes(res: Response): ByteArray = res.body?.bytes() ?: ByteArray(0)

    fun writeTemp(ctx: android.content.Context, b64: String, ext: String): File {
        val dir = File(ctx.cacheDir, "imagegen").apply { mkdirs() }
        val f = File(dir, "gen-${System.currentTimeMillis()}-${(1000..9999).random()}.$ext")
        f.writeBytes(Base64.decode(b64, Base64.DEFAULT))
        return f
    }
}
