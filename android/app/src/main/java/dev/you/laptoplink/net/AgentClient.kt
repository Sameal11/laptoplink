package dev.you.laptoplink.net

import android.content.Context
import dev.you.laptoplink.crypto.Approver
import dev.you.laptoplink.crypto.SignedMessage
import dev.you.laptoplink.proto.ApprovalRequest
import dev.you.laptoplink.proto.AudioGrpcKt
import dev.you.laptoplink.proto.AuthGrpcKt
import dev.you.laptoplink.proto.ClipboardGrpcKt
import dev.you.laptoplink.proto.CommandsGrpcKt
import dev.you.laptoplink.proto.FilesGrpcKt
import dev.you.laptoplink.proto.InboxGrpcKt
import dev.you.laptoplink.proto.MediaGrpcKt
import dev.you.laptoplink.proto.NotificationsGrpcKt
import dev.you.laptoplink.proto.PairingGrpcKt
import dev.you.laptoplink.proto.RemoteGrpcKt
import dev.you.laptoplink.proto.SystemGrpcKt
import io.grpc.ManagedChannel
import io.grpc.Metadata
import java.util.Base64

/** Full gRPC method names as the agent sees them (leading slash), used for approvals. */
object ApprovalMethods {
    const val DESKTOP = "/laptoplink.v1.Remote/Desktop"
    const val SHELL = "/laptoplink.v1.Remote/Shell"
    const val POWEROFF = "/laptoplink.v1.System/Poweroff"
    const val UNLOCK = "/laptoplink.v1.System/Unlock"
    const val CLIPBOARD_GET = "/laptoplink.v1.Clipboard/Get"
    const val INBOX_RECEIVE = "/laptoplink.v1.Inbox/Receive"
    const val FILES_LIST = "/laptoplink.v1.Files/List"
    const val FILES_DOWNLOAD = "/laptoplink.v1.Files/Download"
    const val FILES_UPLOAD = "/laptoplink.v1.Files/Upload"
    const val COMMANDS_RUN = "/laptoplink.v1.Commands/Run"
}

/** One mTLS channel plus a coroutine stub for every service. */
class AgentClient(val channel: ManagedChannel, val deviceId: String, val host: String) {
    val pairing = PairingGrpcKt.PairingCoroutineStub(channel)
    val auth = AuthGrpcKt.AuthCoroutineStub(channel)
    val system = SystemGrpcKt.SystemCoroutineStub(channel)
    val media = MediaGrpcKt.MediaCoroutineStub(channel)
    val clipboard = ClipboardGrpcKt.ClipboardCoroutineStub(channel)
    val commands = CommandsGrpcKt.CommandsCoroutineStub(channel)
    val notifications = NotificationsGrpcKt.NotificationsCoroutineStub(channel)
    val files = FilesGrpcKt.FilesCoroutineStub(channel)
    val inbox = InboxGrpcKt.InboxCoroutineStub(channel)
    val remote = RemoteGrpcKt.RemoteCoroutineStub(channel)
    val audio = AudioGrpcKt.AudioCoroutineStub(channel)

    /**
     * Sensitive call flow: Auth.BeginApproval(method) -> fingerprint over
     * "laptoplink/v1\napprove:<method>\n<device>\n<session>\n<nonce>" -> [call] with the metadata headers
     * x-approval-nonce / x-approval-sig (standard base64) that the caller passes as the stub `headers` argument.
     * Each proof works for exactly one call.
     */
    suspend fun <T> withApproval(method: String, reason: String = "Approve action", call: suspend (Metadata) -> T): T {
        val challenge = auth.beginApproval(ApprovalRequest.newBuilder().setMethod(method).build())
        val nonce = challenge.nonce.toByteArray()
        val message = SignedMessage.build(
            SignedMessage.approvePurpose(method),
            deviceId,
            challenge.sessionId,
            nonce,
        )
        val signature = Approver.approve("Approve on $host", reason, message)
        val md = Metadata()
        md.put(NONCE_KEY, Base64.getEncoder().encodeToString(nonce))
        md.put(SIG_KEY, Base64.getEncoder().encodeToString(signature))
        return call(md)
    }

    fun shutdown() {
        channel.shutdownNow()
    }

    companion object {
        private val NONCE_KEY = Metadata.Key.of("x-approval-nonce", Metadata.ASCII_STRING_MARSHALLER)
        private val SIG_KEY = Metadata.Key.of("x-approval-sig", Metadata.ASCII_STRING_MARSHALLER)
    }
}

/** Process-wide holder of the current client, rebuilt after pairing or forgetting. */
object AgentClients {
    @Volatile
    private var current: AgentClient? = null

    /** The shared client for the stored pairing. Throws [NotPairedException] when unpaired. */
    @Synchronized
    fun get(context: Context): AgentClient {
        current?.let { return it }
        val device = DeviceStore.get(context).load() ?: throw NotPairedException()
        val ctx = Tls.clientSslContext(device)
        val channel = Tls.newChannel(device.host, device.port, ctx)
        return AgentClient(channel, device.deviceId, device.host).also { current = it }
    }

    /** Drops the cached client (call after pairing changes). */
    @Synchronized
    fun reset() {
        current?.shutdown()
        current = null
    }
}
