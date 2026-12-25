package com.toolbox.mobile.data

import android.content.Context
import android.content.SharedPreferences

/** 轻量本地存储：快传链接、AI 生图服务配置与偏好。密钥只存本机 SharedPreferences。 */
object Store {
    private const val FILE = "toolbox_mobile"
    private const val KEY_LINK = "transfer_link"
    private const val KEY_IMG_CONFIG = "imagegen_config"
    private const val KEY_IMG_PREFS = "imagegen_prefs"
    private const val KEY_UPDATE_CHECKED_AT = "update_checked_at"

    private fun sp(ctx: Context): SharedPreferences =
        ctx.applicationContext.getSharedPreferences(FILE, Context.MODE_PRIVATE)

    fun link(ctx: Context): String = sp(ctx).getString(KEY_LINK, "") ?: ""
    fun setLink(ctx: Context, link: String) = sp(ctx).edit().putString(KEY_LINK, link).apply()
    fun clearLink(ctx: Context) = sp(ctx).edit().remove(KEY_LINK).apply()

    fun imageConfig(ctx: Context): String = sp(ctx).getString(KEY_IMG_CONFIG, "") ?: ""
    fun setImageConfig(ctx: Context, json: String) = sp(ctx).edit().putString(KEY_IMG_CONFIG, json).apply()

    fun imagePrefs(ctx: Context): String = sp(ctx).getString(KEY_IMG_PREFS, "") ?: ""
    fun setImagePrefs(ctx: Context, json: String) = sp(ctx).edit().putString(KEY_IMG_PREFS, json).apply()

    fun updateCheckedAt(ctx: Context): Long = sp(ctx).getLong(KEY_UPDATE_CHECKED_AT, 0L)
    fun setUpdateCheckedAt(ctx: Context, ts: Long) = sp(ctx).edit().putLong(KEY_UPDATE_CHECKED_AT, ts).apply()
}
