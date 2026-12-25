package com.toolbox.mobile.util

import android.content.ContentValues
import android.content.Context
import android.media.MediaScannerConnection
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import java.io.File

/**
 * 保存图片到系统相册：Android 10+ 走 MediaStore（免权限），Android 9 及以下写公共 Pictures
 * 并通知媒体扫描（需要调用方先拿到 WRITE_EXTERNAL_STORAGE 运行时权限）。
 */
object Album {
    const val ALBUM_DIR = "工具箱"

    /** Android 9 及以下需要写外部存储权限；10+ 不再需要。 */
    fun needsLegacyPermission(): Boolean = Build.VERSION.SDK_INT <= Build.VERSION_CODES.P

    /** 按文件名后缀判断 MIME；MediaStore 不接受通配符 image/星 这种写法。 */
    fun imageMimeFromName(name: String, fallbackExt: String = "jpg"): String {
        val ext = name.substringAfterLast('.', "").lowercase().ifBlank { fallbackExt }
        return when (ext) {
            "jpg", "jpeg" -> "image/jpeg"
            "png" -> "image/png"
            "webp" -> "image/webp"
            "gif" -> "image/gif"
            "bmp" -> "image/bmp"
            "heic" -> "image/heic"
            "heif" -> "image/heif"
            else -> "image/jpeg"
        }
    }

    fun extForMime(mime: String): String = when (mime.lowercase()) {
        "image/jpeg", "image/jpg" -> "jpg"
        "image/png" -> "png"
        "image/webp" -> "webp"
        "image/gif" -> "gif"
        else -> "jpg"
    }

    fun saveImage(ctx: Context, bytes: ByteArray, displayName: String, mime: String): Boolean {
        if (bytes.isEmpty()) return false
        val clean = displayName.ifBlank { "image-${System.currentTimeMillis()}.${extForMime(mime)}" }
        val finalMime = if (mime.startsWith("image/") && mime != "image/*") mime else imageMimeFromName(clean)
        return try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                val resolver = ctx.contentResolver
                val values = ContentValues().apply {
                    put(MediaStore.Images.Media.DISPLAY_NAME, clean)
                    put(MediaStore.Images.Media.MIME_TYPE, finalMime)
                    put(MediaStore.Images.Media.RELATIVE_PATH, "Pictures/$ALBUM_DIR")
                    put(MediaStore.Images.Media.IS_PENDING, 1)
                }
                val uri = resolver.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, values) ?: return false
                try {
                    val ok = resolver.openOutputStream(uri)?.use { it.write(bytes) } != null
                    values.clear()
                    values.put(MediaStore.Images.Media.IS_PENDING, 0)
                    resolver.update(uri, values, null, null)
                    if (!ok) resolver.delete(uri, null, null)
                    ok
                } catch (e: Exception) {
                    resolver.delete(uri, null, null)
                    throw e
                }
            } else {
                @Suppress("DEPRECATION")
                val dir = File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_PICTURES), ALBUM_DIR)
                if (!dir.exists()) dir.mkdirs()
                val f = File(dir, clean)
                f.writeBytes(bytes)
                MediaScannerConnection.scanFile(ctx, arrayOf(f.absolutePath), arrayOf(finalMime), null)
                true
            }
        } catch (_: Exception) {
            false
        }
    }
}
