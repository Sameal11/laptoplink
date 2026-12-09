package dev.you.laptoplink.pairing

/**
 * The QR payload: laptoplink://pair?v=1&host=<h>&port=<n>&ca=<64 hex>&token=<base64url>
 * Pure JVM (manual parsing), no android.* imports.
 */
data class PairingPayload(
    val host: String,
    val port: Int,
    val caFingerprintHex: String,
    val token: String,
) {
    companion object {
        private val HEX64 = Regex("^[0-9a-f]{64}$")

        /** Returns null when the text is not a valid v1 pairing payload. */
        fun parse(raw: String): PairingPayload? {
            val text = raw.trim()
            val prefix = "laptoplink://pair"
            if (!text.startsWith(prefix, ignoreCase = true)) return null
            var rest = text.substring(prefix.length)
            if (rest.startsWith("/")) rest = rest.substring(1)
            if (!rest.startsWith("?")) return null
            rest = rest.substring(1)
            val hash = rest.indexOf('#')
            if (hash >= 0) rest = rest.substring(0, hash)

            val params = HashMap<String, String>()
            for (pair in rest.split('&')) {
                if (pair.isEmpty()) continue
                val eq = pair.indexOf('=')
                val key = if (eq < 0) pair else pair.substring(0, eq)
                val value = if (eq < 0) "" else pair.substring(eq + 1)
                val k = decode(key) ?: return null
                val v = decode(value) ?: return null
                if (params.containsKey(k)) return null
                params[k] = v
            }

            if (params["v"] != "1") return null
            val host = params["host"]?.trim().orEmpty()
            if (host.isEmpty()) return null
            val port = params["port"]?.toIntOrNull() ?: return null
            if (port < 1 || port > 65535) return null
            val ca = params["ca"]?.lowercase().orEmpty()
            if (!HEX64.matches(ca)) return null
            val token = params["token"].orEmpty()
            if (token.isEmpty()) return null
            return PairingPayload(host, port, ca, token)
        }

        /** Percent-decoding (UTF-8); '+' is kept literally. Null on a malformed escape. */
        private fun decode(s: String): String? {
            if (s.indexOf('%') < 0) return s
            val out = java.io.ByteArrayOutputStream(s.length)
            var i = 0
            while (i < s.length) {
                val c = s[i]
                if (c == '%') {
                    if (i + 3 > s.length) return null
                    val hi = Character.digit(s[i + 1], 16)
                    val lo = Character.digit(s[i + 2], 16)
                    if (hi < 0 || lo < 0) return null
                    out.write(hi * 16 + lo)
                    i += 3
                } else {
                    val b = c.toString().toByteArray(Charsets.UTF_8)
                    out.write(b, 0, b.size)
                    i++
                }
            }
            return String(out.toByteArray(), Charsets.UTF_8)
        }
    }
}
