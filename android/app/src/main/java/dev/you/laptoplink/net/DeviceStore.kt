package dev.you.laptoplink.net

import android.content.Context
import android.content.SharedPreferences
import android.util.Base64

/** Everything stored after a successful pairing. Private to the app (allowBackup=false). */
data class PairedDevice(
    val deviceId: String,
    val deviceName: String,
    val host: String,
    val port: Int,
    val caCertDer: ByteArray,
    val clientCertDer: ByteArray,
    val permissions: List<String>,
)

class DeviceStore private constructor(context: Context) {
    private val prefs: SharedPreferences? = try {
        val base = (context as? android.content.ContextWrapper)?.baseContext
        if (base != null || context !is android.content.ContextWrapper) {
            val appCtx = try { context.applicationContext } catch (_: Throwable) { null }
            (appCtx ?: context).getSharedPreferences("laptoplink_device", Context.MODE_PRIVATE)
        } else {
            null
        }
    } catch (_: Throwable) {
        null
    }

    @Synchronized
    fun load(): PairedDevice? {
        val p = prefs ?: return null
        val id = p.getString(K_ID, null) ?: return null
        val host = p.getString(K_HOST, null) ?: return null
        val ca = p.getString(K_CA, null) ?: return null
        val cert = p.getString(K_CERT, null) ?: return null
        return try {
            PairedDevice(
                deviceId = id,
                deviceName = p.getString(K_NAME, "") ?: "",
                host = host,
                port = p.getInt(K_PORT, 0),
                caCertDer = Base64.decode(ca, Base64.NO_WRAP),
                clientCertDer = Base64.decode(cert, Base64.NO_WRAP),
                permissions = (p.getString(K_PERMS, "") ?: "").split(',').filter { it.isNotEmpty() },
            )
        } catch (e: IllegalArgumentException) {
            null
        }
    }

    @Synchronized
    fun save(d: PairedDevice) {
        prefs?.edit()
            ?.putString(K_ID, d.deviceId)
            ?.putString(K_NAME, d.deviceName)
            ?.putString(K_HOST, d.host)
            ?.putInt(K_PORT, d.port)
            ?.putString(K_CA, Base64.encodeToString(d.caCertDer, Base64.NO_WRAP))
            ?.putString(K_CERT, Base64.encodeToString(d.clientCertDer, Base64.NO_WRAP))
            ?.putString(K_PERMS, d.permissions.joinToString(","))
            ?.commit()
    }

    @Synchronized
    fun clear() {
        prefs?.edit()?.clear()?.commit()
    }

    fun isPaired(): Boolean = load() != null

    companion object {
        private const val K_ID = "deviceId"
        private const val K_NAME = "deviceName"
        private const val K_HOST = "host"
        private const val K_PORT = "port"
        private const val K_CA = "caCertDer"
        private const val K_CERT = "clientCertDer"
        private const val K_PERMS = "permissions"

        @Volatile
        private var instance: DeviceStore? = null

        fun get(context: Context): DeviceStore =
            instance ?: synchronized(this) {
                instance ?: DeviceStore(context).also { instance = it }
            }
    }
}
