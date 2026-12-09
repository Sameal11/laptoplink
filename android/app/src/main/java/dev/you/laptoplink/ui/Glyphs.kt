package dev.you.laptoplink.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Fill
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

enum class Glyph { Home, Media, Files, Remote, More, Back, Lock, Unlock, Send, Play, Pause, Next, Prev, Refresh }

/** Small line icons drawn in code, so the app needs no icon library. 24 x 24 grid, 2 unit stroke. */
@Composable
fun GlyphIcon(glyph: Glyph, tint: Color, modifier: Modifier = Modifier, size: Dp = 24.dp) {
    Canvas(modifier.size(size)) {
        val s = this.size.minDimension / 24f
        val stroke = Stroke(width = 2f * s, cap = StrokeCap.Round, join = StrokeJoin.Round)
        fun p(x: Float, y: Float) = Offset(x * s, y * s)
        fun path(block: Path.(Float) -> Unit) = Path().apply { block(s) }
        fun DrawScope.line(a: Offset, b: Offset) = drawLine(tint, a, b, strokeWidth = 2f * s, cap = StrokeCap.Round)

        when (glyph) {
            Glyph.Home -> drawPath(path { m -> moveTo(4 * m, 11 * m); lineTo(12 * m, 4 * m); lineTo(20 * m, 11 * m); moveTo(6 * m, 10 * m); lineTo(6 * m, 20 * m); lineTo(18 * m, 20 * m); lineTo(18 * m, 10 * m) }, tint, style = stroke)
            Glyph.Media -> {
                drawPath(path { m -> moveTo(9 * m, 18 * m); lineTo(9 * m, 5 * m); lineTo(19 * m, 3 * m); lineTo(19 * m, 16 * m) }, tint, style = stroke)
                drawCircle(tint, 3f * s, p(6.5f, 18f), style = stroke)
                drawCircle(tint, 3f * s, p(16.5f, 16f), style = stroke)
            }
            Glyph.Files -> drawPath(path { m -> moveTo(3 * m, 7 * m); lineTo(3 * m, 19 * m); lineTo(21 * m, 19 * m); lineTo(21 * m, 9 * m); lineTo(11 * m, 9 * m); lineTo(9 * m, 6 * m); lineTo(4 * m, 6 * m); close() }, tint, style = stroke)
            Glyph.Remote -> {
                drawRoundRect(tint, p(3f, 4f), Size(18f * s, 12f * s), CornerRadius(2f * s), style = stroke)
                line(p(9f, 20f), p(15f, 20f)); line(p(12f, 16f), p(12f, 20f))
            }
            Glyph.More -> listOf(5f, 12f, 19f).forEach { drawCircle(tint, 1.8f * s, p(it, 12f), style = Fill) }
            Glyph.Back -> drawPath(path { m -> moveTo(19 * m, 12 * m); lineTo(5 * m, 12 * m); moveTo(11 * m, 6 * m); lineTo(5 * m, 12 * m); lineTo(11 * m, 18 * m) }, tint, style = stroke)
            Glyph.Lock -> {
                drawRoundRect(tint, p(5f, 11f), Size(14f * s, 9f * s), CornerRadius(2f * s), style = stroke)
                drawPath(path { m -> moveTo(8 * m, 11 * m); lineTo(8 * m, 8 * m); cubicTo(8 * m, 2 * m, 16 * m, 2 * m, 16 * m, 8 * m); lineTo(16 * m, 11 * m) }, tint, style = stroke)
            }
            Glyph.Unlock -> {
                drawRoundRect(tint, p(5f, 11f), Size(14f * s, 9f * s), CornerRadius(2f * s), style = stroke)
                drawPath(path { m -> moveTo(8 * m, 11 * m); lineTo(8 * m, 8 * m); cubicTo(8 * m, 2 * m, 16 * m, 2 * m, 16 * m, 6 * m) }, tint, style = stroke)
            }
            Glyph.Send -> drawPath(path { m -> moveTo(12 * m, 20 * m); lineTo(12 * m, 5 * m); moveTo(6 * m, 11 * m); lineTo(12 * m, 5 * m); lineTo(18 * m, 11 * m) }, tint, style = stroke)
            Glyph.Play -> drawPath(path { m -> moveTo(8 * m, 5 * m); lineTo(19 * m, 12 * m); lineTo(8 * m, 19 * m); close() }, tint, style = Fill)
            Glyph.Pause -> {
                drawRoundRect(tint, p(6f, 5f), Size(4f * s, 14f * s), CornerRadius(1f * s), style = Fill)
                drawRoundRect(tint, p(14f, 5f), Size(4f * s, 14f * s), CornerRadius(1f * s), style = Fill)
            }
            Glyph.Refresh -> {
                drawArc(tint, -50f, 270f, false, p(5f, 5f), Size(14f * s, 14f * s), style = stroke)
                line(p(16.5f, 6.6f), p(20f, 6.4f)); line(p(16.5f, 6.6f), p(16f, 3f))
            }
            Glyph.Next -> {
                drawPath(path { m -> moveTo(6 * m, 6 * m); lineTo(15 * m, 12 * m); lineTo(6 * m, 18 * m); close() }, tint, style = Fill)
                line(p(18f, 6f), p(18f, 18f))
            }
            Glyph.Prev -> {
                drawPath(path { m -> moveTo(18 * m, 6 * m); lineTo(9 * m, 12 * m); lineTo(18 * m, 18 * m); close() }, tint, style = Fill)
                line(p(6f, 6f), p(6f, 18f))
            }
        }
    }
}
