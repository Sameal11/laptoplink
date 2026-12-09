package dev.you.laptoplink.pairing

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class PairingPayloadTest {
    private val ca = "ab".repeat(32)
    private fun url(
        v: String = "1",
        host: String = "arch-laptop.tail1234.ts.net",
        port: String = "7443",
        caHex: String = ca,
        token: String = "dG9rZW4tMTIzNDU2Nzg5MA",
    ) = "laptoplink://pair?v=$v&host=$host&port=$port&ca=$caHex&token=$token"

    @Test
    fun parsesValidPayload() {
        val p = PairingPayload.parse(url())
        assertNotNull(p)
        assertEquals("arch-laptop.tail1234.ts.net", p!!.host)
        assertEquals(7443, p.port)
        assertEquals(ca, p.caFingerprintHex)
        assertEquals("dG9rZW4tMTIzNDU2Nzg5MA", p.token)
    }

    @Test
    fun parsesIpv4Host() {
        assertEquals("100.64.1.2", PairingPayload.parse(url(host = "100.64.1.2"))!!.host)
    }

    @Test
    fun rejectsWrongScheme() {
        assertNull(PairingPayload.parse(url().replace("laptoplink://", "https://")))
        assertNull(PairingPayload.parse("hello"))
    }

    @Test
    fun rejectsBadVersion() {
        assertNull(PairingPayload.parse(url(v = "2")))
    }

    @Test
    fun rejectsBadPort() {
        assertNull(PairingPayload.parse(url(port = "0")))
        assertNull(PairingPayload.parse(url(port = "65536")))
        assertNull(PairingPayload.parse(url(port = "abc")))
        assertNotNull(PairingPayload.parse(url(port = "65535")))
        assertNotNull(PairingPayload.parse(url(port = "1")))
    }

    @Test
    fun rejectsBadCaFingerprint() {
        assertNull(PairingPayload.parse(url(caHex = "ab".repeat(31))))
        assertNull(PairingPayload.parse(url(caHex = "zz".repeat(32))))
    }

    @Test
    fun rejectsEmptyTokenOrHost() {
        assertNull(PairingPayload.parse(url(token = "")))
        assertNull(PairingPayload.parse(url(host = "")))
    }

    @Test
    fun rejectsMissingParams() {
        assertNull(PairingPayload.parse("laptoplink://pair?v=1&host=h&port=1"))
    }
}
