package dev.you.laptoplink.net

import dev.you.laptoplink.crypto.ApprovalCancelledException
import dev.you.laptoplink.crypto.ApprovalErrorException
import dev.you.laptoplink.crypto.RePairNeededException
import io.grpc.Status
import io.grpc.StatusException
import io.grpc.StatusRuntimeException
import kotlinx.coroutines.CancellationException

/** There is no stored pairing. */
class NotPairedException : Exception("Not paired with a laptop yet")

/** gRPC status behind a failure, or null. grpc-kotlin throws StatusException; grpc-java throws StatusRuntimeException. */
fun Throwable.grpcStatus(): Status? =
    if (this is StatusException || this is StatusRuntimeException) Status.fromThrowable(this) else null

/** True when the agent answered UNAUTHENTICATED: revoked, unknown certificate, or never paired. */
fun Throwable.isUnauthenticated(): Boolean = grpcStatus()?.code == Status.Code.UNAUTHENTICATED

/** True for PERMISSION_DENIED with a message starting "approval required". */
fun Throwable.needsApproval(): Boolean {
    val s = grpcStatus() ?: return false
    return s.code == Status.Code.PERMISSION_DENIED && s.description?.startsWith("approval required") == true
}

private fun Throwable.rootCauseText(): String {
    var t: Throwable = this
    while (t.cause != null && t.cause !== t) t = t.cause!!
    return t.message ?: t.javaClass.simpleName
}

/** Maps any failure to a message a person can act on. */
fun Throwable.userMessage(): String {
    val s = grpcStatus()
    if (s != null) {
        val detail = listOfNotNull(s.description, s.cause?.rootCauseText()).distinct().joinToString(": ")
        return when (s.code) {
            Status.Code.UNAUTHENTICATED -> "This phone is revoked or not paired. Pair again."
            Status.Code.PERMISSION_DENIED -> "Not allowed: ${s.description ?: "permission denied"}"
            Status.Code.UNAVAILABLE ->
                "Cannot reach the laptop (${detail.ifEmpty { "no details" }}). Is Tailscale connected on this phone, " +
                    "is the agent running, and does the QR host name resolve from the phone?"
            Status.Code.DEADLINE_EXCEEDED -> "The laptop did not answer in time."
            Status.Code.FAILED_PRECONDITION -> "Not available: ${s.description ?: "feature is switched off"}"
            Status.Code.NOT_FOUND -> "Not found: ${s.description ?: ""}".trim()
            Status.Code.INVALID_ARGUMENT -> "Rejected: ${s.description ?: "invalid request"}"
            Status.Code.CANCELLED -> "Cancelled."
            else -> "Error ${s.code}: $detail".trim()
        }
    }
    return when (this) {
        is NotPairedException -> "Not paired. Pair with your laptop first."
        is ApprovalCancelledException -> "Cancelled."
        is ApprovalErrorException -> "Fingerprint check failed: ${message ?: "unknown error"}"
        is RePairNeededException -> "${message ?: "Keys are no longer valid"}. Re-pair needed: forget this laptop and scan the QR code again."
        is CancellationException -> "Cancelled."
        else -> message ?: javaClass.simpleName
    }
}