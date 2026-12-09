package dev.you.laptoplink.files

import android.content.Intent
import android.view.WindowManager
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import dev.you.laptoplink.proto.FileEntry
import dev.you.laptoplink.ui.AppScaffold
import dev.you.laptoplink.ui.ErrorText

@Composable
fun FilesScreen(onBack: () -> Unit, vm: FilesViewModel = viewModel()) {
    val context = LocalContext.current
    val ui by vm.ui.collectAsStateWithLifecycle()

    // No screenshots of file names while this screen is open.
    DisposableEffect(Unit) {
        val window = (context as? android.app.Activity)?.window
        window?.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        onDispose { window?.clearFlags(WindowManager.LayoutParams.FLAG_SECURE) }
    }

    LaunchedEffect(Unit) { vm.loadRoots() }
    LaunchedEffect(ui.share) {
        ui.share?.let { s ->
            val send = Intent(Intent.ACTION_SEND)
                .setType(s.mime)
                .putExtra(Intent.EXTRA_STREAM, s.uri)
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            context.startActivity(Intent.createChooser(send, s.name))
            vm.shareHandled()
        }
    }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) vm.upload(uri)
    }
    BackHandler(enabled = ui.path != null) { vm.up() }

    AppScaffold(title = "Files", onBack = { if (!vm.up()) onBack() }) { padding ->
        Column(modifier = Modifier.fillMaxSize().padding(padding).padding(horizontal = 16.dp)) {
            ErrorText(ui.error)
            ui.message?.let { Text(it, style = MaterialTheme.typography.bodyMedium) }
            if (ui.busy) Text("Working...")
            val path = ui.path
            if (path == null) {
                Text("Allowed folders", style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(vertical = 8.dp))
                LazyColumn {
                    items(ui.roots) { root ->
                        Row(
                            modifier = Modifier.fillMaxWidth().clickable { vm.open(root.path) }.padding(vertical = 12.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text(root.name + if (root.sensitive) "  (fingerprint)" else "")
                            Text(root.path, style = MaterialTheme.typography.bodySmall)
                        }
                        HorizontalDivider()
                    }
                }
            } else {
                Text(path, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(vertical = 8.dp))
                if (ui.writable) {
                    Button(onClick = { picker.launch(arrayOf("*/*")) }, enabled = !ui.busy) { Text("Upload a file here") }
                }
                LazyColumn(modifier = Modifier.weight(1f)) {
                    items(ui.entries) { entry ->
                        EntryRow(entry, onOpen = { vm.open(path.trimEnd('/') + "/" + entry.name) }, onDownload = { vm.download(entry) })
                        HorizontalDivider()
                    }
                }
            }
        }
    }
}

@Composable
private fun EntryRow(entry: FileEntry, onOpen: () -> Unit, onDownload: () -> Unit) {
    Row(
        modifier = Modifier.fillMaxWidth().clickable { if (entry.isDir) onOpen() else onDownload() }.padding(vertical = 12.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(if (entry.isDir) "[folder] ${entry.name}" else entry.name, modifier = Modifier.weight(1f))
        if (!entry.isDir) Text(formatSize(entry.size), style = MaterialTheme.typography.bodySmall)
    }
}

private fun formatSize(b: Long): String = when {
    b < 1024 -> "$b B"
    b < 1024 * 1024 -> "${b / 1024} KiB"
    else -> "%.1f MiB".format(b / 1048576.0)
}
