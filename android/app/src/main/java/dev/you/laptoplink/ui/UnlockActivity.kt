package dev.you.laptoplink.ui

import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.view.WindowManager
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.fragment.app.FragmentActivity
import com.google.protobuf.ByteString
import dev.you.laptoplink.crypto.Approver
import dev.you.laptoplink.crypto.ApprovalCancelledException
import dev.you.laptoplink.crypto.SignedMessage
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.DeviceStore
import dev.you.laptoplink.net.userMessage
import dev.you.laptoplink.proto.ChallengeResponse
import dev.you.laptoplink.service.AgentService
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** "Unlock <laptop>?" prompt. Shown over the lock screen; the fingerprint signs the challenge nonce. */
class UnlockActivity : FragmentActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        setShowWhenLocked(true)
        setTurnScreenOn(true)

        val nonce = intent.getByteArrayExtra(EXTRA_NONCE)
        val session = intent.getStringExtra(EXTRA_SESSION)
        val expires = intent.getLongExtra(EXTRA_EXPIRES, 0L)
        val hostname = intent.getStringExtra(EXTRA_HOST) ?: "laptop"
        val deviceId = DeviceStore.get(this).load()?.deviceId
        if (nonce == null || session == null || deviceId == null) {
            finish()
            return
        }
        setContent {
            LaptopLinkTheme {
                UnlockScreen(hostname, nonce, session, expires, deviceId) {
                    (getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager).cancel(AgentService.UNLOCK_ID)
                    finish()
                }
            }
        }
    }

    override fun onResume() {
        super.onResume()
        Approver.attach(this)
    }

    override fun onPause() {
        Approver.detach(this)
        super.onPause()
    }

    companion object {
        private const val EXTRA_NONCE = "nonce"
        private const val EXTRA_SESSION = "session"
        private const val EXTRA_EXPIRES = "expires"
        private const val EXTRA_HOST = "host"

        fun intent(context: Context, nonce: ByteArray, sessionId: String, expiresUnix: Long, hostname: String): Intent =
            Intent(context, UnlockActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
                .putExtra(EXTRA_NONCE, nonce)
                .putExtra(EXTRA_SESSION, sessionId)
                .putExtra(EXTRA_EXPIRES, expiresUnix)
                .putExtra(EXTRA_HOST, hostname)
    }
}

@Composable
private fun UnlockScreen(
    hostname: String,
    nonce: ByteArray,
    sessionId: String,
    expiresUnix: Long,
    deviceId: String,
    onDone: () -> Unit,
) {
    val context = androidx.compose.ui.platform.LocalContext.current
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var secondsLeft by remember { mutableStateOf(maxOf(0L, expiresUnix - System.currentTimeMillis() / 1000)) }

    LaunchedEffect(Unit) {
        while (secondsLeft > 0) {
            delay(1_000)
            secondsLeft = maxOf(0L, expiresUnix - System.currentTimeMillis() / 1000)
        }
        onDone()
    }

    Surface(modifier = Modifier.fillMaxSize()) {
        Column(
            modifier = Modifier.fillMaxSize().padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text("Unlock $hostname?", style = MaterialTheme.typography.headlineMedium)
            Text("Expires in ${secondsLeft}s")
            ErrorText(error)
            Button(
                enabled = !busy,
                modifier = Modifier.fillMaxWidth(),
                onClick = {
                    busy = true
                    error = null
                    scope.launch {
                        try {
                            val message = SignedMessage.build("unlock", deviceId, sessionId, nonce)
                            val signature = Approver.approve("Unlock $hostname", "Confirm with your fingerprint", message)
                            AgentClients.get(context).auth.respond(
                                ChallengeResponse.newBuilder()
                                    .setNonce(ByteString.copyFrom(nonce))
                                    .setSignatureDer(ByteString.copyFrom(signature))
                                    .build(),
                            )
                            onDone()
                        } catch (e: CancellationException) {
                            throw e
                        } catch (e: ApprovalCancelledException) {
                            busy = false
                        } catch (e: Exception) {
                            error = e.userMessage()
                            busy = false
                        }
                    }
                },
            ) { Text("Unlock with fingerprint") }
            OutlinedButton(
                enabled = !busy,
                modifier = Modifier.fillMaxWidth(),
                onClick = {
                    scope.launch {
                        try {
                            AgentClients.get(context).auth.respond(
                                ChallengeResponse.newBuilder().setNonce(ByteString.copyFrom(nonce)).setDenied(true).build(),
                            )
                        } catch (e: CancellationException) {
                            throw e
                        } catch (e: Exception) {
                            // The laptop times out by itself.
                        }
                        onDone()
                    }
                },
            ) { Text("Deny") }
        }
    }
}
