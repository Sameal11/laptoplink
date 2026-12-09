package dev.you.laptoplink.remote

import java.nio.ByteBuffer
import java.nio.CharBuffer
import java.nio.charset.CodingErrorAction

/**
 * A very small terminal model for a shell running with TERM=dumb: plain text with carriage return,
 * backspace and tab handling. Colour and cursor-movement escape sequences are removed.
 * Full-screen programs (vim, htop) are not supported.
 */
class TermText(private val maxLines: Int = 2000) {
    private val lines = ArrayList<StringBuilder>().apply { add(StringBuilder()) }
    private var col = 0
    private val decoder = Charsets.UTF_8.newDecoder()
        .onMalformedInput(CodingErrorAction.REPLACE)
        .onUnmappableCharacter(CodingErrorAction.REPLACE)
    private var pending = ByteArray(0)

    private enum class Esc { NONE, START, CSI, OSC, OSC_ESC, OTHER }

    private var esc = Esc.NONE
    private var csiParams = StringBuilder()

    @Synchronized
    fun feed(data: ByteArray) {
        val all = pending + data
        val inBuf = ByteBuffer.wrap(all)
        val out = CharBuffer.allocate(all.size + 1)
        decoder.decode(inBuf, out, false)
        pending = ByteArray(inBuf.remaining()).also { inBuf.get(it) }
        out.flip()
        while (out.hasRemaining()) put(out.get())
        while (lines.size > maxLines) lines.removeAt(0)
    }

    @Synchronized
    fun text(): String = lines.joinToString("\n")

    private fun put(c: Char) {
        when (esc) {
            Esc.START -> {
                esc = when (c) {
                    '[' -> { csiParams = StringBuilder(); Esc.CSI }
                    ']' -> Esc.OSC
                    '(', ')', '*', '+' -> Esc.OTHER // charset selection: one more character follows
                    else -> Esc.NONE
                }
                return
            }
            Esc.CSI -> {
                if (c in '@'..'~') {
                    if (c == 'K' && (csiParams.isEmpty() || csiParams.toString() == "0")) eraseToEnd()
                    esc = Esc.NONE
                } else {
                    csiParams.append(c)
                }
                return
            }
            Esc.OSC -> {
                if (c == '\u0007') esc = Esc.NONE else if (c == '\u001B') esc = Esc.OSC_ESC
                return
            }
            Esc.OSC_ESC -> { esc = Esc.NONE; return }
            Esc.OTHER -> { esc = Esc.NONE; return }
            Esc.NONE -> Unit
        }
        val line = lines.last()
        when (c) {
            '\u001B' -> esc = Esc.START
            '\n' -> { lines.add(StringBuilder()); col = 0 }
            '\r' -> col = 0
            '\b' -> if (col > 0) col--
            '\t' -> repeat(8 - col % 8) { write(line, ' ') }
            '\u0007' -> Unit
            else -> if (c >= ' ' && c != '\u007F') write(line, c)
        }
    }

    private fun write(line: StringBuilder, c: Char) {
        while (line.length < col) line.append(' ')
        if (col < line.length) line.setCharAt(col, c) else line.append(c)
        col++
    }

    private fun eraseToEnd() {
        val line = lines.last()
        if (col < line.length) line.setLength(col)
    }
}
