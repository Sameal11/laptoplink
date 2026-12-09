package dev.you.laptoplink.ui

import android.content.ActivityNotFoundException
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.you.laptoplink.net.DeviceStore
import dev.you.laptoplink.pairing.PairingManager
import dev.you.laptoplink.service.AgentService
import dev.you.laptoplink.service.BatteryOptimization
import kotlinx.coroutines.launch

/** Settings tab: theme, keeping the connection alive, and what this phone is paired with. */
@Composable
fun SettingsScreen(onBack: (() -> Unit)?, onForgotten: () -> Unit, onRepair: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val device = remember { DeviceStore.get(context).load() }
    var confirmForget by remember { mutableStateOf(false) }
    var ignoring by remember { mutableStateOf(BatteryOptimization.isIgnoring(context)) }
    var message by remember { mutableStateOf<String?>(null) }
    val theme by ThemePrefs.mode.collectAsState()

    AppScaffold(title = "Settings", onBack = onBack) { padding ->
        ScrollColumn(padding) {
            InfoCard("Theme") {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .background(MaterialTheme.colorScheme.surfaceContainerHigh, MaterialTheme.shapes.small)
                        .padding(4.dp),
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    ThemeMode.entries.forEach { m ->
                        val on = m == theme
                        Text(
                            m.label,
                            textAlign = TextAlign.Center,
                            style = MaterialTheme.typography.labelLarge,
                            color = if (on) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface,
                            modifier = Modifier
                                .weight(1f)
                                .heightIn(min = 44.dp)
                                .background(if (on) MaterialTheme.colorScheme.primary else androidx.compose.ui.graphics.Color.Transparent, MaterialTheme.shapes.extraSmall)
                                .semantics { selected = on }
                                .clickable(role = Role.RadioButton) { ThemePrefs.set(context, m) }
                                .padding(vertical = 12.dp),
                        )
                    }
                }
            }

            InfoCard("Connection") {
                Text(
                    if (ignoring) "Battery optimisation is off for this app, so unlock requests can arrive when the screen is off."
                    else "Android may stop this app in the background, so unlock requests would never arrive. Exclude it from battery optimisation.",
                    style = MaterialTheme.typography.bodyMedium,
                )
                if (!ignoring) {
                    ActionTile("Exclude from battery optimisation", Glyph.Lock, MaterialTheme.colorScheme.primary, MaterialTheme.colorScheme.onPrimary, {
                        try {
                            context.startActivity(BatteryOptimization.requestIntent(context))
                        } catch (e: ActivityNotFoundException) {
                            context.startActivity(BatteryOptimization.settingsIntent())
                        }
                        ignoring = BatteryOptimization.isIgnoring(context)
                    })
                } else {
                    OutlinedButton(onClick = { ignoring = BatteryOptimization.isIgnoring(context) }) { Text("Check again") }
                }
                Text(
                    "Set Tailscale on this phone to always-on, and exclude it from battery optimisation too.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            if (device != null) {
                InfoCard("This pairing") {
                    Fact("Laptop", "${device.host}:${device.port}")
                    Fact("Phone name", device.deviceName)
                    Fact("Access", device.permissions.joinToString(", ").ifEmpty { "none" })
                    Fact("Device id", device.deviceId)
                }
            }

            InfoCard("Pairing") {
                OutlinedButton(onClick = onRepair, modifier = Modifier.fillMaxWidth()) { Text("Pair again with a new QR code") }
                if (device != null) {
                    Text(
                        "Forget this laptop",
                        color = statusColors().broken,
                        style = MaterialTheme.typography.labelLarge,
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable(role = Role.Button) { confirmForget = true }
                            .padding(vertical = 12.dp),
                    )
                }
                ErrorText(message)
            }
        }
    }

    if (confirmForget) {
        AlertDialog(
            onDismissRequest = { confirmForget = false },
            title = { Text("Forget this laptop?") },
            text = { Text("The laptop is told to revoke this phone, and the keys on this phone are deleted.") },
            confirmButton = {
                TextButton(onClick = {
                    confirmForget = false
                    scope.launch {
                        val revoked = PairingManager.forget(context)
                        AgentService.stop(context)
                        if (!revoked) {
                            // Could not reach the laptop: tell the person to revoke it there.
                            message = "Forgotten on this phone only. Run agentctl devices revoke on the laptop to be sure."
                        }
                        onForgotten()
                    }
                }) { Text("Forget") }
            },
            dismissButton = { TextButton(onClick = { confirmForget = false }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun Fact(name: String, value: String) {
    Column(Modifier.fillMaxWidth()) {
        Text(name, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(value, style = MaterialTheme.typography.bodyMedium)
    }
}
