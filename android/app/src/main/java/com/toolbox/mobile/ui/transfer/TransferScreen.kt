package com.toolbox.mobile.ui.transfer

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.OpenableColumns
import android.webkit.MimeTypeMap
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.AddPhotoAlternate
import androidx.compose.material.icons.filled.AttachFile
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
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
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import coil.compose.AsyncImage
import com.google.mlkit.vision.barcode.BarcodeScannerOptions
import com.google.mlkit.vision.barcode.BarcodeScanning
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.common.InputImage
import com.toolbox.mobile.data.Store
import com.toolbox.mobile.data.TransferMessage
import com.toolbox.mobile.data.TransferModels
import com.toolbox.mobile.net.Http
import com.toolbox.mobile.ui.common.PrimaryButton
import com.toolbox.mobile.ui.common.NoteBlock
import com.toolbox.mobile.ui.theme.Tokens
import com.toolbox.mobile.util.Album
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.MultipartBody
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okio.source
import java.util.concurrent.TimeUnit

private val uploadClient: OkHttpClient = OkHttpClient.Builder()
    .connectTimeout(10, TimeUnit.SECONDS)
    .writeTimeout(10, TimeUnit.MINUTES)
    .readTimeout(60, TimeUnit.SECONDS)
    .build()

@Composable
fun TransferScreen(onBack: () -> Unit) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()

    var joined by remember { mutableStateOf(false) }
    var base by remember { mutableStateOf("") }
    var linkInput by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    var online by remember { mutableStateOf(false) }
    var messages by remember { mutableStateOf<List<TransferMessage>>(emptyList()) }
    var draft by remember { mutableStateOf("") }
    var sending by remember { mutableStateOf(false) }
    var uploading by remember { mutableStateOf(false) }
    var uploadText by remember { mutableStateOf("") }
    var note by remember { mutableStateOf("") }
    var showScan by remember { mutableStateOf(false) }
    var showPicker by remember { mutableStateOf(false) }
    var previewMsg by remember { mutableStateOf<TransferMessage?>(null) }
    var saveMsg by remember { mutableStateOf("") }

    val listState = rememberLazyListState()

    // 首次进入时把上次的链接填进输入框（电脑换了会话会失效，由连接报错兜底）
    LaunchedEffect(Unit) {
        if (linkInput.isEmpty()) {
            val saved = Store.link(ctx)
            if (saved.isNotEmpty()) linkInput = saved
        }
    }

    suspend fun refresh(): Boolean = withContext(Dispatchers.IO) {
        try {
            val raw = Http.getJson(base + "messages", mapOf("Accept" to "application/json"))
            val list = TransferModels.parseMessages(raw)
            withContext(Dispatchers.Main) {
                online = true
                if (list != messages) {
                    messages = list
                }
            }
            true
        } catch (_: Exception) {
            withContext(Dispatchers.Main) { online = false }
            false
        }
    }

    // 进入对话后每 1.5s 轮询一次 messages，断开时仍继续重试，恢复后自动上线
    LaunchedEffect(joined, base) {
        if (!joined) return@LaunchedEffect
        while (isActive) {
            refresh()
            delay(1500)
        }
    }

    // 消息条数变多时滚到底部（首次连接后也落到最新一条）
    LaunchedEffect(messages.size) {
        if (messages.isNotEmpty()) {
            listState.animateScrollToItem(messages.lastIndex)
        }
    }

    fun connect() {
        if (busy) return
        val norm = TransferModels.normalizeLink(linkInput)
        if (norm == null) {
            error = "这不是有效的快传链接，请粘贴电脑上显示的完整地址"
            return
        }
        busy = true
        error = ""
        scope.launch {
            base = norm
            val ok = refresh()
            busy = false
            if (ok) {
                joined = true
                note = ""
                online = true
                Store.setLink(ctx, norm)
            } else {
                base = ""
                error = "连不上电脑：确认手机和电脑在同一 Wi-Fi，且电脑上的快传还开着"
            }
        }
    }

    fun leave() {
        joined = false
        online = false
        base = ""
        messages = emptyList()
        error = ""
        note = ""
        saveMsg = ""
        uploadText = ""
        uploading = false
        Store.clearLink(ctx)
    }

    fun sendText() {
        val text = draft.trim()
        if (text.isEmpty() || sending || !online) return
        if (text.length > 4000) {
            note = "单条文字最多 4000 字"
            return
        }
        val currentBase = base
        if (currentBase.isEmpty()) return
        sending = true
        note = ""
        scope.launch {
            val res = withContext(Dispatchers.IO) {
                try {
                    Http.postJsonBody(currentBase + "message", text, "text/plain; charset=utf-8", mapOf("X-Toolbox" to "text"))
                } catch (e: Exception) {
                    -1 to (e.message ?: "发送失败")
                }
            }
            sending = false
            if (res.first == 201) {
                draft = ""
                refresh()
            } else {
                note = "发送失败：" + (res.second.ifBlank { "HTTP ${res.first}" })
            }
        }
    }

    fun uploadUris(uris: List<Uri>) {
        if (uris.isEmpty() || uploading) return
        val currentBase = base
        if (currentBase.isEmpty()) return
        val appCtx = ctx.applicationContext
        uploading = true
        note = ""
        scope.launch {
            val failed = ArrayList<String>()
            for ((idx, uri) in uris.withIndex()) {
                val name = buildDisplayName(appCtx, uri)
                uploadText = "正在发送 ${idx + 1} / ${uris.size} · $name"
                val ok = withContext(Dispatchers.IO) { uploadOne(appCtx, currentBase, uri, name) }
                if (!ok) failed.add(name)
            }
            uploading = false
            uploadText = ""
            if (!joined) return@launch
            if (failed.isNotEmpty()) note = "有 ${failed.size} 个文件发送失败：${failed.joinToString("、")}"
            refresh()
        }
    }

    var pendingSave by remember { mutableStateOf<TransferMessage?>(null) }
    lateinit var saveImageToAlbum: (TransferMessage) -> Unit
    val legacyPermLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        val m = pendingSave
        pendingSave = null
        if (m != null) {
            if (granted) saveImageToAlbum(m)
            else saveMsg = "没有存储权限，无法保存到相册"
        }
    }
    saveImageToAlbum = { m ->
        if (Album.needsLegacyPermission() &&
            ContextCompat.checkSelfPermission(ctx, Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED
        ) {
            pendingSave = m
            legacyPermLauncher.launch(Manifest.permission.WRITE_EXTERNAL_STORAGE)
        } else {
            scope.launch {
                saveMsg = ""
                val ok = withContext(Dispatchers.IO) { saveNetImageToAlbum(ctx, base + "file/${m.id}?inline=1", m.name) }
                saveMsg = if (ok) "已保存到相册" else "保存失败，请检查相册权限"
            }
        }
    }

    val pickImages = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(9)) { uris ->
        uploadUris(uris)
    }
    val pickVideo = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) uploadUris(listOf(uri))
    }
    val pickAnyFiles = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        uploadUris(uris)
    }

    BackHandler(enabled = joined) { leave() }

    if (showScan) {
        ScanDialog(
            onDismiss = { showScan = false },
            onScanned = { text ->
                showScan = false
                linkInput = text
                connect()
            },
        )
    }

    previewMsg?.let { m ->
        FullImageDialog(url = base + "file/${m.id}?inline=1", name = m.name, onDismiss = { previewMsg = null })
    }

    if (showPicker) {
        AlertDialog(
            onDismissRequest = { showPicker = false },
            title = { Text("发送什么") },
            text = {
                Column {
                    PickerRow("从相册选图片") {
                        showPicker = false
                        pickImages.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
                    }
                    PickerRow("从相册选视频") {
                        showPicker = false
                        pickVideo.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.VideoOnly))
                    }
                    PickerRow("选择文件") {
                        showPicker = false
                        pickAnyFiles.launch(arrayOf("*/*"))
                    }
                }
            },
            confirmButton = {
                TextButton(onClick = { showPicker = false }) { Text("取消") }
            },
        )
    }

    Scaffold(
        containerColor = Tokens.bg,
    ) { padding ->
        Column(
            Modifier
                .fillMaxSize()
                .padding(padding)
                .imePadding()
        ) {
            if (!joined) {
                Column(
                    Modifier
                        .fillMaxSize()
                        .verticalScroll(rememberScrollState())
                        .padding(horizontal = 16.dp, vertical = 8.dp)
                ) {
                    Text("连接电脑", style = MaterialTheme.typography.headlineSmall)
                    Spacer(Modifier.height(4.dp))
                    Text(
                        "在电脑上打开「局域网快传」，用手机扫二维码，或粘贴页面上的链接",
                        style = MaterialTheme.typography.bodyMedium.copy(color = Tokens.ink3),
                        modifier = Modifier.padding(bottom = 16.dp),
                    )
                    PrimaryButton("扫码连接", onClick = { showScan = true })
                    Spacer(Modifier.height(16.dp))
                    Text(
                        "或粘贴链接",
                        style = MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.SemiBold),
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Spacer(Modifier.height(8.dp))
                    OutlinedTextField(
                        value = linkInput,
                        onValueChange = { linkInput = it },
                        singleLine = true,
                        placeholder = { Text("http://192.168.x.x:端口/口令/") },
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(Tokens.radiusField),
                        colors = fieldColors(),
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Go),
                        keyboardActions = KeyboardActions(onGo = { connect() }),
                    )
                    Spacer(Modifier.height(16.dp))
                    PrimaryButton(
                        if (busy) "连接中…" else "连接",
                        enabled = !busy,
                        onClick = { connect() },
                    )
                    if (error.isNotEmpty()) {
                        Spacer(Modifier.height(12.dp))
                        NoteBlock(error)
                    }
                    Spacer(Modifier.height(14.dp))
                    Text(
                        "只连同一 Wi-Fi 下的电脑，链接带本次快传口令，电脑结束快传后立即失效。",
                        style = MaterialTheme.typography.labelSmall,
                        modifier = Modifier.padding(horizontal = 4.dp),
                    )
                    Spacer(Modifier.height(24.dp))
                }
            } else {
                // 顶部：返回 + 状态 + 换一台
                Row(
                    Modifier.fillMaxWidth().padding(start = 4.dp, end = 12.dp, top = 4.dp, bottom = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(onClick = { leave() }, modifier = Modifier.size(Tokens.touch)) {
                        Icon(Icons.Default.Close, contentDescription = "断开", tint = Tokens.ink1)
                    }
                    Box(
                        Modifier.size(8.dp).clip(RoundedCornerShape(4.dp))
                            .background(if (online) Tokens.ok else Color(0xFFA4B0C2))
                    )
                    Spacer(Modifier.width(8.dp))
                    Text(
                        if (online) "已连接电脑" else "连接已断开",
                        color = Tokens.ink3,
                        fontSize = 13.sp,
                        modifier = Modifier.weight(1f),
                    )
                    TextButton(onClick = { leave() }) {
                        Text("换一台", color = Tokens.accentHover, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
                    }
                }

                // 对话流：flex:1 自滚
                LazyColumn(
                    state = listState,
                    modifier = Modifier.weight(1f).fillMaxWidth(),
                    contentPadding = PaddingValues(horizontal = 16.dp, vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    if (messages.isEmpty()) {
                        item {
                            Column(
                                Modifier.fillMaxWidth().padding(top = 56.dp, bottom = 40.dp, start = 24.dp, end = 24.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                Text("和电脑对话", style = MaterialTheme.typography.titleMedium)
                                Spacer(Modifier.height(6.dp))
                                Text(
                                    "在下方发文字、照片或文件；电脑发来的内容会出现在这里",
                                    style = MaterialTheme.typography.labelMedium,
                                )
                            }
                        }
                    }
                    items(messages, key = { it.id }) { m ->
                        MessageRow(
                            m = m,
                            base = base,
                            onPreview = { previewMsg = m },
                            onSaveAlbum = { saveImageToAlbum(m) },
                        )
                    }
                }

                if (uploading) {
                    Text(
                        uploadText,
                        style = MaterialTheme.typography.labelSmall,
                        modifier = Modifier.fillMaxWidth().padding(bottom = 4.dp),
                        textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                    )
                }
                if (note.isNotEmpty()) {
                    Text(
                        note,
                        style = MaterialTheme.typography.labelSmall,
                        modifier = Modifier.padding(horizontal = 20.dp, vertical = 2.dp),
                    )
                }
                if (saveMsg.isNotEmpty()) {
                    Text(
                        saveMsg,
                        style = MaterialTheme.typography.labelSmall,
                        modifier = Modifier.padding(horizontal = 20.dp, vertical = 2.dp),
                    )
                }

                // 底部输入区：图片 / 文件 / 文本 / 发送
                Row(
                    Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    RowIconButton(
                        icon = Icons.Default.AddPhotoAlternate,
                        desc = "发送图片或视频",
                        enabled = online && !uploading,
                        onClick = { if (!uploading) showPicker = true },
                    )
                    RowIconButton(
                        icon = Icons.Default.AttachFile,
                        desc = "发送文件",
                        enabled = online && !uploading,
                        onClick = { if (!uploading) pickAnyFiles.launch(arrayOf("*/*")) },
                    )
                    OutlinedTextField(
                        value = draft,
                        onValueChange = { draft = it },
                        singleLine = true,
                        placeholder = { Text("输入文字发给电脑…", fontSize = 15.sp) },
                        modifier = Modifier.weight(1f).height(52.dp),
                        shape = RoundedCornerShape(Tokens.radiusField),
                        colors = fieldColors(),
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                        keyboardActions = KeyboardActions(onSend = { sendText() }),
                    )
                    Spacer(Modifier.width(6.dp))
                    val canSend = online && !sending && draft.trim().isNotEmpty()
                    Box(
                        Modifier
                            .height(44.dp)
                            .clip(RoundedCornerShape(12.dp))
                            .background(if (canSend) Tokens.accent else Tokens.accent.copy(alpha = 0.4f))
                            .clickable(enabled = canSend) { sendText() }
                            .padding(horizontal = 14.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Icon(Icons.AutoMirrored.Filled.Send, contentDescription = null, tint = Color.White, modifier = Modifier.size(16.dp))
                            Spacer(Modifier.width(4.dp))
                            Text("发送", color = Color.White, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun PickerRow(text: String, onClick: () -> Unit) {
    Box(
        Modifier
            .fillMaxWidth()
            .height(Tokens.touch)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.CenterStart,
    ) {
        Text(text, fontSize = 16.sp, color = Tokens.ink1)
    }
}

/** 下载电脑发来的图片并写入系统相册（Android 10+ 走 MediaStore 免权限，9 及以下写公共 Pictures）。 */
private fun saveNetImageToAlbum(ctx: Context, url: String, name: String): Boolean {
    return try {
        val req = Request.Builder().url(url).build()
        val bytes = Http.client.newCall(req).execute().use { res ->
            if (!res.isSuccessful) return false
            res.body?.bytes() ?: return false
        }
        if (bytes.isEmpty()) return false
        var clean = TransferModels.safeName(name, "图片-${System.currentTimeMillis()}.jpg")
        if (!clean.contains('.')) clean += ".jpg"
        val mime = Album.imageMimeFromName(clean)
        Album.saveImage(ctx, bytes, clean, mime)
    } catch (_: Exception) {
        false
    }
}

@Composable
private fun fieldColors() = OutlinedTextFieldDefaults.colors(
    focusedBorderColor = Tokens.accent,
    unfocusedBorderColor = Tokens.line,
    focusedContainerColor = Color.White,
    unfocusedContainerColor = Color.White,
    cursorColor = Tokens.accent,
)

@Composable
private fun RowIconButton(icon: androidx.compose.ui.graphics.vector.ImageVector, desc: String, enabled: Boolean, onClick: () -> Unit) {
    Box(
        Modifier
            .size(44.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(if (enabled) Color.White else Color.White.copy(alpha = 0.5f))
            .clickable(enabled = enabled, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, contentDescription = desc, tint = if (enabled) Tokens.ink2 else Tokens.ink4.copy(alpha = 0.5f))
    }
}

@Composable
private fun MessageRow(m: TransferMessage, base: String, onPreview: () -> Unit, onSaveAlbum: () -> Unit) {
    val me = m.from == "phone"
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement = if (me) Arrangement.End else Arrangement.Start,
    ) {
        Column(
            Modifier.widthIn(max = 300.dp),
            horizontalAlignment = if (me) Alignment.End else Alignment.Start,
        ) {
            when {
                m.kind == "text" -> {
                    Box(
                        Modifier
                            .clip(RoundedCornerShape(16.dp))
                            .background(if (me) Tokens.accent else Color.White)
                            .padding(horizontal = 13.dp, vertical = 10.dp)
                    ) {
                        Text(
                            m.text,
                            color = if (me) Color.White else Tokens.ink1,
                            fontSize = 15.sp,
                            lineHeight = 22.sp,
                        )
                    }
                }
                m.preview == "image" -> {
                    val url = base + "file/" + Uri.encode(m.id) + "?inline=1"
                    AsyncImage(
                        model = url,
                        contentDescription = m.name,
                        contentScale = ContentScale.Fit,
                        modifier = Modifier
                            .widthIn(max = 220.dp)
                            .height(220.dp)
                            .clip(RoundedCornerShape(14.dp))
                            .background(Color(0xFFE8EDF6))
                            .clickable { onPreview() },
                    )
                }
                else -> {
                    Row(
                        Modifier
                            .clip(RoundedCornerShape(16.dp))
                            .background(if (me) Tokens.accent else Color.White)
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Box(
                            Modifier.size(36.dp).clip(RoundedCornerShape(10.dp)).background(Tokens.accentSoft),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text("文", color = Tokens.accentHover, fontSize = 14.sp, fontWeight = FontWeight.Bold)
                        }
                        Spacer(Modifier.width(10.dp))
                        Column {
                            Text(
                                m.name,
                                color = if (me) Color.White else Tokens.ink1,
                                fontSize = 15.sp,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                TransferModels.fmtSize(m.size) + " · " + (if (me) "已发给电脑" else "来自电脑"),
                                color = if (me) Color(0xFFDBE3FF) else Tokens.ink4,
                                fontSize = 12.sp,
                            )
                        }
                    }
                }
            }
            if (m.kind == "file" && m.preview == "image") {
                // 44dp 触控热区：电脑发来的图可存相册；自己发过的图也能存一份
                Row(
                    Modifier.padding(top = 2.dp).height(Tokens.touch).clickable { onSaveAlbum() },
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text("保存到相册", color = Tokens.accentHover, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                }
            }
            Spacer(Modifier.height(4.dp))
            Text(
                (if (me) "我 · " else "电脑 · ") + formatTime(m.time),
                color = Tokens.ink4,
                fontSize = 12.sp,
            )
        }
    }
}

private fun formatTime(ms: Long): String {
    val d = java.util.Date(ms)
    val f = java.text.SimpleDateFormat("HH:mm", java.util.Locale.getDefault())
    return f.format(d)
}

/** 从 content:// URI 取文件名并补上带后缀的展示名；服务端靠后缀判图片/视频预览。 */
private fun buildDisplayName(ctx: Context, uri: Uri): String {
    val cr = ctx.contentResolver
    var raw = ""
    try {
        cr.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) raw = c.getString(0) ?: ""
        }
    } catch (_: Exception) {
    }
    val mime = cr.getType(uri) ?: "application/octet-stream"
    val ext = MimeTypeMap.getSingleton().getExtensionFromMimeType(mime) ?: when {
        mime.startsWith("image/") -> "jpg"
        mime.startsWith("video/") -> "mp4"
        else -> "bin"
    }
    var name = TransferModels.safeName(raw, "文件-${System.currentTimeMillis()}")
    if (!name.contains('.')) name += ".$ext"
    return name
}

/** 用 multipart 上传 content:// 流到 desktop 的 transfer 服务（桌面端已兼容 multipart）。 */
private fun uploadOne(ctx: Context, base: String, uri: Uri, name: String): Boolean {
    return try {
        val cr = ctx.contentResolver
        val mime = cr.getType(uri) ?: "application/octet-stream"
        val body = object : RequestBody() {
            override fun contentType() = mime.toMediaTypeOrNull()
            override fun contentLength(): Long = -1
            override fun writeTo(sink: okio.BufferedSink) {
                cr.openInputStream(uri)?.use { input -> sink.writeAll(input.source()) }
                    ?: throw IllegalStateException("无法读取所选文件")
            }
        }
        val req = Request.Builder()
            .url(base + "upload?name=" + Uri.encode(name))
            .header("X-Toolbox", "file")
            .post(body)
            .build()
        uploadClient.newCall(req).execute().use { res -> res.isSuccessful }
    } catch (_: Exception) {
        false
    }
}

/** 扫码对话框：CameraX 预览 + ML Kit bundled 条码识别；识别到 http 链接即回调。 */
@Composable
private fun ScanDialog(onDismiss: () -> Unit, onScanned: (String) -> Unit) {
    val ctx = LocalContext.current
    var granted by remember { mutableStateOf(ContextCompat.checkSelfPermission(ctx, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) }
    var asked by remember { mutableStateOf(false) }
    val permLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted = it }

    LaunchedEffect(Unit) {
        if (!granted && !asked) {
            asked = true
            permLauncher.launch(Manifest.permission.CAMERA)
        }
    }

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) {
        Box(Modifier.fillMaxSize().background(Color.Black)) {
            if (granted) {
                ScannerView(onScanned = onScanned)
            } else {
                Column(
                    Modifier.align(Alignment.Center).padding(24.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Text("需要相机权限才能扫码", color = Color.White, fontSize = 15.sp)
                    Spacer(Modifier.height(12.dp))
                    TextButton(onClick = { permLauncher.launch(Manifest.permission.CAMERA) }) {
                        Text("重新授权", color = Tokens.accentSoft, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
                    }
                }
            }
            Row(
                Modifier.fillMaxWidth().align(Alignment.TopCenter).statusBarsPadding().padding(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconButton(onClick = onDismiss) {
                    Icon(Icons.Default.Close, contentDescription = "关闭", tint = Color.White)
                }
                Text("对准电脑上的快传二维码", color = Color.White, fontSize = 15.sp, modifier = Modifier.weight(1f))
            }
        }
    }
}

@androidx.annotation.OptIn(androidx.camera.core.ExperimentalGetImage::class)
@Composable
private fun ScannerView(onScanned: (String) -> Unit) {
    val ctx = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val previewView = remember { PreviewView(ctx).apply { scaleType = PreviewView.ScaleType.FILL_CENTER } }
    var handled by remember { mutableStateOf(false) }

    DisposableEffect(lifecycleOwner) {
        val scanner = BarcodeScanning.getClient(
            BarcodeScannerOptions.Builder().setBarcodeFormats(Barcode.FORMAT_QR_CODE).build()
        )
        val future = ProcessCameraProvider.getInstance(ctx)
        var provider: ProcessCameraProvider? = null

        fun bind() {
            try {
                val p = future.get()
                provider = p
                val preview = Preview.Builder().build().also { it.setSurfaceProvider(previewView.surfaceProvider) }
                val analysis = ImageAnalysis.Builder().setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST).build()
                analysis.setAnalyzer(ContextCompat.getMainExecutor(ctx)) { proxy: ImageProxy ->
                    if (handled) {
                        proxy.close()
                        return@setAnalyzer
                    }
                    val media = proxy.image
                    if (media == null) {
                        proxy.close()
                        return@setAnalyzer
                    }
                    val input = InputImage.fromMediaImage(media, proxy.imageInfo.rotationDegrees)
                    scanner.process(input)
                        .addOnSuccessListener { codes ->
                            val raw = codes.firstOrNull()?.rawValue ?: return@addOnSuccessListener
                            if (!handled && TransferModels.normalizeLink(raw) != null) {
                                handled = true
                                onScanned(raw)
                            }
                        }
                        .addOnCompleteListener { proxy.close() }
                }
                p.unbindAll()
                p.bindToLifecycle(lifecycleOwner, CameraSelector.DEFAULT_BACK_CAMERA, preview, analysis)
            } catch (_: Exception) {
            }
        }

        // 从后台回前台时相机被系统解绑，需要重新绑定，否则预览黑屏
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) bind()
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        ContextCompat.getMainExecutor(ctx).execute { bind() }

        onDispose {
            handled = true
            lifecycleOwner.lifecycle.removeObserver(observer)
            try {
                scanner.close()
                provider?.unbindAll()
            } catch (_: Exception) {
            }
        }
    }

    AndroidView(factory = { previewView }, modifier = Modifier.fillMaxSize())
}

@Composable
private fun FullImageDialog(url: String, name: String, onDismiss: () -> Unit) {
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        Box(Modifier.fillMaxSize().background(Color.Black).clickable { onDismiss() }) {
            AsyncImage(
                model = url,
                contentDescription = name,
                contentScale = ContentScale.Fit,
                modifier = Modifier.fillMaxSize().padding(16.dp),
            )
            Row(
                Modifier.fillMaxWidth().align(Alignment.TopCenter).statusBarsPadding().padding(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconButton(onClick = onDismiss) {
                    Icon(Icons.Default.Close, contentDescription = "关闭", tint = Color.White)
                }
                Text(name, color = Color.White, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            }
        }
    }
}
