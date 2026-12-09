package dev.you.laptoplink.crypto

/**
 * Builds the exact bytes that are signed with the approval key (docs/pairing-protocol.md section 5):
 *
 *   "laptoplink/v1\n" + purpose + "\n" + device_id + "\n" + session_id + "\n" + nonce
 *
 * Text is UTF-8, the nonce is appended as raw bytes. Pure JVM, no android.* imports.
 */
object SignedMessage {
    const val PREFIX = "laptoplink/v1\n"
    const val PURPOSE_UNLOCK = "unlock"

    fun approvePurpose(method: String): String = "approve:$method"

    fun build(purpose: String, deviceId: String, sessionId: String, nonce: ByteArray): ByteArray {
        val head = (PREFIX + purpose + "\n" + deviceId + "\n" + sessionId + "\n").toByteArray(Charsets.UTF_8)
        val out = ByteArray(head.size + nonce.size)
        System.arraycopy(head, 0, out, 0, head.size)
        System.arraycopy(nonce, 0, out, head.size, nonce.size)
        return out
    }
}
