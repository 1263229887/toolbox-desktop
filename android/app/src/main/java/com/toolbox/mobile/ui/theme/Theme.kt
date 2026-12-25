package com.toolbox.mobile.ui.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * 移动端设计令牌，与桌面端 frontend/src/styles/tokens.css 共用同一套色值/角色。
 * 字号台阶取 12/13/15/17/20；触控最小 44dp；第三级文字 #606F87 保证白底与 #F2F2F7 上都过 AA。
 */
object Tokens {
    val bg = Color(0xFFF2F2F7)
    val card = Color(0xFFFFFFFF)
    val sunken = Color(0xFFF2F2F7)
    val track = Color(0xFFECEFF5)
    val line = Color(0xFFDCE2EC)

    val ink1 = Color(0xFF172033)
    val ink2 = Color(0xFF43536E)
    val ink3 = Color(0xFF526078)
    val ink4 = Color(0xFF606F87)

    val accent = Color(0xFF3C5EE8)
    val accentHover = Color(0xFF304DCA)
    val accentSoft = Color(0xFFE5EAFF)
    val accentLine = Color(0xFFB9C7FF)

    val ok = Color(0xFF17805A)
    val okSoft = Color(0xFFE3F5EC)
    val warn = Color(0xFFB26A17)
    val warnSoft = Color(0xFFFDF3E3)
    val danger = Color(0xFFC53830)
    val dangerSoft = Color(0xFFFDF1F0)

    val stage = Color(0xFF111827)
    val purple = Color(0xFF6B3FD4)
    val purpleSoft = Color(0xFFF1E8FF)

    val touch = 44.dp
    val radiusCard = 16.dp
    val radiusField = 12.dp
}

private val AppColors = lightColorScheme(
    primary = Tokens.accent,
    onPrimary = Color.White,
    primaryContainer = Tokens.accentSoft,
    onPrimaryContainer = Tokens.accentHover,
    background = Tokens.bg,
    onBackground = Tokens.ink1,
    surface = Tokens.card,
    onSurface = Tokens.ink1,
    surfaceVariant = Tokens.sunken,
    onSurfaceVariant = Tokens.ink3,
    outline = Tokens.line,
    error = Tokens.danger,
    onError = Color.White,
)

private val AppTypography = Typography(
    headlineSmall = TextStyle(fontSize = 20.sp, fontWeight = FontWeight.SemiBold, lineHeight = 26.sp, color = Tokens.ink1),
    titleMedium = TextStyle(fontSize = 17.sp, fontWeight = FontWeight.SemiBold, lineHeight = 24.sp, color = Tokens.ink1),
    bodyLarge = TextStyle(fontSize = 17.sp, lineHeight = 24.sp, color = Tokens.ink1),
    bodyMedium = TextStyle(fontSize = 15.sp, lineHeight = 21.sp, color = Tokens.ink1),
    bodySmall = TextStyle(fontSize = 13.sp, lineHeight = 18.sp, color = Tokens.ink4),
    labelMedium = TextStyle(fontSize = 13.sp, lineHeight = 18.sp, color = Tokens.ink4),
    labelSmall = TextStyle(fontSize = 12.sp, lineHeight = 16.sp, color = Tokens.ink4),
)

@Composable
fun ToolboxTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = AppColors,
        typography = AppTypography,
        content = content,
    )
}
