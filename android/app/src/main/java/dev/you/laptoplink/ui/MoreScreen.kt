package dev.you.laptoplink.ui

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.tooling.preview.Preview

@Composable
fun MoreScreen(onControls: () -> Unit, onSettings: () -> Unit) {
    AppScaffold(title = "More") { padding ->
        ScrollColumn(padding) {
            InfoCard("Laptop controls") {
                Text("Suspend, shut down, clipboard, saved commands and laptop notifications.")
                Button(onClick = onControls, modifier = Modifier.fillMaxWidth()) { Text("Open controls") }
            }
            InfoCard("This app") {
                Text("Pairing, battery settings and forgetting the laptop.")
                OutlinedButton(onClick = onSettings, modifier = Modifier.fillMaxWidth()) { Text("Settings") }
            }
        }
    }
}

@Preview(name = "More Screen", showSystemUi = true)
@Composable
fun MoreScreenPreview() {
    LaptopLinkTheme {
        MoreScreen(onControls = {}, onSettings = {})
    }
}
