package dev.you.laptoplink.crypto

import android.security.keystore.KeyPermanentlyInvalidatedException
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricPrompt
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import java.lang.ref.WeakReference
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext

/** The user cancelled the fingerprint prompt. */
class ApprovalCancelledException : Exception("Approval cancelled")

/** The fingerprint prompt failed (lockout, no biometrics, no foreground activity, ...). */
class ApprovalErrorException(val code: Int, message: String) : Exception(message)

/**
 * Shows a BIOMETRIC_STRONG-only prompt bound to a CryptoObject(Signature) for the approval key and returns the
 * DER ECDSA signature over the given message. The activity that is currently resumed must register itself with
 * [attach] / [detach].
 */
object Approver {
    @Volatile
    private var activityRef: WeakReference<FragmentActivity>? = null

    fun attach(activity: FragmentActivity) {
        activityRef = WeakReference(activity)
    }

    fun detach(activity: FragmentActivity) {
        if (activityRef?.get() === activity) activityRef = null
    }

    /**
     * @param title prompt title
     * @param subtitle prompt subtitle, may be null
     * @param message the exact bytes to sign (see [SignedMessage])
     * @throws ApprovalCancelledException user cancelled
     * @throws ApprovalErrorException prompt error
     * @throws RePairNeededException approval key invalidated or missing
     */
    suspend fun approve(title: String, subtitle: String?, message: ByteArray): ByteArray {
        val activity = activityRef?.get()
            ?: throw ApprovalErrorException(-1, "Open the app to approve this action")

        val manager = BiometricManager.from(activity)
        val can = manager.canAuthenticate(BiometricManager.Authenticators.BIOMETRIC_STRONG)
        if (can != BiometricManager.BIOMETRIC_SUCCESS) {
            throw ApprovalErrorException(can, "Strong biometrics are not available (code $can)")
        }
        val signature = KeyStoreManager.newApprovalSignature()

        return withContext(Dispatchers.Main) {
            suspendCancellableCoroutine<ByteArray> { cont ->
                val callback = object : BiometricPrompt.AuthenticationCallback() {
                    override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                        try {
                            val sig = result.cryptoObject?.signature
                                ?: throw ApprovalErrorException(-2, "No signature returned")
                            sig.update(message)
                            val der = sig.sign()
                            if (cont.isActive) cont.resume(der)
                        } catch (e: KeyPermanentlyInvalidatedException) {
                            if (cont.isActive) cont.resumeWithException(RePairNeededException("Fingerprints changed, pair again", e))
                        } catch (e: Exception) {
                            if (cont.isActive) cont.resumeWithException(e)
                        }
                    }

                    override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                        if (!cont.isActive) return
                        when (errorCode) {
                            BiometricPrompt.ERROR_USER_CANCELED,
                            BiometricPrompt.ERROR_NEGATIVE_BUTTON,
                            BiometricPrompt.ERROR_CANCELED -> cont.resumeWithException(ApprovalCancelledException())
                            else -> cont.resumeWithException(ApprovalErrorException(errorCode, errString.toString()))
                        }
                    }
                    // onAuthenticationFailed: a wrong finger, the prompt stays open and the user retries.
                }

                val prompt = BiometricPrompt(activity, ContextCompat.getMainExecutor(activity), callback)
                val info = BiometricPrompt.PromptInfo.Builder()
                    .setTitle(title)
                    .apply { if (subtitle != null) setSubtitle(subtitle) }
                    .setNegativeButtonText("Cancel")
                    .setAllowedAuthenticators(BiometricManager.Authenticators.BIOMETRIC_STRONG)
                    .setConfirmationRequired(false)
                    .build()
                cont.invokeOnCancellation { activity.runOnUiThread { prompt.cancelAuthentication() } }
                prompt.authenticate(info, BiometricPrompt.CryptoObject(signature))
            }
        }
    }
}
