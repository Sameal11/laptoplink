package dev.you.laptoplink.plugins

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.Alignment
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import dev.you.laptoplink.ui.PanelShape
import dev.you.laptoplink.ui.statusColors
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Slider
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import dev.you.laptoplink.proto.MediaCommand
import dev.you.laptoplink.ui.AppScaffold
import dev.you.laptoplink.ui.ErrorText
import dev.you.laptoplink.ui.InfoCard
import dev.you.laptoplink.ui.ScrollColumn

@Composable
fun ControlsScreen(onBack: () -> Unit, vm: ControlsViewModel = viewModel()) {
    val context = LocalContext.current
    val ui by vm.ui.collectAsStateWithLifecycle()
    var confirmPoweroff by remember { mutableStateOf(false) }

    AppScaffold(title = "Controls", onBack = onBack) { padding ->
        ScrollColumn(padding) {
            ui.message?.let { Text(it) }
            ErrorText(ui.error)

            InfoCard("Power") {
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.fillMaxWidth()) {
                    PowerTile("Lock", MaterialTheme.colorScheme.secondary, MaterialTheme.colorScheme.onSecondary, Modifier.weight(1f)) { vm.lock() }
                    PowerTile("Unlock", MaterialTheme.colorScheme.primary, MaterialTheme.colorScheme.onPrimary, Modifier.weight(1f)) { vm.unlock() }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.fillMaxWidth()) {
                    PowerTile("Suspend", MaterialTheme.colorScheme.surfaceContainerHigh, MaterialTheme.colorScheme.onSurface, Modifier.weight(1f)) { vm.suspendLaptop() }
                    PowerTile("Shut down", statusColors().broken.copy(alpha = 0.14f), statusColors().broken, Modifier.weight(1f)) { confirmPoweroff = true }
                }
                Text(
                    "A laptop that is shut down cannot be woken from here. Lock or suspend keeps it reachable.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            InfoCard("Clipboard") {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                    OutlinedButton(onClick = {
                        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                        val text = cm.primaryClip?.getItemAt(0)?.coerceToText(context)?.toString().orEmpty()
                        if (text.isNotEmpty()) vm.sendClipboard(text)
                    }) { Text("Send to laptop") }
                    OutlinedButton(onClick = {
                        vm.fetchClipboard { text ->
                            val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                            cm.setPrimaryClip(ClipData.newPlainText("laptop", text))
                        }
                    }) { Text("Get from laptop") }
                }
            }

            if (ui.commands.isNotEmpty()) {
                InfoCard("Saved commands") {
                    ui.commands.forEach { cmd ->
                        OutlinedButton(onClick = { vm.runCommand(cmd) }, modifier = Modifier.fillMaxWidth()) {
                            Text(cmd.name + if (cmd.safe) "" else "  (fingerprint)")
                        }
                        if (cmd.description.isNotBlank()) Text(cmd.description)
                    }
                }
            }

            InfoCard("Laptop notifications") {
                if (ui.notifications.isEmpty()) Text("Nothing yet.")
                ui.notifications.forEach { n -> Text("${n.app}: ${n.summary} ${n.body}".trim()) }
            }
        }
    }

    if (confirmPoweroff) {
        AlertDialog(
            onDismissRequest = { confirmPoweroff = false },
            title = { Text("Shut down the laptop?") },
            text = { Text("You will need your fingerprint, and the laptop cannot be turned on again from here.") },
            confirmButton = { TextButton(onClick = { confirmPoweroff = false; vm.poweroff() }) { Text("Shut down") } },
            dismissButton = { TextButton(onClick = { confirmPoweroff = false }) { Text("Cancel") } },
        )
    }
}

/** One big two-corner button. Colours say what it does: dark = lock, blue = unlock, grey = suspend, red = shut down. */
@Composable
private fun PowerTile(label: String, container: Color, content: Color, modifier: Modifier, onClick: () -> Unit) {
    Box(
        modifier
            .heightIn(min = 64.dp)
            .background(container, PanelShape)
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Text(label, style = MaterialTheme.typography.titleLarge, color = content)
    }
}