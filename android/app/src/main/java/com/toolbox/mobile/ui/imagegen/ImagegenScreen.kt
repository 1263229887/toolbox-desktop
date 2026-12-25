package com.toolbox.mobile.ui.imagegen

import android.content.Context
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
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
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import coil.compose.AsyncImage
import com.toolbox.mobile.data.ImagegenPresets
import com.toolbox.mobile.data.Store
import com.toolbox.mobile.net.Http
import com.toolbox.mobile.ui.common.ChipButton
import com.toolbox.mobile.ui.common.NoteBlock
import com.toolbox.mobile.ui.common.PrimaryButton
import com.toolbox.mobile.ui.common.Segmented
import com.toolbox.mobile.ui.theme.Tokens
import com.toolbox.mobile.util.Album
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.MultipartBody
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.util.UUID

private const val DEFAULT_BASE = "https://img.aigoing.top/v1"
private const val DEFAULT_MODEL = "gpt-image-2.6-flare"
private const val REF_MAX = 4
private const val REF_BYTES = 10L * 1024 * 1024

private data class RefImage(val id: String, val uri: Uri, val name: String)
private data class GenItem(
    val id: String,
    val file: File,
    val width: Int,
    val height: Int,
    val prompt: String,
    val model: String,
    val format: String,
    val size: String,
    val revisedPrompt: String,
)
private data class ImgConfig(val baseUrl: String, val apiKey: String)

@Composable
fun ImagegenScreen(onBack: () -> Unit) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()

    // ---- 配置与偏好 ----
    var config by remember { mutableStateOf(loadConfig(ctx)) }
    var showConfig by remember { mutableStateOf(config.apiKey.isBlank()) }
    var baseInput by remember { mutableStateOf(config.baseUrl.ifBlank { DEFAULT_BASE }) }
    var keyInput by remember { mutableStateOf(config.apiKey) }
    var cfgMsg by remember { mutableStateOf("") }

    var models by remember { mutableStateOf<List<String>>(emptyList()) }
    var modelsLoading by remember { mutableStateOf(false) }
    var modelsError by remember { mutableStateOf("") }
    var model by remember { mutableStateOf(DEFAULT_MODEL) }
    var prompt by remember { mutableStateOf("") }
    var ratio by remember { mutableStateOf("1:1") }
    var resolution by remember { mutableStateOf("1K") }
    var quality by remember { mutableStateOf("low") }
    var format by remember { mutableStateOf("png") }
    var background by remember { mutableStateOf("auto") }
    var quantity by remember { mutableStateOf(1) }
    var outputOpen by remember { mutableStateOf(false) }

    var refs by remember { mutableStateOf<List<RefImage>>(emptyList()) }
    var generating by remember { mutableStateOf(false) }
    var genSeconds by remember { mutableStateOf(0) }
    var genError by remember { mutableStateOf("") }
    var gallery by remember { mutableStateOf<List<GenItem>>(emptyList()) }
    var selected by remember { mutableStateOf(0) }
    var saving by remember { mutableStateOf(false) }
    var actionMsg by remember { mutableStateOf("") }
    var confirmDelId by remember { mutableStateOf("") }
    var previewIdx by remember { mutableStateOf(-1) }

    val configured = config.baseUrl.isNotBlank() && config.apiKey.isNotBlank()
    val sizeInfo = remember(ratio, resolution) { ImagegenPresets.computeSize(ratio, resolution) }
    val canGenerate = !generating && configured && prompt.trim().isNotEmpty()
    val current: GenItem? = gallery.getOrNull(selected.coerceIn(0, (gallery.size - 1).coerceAtLeast(0)))

    // 加载一次偏好
    androidx.compose.runtime.LaunchedEffect(Unit) {
        val raw = Store.imagePrefs(ctx)
        if (raw.isNotBlank()) {
            try {
                val p = JSONObject(raw)
                if (p.has("prompt")) prompt = p.optString("prompt", prompt)
                if (p.has("ratio")) ratio = p.optString("ratio", ratio)
                if (p.has("resolution")) resolution = p.optString("resolution", resolution)
                if (p.has("quality")) quality = p.optString("quality", quality)
                if (p.has("format")) format = p.optString("format", format)
                if (p.has("background")) background = p.optString("background", background)
                if (p.has("quantity")) quantity = p.optInt("quantity", quantity).coerceIn(1, 4)
                if (p.has("model")) model = p.optString("model", model).ifBlank { DEFAULT_MODEL }
                if (background == "transparent" && format == "jpeg") format = "png"
            } catch (_: Exception) {
            }
        }
    }

    fun reloadModels() {
        // 注意：不能读组合期算好的 configured 快照——刚点完「保存配置」时它还是旧值
        val cfg = config
        if (cfg.baseUrl.isBlank() || cfg.apiKey.isBlank() || modelsLoading) return
        modelsLoading = true
        modelsError = ""
        scope.launch {
            val r = withContext(Dispatchers.IO) { runCatching { fetchModels(cfg) } }
            modelsLoading = false
            r.onSuccess { names ->
                models = names
                if (names.isNotEmpty() && names.none { it == model }) model = names[0]
            }.onFailure { e ->
                modelsError = "模型列表获取失败：" + (e.message ?: "请重试")
            }
        }
    }

    androidx.compose.runtime.LaunchedEffect(Unit) {
        if (configured) reloadModels()
    }

    fun savePrefs() {
        val o = JSONObject()
        o.put("prompt", prompt)
        o.put("ratio", ratio)
        o.put("resolution", resolution)
        o.put("quality", quality)
        o.put("format", format)
        o.put("background", background)
        o.put("quantity", quantity)
        o.put("model", model)
        Store.setImagePrefs(ctx, o.toString())
    }

    // 生成计时
    androidx.compose.runtime.LaunchedEffect(generating) {
        if (!generating) return@LaunchedEffect
        genSeconds = 0
        while (isActive && generating) {
            delay(1000)
            genSeconds += 1
        }
    }

    val pickRefs = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(REF_MAX)) { uris ->
        val room = REF_MAX - refs.size
        val added = ArrayList<RefImage>()
        var skippedBig = 0
        for (u in uris.take(room)) {
            val size = contentSize(ctx, u)
            if (size > REF_BYTES) {
                skippedBig++
                continue
            }
            added.add(RefImage(UUID.randomUUID().toString(), u, displayName(ctx, u)))
        }
        refs = refs + added
        actionMsg = when {
            skippedBig > 0 -> "有 $skippedBig 张超过 10MB，已跳过"
            uris.size > room -> "最多 4 张参考图，已取前 $room 张"
            else -> actionMsg
        }
    }

    fun generate() {
        if (generating) return
        if (!configured) {
            genError = "还没配置生图服务：请先填写访问地址与 API 密钥"
            showConfig = true
            return
        }
        if (prompt.trim().isEmpty()) {
            genError = "先写下图片描述"
            return
        }
        savePrefs()
        generating = true
        genError = ""
        actionMsg = ""
        confirmDelId = ""
        val reqPrompt = prompt.trim()
        val reqModel = model.ifBlank { DEFAULT_MODEL }
        val reqSize = sizeInfo.size
        val reqQuality = quality
        val reqFormat = format
        val reqBg = background
        val reqQty = quantity
        val snapRefs = refs
        val appCtx = ctx.applicationContext
        val snapConfig = config
        scope.launch {
            try {
                val items = withContext(Dispatchers.IO) {
                    requestAndPersist(appCtx, snapConfig, reqModel, reqPrompt, reqSize, reqQuality, reqFormat, reqBg, reqQty, snapRefs)
                }
                if (items.isEmpty()) throw IllegalStateException("接口已响应，但没有找到图片数据")
                gallery = items + gallery
                selected = 0
                actionMsg = "已生成 ${items.size} 张，可保存到相册"
            } catch (e: Exception) {
                genError = e.message ?: "生成失败"
            } finally {
                generating = false
                savePrefs()
            }
        }
    }

    previewIdx.takeIf { it >= 0 }?.let { idx ->
        ImageViewerDialog(
            images = gallery,
            index = idx,
            onChange = { previewIdx = it },
            onDismiss = { previewIdx = -1 },
        )
    }

    Scaffold(containerColor = Tokens.bg) { padding ->
        Column(
            Modifier
                .fillMaxSize()
                .padding(padding)
                .imePadding()
        ) {
            // 顶部栏
            Row(
                Modifier.fillMaxWidth().padding(start = 4.dp, end = 12.dp, top = 4.dp, bottom = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconButton(onClick = onBack, modifier = Modifier.size(Tokens.touch)) {
                    Icon(Icons.Default.Close, contentDescription = "返回", tint = Tokens.ink1)
                }
                Text("AI 生图", style = MaterialTheme.typography.titleMedium, modifier = Modifier.weight(1f))
                Text(
                    if (showConfig) "收起" else "服务配置",
                    color = Tokens.accentHover,
                    fontSize = 15.sp,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.clip(RoundedCornerShape(10.dp)).clickable { showConfig = !showConfig }.padding(8.dp),
                )
            }

            Column(
                Modifier
                    .fillMaxSize()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 16.dp)
            ) {
                Text(
                    "写描述出图，也可加参考图继续改",
                    style = MaterialTheme.typography.bodyMedium.copy(color = Tokens.ink3),
                    modifier = Modifier.padding(start = 4.dp, bottom = 14.dp),
                )

                // 服务配置卡：未配置时强制展开
                if (showConfig || !configured) {
                    CardBlock {
                        Text("生图服务", style = MaterialTheme.typography.titleMedium)
                        Spacer(Modifier.height(4.dp))
                        Text("与桌面端「设置 → AI 生图」同一服务；密钥只存在本机。", style = MaterialTheme.typography.labelSmall)
                        Spacer(Modifier.height(12.dp))
                        Text("访问地址", style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(bottom = 6.dp))
                        OutlinedTextField(
                            value = baseInput,
                            onValueChange = { baseInput = it },
                            singleLine = true,
                            placeholder = { Text(DEFAULT_BASE) },
                            modifier = Modifier.fillMaxWidth(),
                            shape = RoundedCornerShape(Tokens.radiusField),
                            colors = textFieldColors(),
                        )
                        Spacer(Modifier.height(12.dp))
                        Text("API 密钥", style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(bottom = 6.dp))
                        OutlinedTextField(
                            value = keyInput,
                            onValueChange = { keyInput = it },
                            singleLine = true,
                            placeholder = { Text("sk-…") },
                            modifier = Modifier.fillMaxWidth(),
                            shape = RoundedCornerShape(Tokens.radiusField),
                            colors = textFieldColors(),
                        )
                        Spacer(Modifier.height(16.dp))
                        PrimaryButton("保存并拉取模型") {
                            val b = baseInput.trim().trimEnd('/')
                            val k = keyInput.trim()
                            if (b.isEmpty() || k.isEmpty()) {
                                cfgMsg = "访问地址和 API 密钥都要填写"
                            } else {
                                cfgMsg = ""
                                config = ImgConfig(b, k)
                                Store.setImageConfig(ctx, JSONObject().put("baseUrl", b).put("apiKey", k).toString())
                                showConfig = false
                                reloadModels()
                            }
                        }
                        if (cfgMsg.isNotEmpty()) {
                            Spacer(Modifier.height(12.dp))
                            NoteBlock(cfgMsg)
                        }
                    }
                }

                // 提示词卡
                CardBlock {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text("图片描述", style = MaterialTheme.typography.bodyMedium.copy(fontWeight = FontWeight.SemiBold), modifier = Modifier.weight(1f))
                        Text(
                            if (refs.isNotEmpty()) "参考图编辑" else "文本生图",
                            color = if (refs.isNotEmpty()) Tokens.accentHover else Tokens.ink4,
                            fontSize = 12.sp,
                            fontWeight = if (refs.isNotEmpty()) FontWeight.SemiBold else FontWeight.Normal,
                        )
                    }
                    Spacer(Modifier.height(10.dp))
                    OutlinedTextField(
                        value = prompt,
                        onValueChange = { if (it.length <= 2000) prompt = it },
                        placeholder = { Text(if (refs.isNotEmpty()) "描述要修改的部分，以及希望保留的细节" else "描述主体、场景和光线…") },
                        modifier = Modifier.fillMaxWidth().heightIn(min = 96.dp),
                        shape = RoundedCornerShape(Tokens.radiusField),
                        colors = textFieldColors(),
                    )
                    Spacer(Modifier.height(12.dp))
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text("添加风格 · 点一下拼到描述后面", style = MaterialTheme.typography.labelMedium, modifier = Modifier.weight(1f))
                        Text("${prompt.length} 字", style = MaterialTheme.typography.labelSmall)
                    }
                    Spacer(Modifier.height(8.dp))
                    Row(
                        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        ImagegenPresets.styles.forEach { s ->
                            ChipButton(s.label, on = false) {
                                val base = prompt.trim()
                                prompt = if (base.isEmpty()) s.suffix.trimStart('，') else base + s.suffix
                            }
                        }
                    }

                    // 参考图
                    Spacer(Modifier.height(14.dp))
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text("参考图", style = MaterialTheme.typography.bodyMedium.copy(fontWeight = FontWeight.SemiBold), modifier = Modifier.weight(1f))
                        Text("${refs.size} / $REF_MAX", style = MaterialTheme.typography.labelSmall)
                    }
                    if (refs.isNotEmpty()) {
                        Spacer(Modifier.height(8.dp))
                        Row(
                            Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            refs.forEach { r ->
                                Box(Modifier.size(72.dp)) {
                                    AsyncImage(
                                        model = r.uri,
                                        contentDescription = r.name,
                                        contentScale = ContentScale.Crop,
                                        modifier = Modifier.fillMaxSize().clip(RoundedCornerShape(12.dp)).background(Color(0xFFE9EDF4)),
                                    )
                                    Box(
                                        Modifier.align(Alignment.TopEnd).size(24.dp).clip(RoundedCornerShape(12.dp))
                                            .background(Color(0xD1172033)).clickable { refs = refs.filterNot { it.id == r.id } },
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Text("×", color = Color.White, fontSize = 15.sp, fontWeight = FontWeight.Bold)
                                    }
                                }
                            }
                        }
                        Spacer(Modifier.height(8.dp))
                        Text("常用改法：", style = MaterialTheme.typography.labelSmall, modifier = Modifier.padding(bottom = 6.dp))
                        Row(
                            Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            ImagegenPresets.editSuggestions.forEach { t ->
                                ChipButton(t, on = false) { prompt = t }
                            }
                        }
                    }
                    Spacer(Modifier.height(8.dp))
                    Box(
                        Modifier
                            .fillMaxWidth()
                            .height(48.dp)
                            .clip(RoundedCornerShape(12.dp))
                            .background(Tokens.sunken)
                            .clickable(enabled = refs.size < REF_MAX) {
                                pickRefs.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
                            },
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            if (refs.size >= REF_MAX) "已达 4 张上限" else "＋ 从相册添加参考图",
                            color = if (refs.size >= REF_MAX) Tokens.ink4 else Tokens.accentHover,
                            fontSize = 15.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }

                // 模型卡
                CardBlock {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text("模型", style = MaterialTheme.typography.bodyMedium.copy(fontWeight = FontWeight.SemiBold), modifier = Modifier.weight(1f))
                        Text(
                            if (modelsLoading) "拉取中…" else "刷新",
                            color = Tokens.accentHover,
                            fontSize = 13.sp,
                            fontWeight = FontWeight.SemiBold,
                            modifier = Modifier.clip(RoundedCornerShape(8.dp)).clickable(enabled = !modelsLoading && configured) {
                                reloadModels()
                            }.padding(6.dp),
                        )
                    }
                    Spacer(Modifier.height(8.dp))
                    if (!configured) {
                        NoteBlock("还没配置生图服务：在上面填写访问地址和 API 密钥后保存。", danger = false)
                    } else {
                        if (models.isNotEmpty()) {
                            Row(
                                Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                models.forEach { m ->
                                    ChipButton(m, on = model == m) { model = m }
                                }
                            }
                            Spacer(Modifier.height(6.dp))
                        }
                        val hint = ImagegenPresets.modelHints[model]
                        if (hint != null) {
                            Text(hint, style = MaterialTheme.typography.labelSmall)
                        } else if (modelsError.isNotEmpty()) {
                            Text(modelsError, color = Color(0xFFB3271F), fontSize = 12.sp)
                        } else if (models.isEmpty() && model.isNotEmpty()) {
                            Text("当前模型：$model", style = MaterialTheme.typography.labelSmall)
                        }
                    }
                }

                // 尺寸与数量卡
                CardBlock {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text("比例", style = MaterialTheme.typography.bodyMedium.copy(fontWeight = FontWeight.SemiBold), modifier = Modifier.weight(1f))
                        Text(sizeInfo.size, style = MaterialTheme.typography.labelSmall)
                    }
                    Spacer(Modifier.height(10.dp))
                    Row(
                        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        ImagegenPresets.ratios.forEach { r -> ChipButton(r.id, on = ratio == r.id) { ratio = r.id; savePrefs() } }
                    }
                    Spacer(Modifier.height(12.dp))
                    Text("清晰度", style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(bottom = 6.dp))
                    Segmented(
                        options = ImagegenPresets.resolutions,
                        isSelected = { it == resolution },
                        label = { it },
                        onSelect = { resolution = it; savePrefs() },
                    )
                    Spacer(Modifier.height(12.dp))
                    Text("数量", style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(bottom = 6.dp))
                    Segmented(
                        options = listOf(1, 2, 3, 4),
                        isSelected = { it == quantity },
                        label = { it.toString() },
                        onSelect = { quantity = it; savePrefs() },
                    )
                }

                // 输出设置卡（折叠）
                CardBlock {
                    Row(
                        Modifier.fillMaxWidth().clickable { outputOpen = !outputOpen },
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text("输出设置", style = MaterialTheme.typography.bodyMedium.copy(fontWeight = FontWeight.SemiBold), modifier = Modifier.weight(1f))
                        Text(
                            ImagegenPresets.optionLabel(ImagegenPresets.qualities, quality) + " · " +
                                format.uppercase() + " · " + ImagegenPresets.optionLabel(ImagegenPresets.backgrounds, background),
                            style = MaterialTheme.typography.labelSmall,
                        )
                    }
                    if (outputOpen) {
                        Spacer(Modifier.height(10.dp))
                        Text("质量", style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(bottom = 6.dp))
                        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            ImagegenPresets.qualities.forEach { q -> ChipButton(q.label, on = quality == q.value) { quality = q.value; savePrefs() } }
                        }
                        Spacer(Modifier.height(10.dp))
                        Text("格式", style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(bottom = 6.dp))
                        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            ImagegenPresets.formats.forEach { f ->
                                ChipButton(f.label, on = format == f.value, enabled = !(f.value == "jpeg" && background == "transparent")) {
                                    if (!(f.value == "jpeg" && background == "transparent")) { format = f.value; savePrefs() }
                                }
                            }
                        }
                        Spacer(Modifier.height(10.dp))
                        Text("背景", style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(bottom = 6.dp))
                        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            ImagegenPresets.backgrounds.forEach { b ->
                                ChipButton(b.label, on = background == b.value) {
                                    background = b.value
                                    if (background == "transparent" && format == "jpeg") format = "png"
                                    savePrefs()
                                }
                            }
                        }
                        if (background == "transparent") {
                            Spacer(Modifier.height(8.dp))
                            Text("透明背景仅支持 PNG 和 WEBP", style = MaterialTheme.typography.labelSmall)
                        }
                    }
                }

                // 生成按钮
                PrimaryButton(
                    text = if (generating) "生成中 · 已等待 $genSeconds 秒" else (if (refs.isNotEmpty()) "参考图生成" else "生成图片") + " · $quantity 张",
                    enabled = canGenerate,
                    onClick = { generate() },
                )
                if (genError.isNotEmpty()) {
                    Spacer(Modifier.height(8.dp))
                    NoteBlock(genError)
                }
                Spacer(Modifier.height(16.dp))

                // 生成中
                if (generating) {
                    CardBlock {
                        Text("${if (refs.isNotEmpty()) "正在按参考图生成" else "正在生成"} $quantity 张图片", style = MaterialTheme.typography.titleMedium)
                        Spacer(Modifier.height(12.dp))
                        val passed = (genSeconds / 6).coerceAtMost(2)
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            for (i in 0..2) {
                                Box(
                                    Modifier.width(36.dp).height(4.dp).clip(RoundedCornerShape(2.dp))
                                        .background(if (i <= passed) Tokens.accent else Color(0xFFB8C3D3))
                                )
                            }
                        }
                        Spacer(Modifier.height(10.dp))
                        Text("已等待 $genSeconds 秒，生成完立即展示，请勿退出", style = MaterialTheme.typography.labelSmall)
                    }
                }

                // 当前结果
                if (current != null && !generating) {
                    Column(
                        Modifier.fillMaxWidth().clip(RoundedCornerShape(Tokens.radiusCard)).background(Tokens.card).padding(16.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Box(
                            Modifier.fillMaxWidth().height(300.dp).clip(RoundedCornerShape(14.dp)).background(Tokens.stage).clickable {
                                previewIdx = selected
                            },
                            contentAlignment = Alignment.Center,
                        ) {
                            AsyncImage(
                                model = current.file,
                                contentDescription = current.prompt,
                                contentScale = ContentScale.Fit,
                                modifier = Modifier.fillMaxSize(),
                            )
                        }
                        Spacer(Modifier.height(10.dp))
                        Row(Modifier.fillMaxWidth()) {
                            Text(
                                listOfNotNull(
                                    if (current.width > 0) "${current.width}×${current.height}" else current.size,
                                    current.format.uppercase(),
                                    current.model,
                                ).joinToString(" · "),
                                style = MaterialTheme.typography.labelSmall,
                                modifier = Modifier.weight(1f),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (gallery.size > 1) {
                            Spacer(Modifier.height(10.dp))
                            Row(
                                Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween,
                            ) {
                                NavButton("上一张", enabled = selected > 0) { selected = (selected - 1).coerceAtLeast(0); actionMsg = "" }
                                Text("${selected + 1} / ${gallery.size}", style = MaterialTheme.typography.labelMedium)
                                NavButton("下一张", enabled = selected < gallery.size - 1) { selected = (selected + 1).coerceAtMost(gallery.size - 1); actionMsg = "" }
                            }
                        }
                        Spacer(Modifier.height(12.dp))
                        PrimaryButton(if (saving) "保存中…" else "保存到相册", enabled = !saving) {
                            if (!saving) {
                                saving = true
                                actionMsg = ""
                                scope.launch {
                                    val ok = withContext(Dispatchers.IO) {
                                        runCatching {
                                            Album.saveImage(ctx, current.file.readBytes(), current.file.name, Album.imageMimeFromName(current.file.name, current.format))
                                        }.getOrDefault(false)
                                    }
                                    saving = false
                                    actionMsg = if (ok) "已保存到相册" else "保存失败，请检查相册权限"
                                }
                            }
                        }
                        Spacer(Modifier.height(4.dp))
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                            TextAction("作参考图") {
                                actionMsg = ""
                                if (refs.size >= REF_MAX) {
                                    actionMsg = "最多 4 张参考图，先移除一张再加"
                                } else {
                                    refs = refs + RefImage("gen-${current.id}", Uri.fromFile(current.file), current.file.name)
                                    prompt = ""
                                    actionMsg = "已设为参考图，写好要改的地方再点「参考图生成」"
                                    savePrefs()
                                }
                            }
                            TextAction("复用描述") {
                                actionMsg = ""
                                if (current.prompt.isEmpty()) actionMsg = "这张图没有记录描述"
                                else {
                                    prompt = current.prompt
                                    actionMsg = "描述已回填，调整后重新生成"
                                    savePrefs()
                                }
                            }
                            TextAction(
                                if (confirmDelId == current.id) "再点一次删除" else "删除",
                                danger = confirmDelId == current.id,
                            ) {
                                if (confirmDelId != current.id) {
                                    confirmDelId = current.id
                                } else {
                                    confirmDelId = ""
                                    val next = gallery.filterNot { it.id == current.id }
                                    gallery = next
                                    selected = selected.coerceAtMost((next.size - 1).coerceAtLeast(0))
                                    actionMsg = "已从本次结果移除"
                                }
                            }
                        }
                        if (actionMsg.isNotEmpty()) {
                            Spacer(Modifier.height(4.dp))
                            Text(actionMsg, style = MaterialTheme.typography.labelSmall, modifier = Modifier.fillMaxWidth())
                        }
                    }
                    Spacer(Modifier.height(12.dp))
                }

                // 历史记录
                if (gallery.isNotEmpty()) {
                    CardBlock {
                        Text("本次结果", style = MaterialTheme.typography.bodyMedium.copy(fontWeight = FontWeight.SemiBold))
                        Spacer(Modifier.height(4.dp))
                        Text("结果只留到应用退出，要留存请先保存到相册。", style = MaterialTheme.typography.labelSmall)
                        Spacer(Modifier.height(10.dp))
                        // 三列网格，用 chunked 行铺开
                        gallery.chunked(3).forEachIndexed { rowIdx, row ->
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                row.forEachIndexed { colIdx, it ->
                                    val globalIdx = rowIdx * 3 + colIdx
                                    Box(Modifier.size(96.dp)) {
                                        AsyncImage(
                                            model = it.file,
                                            contentDescription = it.prompt,
                                            contentScale = ContentScale.Crop,
                                            modifier = Modifier.fillMaxSize().clip(RoundedCornerShape(10.dp)).background(Tokens.sunken)
                                                .clickable { selected = globalIdx; actionMsg = "" },
                                        )
                                        if (globalIdx == selected) {
                                            Box(
                                                Modifier.align(Alignment.TopEnd).padding(6.dp).size(10.dp)
                                                    .clip(RoundedCornerShape(5.dp)).background(Tokens.accent)
                                            )
                                        }
                                    }
                                }
                            }
                            Spacer(Modifier.height(8.dp))
                        }
                    }
                }

                // 空态说明
                if (gallery.isEmpty() && !generating) {
                    CardBlock {
                        Text("怎么用", style = MaterialTheme.typography.titleMedium)
                        listOf(
                            "在「服务配置」里填一次访问地址与 API 密钥",
                            "写下画面描述，点风格标签可快速拼上语气",
                            "也可以从相册加一张参考图，描述要改的地方",
                            "生成后点图片看大图，保存到相册即可留存",
                        ).forEachIndexed { i, s ->
                            Spacer(Modifier.height(12.dp))
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Box(
                                    Modifier.size(24.dp).clip(RoundedCornerShape(12.dp)).background(Tokens.accentSoft),
                                    contentAlignment = Alignment.Center,
                                ) { Text("${i + 1}", color = Tokens.accentHover, fontSize = 12.sp, fontWeight = FontWeight.Bold) }
                                Spacer(Modifier.width(12.dp))
                                Text(s, style = MaterialTheme.typography.bodyMedium.copy(color = Tokens.ink3), modifier = Modifier.weight(1f))
                            }
                        }
                        Spacer(Modifier.height(16.dp))
                        Text("试试这些描述", style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(bottom = 8.dp))
                        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            ImagegenPresets.tryPrompts.forEach { t -> ChipButton(t.label, on = false) { prompt = t.prompt } }
                        }
                    }
                }
                Spacer(Modifier.height(32.dp))
            }
        }
    }
}

@Composable
private fun CardBlock(content: @Composable () -> Unit) {
    Column(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(Tokens.radiusCard))
            .background(Tokens.card)
            .padding(16.dp)
            .padding(bottom = 0.dp)
    ) {
        content()
        Spacer(Modifier.height(16.dp))
    }
}

@Composable
private fun NavButton(text: String, enabled: Boolean, onClick: () -> Unit) {
    Box(
        Modifier
            .height(44.dp)
            .clip(RoundedCornerShape(10.dp))
            .background(if (enabled) Tokens.sunken else Tokens.sunken.copy(alpha = 0.5f))
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 12.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(text, color = if (enabled) Tokens.accentHover else Tokens.ink4.copy(alpha = 0.45f), fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
    }
}

@Composable
private fun TextAction(text: String, danger: Boolean = false, onClick: () -> Unit) {
    Box(
        Modifier.height(44.dp).clickable(onClick = onClick).padding(horizontal = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(text, color = if (danger) Tokens.danger else Tokens.accentHover, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
    }
}

@Composable
private fun textFieldColors() = OutlinedTextFieldDefaults.colors(
    focusedBorderColor = Tokens.accent,
    unfocusedBorderColor = Tokens.line,
    focusedContainerColor = Tokens.sunken,
    unfocusedContainerColor = Tokens.sunken,
    cursorColor = Tokens.accent,
)

@Composable
private fun ImageViewerDialog(images: List<GenItem>, index: Int, onChange: (Int) -> Unit, onDismiss: () -> Unit) {
    val cur = images.getOrNull(index.coerceIn(0, images.lastIndex)) ?: return
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        Box(Modifier.fillMaxSize().background(Color.Black).clickable { onDismiss() }) {
            AsyncImage(
                model = cur.file,
                contentDescription = cur.prompt,
                contentScale = ContentScale.Fit,
                modifier = Modifier.fillMaxSize().padding(16.dp),
            )
            Row(
                Modifier.fillMaxWidth().align(Alignment.TopCenter).statusBarsPadding().padding(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconButton(onClick = onDismiss) { Icon(Icons.Default.Close, contentDescription = "关闭", tint = Color.White) }
                Text("${index + 1} / ${images.size}", color = Color.White, fontSize = 14.sp, modifier = Modifier.weight(1f), textAlign = TextAlign.Center)
                IconButton(onClick = { if (index > 0) onChange(index - 1) }, enabled = index > 0) {
                    Text("‹", color = if (index > 0) Color.White else Color.White.copy(alpha = 0.35f), fontSize = 26.sp)
                }
                IconButton(onClick = { if (index < images.lastIndex) onChange(index + 1) }, enabled = index < images.lastIndex) {
                    Text("›", color = if (index < images.lastIndex) Color.White else Color.White.copy(alpha = 0.35f), fontSize = 26.sp)
                }
            }
        }
    }
}

// ---------------- 配置 / 网络 / 文件工具 ----------------

private fun loadConfig(ctx: Context): ImgConfig {
    val raw = Store.imageConfig(ctx)
    if (raw.isBlank()) return ImgConfig(DEFAULT_BASE, "")
    return try {
        val o = JSONObject(raw)
        ImgConfig(o.optString("baseUrl", DEFAULT_BASE).ifBlank { DEFAULT_BASE }, o.optString("apiKey", ""))
    } catch (_: Exception) {
        ImgConfig(DEFAULT_BASE, "")
    }
}

private fun siteUrl(base: String): String = base.trimEnd('/').removeSuffix("/v1")

private fun fetchModels(config: ImgConfig): List<String> {
    val req = Request.Builder()
        .url(siteUrl(config.baseUrl) + "/api/public-models")
        .header("Content-Type", "application/json")
        .post(JSONObject().put("baseUrl", config.baseUrl).put("apiKey", config.apiKey).toString()
            .toRequestBody("application/json".toMediaTypeOrNull()))
        .build()
    Http.client.newCall(req).execute().use { res ->
        val text = res.body?.string() ?: ""
        if (!res.isSuccessful) throw java.io.IOException(Http.errorText(text, res.code))
        val arr = JSONObject(text).optJSONArray("models") ?: JSONArray()
        val out = ArrayList<String>()
        for (i in 0 until arr.length()) {
            val v = arr.optString(i, "")
            if (v.isNotBlank()) out.add(v)
        }
        return out
    }
}

private fun displayName(ctx: Context, uri: Uri): String {
    var raw = ""
    try {
        ctx.contentResolver.query(uri, arrayOf(android.provider.OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) raw = c.getString(0) ?: ""
        }
    } catch (_: Exception) {
    }
    return raw.ifBlank { "参考图" }
}

private fun contentSize(ctx: Context, uri: Uri): Long {
    return try {
        ctx.contentResolver.query(uri, arrayOf(android.provider.OpenableColumns.SIZE), null, null, null)?.use { c ->
            if (c.moveToFirst()) c.getLong(0) else -1L
        } ?: -1L
    } catch (_: Exception) {
        -1L
    }
}

private fun fmtExt(format: String): String {
    val t = format.lowercase()
    return when (t) {
        "jpeg", "jpg" -> "jpg"
        "webp" -> "webp"
        "gif" -> "gif"
        else -> "png"
    }
}

private fun requestAndPersist(
    ctx: Context,
    config: ImgConfig,
    model: String,
    prompt: String,
    size: String,
    quality: String,
    format: String,
    background: String,
    quantity: Int,
    refs: List<RefImage>,
): List<GenItem> {
    val site = siteUrl(config.baseUrl)
    val json = JSONObject()
    if (refs.isEmpty()) {
        // 无参考图：上游代理接受 urlencoded 表单
        fun enc(v: String) = java.net.URLEncoder.encode(v, "UTF-8")
        val body = listOf(
            "baseUrl=" + enc(config.baseUrl),
            "apiKey=" + enc(config.apiKey),
            "model=" + enc(model),
            "prompt=" + enc(prompt),
            "size=" + enc(size),
            "quality=" + enc(quality),
            "outputFormat=" + enc(format),
            "background=" + enc(background),
            "quantity=" + enc(quantity.toString()),
        ).joinToString("&")
        val req = Request.Builder()
            .url("$site/api/public-image")
            .header("Content-Type", "application/x-www-form-urlencoded")
            .post(body.toRequestBody("application/x-www-form-urlencoded".toMediaTypeOrNull()))
            .build()
        Http.imageClient.newCall(req).execute().use { res ->
            val text = res.body?.string() ?: ""
            if (!res.isSuccessful) throw java.io.IOException(Http.errorText(text, res.code))
            json.put("raw", text)
        }
    } else {
        // 有参考图：multipart/form-data，images 为多个同名字段
        val builder = MultipartBody.Builder().setType(MultipartBody.FORM)
            .addFormDataPart("baseUrl", config.baseUrl)
            .addFormDataPart("apiKey", config.apiKey)
            .addFormDataPart("model", model)
            .addFormDataPart("prompt", prompt)
            .addFormDataPart("size", size)
            .addFormDataPart("quality", quality)
            .addFormDataPart("outputFormat", format)
            .addFormDataPart("background", background)
            .addFormDataPart("quantity", quantity.toString())
        refs.take(REF_MAX).forEachIndexed { idx, r ->
            val bytes = ctx.contentResolver.openInputStream(r.uri)?.use { it.readBytes() } ?: ByteArray(0)
            if (bytes.isEmpty()) return@forEachIndexed
            val mime = ctx.contentResolver.getType(r.uri) ?: "image/jpeg"
            val ext = when {
                mime.contains("png") -> "png"
                mime.contains("webp") -> "webp"
                else -> "jpg"
            }
            builder.addFormDataPart("images", "ref-${idx + 1}.$ext", bytes.toRequestBody(mime.toMediaTypeOrNull()))
        }
        val req = Request.Builder().url("$site/api/public-image").post(builder.build()).build()
        Http.imageClient.newCall(req).execute().use { res ->
            val text = res.body?.string() ?: ""
            if (!res.isSuccessful) throw java.io.IOException(Http.errorText(text, res.code))
            json.put("raw", text)
        }
    }

    val raw = json.optString("raw")
    val obj = JSONObject(raw)
    val nodes = ArrayList<JSONObject>()
    obj.optJSONArray("data")?.let { arr -> for (i in 0 until arr.length()) arr.optJSONObject(i)?.let { nodes.add(it) } }
    obj.optJSONArray("images")?.let { arr ->
        for (i in 0 until arr.length()) {
            val v = arr.opt(i)
            when (v) {
                is String -> nodes.add(JSONObject().put("b64_json", v))
                is JSONObject -> nodes.add(v)
            }
        }
    }
    if (nodes.isEmpty()) return emptyList()

    val dir = File(ctx.cacheDir, "imagegen").apply { mkdirs() }
    val ts = System.currentTimeMillis()
    val out = ArrayList<GenItem>()
    nodes.forEachIndexed { i, node ->
        val b64 = node.optString("b64_json", "")
        val url = node.optString("url", "")
        val mime = node.optString("mime_type", "")
        val ext = if (mime.isNotBlank()) fmtExt(mime.substringAfter('/')) else fmtExt(format)
        val file = File(dir, "gen-$ts-${i + 1}.$ext")
        try {
            if (b64.isNotBlank()) {
                val payload = if (b64.startsWith("data:")) b64.substringAfter(',') else b64
                file.writeBytes(android.util.Base64.decode(payload, android.util.Base64.DEFAULT))
            } else if (url.isNotBlank()) {
                val req = Request.Builder().url(url).build()
                Http.imageClient.newCall(req).execute().use { res ->
                    if (!res.isSuccessful) return@forEachIndexed
                    val bytes = res.body?.bytes() ?: return@forEachIndexed
                    if (bytes.isEmpty()) return@forEachIndexed
                    file.writeBytes(bytes)
                }
            } else {
                return@forEachIndexed
            }
            out.add(
                GenItem(
                    id = "$ts-$i-${UUID.randomUUID()}",
                    file = file,
                    width = node.optInt("width", 0),
                    height = node.optInt("height", 0),
                    prompt = prompt,
                    model = model,
                    format = ext,
                    size = size,
                    revisedPrompt = node.optString("revised_prompt", ""),
                )
            )
        } catch (_: Exception) {
        }
    }
    return out
}
