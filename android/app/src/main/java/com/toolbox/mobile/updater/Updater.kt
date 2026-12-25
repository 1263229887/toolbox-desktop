package com.toolbox.mobile.updater

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import com.toolbox.mobile.BuildConfig
import com.toolbox.mobile.net.Http
import okhttp3.Request
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.util.concurrent.TimeUnit

/** 更新检查结果。available 时 downloadUrl 优先取 release 附件里的 apk，没有附件则退到 release 页面。 */
data class UpdateInfo(
    val latestVersion: String,
    val tag: String,
    val notes: String,
    val downloadUrl: String,
    val sizeBytes: Long,
    val publishedAt: String,
    val isNewer: Boolean,
)

object Updater {
    const val REPO = "1263229887/toolbox-desktop"
    const val RELEASES_PAGE = "https://github.com/$REPO/releases"
    // 仓库里同时放桌面端与安卓端的 release：安卓包按 tag 前缀 android-v 或 .apk 附件识别，
    // 不用 /releases/latest（那个会被桌面端或其它发布顶掉）。
    private const val RELEASES_API = "https://api.github.com/repos/$REPO/releases?per_page=30"
    // GitHub 直连不稳时的下载镜像（与桌面端分发同款思路），仅用于下载安装包
    private const val MIRROR_PREFIX = "https://gh-proxy.com/"

    // 直连 GitHub 在国内可能极慢：给直连一个 45s 总时长上限，超时/失败就退到镜像；
    // 镜像走单独的 client（不限总时长，只限单次读超时）
    private val directClient = okhttp3.OkHttpClient.Builder()
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(30, TimeUnit.SECONDS)
        .callTimeout(45, TimeUnit.SECONDS)
        .build()

    private val mirrorClient = okhttp3.OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(10, TimeUnit.MINUTES)
        .callTimeout(15, TimeUnit.MINUTES)
        .build()

    /** 按点分数字字段比较版本号（0.2.10 > 0.2.9；预发布后缀不参与比较）。 */
    fun isNewer(a: String, b: String): Boolean {
        val asList = a.substringBefore('-').split('.')
        val bsList = b.substringBefore('-').split('.')
        val n = maxOf(asList.size, bsList.size)
        for (i in 0 until n) {
            val x = asList.getOrNull(i)?.toIntOrNull() ?: 0
            val y = bsList.getOrNull(i)?.toIntOrNull() ?: 0
            if (x != y) return x > y
        }
        return false
    }

    /** 查 GitHub 最近 release，挑出最新一个带安卓包的（tag 以 android- 开头或挂了 .apk）。 */
    fun checkLatest(): UpdateInfo {
        val req = Request.Builder()
            .url(RELEASES_API)
            .header("Accept", "application/vnd.github+json")
            .header("User-Agent", "toolbox-android/${BuildConfig.VERSION_NAME}")
            .build()
        val text = Http.client.newCall(req).execute().use { res ->
            val body = res.body?.string() ?: ""
            if (!res.isSuccessful) {
                val hint = if (res.code == 403 || res.code == 429) {
                    "GitHub 接口限流，稍后再试"
                } else {
                    Http.errorText(body, res.code)
                }
                throw IOException(hint)
            }
            body
        }
        val arr = try {
            JSONArray(text)
        } catch (e: Exception) {
            throw IOException("GitHub 返回内容无法解析，请稍后重试")
        }
        var chosen: JSONObject? = null
        var chosenApk = ""
        var chosenSize = 0L
        for (i in 0 until arr.length()) {
            val r = arr.optJSONObject(i) ?: continue
            if (r.optBoolean("draft", false)) continue
            val tag = r.optString("tag_name", "")
            val assets = r.optJSONArray("assets")
            var apkUrl = ""
            var size = 0L
            if (assets != null) {
                for (j in 0 until assets.length()) {
                    val a = assets.optJSONObject(j) ?: continue
                    if (a.optString("name", "").endsWith(".apk", ignoreCase = true)) {
                        apkUrl = a.optString("browser_download_url", "")
                        size = a.optLong("size", 0)
                        break
                    }
                }
            }
            val isAndroid = tag.startsWith("android-", ignoreCase = true)
            if (apkUrl.isNotBlank() || isAndroid) {
                chosen = r
                chosenApk = apkUrl
                chosenSize = size
                break // releases 按发布时间倒序，第一条就是最新
            }
        }
        if (chosen == null) {
            // 还没有任何安卓发布：返回一个 isNewer=false 的占位，页面显示已是最新
            return UpdateInfo(
                latestVersion = BuildConfig.VERSION_NAME,
                tag = "",
                notes = "",
                downloadUrl = RELEASES_PAGE,
                sizeBytes = 0,
                publishedAt = "",
                isNewer = false,
            )
        }
        val tag = chosen.optString("tag_name", "")
        // 版本号：android-v0.2.0 -> 0.2.0；不带前缀时也兼容 v0.2.0
        val version = tag.substringAfter("android-", tag).trimStart('v', 'V')
        val notes = chosen.optString("body", "")
        val publishedAt = chosen.optString("published_at", "")
        return UpdateInfo(
            latestVersion = version,
            tag = tag,
            notes = notes,
            downloadUrl = chosenApk.ifBlank { chosen.optString("html_url", RELEASES_PAGE) },
            sizeBytes = chosenSize,
            publishedAt = publishedAt,
            isNewer = version.isNotBlank() && isNewer(version, BuildConfig.VERSION_NAME),
        )
    }

    fun hasApkAsset(info: UpdateInfo): Boolean = info.downloadUrl.endsWith(".apk", ignoreCase = true)

    fun apkDir(ctx: Context): File = File(ctx.cacheDir, "updater").apply { mkdirs() }

    /**
     * 下载 APK 到 cache/updater，边下边回调进度（0..100，未知总长时 -1）。
     * GitHub 直连失败（超时/断流）时自动退到 gh-proxy 再下一次；都失败才抛错。
     */
    fun downloadApk(ctx: Context, url: String, version: String, onProgress: (Int) -> Unit): File {
        val mirror = MIRROR_PREFIX + url
        val candidates = listOf(
            url to directClient,
            mirror to mirrorClient,
        )
        var lastErr: Exception? = null
        for ((u, client) in candidates) {
            try {
                return downloadOnce(ctx, u, client, version, onProgress)
            } catch (e: Exception) {
                lastErr = e
                // 直连失败时清掉半截临时文件，进度从 0 重来
                File(apkDir(ctx), "download.tmp").delete()
            }
        }
        throw lastErr ?: IOException("下载失败")
    }

    private fun downloadOnce(ctx: Context, url: String, client: okhttp3.OkHttpClient, version: String, onProgress: (Int) -> Unit): File {
        val req = Request.Builder().url(url).header("User-Agent", "toolbox-android/${BuildConfig.VERSION_NAME}").build()
        client.newCall(req).execute().use { res ->
            if (!res.isSuccessful) throw IOException("下载失败（HTTP ${res.code}）")
            val body = res.body ?: throw IOException("下载失败：响应为空")
            val total = body.contentLength()
            val dest = File(apkDir(ctx), "toolbox-android-$version.apk")
            val tmp = File(apkDir(ctx), "download.tmp")
            body.byteStream().use { input ->
                tmp.outputStream().use { output ->
                    val buf = ByteArray(64 * 1024)
                    var got = 0L
                    var lastPct = -1
                    while (true) {
                        val n = input.read(buf)
                        if (n < 0) break
                        output.write(buf, 0, n)
                        got += n
                        val pct = if (total > 0) ((got * 100) / total).toInt().coerceIn(0, 100) else -1
                        if (pct != lastPct) {
                            lastPct = pct
                            onProgress(pct)
                        }
                    }
                }
            }
            if (tmp.length() <= 0) {
                tmp.delete()
                throw IOException("下载失败：文件为空")
            }
            if (dest.exists()) dest.delete()
            if (!tmp.renameTo(dest)) {
                tmp.copyTo(dest, overwrite = true)
                tmp.delete()
            }
            return dest
        }
    }

    /** 清理旧安装包，只保留最新一次下载结果。 */
    fun cleanOldApks(ctx: Context, keep: File?) {
        try {
            apkDir(ctx).listFiles()?.forEach { f ->
                if (f != keep && f.name.endsWith(".apk", ignoreCase = true)) f.delete()
            }
        } catch (_: Exception) {
        }
    }

    fun canInstallPackages(ctx: Context): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return true
        return ctx.packageManager.canRequestPackageInstalls()
    }

    fun openInstallPermissionSettings(ctx: Context) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val intent = Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${ctx.packageName}"))
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        ctx.startActivity(intent)
    }

    /** 调起系统安装器；返回 false 表示启动失败（调用方给提示）。 */
    fun installApk(ctx: Context, apk: File): Boolean {
        return try {
            val uri = FileProvider.getUriForFile(ctx, "${ctx.packageName}.fileprovider", apk)
            val intent = Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(uri, "application/vnd.android.package-archive")
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            ctx.startActivity(intent)
            true
        } catch (_: Exception) {
            false
        }
    }

    fun openReleasePage(ctx: Context) {
        try {
            val intent = Intent(Intent.ACTION_VIEW, Uri.parse(RELEASES_PAGE)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            ctx.startActivity(intent)
        } catch (_: Exception) {
        }
    }
}
