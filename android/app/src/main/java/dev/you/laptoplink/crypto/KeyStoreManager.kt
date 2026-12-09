package dev.you.laptoplink.crypto

import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.ProviderException
import java.security.PublicKey
import java.security.Signature
import java.security.spec.ECGenParameterSpec

/** The approval key was invalidated (new fingerprint enrolled) or is gone: the phone must be paired again. */
class RePairNeededException(message: String, cause: Throwable? = null) : Exception(message, cause)

/**
 * Owns the two Android Keystore keys (both EC secp256r1, SHA-256):
 *  - transport key: no user authentication, signs the mTLS handshake in the background
 *  - approval key: biometric-strong required for every use, invalidated by new enrolment, StrongBox if available
 */
object KeyStoreManager {
    const val TRANSPORT_ALIAS = "laptoplink_transport"
    const val APPROVAL_ALIAS = "laptoplink_approval"
    private const val PROVIDER = "AndroidKeyStore"
    private const val SIGNATURE_ALGORITHM = "SHA256withECDSA"

    private fun keyStore(): KeyStore = KeyStore.getInstance(PROVIDER).apply { load(null) }

    fun hasTransportKey(): Boolean = keyStore().containsAlias(TRANSPORT_ALIAS)

    fun hasApprovalKey(): Boolean = keyStore().containsAlias(APPROVAL_ALIAS)

    /** Creates (replacing any old one) the transport key and returns its public half. */
    fun createTransportKey(): PublicKey {
        deleteAlias(TRANSPORT_ALIAS)
        val spec = KeyGenParameterSpec.Builder(TRANSPORT_ALIAS, KeyProperties.PURPOSE_SIGN)
            .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
            .setDigests(KeyProperties.DIGEST_SHA256, KeyProperties.DIGEST_NONE)
            .setUserAuthenticationRequired(false)
            .build()
        return generate(spec)
    }

    /** Creates (replacing any old one) the approval key and returns its public half. StrongBox first, then fallback. */
    @Suppress("DEPRECATION")
    fun createApprovalKey(): PublicKey {
        deleteAlias(APPROVAL_ALIAS)
        fun spec(strongBox: Boolean): KeyGenParameterSpec {
            val b = KeyGenParameterSpec.Builder(APPROVAL_ALIAS, KeyProperties.PURPOSE_SIGN)
                .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                .setDigests(KeyProperties.DIGEST_SHA256)
                .setUserAuthenticationRequired(true)
                .setInvalidatedByBiometricEnrollment(true)
            if (Build.VERSION.SDK_INT >= 30) {
                b.setUserAuthenticationParameters(0, KeyProperties.AUTH_BIOMETRIC_STRONG)
            } else {
                b.setUserAuthenticationValidityDurationSeconds(-1)
            }
            if (strongBox) b.setIsStrongBoxBacked(true)
            return b.build()
        }
        return try {
            generate(spec(strongBox = true))
        } catch (e: ProviderException) {
            // StrongBoxUnavailableException extends ProviderException; some devices throw a plain one.
            deleteAlias(APPROVAL_ALIAS)
            generate(spec(strongBox = false))
        }
    }

    private fun generate(spec: KeyGenParameterSpec): PublicKey {
        val gen = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, PROVIDER)
        gen.initialize(spec)
        return gen.generateKeyPair().public
    }

    fun transportPrivateKey(): PrivateKey? = keyStore().getKey(TRANSPORT_ALIAS, null) as? PrivateKey

    fun transportPublicKey(): PublicKey? = keyStore().getCertificate(TRANSPORT_ALIAS)?.publicKey

    fun approvalPublicKey(): PublicKey? = keyStore().getCertificate(APPROVAL_ALIAS)?.publicKey

    /** SHA256withECDSA signature over [data] with the transport key (no user authentication). */
    fun signWithTransportKey(data: ByteArray): ByteArray {
        val key = transportPrivateKey() ?: throw RePairNeededException("Transport key missing, pair again")
        val sig = Signature.getInstance(SIGNATURE_ALGORITHM)
        sig.initSign(key)
        sig.update(data)
        return sig.sign()
    }

    /**
     * A Signature initialised for signing with the approval key, to be wrapped in a BiometricPrompt.CryptoObject.
     * Throws [RePairNeededException] when the key was invalidated by a new fingerprint enrolment or is missing.
     */
    fun newApprovalSignature(): Signature {
        val key = try {
            keyStore().getKey(APPROVAL_ALIAS, null) as? PrivateKey
        } catch (e: KeyPermanentlyInvalidatedException) {
            throw RePairNeededException("Approval key invalidated, pair again", e)
        } catch (e: java.security.UnrecoverableKeyException) {
            throw RePairNeededException("Approval key unusable, pair again", e)
        } ?: throw RePairNeededException("Approval key missing, pair again")
        return try {
            Signature.getInstance(SIGNATURE_ALGORITHM).also { it.initSign(key) }
        } catch (e: KeyPermanentlyInvalidatedException) {
            throw RePairNeededException("Fingerprints changed, pair again", e)
        }
    }

    fun deleteKeys() {
        deleteAlias(TRANSPORT_ALIAS)
        deleteAlias(APPROVAL_ALIAS)
    }

    private fun deleteAlias(alias: String) {
        val ks = keyStore()
        if (ks.containsAlias(alias)) ks.deleteEntry(alias)
    }
}
