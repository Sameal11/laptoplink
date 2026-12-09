package dev.you.laptoplink.ui

import android.app.Application
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.launch
import dev.you.laptoplink.files.SendCard
import androidx.lifecycle.viewmodel.compose.viewModel
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.ApprovalMethods
import dev.you.laptoplink.net.DeviceStore
import dev.you.laptoplink.net.PairedDevice
import dev.you.laptoplink.net.userMessage
import dev.you.laptoplink.proto.Empty
import dev.you.laptoplink.proto.StatusReply
import dev.you.laptoplink.service.AgentService
import dev.you.laptoplink.service.ConnectionState
import dev.you.laptoplink.service.Link
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow


sealed interface StatusUi {
    data object Idle : StatusUi
    data class Loaded(val reply: StatusReply) : StatusUi
    data class Failed(val message: String) : StatusUi
}

class HomeViewModel(app: Application) : AndroidViewModel(app) {
    private val store = DeviceStore.get(app)
    private val _device = MutableStateFlow(store.load())
    val device: StateFlow<PairedDevice?> = _device.asStateFlow()
    private val _status = MutableStateFlow<StatusUi>(StatusUi.Idle)
    val status: StateFlow<StatusUi> = _status.asStateFlow()

    private val _note = MutableStateFlow<String?>(null)
    val note: StateFlow<String?> = _note.asStateFlow()

    fun lock() = quick("Laptop locked") { AgentClients.get(getApplication()).system.lock(Empty.getDefaultInstance()) }

    fun unlock() = quick("Laptop unlocked") {
        val c = AgentClients.get(getApplication())
        c.withApproval(ApprovalMethods.UNLOCK, "Unlock the laptop") { md -> c.system.unlock(Empty.getDefaultInstance(), md) }
    }

    private fun quick(ok: String, block: suspend () -> Unit) {
        viewModelScope.launch {
            _note.value = try {
                block()
                ok
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                e.userMessage()
            }
        }
    }

    fun refreshDevice() {
        _device.value = store.load()
        if (_device.value == null) _status.value = StatusUi.Idle
    }

    /** Polls System.Status every 10 s until the calling coroutine (the visible screen) is cancelled. */
    suspend fun pollStatus() {
        while (true) {
            if (store.load() != null) {
                try {
                    val reply = AgentClients.get(getApplication()).system.status(Empty.getDefaultInstance())
                    _status.value = StatusUi.Loaded(reply)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    _status.value = StatusUi.Failed(e.userMessage())
                }
            }
            delay(10_000)
        }
    }
}

@Composable
fun HomeScreen(
    onPair: () -> Unit,
    onControls: () -> Unit = {},
    vm: HomeViewModel = viewModel(),
) {
    val context = LocalContext.current
    val device by vm.device.collectAsStateWithLifecycle()
    val note by vm.note.collectAsStateWithLifecycle()
    val status by vm.status.collectAsStateWithLifecycle()
    val link by ConnectionState.state.collectAsStateWithLifecycle()

    LaunchedEffect(Unit) {
        vm.refreshDevice()
        if (DeviceStore.get(context).isPaired()) {
            try {
                AgentService.start(context)
            } catch (e: Exception) {
                // The system may refuse a start from the background; the next launch retries.
            }
        }
    }
    // Restarting the poll when the link comes up reads the laptop's status at once.
    LaunchedEffect(device, link is Link.Connected) {
        if (device != null) vm.pollStatus()
    }

    val d = device
    AppScaffold(title = d?.deviceName?.ifBlank { d.host } ?: "LaptopLink") { padding ->
        ScrollColumn(padding) {
            if (d == null) {
                InfoCard("Not paired") {
                    Text("Run agentctl pair on your laptop, then scan the QR code it shows.")
                    ActionTile("Pair with laptop", Glyph.Send, MaterialTheme.colorScheme.primary, MaterialTheme.colorScheme.onPrimary, onPair)
                }
            } else {
                TetherLine(link)
                Text(linkText(link, d), style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (link is Link.Revoked) {
                    ActionTile("Pair again", Glyph.Send, MaterialTheme.colorScheme.primary, MaterialTheme.colorScheme.onPrimary, onPair)
                }
                if (link is Link.Disconnected || link is Link.Connecting) {
                    ActionTile(
                        "Refresh",
                        Glyph.Refresh,
                        MaterialTheme.colorScheme.secondary,
                        MaterialTheme.colorScheme.onSecondary,
                        { AgentService.reconnect(context) },
                    )
                }

                when (val s = status) {
                    is StatusUi.Idle -> Text("Reading laptop status", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    is StatusUi.Failed -> ErrorText(s.message)
                    is StatusUi.Loaded -> StatusRow(s.reply)
                }

                Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.fillMaxWidth()) {
                    ActionTile("Lock", Glyph.Lock, MaterialTheme.colorScheme.secondary, MaterialTheme.colorScheme.onSecondary, { vm.lock() }, Modifier.weight(1f))
                    ActionTile("Unlock", Glyph.Unlock, MaterialTheme.colorScheme.primary, MaterialTheme.colorScheme.onPrimary, { vm.unlock() }, Modifier.weight(1f))
                }
                note?.let {
                    val failed = it != "Laptop locked" && it != "Laptop unlocked"
                    Text(it, color = if (failed) statusColors().broken else statusColors().ok, style = MaterialTheme.typography.bodyMedium)
                }
                SendCard()
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clickable(role = Role.Button, onClick = onControls)
                        .padding(vertical = 14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Column(Modifier.weight(1f)) {
                        Text("Power, clipboard and commands", style = MaterialTheme.typography.titleMedium)
                        Text("Suspend, shut down, copy text, run saved commands", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    GlyphIcon(Glyph.Next, MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    }
}

/** Big two-corner button. Colours are passed in so Lock and Unlock read as different things at a glance. */
@Composable
fun ActionTile(
    label: String,
    glyph: Glyph,
    container: Color,
    content: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .heightIn(min = 72.dp)
            .background(container, PanelShape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 20.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        GlyphIcon(glyph, content)
        Text(label, style = MaterialTheme.typography.headlineSmall, color = content)
    }
}

/**
 * The one memorable element: a phone dot and a laptop dot joined by a line that shows the state of the link.
 * Solid green = connected, moving amber dashes = connecting, a red gap = offline or revoked.
 */
@Composable
private fun TetherLine(link: Link) {
    val colors = statusColors()
    val connecting = link is Link.Connecting || link is Link.NotPaired
    val phase by rememberInfiniteTransition(label = "tether").animateFloat(
        initialValue = 0f,
        targetValue = 24f,
        animationSpec = infiniteRepeatable(tween(900, easing = LinearEasing)),
        label = "dash",
    )
    val color = when (link) {
        is Link.Connected -> colors.ok
        is Link.Connecting, is Link.NotPaired -> colors.working
        else -> colors.broken
    }
    val desc = when (link) {
        is Link.Connected -> "Connected"
        is Link.Connecting, is Link.NotPaired -> "Connecting"
        else -> "Not connected"
    }
    Canvas(
        Modifier
            .fillMaxWidth()
            .height(28.dp)
            .semantics { contentDescription = desc },
    ) {
        val y = size.height / 2
        val r = 7.dp.toPx()
        val x0 = r
        val x1 = size.width - r
        val w = 3.dp.toPx()
        when {
            link is Link.Connected -> drawLine(color, Offset(x0, y), Offset(x1, y), strokeWidth = w, cap = StrokeCap.Round)
            connecting -> drawLine(
                color, Offset(x0, y), Offset(x1, y), strokeWidth = w, cap = StrokeCap.Round,
                pathEffect = PathEffect.dashPathEffect(floatArrayOf(10.dp.toPx(), 14.dp.toPx()), phase.dp.toPx()),
            )
            else -> {
                val mid = (x0 + x1) / 2
                val gap = 18.dp.toPx()
                drawLine(color, Offset(x0, y), Offset(mid - gap, y), strokeWidth = w, cap = StrokeCap.Round)
                drawLine(color, Offset(mid + gap, y), Offset(x1, y), strokeWidth = w, cap = StrokeCap.Round)
            }
        }
        drawCircle(color, r, Offset(x0, y))
        drawCircle(color, r, Offset(x1, y), style = Stroke(width = w))
    }
}

@Composable
private fun StatusRow(r: StatusReply) {
    val battery = if (r.batteryPercent < 0) "None" else "${r.batteryPercent}%"
    val batteryNote = when {
        r.batteryPercent < 0 -> "no battery"
        r.charging -> "charging"
        else -> "on battery"
    }
    val memory = if (r.memTotalKb > 0) "${(r.memTotalKb - r.memAvailableKb) * 100 / r.memTotalKb}%" else "-"
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Stat("Battery", battery, batteryNote, Modifier.weight(1f))
        Stat("Memory", memory, "in use", Modifier.weight(1f))
        Stat("Up for", formatUptime(r.uptimeSeconds), "load %.1f".format(r.load1), Modifier.weight(1.3f))
    }
}

@Composable
private fun Stat(name: String, value: String, note: String, modifier: Modifier = Modifier) {
    Column(modifier) {
        Text(name, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(value, style = MaterialTheme.typography.headlineMedium)
        Text(note, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

private fun linkText(link: Link, d: PairedDevice): String = when (link) {
    is Link.NotPaired -> "Starting connection to ${d.host}"
    is Link.Connecting -> "Connecting to ${d.host}"
    is Link.Connected -> "Connected to ${link.hostname}"
    is Link.Disconnected -> "Offline: ${link.reason}. Retrying automatically, or tap Refresh."
    is Link.Revoked -> "This phone was revoked on the laptop. Pair again."
}

private fun formatUptime(seconds: Long): String {
    val d = seconds / 86_400
    val h = (seconds % 86_400) / 3_600
    val m = (seconds % 3_600) / 60
    return if (d > 0) "${d}d ${h}h ${m}m" else "${h}h ${m}m"
}
