package dev.you.laptoplink.crypto

import java.security.KeyPairGenerator
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class CsrBuilderTest {

    /** Minimal DER reader: returns tag, value offset and value length at [pos]. */
    private class Tlv(val tag: Int, val valueStart: Int, val length: Int) {
        val end: Int get() = valueStart + length
    }

    private fun read(buf: ByteArray, pos: Int): Tlv {
        val tag = buf[pos].toInt() and 0xFF
        val first = buf[pos + 1].toInt() and 0xFF
        if (first < 0x80) return Tlv(tag, pos + 2, first)
        val n = first and 0x7F
        assertTrue("long form must use >= 1 byte", n in 1..4)
        var len = 0
        for (i in 0 until n) len = (len shl 8) or (buf[pos + 2 + i].toInt() and 0xFF)
        assertTrue("long form only when needed", len >= 0x80)
        assertTrue("no leading zero length byte", (buf[pos + 2].toInt() and 0xFF) != 0)
        return Tlv(tag, pos + 2 + n, len)
    }

    private fun newKey() = KeyPairGenerator.getInstance("EC").apply {
        initialize(ECGenParameterSpec("secp256r1"))
    }.generateKeyPair()

    @Test
    fun csrIsStructurallyValidAndSignatureVerifies() {
        val kp = newKey()
        val spki = kp.public.encoded
        val csr = CsrBuilder.build("Pixel 8") { data ->
            Signature.getInstance("SHA256withECDSA").run {
                initSign(kp.private)
                update(data)
                sign()
            }
        }

        val outer = read(csr, 0)
        assertEquals(0x30, outer.tag)
        assertEquals("outer length covers the whole buffer", csr.size, outer.end)

        val info = read(csr, outer.valueStart)
        assertEquals(0x30, info.tag)
        val infoBytes = csr.copyOfRange(outer.valueStart, info.end)

        var p = info.valueStart
        val version = read(csr, p)
        assertEquals(0x02, version.tag)
        assertEquals(1, version.length)
        assertEquals(0, csr[version.valueStart].toInt())
        p = version.end

        val subject = read(csr, p)
        assertEquals(0x30, subject.tag)
        val rdn = read(csr, subject.valueStart)
        assertEquals(0x31, rdn.tag)
        val atv = read(csr, rdn.valueStart)
        assertEquals(0x30, atv.tag)
        val oid = read(csr, atv.valueStart)
        assertEquals(0x06, oid.tag)
        assertArrayEquals(byteArrayOf(0x55, 0x04, 0x03), csr.copyOfRange(oid.valueStart, oid.end))
        val cn = read(csr, oid.end)
        assertEquals(0x0C, cn.tag)
        assertEquals("Pixel 8", String(csr, cn.valueStart, cn.length, Charsets.UTF_8))
        assertEquals(atv.end, cn.end)
        p = subject.end

        val pk = read(csr, p)
        assertEquals(0x30, pk.tag)
        assertArrayEquals("SPKI is embedded verbatim", spki, csr.copyOfRange(p, pk.end))
        p = pk.end

        assertEquals(0xA0, csr[p].toInt() and 0xFF)
        assertEquals(0x00, csr[p + 1].toInt())
        p += 2
        assertEquals(info.end, p)

        val alg = read(csr, p)
        assertEquals(0x30, alg.tag)
        val algOid = read(csr, alg.valueStart)
        assertEquals(0x06, algOid.tag)
        assertEquals("no parameters", alg.end, algOid.end)
        assertArrayEquals(
            byteArrayOf(0x2A, 0x86.toByte(), 0x48, 0xCE.toByte(), 0x3D, 0x04, 0x03, 0x02),
            csr.copyOfRange(algOid.valueStart, algOid.end),
        )
        p = alg.end

        val bits = read(csr, p)
        assertEquals(0x03, bits.tag)
        assertEquals(0x00, csr[bits.valueStart].toInt())
        assertEquals(outer.end, bits.end)
        val sig = csr.copyOfRange(bits.valueStart + 1, bits.end)

        val verifier = Signature.getInstance("SHA256withECDSA")
        verifier.initVerify(kp.public)
        verifier.update(infoBytes)
        assertTrue("CSR signature verifies", verifier.verify(sig))
    }

    @Test
    fun longFormLengthsAreCorrect() {
        // 200 bytes -> 81 C8 ; 300 bytes -> 82 01 2C ; 127 -> short ; 128 -> 81 80
        assertArrayEquals(byteArrayOf(0x04, 127) + ByteArray(127), CsrBuilder.tlv(0x04, ByteArray(127)))
        val t128 = CsrBuilder.tlv(0x04, ByteArray(128))
        assertEquals(0x81, t128[1].toInt() and 0xFF)
        assertEquals(0x80, t128[2].toInt() and 0xFF)
        assertEquals(131, t128.size)
        val t300 = CsrBuilder.tlv(0x04, ByteArray(300))
        assertEquals(0x82, t300[1].toInt() and 0xFF)
        assertEquals(0x01, t300[2].toInt() and 0xFF)
        assertEquals(0x2C, t300[3].toInt() and 0xFF)
        assertEquals(304, t300.size)
    }

    @Test
    fun longCommonNameUsesLongFormLength() {
        val kp = newKey()
        val name = "x".repeat(300)
        val csr = CsrBuilder.build(name, kp.public.encoded) { ByteArray(70) { 1 } }
        val outer = read(csr, 0)
        assertEquals(csr.size, outer.end)
        assertTrue(outer.length > 300)
    }
}
