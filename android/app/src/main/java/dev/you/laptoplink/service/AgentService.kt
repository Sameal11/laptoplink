package dev.you.laptoplink.service

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import dev.you.laptoplink.R
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.DeviceStore
import dev.you.laptoplink.net.isUnauthenticated
import dev.you.laptoplink.net.userMessage
import dev.you.laptoplink.proto.ChallengeEvent
import dev.you.laptoplink.proto.Empty
import dev.you.laptoplink.ui.MainActivity
import dev.you.laptoplink.ui.UnlockActivity
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Foreground service that keeps Auth.Subscribe open so the laptop can ask for an unlock at any time.
 * Reconnects with exponential backoff (1 s .. 60 s) and publishes [ConnectionState].
 */
class AgentService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var loop: Job? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        createChannels()
        val notification = ongoingNotification("Connecting")
        startForeground(ONGOING_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (loop?.isActive != true) {
            loop = scope.launch { runLoop() }
        }
        return START_STICKY
    }

    override fun onDestroy() {
        scope.cancel()
        super.onDestroy()
    }

    private suspend fun runLoop() {
        var backoffMs = 1_000L
        val store = DeviceStore.get(this)
        while (scope.isActive) {
            if (store.load() == null) {
                ConnectionState.set(Link.NotPaired)
                stopSelf()
                return
            }
            try {
                ConnectionState.set(Link.Connecting)
                val client = AgentClients.get(this)
                val ping = client.system.ping(Empty.getDefaultInstance())
                ConnectionState.set(Link.Connected(ping.hostname))
                updateOngoing("Connected to ${ping.hostname}")
                backoffMs = 1_000L
                coroutineScope {
                    launch { InboxReceiver.run(this@AgentService, client) }
                    client.auth.subscribe(Empty.getDefaultInstance()).collect { event -> onChallenge(event) }
                }
                // The stream ended without an error: the agent closed it. Reconnect.
                ConnectionState.set(Link.Disconnected("Connection closed", 1))
                updateOngoing("Reconnecting")
                delay(1_000L)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (e.isUnauthenticated()) {
                    ConnectionState.set(Link.Revoked)
                    updateOngoing("Revoked: pair again")
                    return
                }
                val seconds = (backoffMs / 1000).toInt()
                ConnectionState.set(Link.Disconnected(e.userMessage(), seconds))
                updateOngoing("Offline, retrying in ${seconds}s")
                // Wait out the backoff, but start again at once if the person taps Refresh.
                val woken = withTimeoutOrNull(backoffMs) { wake.receive() } != null
                backoffMs = if (woken) 1_000L else (backoffMs * 2).coerceAtMost(60_000L)
            }
        }
    }

    private fun onChallenge(event: ChallengeEvent) {
        val nowSeconds = System.currentTimeMillis() / 1000
        if (event.expiresUnix <= nowSeconds) return

        val intent = UnlockActivity.intent(this, event.nonce.toByteArray(), event.sessionId, event.expiresUnix, event.hostname)
        val pending = PendingIntent.getActivity(
            this,
            (event.sessionId.hashCode() and 0x7FFFFFFF),
            intent,
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val notification = NotificationCompat.Builder(this, CHANNEL_UNLOCK)
            .setSmallIcon(R.drawable.ic_stat_laptop)
            .setContentTitle("Unlock ${event.hostname}?")
            .setContentText("Confirm with your fingerprint")
            .setPriority(NotificationCompat.PRIORITY_MAX)
            .setCategory(NotificationCompat.CATEGORY_ALARM)
            .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
            .setAutoCancel(true)
            .setOnlyAlertOnce(false)
            .setTimeoutAfter(30_000L)
            .setContentIntent(pending)
            .setFullScreenIntent(pending, true)
            .build()
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        nm.notify(UNLOCK_ID, notification)

        if (AppForeground.isVisible()) {
            try {
                startActivity(intent)
            } catch (e: Exception) {
                // The notification is still there.
            }
        }
    }

    private fun createChannels() {
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        nm.createNotificationChannel(
            NotificationChannel(CHANNEL_ONGOING, "Connection", NotificationManager.IMPORTANCE_LOW).apply {
                description = "Shows that the app is connected to your laptop"
                setShowBadge(false)
            },
        )
        nm.createNotificationChannel(
            NotificationChannel(CHANNEL_UNLOCK, "Unlock requests", NotificationManager.IMPORTANCE_HIGH).apply {
                description = "Asks you to confirm an unlock of your laptop"
                lockscreenVisibility = Notification.VISIBILITY_PUBLIC
            },
        )
    }

    private fun ongoingNotification(text: String): Notification {
        val open = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        return NotificationCompat.Builder(this, CHANNEL_ONGOING)
            .setSmallIcon(R.drawable.ic_stat_laptop)
            .setContentTitle("laptoplink")
            .setContentText(text)
            .setOngoing(true)
            .setContentIntent(open)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .build()
    }

    private fun updateOngoing(text: String) {
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        nm.notify(ONGOING_ID, ongoingNotification(text))
    }

    companion object {
        private const val CHANNEL_ONGOING = "connection"
        private const val CHANNEL_UNLOCK = "unlock"
        private const val ONGOING_ID = 1
        const val UNLOCK_ID = 2

        fun start(context: Context) {
            ContextCompat.startForegroundService(context, Intent(context, AgentService::class.java))
        }

        private val wake = Channel<Unit>(Channel.CONFLATED)

        /** Retry the connection now instead of waiting for the backoff (up to 60 s). Starts the service if it is not running. */
        fun reconnect(context: Context) {
            try {
                start(context)
            } catch (e: Exception) {
                // The system may refuse a background start; the service retries by itself.
            }
            wake.trySend(Unit)
        }

        fun stop(context: Context) {
            context.stopService(Intent(context, AgentService::class.java))
            ConnectionState.set(Link.NotPaired)
        }
    }
}