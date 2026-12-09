package dev.you.laptoplink.media

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Button
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Slider
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import dev.you.laptoplink.proto.AudioDevice
import dev.you.laptoplink.proto.MediaCommand
import dev.you.laptoplink.ui.AppScaffold
import dev.you.laptoplink.ui.ErrorText
import dev.you.laptoplink.ui.InfoCard
import dev.you.laptoplink.ui.ScrollColumn

@Composable
fun MediaScreen(vm: MediaViewModel = viewModel()) {
    val ui by vm.ui.collectAsStateWithLifecycle()
    LaunchedEffect(Unit) { vm.poll() }

    AppScaffold(title = "Media & sound") { padding ->
        ScrollColumn(padding) {
            ErrorText(ui.error)
            NowPlaying(ui, vm)
            ui.audio?.let { a ->
                DeviceCard("Speakers / headphones", false, a.outputsList, vm)
                DeviceCard("Microphone", true, a.inputsList, vm)
            }
        }
    }
}

@Composable
private fun NowPlaying(ui: MediaUi, vm: MediaViewModel) {
    InfoCard("Now playing") {
        val m = ui.media
        if (m == null || !m.hasPlayer) {
            Text("No media player is running on the laptop.")
            return@InfoCard
        }
        Text(m.title.ifBlank { "Unknown title" }, style = MaterialTheme.typography.titleLarge)
        Text(listOf(m.artist, m.album).filter { it.isNotBlank() }.joinToString(" - ").ifBlank { m.player })
        if (m.lengthSeconds > 0) {
            var pos by remember(m.positionSeconds) { mutableStateOf(m.positionSeconds.toFloat()) }
            Slider(
                value = pos.coerceIn(0f, m.lengthSeconds.toFloat()),
                onValueChange = { pos = it },
                onValueChangeFinished = { vm.seek(pos.toDouble()) },
                valueRange = 0f..m.lengthSeconds.toFloat(),
            )
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                Text(clock(pos.toDouble()))
                Text(clock(m.lengthSeconds))
            }
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(onClick = { vm.command(MediaCommand.Action.PREVIOUS) }, modifier = Modifier.weight(1f)) { Text("Prev") }
            Button(onClick = { vm.command(MediaCommand.Action.PLAY_PAUSE) }, modifier = Modifier.weight(1.4f)) {
                Text(if (m.status == "Playing") "Pause" else "Play")
            }
            OutlinedButton(onClick = { vm.command(MediaCommand.Action.NEXT) }, modifier = Modifier.weight(1f)) { Text("Next") }
        }
    }
}

@Composable
private fun DeviceCard(title: String, input: Boolean, devices: List<AudioDevice>, vm: MediaViewModel) {
    InfoCard(title) {
        if (devices.isEmpty()) {
            Text("No devices found. Is pactl installed (pipewire-pulse)?")
            return@InfoCard
        }
        val cur = devices.firstOrNull { it.isDefault } ?: devices.first()
        var level by remember(cur.name, cur.volume) { mutableStateOf(cur.volume.toFloat()) }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            Text(cur.description.ifBlank { cur.name }, modifier = Modifier.weight(1f))
            Text("${(level * 100).toInt()}%")
        }
        Slider(
            value = level,
            onValueChange = { level = it },
            onValueChangeFinished = { vm.setVolume(input, cur.name, level.toDouble()) },
            valueRange = 0f..1f,
        )
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(onClick = { vm.setMute(input, cur.name, !cur.muted) }) { Text(if (cur.muted) "Unmute" else "Mute") }
            TextButton(onClick = { vm.setVolume(input, cur.name, (level - 0.05f).coerceAtLeast(0f).toDouble()) }) { Text("-5%") }
            TextButton(onClick = { vm.setVolume(input, cur.name, (level + 0.05f).coerceAtMost(1f).toDouble()) }) { Text("+5%") }
        }
        if (devices.size > 1) {
            Text("Use this device:", style = MaterialTheme.typography.labelLarge)
            devices.forEach { d ->
                FilterChip(
                    selected = d.isDefault,
                    onClick = { if (!d.isDefault) vm.setDefault(input, d.name) },
                    label = { Text(d.description.ifBlank { d.name }) },
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }
}

private fun clock(s: Double): String {
    val t = s.toLong().coerceAtLeast(0)
    return "%d:%02d".format(t / 60, t % 60)
}
