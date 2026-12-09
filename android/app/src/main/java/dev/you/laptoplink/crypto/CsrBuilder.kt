package dev.you.laptoplink.crypto

import java.io.ByteArrayOutputStream

/**
 * Hand-written DER PKCS#10 certification request (ecdsa-with-SHA256). Pure JVM, no android.* imports.
 *
 * CertificationRequest ::= SEQUENCE {
 *   certificationRequestInfo SEQUENCE {
 *     version INTEGER 0,
 *     subject Name (CN=<name>, UTF8String),
 *     subjectPKInfo  (the public key's X.509 encoding, verbatim),
 *     attributes [0] IMPLICIT SET {}   -- A0 00
 *   },
 *   signatureAlgorithm SEQUENCE { OID 1.2.840.10045.4.3.2 },   -- no parameters
 *   signature BIT STRING (00 unused-bits byte + DER ECDSA signature)
 * }
 */
object CsrBuilder {
    private val OID_COMMON_NAME = byteArrayOf(0x55, 0x04, 0x03)
    private val OID_ECDSA_SHA256 = byteArrayOf(
        0x2A, 0x86.toByte(), 0x48, 0xCE.toByte(), 0x3D, 0x04, 0x03, 0x02,
    )

    /**
     * @param commonName subject CN
     * @param publicKeyX509 PublicKey.getEncoded() of the transport key (SubjectPublicKeyInfo)
     * @param signer signs the given bytes with SHA256withECDSA using the transport private key, DER output
     */
    fun build(commonName: String, publicKeyX509: ByteArray, signer: (ByteArray) -> ByteArray): ByteArray {
        val version = tlv(0x02, byteArrayOf(0x00))
        val cn = tlv(0x0C, commonName.toByteArray(Charsets.UTF_8))
        val atv = tlv(0x30, tlv(0x06, OID_COMMON_NAME) + cn)
        val subject = tlv(0x30, tlv(0x31, atv))
        val attributes = byteArrayOf(0xA0.toByte(), 0x00)
        val info = tlv(0x30, version + subject + publicKeyX509 + attributes)

        val sigAlg = tlv(0x30, tlv(0x06, OID_ECDSA_SHA256))
        val signature = signer(info)
        val sigBits = tlv(0x03, byteArrayOf(0x00) + signature)
        return tlv(0x30, info + sigAlg + sigBits)
    }

    /** Encodes one DER TLV with a short- or long-form length. */
    fun tlv(tag: Int, value: ByteArray): ByteArray {
        val out = ByteArrayOutputStream(value.size + 6)
        out.write(tag)
        writeLength(out, value.size)
        out.write(value, 0, value.size)
        return out.toByteArray()
    }

    private fun writeLength(out: ByteArrayOutputStream, len: Int) {
        if (len < 0x80) {
            out.write(len)
            return
        }
        var n = 0
        var t = len
        while (t > 0) {
            n++
            t = t ushr 8
        }
        out.write(0x80 or n)
        for (i in n - 1 downTo 0) {
            out.write((len ushr (8 * i)) and 0xFF)
        }
    }
}
