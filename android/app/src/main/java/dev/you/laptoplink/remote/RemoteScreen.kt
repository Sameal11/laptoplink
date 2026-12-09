package dev.you.laptoplink.remote

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Button
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import dev.you.laptoplink.ui.AppScaffold
import dev.you.laptoplink.ui.InfoCard
import dev.you.laptoplink.ui.ScrollColumn

/** Remote control entry: the laptop screen and a terminal, both inside this app. */
@Composable
fun RemoteScreen(onBack: () -> Unit, onDesktop: () -> Unit, onTerminal: () -> Unit) {
    AppScaffold(title = "Remote control", onBack = onBack) { padding ->
        ScrollColumn(padding) {
            InfoCard("Laptop screen") {
                Text("See and control the laptop desktop. Needs your fingerprint each time you open it, and the \"remote\" permission.")
                Text("One-time setup on the laptop: agentctl remote setup")
                Button(onClick = onDesktop, modifier = Modifier.fillMaxWidth()) { Text("Open screen") }
            }
            InfoCard("Terminal") {
                Text("A shell on the laptop. Needs your fingerprint each time you open it, and the \"shell\" permission.")
                Button(onClick = onTerminal, modifier = Modifier.fillMaxWidth()) { Text("Open terminal") }
            }
        }
    }
}
