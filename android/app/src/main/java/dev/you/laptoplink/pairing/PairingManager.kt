package dev.you.laptoplink.pairing

import android.content.Context
import dev.you.laptoplink.crypto.CsrBuilder
import dev.you.laptoplink.crypto.KeyStoreManager
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.DeviceStore
import dev.you.laptoplink.net.PairedDevice
import dev.you.laptoplink.net.Tls
import dev.you.laptoplink.proto.Empty
import dev.you.laptoplink.proto.PairRequest
import dev.you.laptoplink.proto.PairingGrpcKt
import com.google.protobuf.ByteString
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

object PairingManager {

    /**
     * Creates both Keystore keys, builds the CSR for the transport key, calls Pairing.Pair over a channel that
     * trusts only the scanned CA fingerprint, and stores the result. On failure the new keys are deleted again.
     */
    suspend fun pair(context: Context, payload: PairingPayload, deviceName: String): PairedDevice =
        withContext(Dispatchers.IO) {
            val appContext = context.applicationContext
            AgentClients.reset()
            try {
                val transportPub = KeyStoreManager.createTransportKey()
                val approvalPub = KeyStoreManager.createApprovalKey()
                val csr = CsrBuilder.build(deviceName, transportPub.encoded) { data ->
                    KeyStoreManager.signWithTransportKey(data)
                }

                val ssl = Tls.pairingSslContext(payload.caFingerprintHex)
                val channel = Tls.newChannel(payload.host, payload.port, ssl)
                val response = try {
                    PairingGrpcKt.PairingCoroutineStub(channel).withDeadlineAfter(20, TimeUnit.SECONDS).pair(
                        PairRequest.newBuilder()
                            .setToken(payload.token)
                            .setCsrDer(ByteString.copyFrom(csr))
                            .setApprovalPubkeyDer(ByteString.copyFrom(approvalPub.encoded))
                            .setDeviceName(deviceName)
                            .build(),
                    )
                } finally {
                    channel.shutdownNow()
                }

                val device = PairedDevice(
                    deviceId = response.deviceId,
                    deviceName = deviceName,
                    host = payload.host,
                    port = payload.port,
                    caCertDer = response.caCertDer.toByteArray(),
                    clientCertDer = response.clientCertDer.toByteArray(),
                    permissions = response.permissionsList.toList(),
                )
                // Fail early if the agent returned something that is not a certificate.
                Tls.parseCert(device.caCertDer)
                Tls.parseCert(device.clientCertDer)
                DeviceStore.get(appContext).save(device)
                device
            } catch (e: Throwable) {
                KeyStoreManager.deleteKeys()
                throw e
            }
        }

    /**
     * "Forget this laptop": asks the agent to revoke this device (best effort, needs a network path),
     * then clears the store and deletes both keys. Returns true when the agent confirmed the revocation.
     */
    suspend fun forget(context: Context): Boolean = withContext(Dispatchers.IO) {
        val appContext = context.applicationContext
        var revoked = false
        try {
            val client = AgentClients.get(appContext)
            val ack = client.pairing.withDeadlineAfter(10, TimeUnit.SECONDS).revoke(Empty.getDefaultInstance())
            revoked = ack.ok
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (e: Exception) {
            // Offline, already revoked or never paired: still wipe the local state below.
        }
        AgentClients.reset()
        DeviceStore.get(appContext).clear()
        KeyStoreManager.deleteKeys()
        revoked
    }
}
