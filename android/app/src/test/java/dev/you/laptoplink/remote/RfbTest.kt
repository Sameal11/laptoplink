package dev.you.laptoplink.remote

import java.io.DataInputStream
import java.io.DataOutputStream
import java.net.ServerSocket
import java.net.Socket
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class RfbTest {
    private fun hex(s: String) = s.chunked(2).map { it.toInt(16).toByte() }.toByteArray()

    private class Sink : FrameSink {
        var w = 0
        var h = 0
        var px = IntArray(0)
        var updates = 0

        override fun resize(width: Int, height: Int) { w = width; h = height; px = IntArray(width * height) }
        override fun draw(x: Int, y: Int, w: Int, h: Int, argb: IntArray) {
            for (r in 0 until h) for (c in 0 until w) px[(y + r) * this.w + x + c] = argb[r * w + c]
        }
        override fun copy(srcX: Int, srcY: Int, w: Int, h: Int, dstX: Int, dstY: Int) {
            val tmp = IntArray(w * h)
            for (r in 0 until h) for (c in 0 until w) tmp[r * w + c] = px[(srcY + r) * this.w + srcX + c]
            for (r in 0 until h) for (c in 0 until w) px[(dstY + r) * this.w + dstX + c] = tmp[r * w + c]
        }
        override fun updated() { updates++ }
    }

    @Test
    fun vncAuthMatchesKnownVector() {
        // Independent reference: single DES with bit-reversed key "secret12", computed with another implementation.
        val out = VncAuth.response("secret12", ByteArray(16) { it.toByte() })
        assertArrayEquals(hex("adcd997f8e16fee575e973f93c2b62b4"), out)
    }

    @Test
    fun keySyms() {
        assertEquals('a'.code, KeySyms.fromCodePoint('a'.code))
        assertEquals(KeySyms.RETURN, KeySyms.fromCodePoint('\n'.code))
        assertEquals(0x01000000 + 0x20AC, KeySyms.fromCodePoint(0x20AC))
    }

    /** Runs [server] against a client connected over a real socket. */
    private fun session(password: String, server: (DataInputStream, DataOutputStream) -> Unit, client: (RfbClient, Sink) -> Unit) {
        ServerSocket(0).use { ss ->
            var failure: Throwable? = null
            val t = Thread {
                try {
                    ss.accept().use { s ->
                        server(DataInputStream(s.getInputStream()), DataOutputStream(s.getOutputStream()))
                    }
                } catch (e: Throwable) {
                    failure = e
                }
            }
            t.start()
            Socket("127.0.0.1", ss.localPort).use { s ->
                val sink = Sink()
                val c = RfbClient(s.getInputStream(), s.getOutputStream(), password, sink)
                client(c, sink)
            }
            t.join(5000)
            failure?.let { throw it }
        }
    }

    private fun greet(i: DataInputStream, o: DataOutputStream, password: String, ok: Boolean) {
        o.write("RFB 003.008\n".toByteArray())
        val ver = ByteArray(12).also { i.readFully(it) }
        assertEquals("RFB 003.008\n", String(ver))
        o.write(byteArrayOf(1, 2)) // one security type: VNC auth
        assertEquals(2, i.readUnsignedByte())
        val challenge = ByteArray(16) { it.toByte() }
        o.write(challenge)
        val resp = ByteArray(16).also { i.readFully(it) }
        if (!ok || !resp.contentEquals(VncAuth.response(password, challenge))) {
            o.writeInt(1)
            val why = "bad password".toByteArray()
            o.writeInt(why.size)
            o.write(why)
            return
        }
        o.writeInt(0)
        assertEquals(1, i.readUnsignedByte()) // ClientInit shared
        o.writeShort(4)
        o.writeShort(2)
        o.write(ByteArray(16))
        val name = "test".toByteArray()
        o.writeInt(name.size)
        o.write(name)
    }

    @Test
    fun fullSession() {
        session(
            "secret12",
            server = { i, o ->
                greet(i, o, "secret12", true)
                val spf = ByteArray(20).also { i.readFully(it) }
                assertEquals(0, spf[0].toInt())
                assertEquals(32, spf[4].toInt()) // bits per pixel
                val encHead = ByteArray(4).also { i.readFully(it) }
                assertEquals(2, encHead[0].toInt())
                val nEnc = ((encHead[2].toInt() and 0xFF) shl 8) or (encHead[3].toInt() and 0xFF)
                val encs = (0 until nEnc).map { i.readInt() }
                assertEquals(listOf(16, 1, 0, -223), encs)
                val req = ByteArray(10).also { i.readFully(it) }
                assertEquals(3, req[0].toInt())
                assertEquals(0, req[1].toInt()) // full update first
                assertEquals(4, ((req[6].toInt() and 0xFF) shl 8) or (req[7].toInt() and 0xFF))

                // Update: a 4x2 Raw rect (BGRX), then CopyRect of the top-left 2x1 to (2,1).
                o.writeByte(0); o.writeByte(0); o.writeShort(2)
                o.writeShort(0); o.writeShort(0); o.writeShort(4); o.writeShort(2); o.writeInt(0)
                for (n in 0 until 8) o.write(byteArrayOf((n + 1).toByte(), (n + 2).toByte(), (n + 3).toByte(), 0)) // B, G, R, pad
                o.writeShort(2); o.writeShort(1); o.writeShort(2); o.writeShort(1); o.writeInt(1)
                o.writeShort(0); o.writeShort(0)
                o.flush()
                val inc = ByteArray(10).also { i.readFully(it) }
                assertEquals(1, inc[1].toInt()) // then incremental

                val ptr = ByteArray(6).also { i.readFully(it) }
                assertArrayEquals(byteArrayOf(5, 1, 0, 3, 0, 1), ptr) // left button at (3,1)
                val key = ByteArray(8).also { i.readFully(it) }
                assertArrayEquals(byteArrayOf(4, 1, 0, 0, 0, 0, 0, 0x61), key) // 'a' down
            },
            client = { c, sink ->
                c.handshake()
                assertEquals(4, c.width)
                assertEquals(2, c.height)
                assertEquals("test", c.desktopName)
                val reader = Thread {
                    try { c.run() } catch (e: java.io.IOException) { /* closed by the server */ }
                }
                reader.start()
                val deadline = System.currentTimeMillis() + 3000
                while (sink.updates == 0 && System.currentTimeMillis() < deadline) Thread.sleep(10)
                assertEquals(1, sink.updates)
                // pixel 0: B=1 G=2 R=3 -> 0xFF030201
                assertEquals(0xFF030201.toInt(), sink.px[0])
                // pixel 4 (row 1, col 0) is untouched: B=5 G=6 R=7
                assertEquals(0xFF070605.toInt(), sink.px[4])
                // CopyRect put pixels (0,0),(1,0) at (2,1),(3,1) = indexes 6 and 7
                assertEquals(0xFF030201.toInt(), sink.px[6])
                assertEquals(0xFF040302.toInt(), sink.px[7])
                c.pointer(3, 1, 1)
                c.key('a'.code, true)
                reader.join(3000)
            },
        )
    }

    /** Writes ZRLE rect data the way a server does: one zlib stream for the connection, flushed per rect. */
    private class ZrleWriter {
        private val deflater = java.util.zip.Deflater()

        fun compress(raw: ByteArray): ByteArray {
            deflater.setInput(raw)
            val out = java.io.ByteArrayOutputStream()
            val buf = ByteArray(4096)
            while (true) {
                val n = deflater.deflate(buf, 0, buf.size, java.util.zip.Deflater.SYNC_FLUSH)
                out.write(buf, 0, n)
                if (n < buf.size) break
            }
            return out.toByteArray()
        }
    }

    private fun cp(b: Int, g: Int, r: Int) = byteArrayOf(b.toByte(), g.toByte(), r.toByte())
    private fun argb(r: Int, g: Int, b: Int) = (0xFF shl 24) or (r shl 16) or (g shl 8) or b

    @Test
    fun zrleStreamContinuesAcrossRects() {
        // Two rects in one update share the connection's zlib stream; the second paints over the first.
        val green = argb(30, 220, 40)
        val result = IntArray(8)
        session(
            "pw",
            server = { i, o ->
                greet(i, o, "pw", true)
                ByteArray(20).also { i.readFully(it) }
                val head = ByteArray(4).also { i.readFully(it) }
                repeat(((head[2].toInt() and 0xFF) shl 8) or (head[3].toInt() and 0xFF)) { i.readInt() }
                ByteArray(10).also { i.readFully(it) }
                val z = ZrleWriter()
                o.writeByte(0); o.writeByte(0); o.writeShort(2)
                for (tile in listOf(byteArrayOf(1) + cp(20, 10, 200), byteArrayOf(1) + cp(40, 220, 30))) {
                    val data = z.compress(tile)
                    o.writeShort(0); o.writeShort(0); o.writeShort(4); o.writeShort(2); o.writeInt(16)
                    o.writeInt(data.size); o.write(data)
                }
                o.flush()
                i.read()
            },
            client = { c, sink ->
                c.handshake()
                val reader = Thread { try { c.run() } catch (e: java.io.IOException) { } }
                reader.start()
                val deadline = System.currentTimeMillis() + 3000
                while (sink.updates == 0 && System.currentTimeMillis() < deadline) Thread.sleep(10)
                assertEquals(1, sink.updates)
                for (k in 0 until 8) result[k] = sink.px[k]
            },
        )
        assertEquals(List(8) { green }, result.toList())
    }

    @Test
    fun zrleIndividualTileKinds() {
        // Decode each kind in its own session so every result can be checked exactly.
        val red = argb(200, 10, 20)
        val green = argb(30, 220, 40)
        val blue = argb(50, 60, 230)
        val kinds = listOf(
            byteArrayOf(0) + cp(20, 10, 200) + (1..7).fold(ByteArray(0)) { a, _ -> a + cp(230, 60, 50) } to
                IntArray(8) { if (it == 0) red else blue },
            byteArrayOf(1) + cp(40, 220, 30) to IntArray(8) { green },
            byteArrayOf(3) + cp(20, 10, 200) + cp(40, 220, 30) + cp(230, 60, 50) +
                byteArrayOf(0b00_01_10_01.toByte(), 0b10_10_00_00.toByte()) to
                intArrayOf(red, green, blue, green, blue, blue, red, red),
            byteArrayOf(128.toByte()) + cp(40, 220, 30) + byteArrayOf(4) + cp(230, 60, 50) + byteArrayOf(2) to
                intArrayOf(green, green, green, green, green, blue, blue, blue),
            byteArrayOf((128 + 2).toByte()) + cp(20, 10, 200) + cp(230, 60, 50) + byteArrayOf(0, (1 or 128).toByte(), 6) to
                intArrayOf(red, blue, blue, blue, blue, blue, blue, blue),
        )
        for ((tile, expected) in kinds) {
            val result = IntArray(8)
            session(
                "pw",
                server = { i, o ->
                    greet(i, o, "pw", true)
                    ByteArray(20).also { i.readFully(it) }
                    val head = ByteArray(4).also { i.readFully(it) }
                    repeat(((head[2].toInt() and 0xFF) shl 8) or (head[3].toInt() and 0xFF)) { i.readInt() }
                    ByteArray(10).also { i.readFully(it) }
                    val data = ZrleWriter().compress(tile)
                    o.writeByte(0); o.writeByte(0); o.writeShort(1)
                    o.writeShort(0); o.writeShort(0); o.writeShort(4); o.writeShort(2); o.writeInt(16)
                    o.writeInt(data.size); o.write(data)
                    o.flush()
                    i.read()
                },
                client = { c, sink ->
                    c.handshake()
                    val reader = Thread { try { c.run() } catch (e: java.io.IOException) { } }
                    reader.start()
                    val deadline = System.currentTimeMillis() + 3000
                    while (sink.updates == 0 && System.currentTimeMillis() < deadline) Thread.sleep(10)
                    assertEquals(1, sink.updates)
                    for (k in 0 until 8) result[k] = sink.px[k]
                },
            )
            assertEquals(expected.toList(), result.toList())
        }
    }

    @Test
    fun wrongPasswordIsReported() {
        var message = ""
        session(
            "right",
            server = { i, o -> greet(i, o, "right", false) },
            client = { c, _ ->
                try {
                    c.handshake()
                } catch (e: RfbException) {
                    message = e.message.orEmpty()
                }
            },
        )
        assertTrue(message, message.contains("bad password"))
    }

    @Test
    fun terminalText() {
        val t = TermText()
        t.feed("ls\r\nfoo\tbar \u001B[31mred\u001B[0m\r\n".toByteArray())
        t.feed("abc\b\bX\u001B[K\r\n$ ".toByteArray())
        assertEquals("ls\nfoo     bar red\naX\n$ ", t.text())
        // a multi-byte character split across two reads
        val euro = "€".toByteArray()
        val t2 = TermText()
        t2.feed(byteArrayOf(euro[0]))
        t2.feed(byteArrayOf(euro[1], euro[2]))
        assertEquals("€", t2.text())
        // an OSC title sequence is dropped
        val t3 = TermText()
        t3.feed("\u001B]0;title\u0007ok".toByteArray())
        assertEquals("ok", t3.text())
    }
}
