package dev.you.laptoplink.pairing

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.userMessage
import dev.you.laptoplink.service.AgentService
import dev.you.laptoplink.ui.AppScaffold
import dev.you.laptoplink.ui.ErrorText
import dev.you.laptoplink.ui.InfoCard
import dev.you.laptoplink.ui.ScrollColumn
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

/** Scan the QR code from `agentctl pair`, name the phone, pair. */
@Composable
fun PairScreen(onBack: () -> Unit, onPaired: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var hasCamera by remember {
        mutableStateOf(ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
    }
    val cameraPermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { hasCamera = it }
    var payload by remember { mutableStateOf<PairingPayload?>(null) }
    var name by remember { mutableStateOf(Build.MODEL ?: "My phone") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }

    AppScaffold(title = "Pair with laptop", onBack = onBack) { padding ->
        ScrollColumn(padding) {
            val p = payload
            if (p == null) {
                if (!hasCamera) {
                    InfoCard("Camera needed") {
                        Text("The camera is only used to scan the pairing QR code.")
                        Button(onClick = { cameraPermission.launch(Manifest.permission.CAMERA) }) { Text("Allow camera") }
                    }
                } else {
                    Text("On the laptop run: agentctl pair --name \"My phone\"")
                    QrScanner(
                        onCode = { raw ->
                            val parsed = PairingPayload.parse(raw)
                            if (parsed != null) {
                                payload = parsed
                                error = null
                            } else {
                                error = "That is not a laptoplink pairing code."
                            }
                        },
                        modifier = Modifier.fillMaxWidth().height(360.dp),
                    )
                }
                ErrorText(error)
            } else {
                InfoCard("Laptop found") {
                    Text("Address: ${p.host}:${p.port}")
                    Text("Certificate authority: ${p.caFingerprintHex.take(16)}...")
                    Text("The fingerprint above must match what agentctl printed.")
                }
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it.take(64) },
                    label = { Text("Name of this phone") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                ErrorText(error)
                Button(
                    enabled = !busy && name.isNotBlank(),
                    modifier = Modifier.fillMaxWidth(),
                    onClick = {
                        busy = true
                        error = null
                        scope.launch {
                            try {
                                PairingManager.pair(context, p, name.trim())
                                AgentClients.reset()
                                try {
                                    AgentService.start(context)
                                } catch (e: Exception) {
                                    // Started again from the Home screen.
                                }
                                onPaired()
                            } catch (e: CancellationException) {
                                throw e
                            } catch (e: Exception) {
                                error = e.userMessage() + " Run agentctl pair again for a fresh code."
                                payload = null
                                busy = false
                            }
                        }
                    },
                ) { Text(if (busy) "Pairing..." else "Pair") }
            }
        }
    }
}
