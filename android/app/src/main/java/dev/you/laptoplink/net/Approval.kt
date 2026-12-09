package dev.you.laptoplink.net

import io.grpc.Metadata
import kotlinx.coroutines.CancellationException

/**
 * Runs [call] without a fingerprint proof first. When the agent answers PERMISSION_DENIED with
 * "approval required...", asks for a fingerprint and runs it again with the proof headers.
 */
suspend fun <T> AgentClient.callMaybeApproved(method: String, reason: String, call: suspend (Metadata) -> T): T =
    try {
        call(Metadata())
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        if (e.needsApproval()) withApproval(method, reason, call) else throw e
    }