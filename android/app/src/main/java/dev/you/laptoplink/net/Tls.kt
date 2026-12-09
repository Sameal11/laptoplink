package dev.you.laptoplink.net

import dev.you.laptoplink.crypto.KeyStoreManager
import io.grpc.ManagedChannel
import io.grpc.okhttp.OkHttpChannelBuilder
import java.io.ByteArrayInputStream
import java.net.Socket
import java.security.KeyStore
import java.security.MessageDigest
import java.security.Principal
import java.security.PrivateKey
import java.security.cert.CertPathValidator
import java.security.cert.CertificateException
import java.security.cert.CertificateFactory
import java.security.cert.PKIXParameters
import java.security.cert.TrustAnchor
import java.security.cert.X509Certificate
import java.util.concurrent.TimeUnit
import javax.net.ssl.KeyManager
import javax.net.ssl.SSLContext
import javax.net.ssl.TrustManager
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509KeyManager
import javax.net.ssl.X509TrustManager

/** TLS helpers: pinned-CA trust for pairing, CA-anchored trust and Keystore client key for normal connections. */
object Tls {
    private const val CLIENT_ALIAS = "client"

    fun sha256Hex(bytes: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it.toInt() and 0xFF) }

    fun parseCert(der: ByteArray): X509Certificate =
        CertificateFactory.getInstance("X.509").generateCertificate(ByteArrayInputStream(der)) as X509Certificate

    /** Pairing: no client certificate, server chain must contain the CA with the scanned fingerprint. */
    fun pairingSslContext(caFingerprintHex: String): SSLContext {
        val ctx = SSLContext.getInstance("TLS")
        ctx.init(null, arrayOf<TrustManager>(PinnedCaTrustManager(caFingerprintHex)), null)
        return ctx
    }

    /** Normal connections: trust anchor = stored CA, client key = Keystore transport key, chain = [client cert]. */
    fun clientSslContext(device: PairedDevice): SSLContext {
        val trust = PinnedCaTrustManager(sha256Hex(device.caCertDer))
        val keyManager = TransportKeyManager(
            alias = CLIENT_ALIAS,
            chain = arrayOf(parseCert(device.clientCertDer)),
        )
        val ctx = SSLContext.getInstance("TLS")
        ctx.init(arrayOf<KeyManager>(keyManager), arrayOf<TrustManager>(trust), null)
        return ctx
    }

    /** gRPC over OkHttp. Hostname verification against the leaf SANs is done by grpc-okhttp. */
    fun newChannel(host: String, port: Int, ctx: SSLContext): ManagedChannel =
        OkHttpChannelBuilder.forAddress(host, port)
            .sslSocketFactory(ctx.socketFactory)
            .keepAliveTime(30, TimeUnit.SECONDS)
            .keepAliveWithoutCalls(true)
            .keepAliveTimeout(10, TimeUnit.SECONDS)
            .build()
}

/**
 * Pairing trust: the presented chain must contain a certificate whose SHA-256 equals the scanned fingerprint;
 * that certificate is then the only PKIX trust anchor for the rest of the chain.
 */
class PinnedCaTrustManager(expectedFingerprintHex: String) : X509TrustManager {
    private val expected = expectedFingerprintHex.lowercase()

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        throw CertificateException("client certificates are not accepted here")
    }

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        if (chain == null || chain.isEmpty()) throw CertificateException("empty certificate chain")
        val ca = chain.firstOrNull { Tls.sha256Hex(it.encoded) == expected }
            ?: throw CertificateException("server did not present the pinned CA")
        val path = chain.filter { it !== ca }
        if (path.isEmpty()) throw CertificateException("server did not present a leaf certificate")
        val certPath = CertificateFactory.getInstance("X.509").generateCertPath(path)
        val params = PKIXParameters(setOf(TrustAnchor(ca, null)))
        params.isRevocationEnabled = false
        try {
            CertPathValidator.getInstance("PKIX").validate(certPath, params)
        } catch (e: java.security.GeneralSecurityException) {
            throw CertificateException("chain is not signed by the pinned CA: ${e.message}", e)
        }
    }

    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

/** Offers the Keystore transport key and the stored client certificate for alias "client". */
class TransportKeyManager(
    private val alias: String,
    private val chain: Array<X509Certificate>,
) : X509KeyManager {
    override fun chooseClientAlias(keyType: Array<out String>?, issuers: Array<out Principal>?, socket: Socket?): String? = alias

    override fun getClientAliases(keyType: String?, issuers: Array<out Principal>?): Array<String> = arrayOf(alias)

    override fun getCertificateChain(alias: String?): Array<X509Certificate>? =
        if (alias == this.alias) chain else null

    override fun getPrivateKey(alias: String?): PrivateKey? =
        if (alias == this.alias) KeyStoreManager.transportPrivateKey() else null

    override fun chooseServerAlias(keyType: String?, issuers: Array<out Principal>?, socket: Socket?): String? = null

    override fun getServerAliases(keyType: String?, issuers: Array<out Principal>?): Array<String>? = null
}
