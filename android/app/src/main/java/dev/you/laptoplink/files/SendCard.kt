package dev.you.laptoplink.files

import android.app.Application
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.unit.dp
import androidx.compose.runtime.collectAsState
import androidx.lifecycle.viewmodel.compose.viewModel
import dev.you.laptoplink.ui.InfoCard

/** "Send to laptop": pick any files (photos, documents) or paste a link. */
@Composable
fun SendCard(vm: SendViewModel = if (LocalInspectionMode.current) SendViewModel(Application()) else viewModel()) {
    val ui by vm.ui.collectAsState()
    var link by remember { mutableStateOf("") }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { vm.sendFiles(it) }

    InfoCard("Send to laptop") {
        Text("Files go to Downloads/LaptopLink on the laptop. Links open in its browser.")
        Button(onClick = { picker.launch("*/*") }, enabled = !ui.busy, modifier = Modifier.fillMaxWidth()) {
            Text("Choose files or photos")
        }
        OutlinedTextField(
            value = link,
            onValueChange = { link = it },
            label = { Text("Link") },
            singleLine = true,
            modifier = Modifier.fillMaxWidth(),
        )
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
            OutlinedButton(onClick = { vm.sendLink(link); link = "" }, enabled = !ui.busy && link.isNotBlank()) { Text("Send link") }
        }
        ui.message?.let {
            Text(it, color = if (ui.isError) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary)
        }
    }
}
