package dev.you.laptoplink.ui

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.os.SystemClock
import android.view.WindowManager
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricPrompt
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.Text
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import dev.you.laptoplink.crypto.Approver
import dev.you.laptoplink.net.DeviceStore
import dev.you.laptoplink.service.AgentService
import dev.you.laptoplink.service.AppForeground

class MainActivity : FragmentActivity() {
    private val notificationPermission =
        registerForActivityResult(ActivityResultContracts.RequestPermission()) { /* nothing to do either way */ }

    // App lock: the screens stay hidden until a fingerprint (or the phone's screen lock) is confirmed.
    private var unlocked by mutableStateOf(false)
    private var prompting = false
    private var leftAt = 0L

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.setFlags(WindowManager.LayoutParams.FLAG_SECURE, WindowManager.LayoutParams.FLAG_SECURE) // no screenshots or recents preview
        if (Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
        if (DeviceStore.get(this).isPaired()) {
            try {
                AgentService.start(this)
            } catch (e: Exception) {
                // Retried from the Home screen.
            }
        }
        setContent {
            LaptopLinkTheme {
                if (unlocked) {
                    AppNav()
                } else {
                    Column(Modifier.fillMaxSize().padding(24.dp), verticalArrangement = Arrangement.Center) {
                        Text("laptoplink is locked")
                        Button(onClick = { promptUnlock() }, modifier = Modifier.padding(top = 16.dp)) { Text("Unlock") }
                    }
                }
            }
        }
    }

    private fun promptUnlock() {
        if (prompting) return
        val auth = BiometricManager.Authenticators.BIOMETRIC_STRONG or BiometricManager.Authenticators.DEVICE_CREDENTIAL
        if (BiometricManager.from(this).canAuthenticate(auth) != BiometricManager.BIOMETRIC_SUCCESS) {
            unlocked = true // the phone has no screen lock or biometrics at all: nothing to ask
            return
        }
        prompting = true
        val callback = object : BiometricPrompt.AuthenticationCallback() {
            override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                prompting = false
                unlocked = true
            }

            override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                prompting = false // stay locked; the button asks again
            }
        }
        val info = BiometricPrompt.PromptInfo.Builder()
            .setTitle("Unlock laptoplink")
            .setAllowedAuthenticators(auth)
            .build()
        BiometricPrompt(this, ContextCompat.getMainExecutor(this), callback).authenticate(info)
    }

    override fun onStart() {
        super.onStart()
        AppForeground.setVisible(true)
    }

    override fun onResume() {
        super.onResume()
        Approver.attach(this)
        if (unlocked && leftAt != 0L && SystemClock.elapsedRealtime() - leftAt > LOCK_AFTER_MS) unlocked = false
        if (!unlocked) promptUnlock()
    }

    override fun onPause() {
        Approver.detach(this)
        super.onPause()
    }

    override fun onStop() {
        leftAt = SystemClock.elapsedRealtime()
        AppForeground.setVisible(false)
        super.onStop()
    }

    companion object {
        private const val LOCK_AFTER_MS = 2 * 60 * 1000L // lock again after 2 minutes in the background
    }
}
