package dev.you.laptoplink.crypto

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Test

class SignedMessageTest {
    @Test
    fun unlockMessageHasExactBytes() {
        val nonce = ByteArray(32) { it.toByte() }
        val msg = SignedMessage.build(SignedMessage.PURPOSE_UNLOCK, "dev-1", "sess-9", nonce)
        val head = "laptoplink/v1\nunlock\ndev-1\nsess-9\n".toByteArray(Charsets.UTF_8)
        assertArrayEquals(head + nonce, msg)
    }

    @Test
    fun approvePurposeIncludesFullMethod() {
        assertEquals(
            "approve:/laptoplink.v1.System/Poweroff",
            SignedMessage.approvePurpose("/laptoplink.v1.System/Poweroff"),
        )
        val nonce = byteArrayOf(0x00, 0x0A, 0xFF.toByte())
        val msg = SignedMessage.build(SignedMessage.approvePurpose("/laptoplink.v1.System/Poweroff"), "d", "s", nonce)
        val expected = "laptoplink/v1\napprove:/laptoplink.v1.System/Poweroff\nd\ns\n".toByteArray(Charsets.UTF_8) + nonce
        assertArrayEquals(expected, msg)
    }

    @Test
    fun textIsUtf8() {
        val msg = SignedMessage.build("unlock", "d", "sé", ByteArray(0))
        assertArrayEquals("laptoplink/v1\nunlock\nd\nsé\n".toByteArray(Charsets.UTF_8), msg)
    }
}
