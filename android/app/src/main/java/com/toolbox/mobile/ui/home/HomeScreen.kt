package com.toolbox.mobile.ui.home

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.toolbox.mobile.BuildConfig
import com.toolbox.mobile.data.Store
import com.toolbox.mobile.updater.UpdateInfo
import com.toolbox.mobile.updater.Updater
import com.toolbox.mobile.ui.theme.Tokens
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File

private data class ToolEntry(
    val id: String, val name: String, val desc: String,
    val glyph: String, val bg: Color, val fg: Color, val route: String,
)
private data class ToolGroup(val name: String, val tools: List<ToolEntry>)

private val groups = listOf(
    ToolGroup(
        "传输", listOf(
            ToolEntry(
                "transfer", "局域网快传",
                "扫电脑上的二维码，同一 Wi-Fi 下与电脑对话式互发文字、图片与文件",
                "传", Tokens.okSoft, Tokens.ok, "transfer",
            ),
        ),
    ),
    ToolGroup(
        "创作", listOf(
            ToolEntry(
                "imagegen", "AI 生图",
                "文字出图或参考图改图，支持比例、清晰度、数量与输出设置",
                "绘", Tokens.purpleSoft, Tokens.purple, "imagegen",
            ),
        ),
    ),
)

private sealed interface UpdateUi {
    data object Idle : UpdateUi
    data object Checking : UpdateUi
    data class UpToDate(val version: String) : UpdateUi
    data class Available(val info: UpdateInfo) : UpdateUi
    data class Downloading(val pct: Int) : UpdateUi
    data class ReadyToInstall(val info: UpdateInfo, val apk: File) : UpdateUi
    data class Error(val message: String) : UpdateUi
}

@Composable
fun HomeScreen(onOpen: (String) -> Unit) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var updateUi by remember { mutableStateOf<UpdateUi>(UpdateUi.Idle) }
    var installHint by remember { mutableStateOf("") }

    fun startInstall(info: UpdateInfo, apk: File) {
        installHint = ""
        if (!Updater.canInstallPackages(ctx)) {
            // Android 8+ 需要用户授权「安装未知应用」：跳到系统页，回来再点「安装更新」
            Updater.openInstallPermissionSettings(ctx)
            installHint = "请在系统设置里允许「安装未知应用」，返回后再点一次「安装更新」"
            return
        }
        if (!Updater.installApk(ctx, apk)) {
            updateUi = UpdateUi.Error("无法调起系统安装器，请稍后重试")
        }
    }

    fun cachedApk(info: UpdateInfo): File? {
        val f = File(Updater.apkDir(ctx), "toolbox-android-${info.latestVersion}.apk")
        return if (f.exists() && f.length() > 0) f else null
    }

    fun presentUpdate(info: UpdateInfo) {
        val apk = cachedApk(info)
        updateUi = if (apk != null) UpdateUi.ReadyToInstall(info, apk) else UpdateUi.Available(info)
    }

    fun checkUpdate() {
        if (updateUi is UpdateUi.Checking || updateUi is UpdateUi.Downloading) return
        updateUi = UpdateUi.Checking
        scope.launch {
            val r = withContext(Dispatchers.IO) { runCatching { Updater.checkLatest() } }
            r.onSuccess { info ->
                Store.setUpdateCheckedAt(ctx, System.currentTimeMillis())
                if (info.isNewer) presentUpdate(info)
                else updateUi = UpdateUi.UpToDate(info.latestVersion.ifBlank { BuildConfig.VERSION_NAME })
            }.onFailure { e ->
                updateUi = UpdateUi.Error("检查更新失败：" + (e.message ?: "网络不可用"))
            }
        }
    }

    fun downloadAndInstall(info: UpdateInfo) {
        if (!Updater.hasApkAsset(info)) {
            // 该 release 没有挂 apk 附件，退到浏览器打开发布页
            Updater.openReleasePage(ctx)
            return
        }
        updateUi = UpdateUi.Downloading(0)
        scope.launch {
            val r = withContext(Dispatchers.IO) {
                runCatching { Updater.downloadApk(ctx, info.downloadUrl, info.latestVersion) { pct ->
                    scope.launch { updateUi = UpdateUi.Downloading(pct) }
                } }
            }
            r.onSuccess { apk ->
                Updater.cleanOldApks(ctx, apk)
                updateUi = UpdateUi.ReadyToInstall(info, apk)
                startInstall(info, apk)
            }.onFailure { e ->
                updateUi = UpdateUi.Error("下载失败：" + (e.message ?: "请稍后重试"))
            }
        }
    }

    // 启动/回到首页时静默查一次（6 小时内不重复打 GitHub 接口），有新版才提示
    LaunchedEffect(Unit) {
        val now = System.currentTimeMillis()
        if (now - Store.updateCheckedAt(ctx) < 6 * 3600_000L) return@LaunchedEffect
        val r = withContext(Dispatchers.IO) { runCatching { Updater.checkLatest() } }
        r.onSuccess { info ->
            Store.setUpdateCheckedAt(ctx, System.currentTimeMillis())
            if (info.isNewer) presentUpdate(info)
        }
    }

    Scaffold(containerColor = Tokens.bg) { padding ->
        Column(
            Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 16.dp)
        ) {
            Text("个人工具箱", style = MaterialTheme.typography.headlineSmall, modifier = Modifier.padding(horizontal = 4.dp))
            Spacer(Modifier.height(6.dp))
            Text(
                "只留手机上顺手的工具，全部本机可用、不存历史",
                style = MaterialTheme.typography.bodyMedium.copy(color = Tokens.ink3),
                modifier = Modifier.padding(horizontal = 4.dp),
            )
            Spacer(Modifier.height(20.dp))

            groups.forEach { group ->
                Text(
                    group.name,
                    style = MaterialTheme.typography.labelMedium.copy(fontWeight = FontWeight.SemiBold),
                    modifier = Modifier.padding(start = 4.dp, bottom = 8.dp),
                )
                Column(
                    Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(Tokens.radiusCard))
                        .background(Tokens.card)
                        .padding(horizontal = 16.dp)
                ) {
                    group.tools.forEachIndexed { index, tool ->
                        ToolRow(tool, onOpen)
                        if (index != group.tools.lastIndex) {
                            HorizontalDivider(color = Color(0xFFEEF0F4), thickness = 1.dp)
                        }
                    }
                }
                Spacer(Modifier.height(16.dp))
            }

            // 更新卡片
            Column(
                Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(Tokens.radiusCard))
                    .background(Tokens.card)
                    .padding(16.dp)
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("版本", style = MaterialTheme.typography.bodyMedium.copy(fontWeight = FontWeight.SemiBold))
                        Spacer(Modifier.height(2.dp))
                        Text("当前 ${BuildConfig.VERSION_NAME}", style = MaterialTheme.typography.labelSmall)
                    }
                    when (val ui = updateUi) {
                        is UpdateUi.Checking -> Text("检查中…", style = MaterialTheme.typography.labelMedium)
                        is UpdateUi.Downloading -> Text(if (ui.pct >= 0) "下载中 ${ui.pct}%" else "下载中…", style = MaterialTheme.typography.labelMedium)
                        else -> Text(
                            "检查更新",
                            color = Tokens.accentHover,
                            fontSize = 15.sp,
                            fontWeight = FontWeight.SemiBold,
                            modifier = Modifier.clip(RoundedCornerShape(8.dp)).clickable { checkUpdate() }.padding(8.dp),
                        )
                    }
                }
                when (val ui = updateUi) {
                    is UpdateUi.UpToDate -> {
                        Spacer(Modifier.height(8.dp))
                        Text("已是最新版本", style = MaterialTheme.typography.labelSmall)
                    }
                    is UpdateUi.Available -> {
                        Spacer(Modifier.height(10.dp))
                        Text(
                            "发现新版本 ${ui.info.latestVersion}" + if (ui.info.sizeBytes > 0) " · ${"%.1f".format(ui.info.sizeBytes / 1048576.0)} MB" else "",
                            color = Tokens.accentHover,
                            fontSize = 14.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                        if (ui.info.notes.isNotBlank()) {
                            Spacer(Modifier.height(4.dp))
                            Text(
                                ui.info.notes.lineSequence().take(6).joinToString("\n").trim(),
                                style = MaterialTheme.typography.labelSmall,
                                maxLines = 6,
                            )
                        }
                        Spacer(Modifier.height(10.dp))
                        Box(
                            Modifier
                                .fillMaxWidth()
                                .height(44.dp)
                                .clip(RoundedCornerShape(Tokens.radiusField))
                                .background(Tokens.accent)
                                .clickable { downloadAndInstall(ui.info) },
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                if (Updater.hasApkAsset(ui.info)) "下载并安装" else "打开发布页",
                                color = Color.White,
                                fontSize = 15.sp,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                    is UpdateUi.Downloading -> {
                        Spacer(Modifier.height(10.dp))
                        if (ui.pct >= 0) {
                            LinearProgressIndicator(
                                progress = { ui.pct / 100f },
                                modifier = Modifier.fillMaxWidth().height(4.dp).clip(RoundedCornerShape(2.dp)),
                                color = Tokens.accent,
                                trackColor = Tokens.track,
                            )
                        } else {
                            LinearProgressIndicator(
                                modifier = Modifier.fillMaxWidth().height(4.dp).clip(RoundedCornerShape(2.dp)),
                                color = Tokens.accent,
                                trackColor = Tokens.track,
                            )
                        }
                        Spacer(Modifier.height(6.dp))
                        Text("正在下载安装包，请勿退出", style = MaterialTheme.typography.labelSmall)
                    }
                    is UpdateUi.ReadyToInstall -> {
                        Spacer(Modifier.height(10.dp))
                        Text("安装包已下载完成", style = MaterialTheme.typography.labelSmall)
                        if (installHint.isNotEmpty()) {
                            Spacer(Modifier.height(6.dp))
                            Text(installHint, color = Tokens.warn, fontSize = 12.sp, lineHeight = 16.sp)
                        }
                        Spacer(Modifier.height(8.dp))
                        Box(
                            Modifier
                                .fillMaxWidth()
                                .height(44.dp)
                                .clip(RoundedCornerShape(Tokens.radiusField))
                                .background(Tokens.accentSoft)
                                .clickable { startInstall(ui.info, ui.apk) },
                            contentAlignment = Alignment.Center,
                        ) {
                            Text("安装更新", color = Tokens.accentHover, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
                        }
                    }
                    is UpdateUi.Error -> {
                        Spacer(Modifier.height(8.dp))
                        Text(ui.message, color = Color(0xFFB3271F), fontSize = 12.sp, lineHeight = 16.sp)
                    }
                    else -> {}
                }
            }

            Spacer(Modifier.height(16.dp))
            Text(
                "桌面端的「个人启动台」「打包发布」依赖本机应用与构建环境，不搬到手机；在线解析只留在桌面端，AI 生图与快传在两端保持一致口径。",
                style = MaterialTheme.typography.labelSmall,
                modifier = Modifier.padding(horizontal = 4.dp),
            )
        }
    }
}

@Composable
private fun ToolRow(tool: ToolEntry, onOpen: (String) -> Unit) {
    Row(
        Modifier
            .fillMaxWidth()
            .clickable { onOpen(tool.route) }
            .padding(vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.Start,
    ) {
        Box(
            Modifier.size(44.dp).clip(RoundedCornerShape(12.dp)).background(tool.bg),
            contentAlignment = Alignment.Center,
        ) {
            Text(tool.glyph, color = tool.fg, fontSize = 18.sp, fontWeight = FontWeight.Bold)
        }
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(tool.name, style = MaterialTheme.typography.titleMedium)
            Spacer(Modifier.height(2.dp))
            Text(tool.desc, style = MaterialTheme.typography.labelMedium)
        }
        Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, contentDescription = null, tint = Color(0xFF9AA6B8))
    }
}
