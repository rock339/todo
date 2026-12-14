package com.todo.mobile.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.Easing

/**
 * 设计变量：与 src/styles.css 的 --ds-* 一一对应。
 * 组件内禁止再写十六进制色值或任意间距，统一从这里取值。
 * 当前只提供浅色主题（与 Web 0.1.0 一致）。
 */
object Ds {

    // 颜色
    val BgBase = Color(0xFFF6F7F9)
    val Surface = Color(0xFFFFFFFF)
    val SurfaceSubtle = Color(0xFFF9FAFB)
    val SurfaceHover = Color(0xFFF2F4F7)
    val TextPrimary = Color(0xFF171A1F)
    val TextSecondary = Color(0xFF5F6672)
    val TextMuted = Color(0xFF8A919D)
    val Border = Color(0xFFE3E6EA)
    val BorderStrong = Color(0xFFD4D8DE)
    val Accent = Color(0xFF1688F8)
    val AccentHover = Color(0xFF0877E6)
    val AccentSoft = Color(0xFFEAF4FF)
    val OnAccent = Color(0xFFFFFFFF)
    val Danger = Color(0xFFA4262C)
    val DangerSoft = Color(0xFFFDEAEA)
    val Warning = Color(0xFF986F0B)
    val WarningSoft = Color(0xFFFFF8E6)
    val Success = Color(0xFF2F7D32)
    val SuccessSoft = Color(0xFFE8F5E9)
    val Scrim = Color(0xCC171A1F)

    // 间距刻度（4 的倍数）
    object Space {
        val X1: Dp = 4.dp
        val X2: Dp = 8.dp
        val X3: Dp = 12.dp
        val X4: Dp = 16.dp
        val X6: Dp = 24.dp
        val X8: Dp = 32.dp
        val X10: Dp = 40.dp
        val X12: Dp = 48.dp
    }

    // 圆角
    object Radius {
        val R1: Dp = 4.dp
        val R2: Dp = 8.dp
        val R3: Dp = 12.dp
        val R4: Dp = 16.dp
    }

    // 尺寸
    object Size {
        /** 规范要求命中区域不小于 44×44；这里统一用 48dp 更稳。 */
        val HitArea: Dp = 48.dp
        val Icon: Dp = 24.dp
        val ListRow: Dp = 56.dp
        val Divider: Dp = 1.dp
    }

    // 字体：数值一律等宽 + tabular-nums
    val Mono: FontFamily = FontFamily.Monospace

    fun monoStyle(size: Int, lineHeight: Int, weight: FontWeight = FontWeight.Medium) = TextStyle(
        fontFamily = Mono,
        fontWeight = weight,
        fontSize = size.sp,
        lineHeight = lineHeight.sp,
        fontFeatureSettings = "tnum",
    )

    // 动效
    object Motion {
        const val Fast = 120
        const val Base = 200
        const val Slow = 300
        val Standard: Easing = CubicBezierEasing(0.2f, 0f, 0f, 1f)
        val Decelerate: Easing = CubicBezierEasing(0f, 0f, 0.2f, 1f)
    }

    val shapes = Shapes(
        extraSmall = RoundedCornerShape(Radius.R1),
        small = RoundedCornerShape(Radius.R2),
        medium = RoundedCornerShape(Radius.R3),
        large = RoundedCornerShape(Radius.R4),
        extraLarge = RoundedCornerShape(Radius.R4),
    )
}

private val dsColorScheme = lightColorScheme(
    primary = Ds.Accent,
    onPrimary = Ds.OnAccent,
    primaryContainer = Ds.AccentSoft,
    onPrimaryContainer = Ds.TextPrimary,
    secondary = Ds.TextSecondary,
    onSecondary = Ds.OnAccent,
    background = Ds.BgBase,
    onBackground = Ds.TextPrimary,
    surface = Ds.Surface,
    onSurface = Ds.TextPrimary,
    surfaceVariant = Ds.SurfaceSubtle,
    onSurfaceVariant = Ds.TextSecondary,
    outline = Ds.BorderStrong,
    outlineVariant = Ds.Border,
    error = Ds.Danger,
    onError = Ds.OnAccent,
    errorContainer = Ds.DangerSoft,
    onErrorContainer = Ds.Danger,
)

private val dsTypography = Typography(
    displaySmall = TextStyle(
        fontFamily = FontFamily.Default,
        fontWeight = FontWeight.SemiBold,
        fontSize = 32.sp,
        lineHeight = 40.sp,
    ),
    titleLarge = TextStyle(
        fontFamily = FontFamily.Default,
        fontWeight = FontWeight.SemiBold,
        fontSize = 20.sp,
        lineHeight = 28.sp,
    ),
    titleMedium = TextStyle(
        fontFamily = FontFamily.Default,
        fontWeight = FontWeight.Medium,
        fontSize = 16.sp,
        lineHeight = 24.sp,
    ),
    bodyLarge = TextStyle(
        fontFamily = FontFamily.Default,
        fontWeight = FontWeight.Normal,
        fontSize = 16.sp,
        lineHeight = 24.sp,
    ),
    bodyMedium = TextStyle(
        fontFamily = FontFamily.Default,
        fontWeight = FontWeight.Normal,
        fontSize = 14.sp,
        lineHeight = 20.sp,
    ),
    bodySmall = TextStyle(
        fontFamily = FontFamily.Default,
        fontWeight = FontWeight.Normal,
        fontSize = 12.sp,
        lineHeight = 16.sp,
    ),
    labelLarge = TextStyle(
        fontFamily = FontFamily.Default,
        fontWeight = FontWeight.Medium,
        fontSize = 14.sp,
        lineHeight = 20.sp,
    ),
    labelSmall = TextStyle(
        fontFamily = FontFamily.Default,
        fontWeight = FontWeight.Medium,
        fontSize = 12.sp,
        lineHeight = 16.sp,
    ),
)

@Composable
fun TodoTheme(content: @Composable () -> Unit) {
    // 深色主题尚未实现（与 Web 0.1.0 一致）；保留 isSystemInDarkTheme 便于后续接入。
    @Suppress("UNUSED_VARIABLE")
    val dark = isSystemInDarkTheme()
    MaterialTheme(
        colorScheme = dsColorScheme,
        typography = dsTypography,
        shapes = Ds.shapes,
        content = content,
    )
}
