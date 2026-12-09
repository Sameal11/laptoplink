package dev.you.laptoplink.remote

import java.io.DataInputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.util.zip.DataFormatException
import java.util.zip.Inflater
import javax.crypto.Cipher
import javax.crypto.spec.SecretKeySpec

/** Where decoded screen pixels go. Implemented with a Bitmap on Android and an IntArray in tests. */
interface FrameSink {
    fun resize(width: Int, height: Int)
    fun draw(x: Int, y: Int, w: Int, h: Int, argb: IntArray)
    fun copy(srcX: Int, srcY: Int, w: Int, h: Int, dstX: Int, dstY: Int)

    /** One FramebufferUpdate message has been fully applied. */
    fun updated()
}

class RfbException(message: String) : IOException(message)

/** Classic VNC authentication: DES with the password as key, every key byte bit-reversed. */
object VncAuth {
    fun response(password: String, challenge: ByteArray): ByteArray {
        require(challenge.size == 16) { "challenge must be 16 bytes" }
        val key = ByteArray(8)
        val pw = password.toByteArray(Charsets.ISO_8859_1)
        for (i in 0 until 8) {
            val b = if (i < pw.size) pw[i].toInt() and 0xFF else 0
            key[i] = (Integer.reverse(b) ushr 24).toByte()
        }
        val cipher = Cipher.getInstance("DES/ECB/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, SecretKeySpec(key, "DES"))
        return cipher.doFinal(challenge)
    }
}

/** X11 keysyms for the keys the app sends. */
object KeySyms {
    const val BACKSPACE = 0xFF08
    const val TAB = 0xFF09
    const val RETURN = 0xFF0D
    const val ESCAPE = 0xFF1B
    const val HOME = 0xFF50
    const val LEFT = 0xFF51
    const val UP = 0xFF52
    const val RIGHT = 0xFF53
    const val DOWN = 0xFF54
    const val PAGE_UP = 0xFF55
    const val PAGE_DOWN = 0xFF56
    const val END = 0xFF57
    const val DELETE = 0xFFFF
    const val SHIFT_L = 0xFFE1
    const val CONTROL_L = 0xFFE3
    const val ALT_L = 0xFFE9
    const val SUPER_L = 0xFFEB

    /** Keysym for a Unicode code point (Latin-1 maps to itself, everything else to 0x01000000 + code point). */
    fun fromCodePoint(cp: Int): Int = when {
        cp == '\n'.code -> RETURN
        cp == '\t'.code -> TAB
        cp in 0x20..0x7E || cp in 0xA0..0xFF -> cp
        else -> 0x01000000 + cp
    }
}

/**
 * A small RFB 3.3 / 3.7 / 3.8 client: VNC password authentication, Raw, CopyRect and DesktopSize.
 * Everything is blocking; call [handshake] and then [run] on a background thread. [pointer], [key] and
 * [requestUpdate] may be called from any thread.
 */
class RfbClient(
    input: InputStream,
    private val output: OutputStream,
    private val password: String,
    private val sink: FrameSink,
) {
    private val din = DataInputStream(input)
    private val writeLock = Any()

    @Volatile var width = 0; private set
    @Volatile var height = 0; private set
    @Volatile var desktopName = ""; private set

    fun handshake() {
        val ver = ByteArray(12)
        din.readFully(ver)
        val text = String(ver, Charsets.US_ASCII)
        if (!text.startsWith("RFB 003.")) throw RfbException("Not a VNC server")
        val minor = text.substring(8, 11).trim().toIntOrNull() ?: 3
        val use = if (minor >= 8) 8 else if (minor == 7) 7 else 3
        write("RFB 003.00$use\n".toByteArray(Charsets.US_ASCII))

        val secType: Int
        if (use >= 7) {
            val n = din.readUnsignedByte()
            if (n == 0) throw RfbException("Server refused: " + readReason())
            val types = ByteArray(n).also { din.readFully(it) }.map { it.toInt() and 0xFF }
            secType = when {
                2 in types -> 2
                1 in types -> 1
                else -> throw RfbException("No supported security type (server offers $types)")
            }
            write(byteArrayOf(secType.toByte()))
        } else {
            secType = din.readInt()
            if (secType == 0) throw RfbException("Server refused: " + readReason())
            if (secType != 1 && secType != 2) throw RfbException("Unsupported security type $secType")
        }
        if (secType == 2) {
            val challenge = ByteArray(16).also { din.readFully(it) }
            write(VncAuth.response(password, challenge))
        }
        if (use >= 8 || secType != 1) {
            val result = din.readInt()
            if (result != 0) {
                val why = if (use >= 8) runCatching { readReason() }.getOrDefault("") else ""
                throw RfbException("VNC login failed" + if (why.isNotBlank()) ": $why" else " (wrong password?)")
            }
        }
        write(byteArrayOf(1)) // ClientInit: shared
        width = din.readUnsignedShort()
        height = din.readUnsignedShort()
        din.skipBytes(16) // the server's pixel format; we set our own below
        val nameLen = din.readInt()
        if (nameLen < 0 || nameLen > 4096) throw RfbException("Bad desktop name")
        desktopName = String(ByteArray(nameLen).also { din.readFully(it) }, Charsets.UTF_8)

        write(
            byteArrayOf(
                0, 0, 0, 0, // SetPixelFormat
                32, 24, 0, 1, // bits per pixel, depth, little endian, true colour
                0, 255.toByte(), 0, 255.toByte(), 0, 255.toByte(), // red, green, blue max
                16, 8, 0, // red, green, blue shift
                0, 0, 0,
            ),
        )
        val encodings = intArrayOf(16, 1, 0, -223) // ZRLE, CopyRect, Raw, DesktopSize
        val enc = ByteArray(4 + 4 * encodings.size)
        enc[0] = 2
        enc[2] = (encodings.size shr 8).toByte()
        enc[3] = encodings.size.toByte()
        encodings.forEachIndexed { i, e -> putInt(enc, 4 + 4 * i, e) }
        write(enc)
        sink.resize(width, height)
    }

    /** Reads server messages until the connection closes. Requests the next update after each one. */
    fun run() {
        requestUpdate(incremental = false)
        while (true) {
            when (val type = din.readUnsignedByte()) {
                0 -> {
                    din.skipBytes(1)
                    val rects = din.readUnsignedShort()
                    repeat(rects) { readRect() }
                    sink.updated()
                    requestUpdate(incremental = true)
                }
                1 -> { // SetColourMapEntries: not used with true colour
                    din.skipBytes(1)
                    din.readUnsignedShort()
                    val n = din.readUnsignedShort()
                    skipFully(6L * n)
                }
                2 -> Unit // Bell
                3 -> { // ServerCutText
                    din.skipBytes(3)
                    val n = din.readInt()
                    if (n < 0) throw RfbException("Bad clipboard length")
                    skipFully(n.toLong())
                }
                else -> throw RfbException("Unknown server message $type")
            }
        }
    }

    private fun readRect() {
        val x = din.readUnsignedShort()
        val y = din.readUnsignedShort()
        val w = din.readUnsignedShort()
        val h = din.readUnsignedShort()
        when (val enc = din.readInt()) {
            0 -> readRaw(x, y, w, h)
            16 -> readZrle(x, y, w, h)
            1 -> {
                val sx = din.readUnsignedShort()
                val sy = din.readUnsignedShort()
                sink.copy(sx, sy, w, h, x, y)
            }
            -223 -> {
                width = w
                height = h
                sink.resize(w, h)
            }
            else -> throw RfbException("Unsupported encoding $enc")
        }
    }

    private fun readRaw(x: Int, y: Int, w: Int, h: Int) {
        if (w == 0 || h == 0) return
        val bandRows = maxOf(1, minOf(h, 262_144 / w)) // at most about 1 MB per read
        var row = 0
        while (row < h) {
            val rows = minOf(bandRows, h - row)
            val bytes = ByteArray(rows * w * 4)
            din.readFully(bytes)
            val px = IntArray(rows * w)
            for (i in px.indices) {
                val o = i * 4
                px[i] = (0xFF shl 24) or ((bytes[o + 2].toInt() and 0xFF) shl 16) or
                    ((bytes[o + 1].toInt() and 0xFF) shl 8) or (bytes[o].toInt() and 0xFF)
            }
            sink.draw(x, y + row, w, rows, px)
            row += rows
        }
    }

    // ---- ZRLE: zlib-compressed 64x64 tiles; one zlib stream lives for the whole connection ----

    private val inflater = Inflater()

    private fun inflateBytes(n: Int): ByteArray {
        val out = ByteArray(n)
        var off = 0
        try {
            while (off < n) {
                val r = inflater.inflate(out, off, n - off)
                if (r == 0) {
                    if (inflater.needsInput() || inflater.finished() || inflater.needsDictionary()) {
                        throw RfbException("ZRLE data ended early")
                    }
                }
                off += r
            }
        } catch (e: DataFormatException) {
            throw RfbException("Bad ZRLE data")
        }
        return out
    }

    private fun inflateByte(): Int = inflateBytes(1)[0].toInt() and 0xFF

    /** One compressed pixel: 3 bytes, blue first (our format is little-endian 0x00RRGGBB). */
    private fun cpixel(): Int {
        val b = inflateBytes(3)
        return (0xFF shl 24) or ((b[2].toInt() and 0xFF) shl 16) or ((b[1].toInt() and 0xFF) shl 8) or (b[0].toInt() and 0xFF)
    }

    private fun runLength(): Int {
        var run = 1
        while (true) {
            val b = inflateByte()
            run += b
            if (b != 255) return run
        }
    }

    private fun readZrle(x: Int, y: Int, w: Int, h: Int) {
        val len = din.readInt()
        if (len < 0 || len > (32 shl 20)) throw RfbException("Bad ZRLE length")
        inflater.setInput(ByteArray(len).also { din.readFully(it) })
        var ty = 0
        while (ty < h) {
            val th = minOf(64, h - ty)
            var tx = 0
            while (tx < w) {
                val tw = minOf(64, w - tx)
                sink.draw(x + tx, y + ty, tw, th, zrleTile(tw, th))
                tx += 64
            }
            ty += 64
        }
    }

    private fun zrleTile(tw: Int, th: Int): IntArray {
        val px = IntArray(tw * th)
        val sub = inflateByte()
        val rle = sub and 128 != 0
        val ps = sub and 127
        when {
            !rle && ps == 0 -> for (i in px.indices) px[i] = cpixel()
            !rle && ps == 1 -> px.fill(cpixel())
            !rle && ps in 2..16 -> {
                val palette = IntArray(ps) { cpixel() }
                val bits = if (ps == 2) 1 else if (ps <= 4) 2 else 4
                val rowBytes = (tw * bits + 7) / 8
                for (row in 0 until th) {
                    val rb = inflateBytes(rowBytes)
                    for (k in 0 until tw) {
                        val bitPos = k * bits
                        val shift = 8 - bits - (bitPos % 8)
                        val idx = ((rb[bitPos / 8].toInt() and 0xFF) shr shift) and ((1 shl bits) - 1)
                        px[row * tw + k] = palette[minOf(idx, ps - 1)]
                    }
                }
            }
            rle && ps == 0 -> {
                var i = 0
                while (i < px.size) {
                    val c = cpixel()
                    val run = runLength()
                    if (i + run > px.size) throw RfbException("ZRLE run too long")
                    px.fill(c, i, i + run)
                    i += run
                }
            }
            rle && ps >= 2 -> {
                val palette = IntArray(ps) { cpixel() }
                var i = 0
                while (i < px.size) {
                    val b = inflateByte()
                    val c = palette[minOf(b and 127, ps - 1)]
                    val run = if (b and 128 != 0) runLength() else 1
                    if (i + run > px.size) throw RfbException("ZRLE run too long")
                    px.fill(c, i, i + run)
                    i += run
                }
            }
            else -> throw RfbException("Bad ZRLE tile type $sub")
        }
        return px
    }

    fun requestUpdate(incremental: Boolean) {
        val m = ByteArray(10)
        m[0] = 3
        m[1] = if (incremental) 1 else 0
        putShort(m, 6, width)
        putShort(m, 8, height)
        write(m)
    }

    /** [buttons] is the RFB button mask: 1 left, 2 middle, 4 right, 8 wheel up, 16 wheel down. */
    fun pointer(x: Int, y: Int, buttons: Int) {
        val m = ByteArray(6)
        m[0] = 5
        m[1] = buttons.toByte()
        putShort(m, 2, x.coerceIn(0, maxOf(0, width - 1)))
        putShort(m, 4, y.coerceIn(0, maxOf(0, height - 1)))
        write(m)
    }

    fun key(keysym: Int, down: Boolean) {
        val m = ByteArray(8)
        m[0] = 4
        m[1] = if (down) 1 else 0
        putInt(m, 4, keysym)
        write(m)
    }

    /** Presses and releases a key, with modifiers held around it. */
    fun tap(keysym: Int, vararg modifiers: Int) {
        modifiers.forEach { key(it, true) }
        key(keysym, true)
        key(keysym, false)
        modifiers.reversed().forEach { key(it, false) }
    }

    private fun readReason(): String {
        val n = din.readInt()
        if (n < 0 || n > 4096) return ""
        return String(ByteArray(n).also { din.readFully(it) }, Charsets.UTF_8)
    }

    private fun skipFully(n: Long) {
        var left = n
        val buf = ByteArray(8192)
        while (left > 0) {
            val r = din.read(buf, 0, minOf(left, buf.size.toLong()).toInt())
            if (r < 0) throw RfbException("Connection closed")
            left -= r
        }
    }

    private fun write(b: ByteArray) {
        synchronized(writeLock) {
            output.write(b)
            output.flush()
        }
    }

    private fun putShort(a: ByteArray, off: Int, v: Int) {
        a[off] = (v shr 8).toByte()
        a[off + 1] = v.toByte()
    }

    private fun putInt(a: ByteArray, off: Int, v: Int) {
        a[off] = (v shr 24).toByte()
        a[off + 1] = (v shr 16).toByte()
        a[off + 2] = (v shr 8).toByte()
        a[off + 3] = v.toByte()
    }
}
