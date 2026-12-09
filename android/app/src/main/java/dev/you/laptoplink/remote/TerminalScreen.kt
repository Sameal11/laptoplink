package dev.you.laptoplink.remote

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import dev.you.laptoplink.ui.AppScaffold
import dev.you.laptoplink.ui.ErrorText
import dev.you.laptoplink.ui.Glyph
import dev.you.laptoplink.ui.GlyphIcon
import dev.you.laptoplink.ui.PanelShape

private val ScreenInk = Color(0xFF0F1A24)
private val ScreenText = Color(0xFFD7E2EC)
private val ScreenDim = Color(0xFF8A9BAB)

/**
 * A terminal on the laptop: output on a dark screen, and a command bar pinned to the bottom edge.
 * The bar rises with the keyboard (imePadding), so the box is always visible while typing.
 */
@Composable
fun TerminalScreen(onBack: () -> Unit, vm: TerminalViewModel = viewModel()) {
    val ui by vm.ui.collectAsStateWithLifecycle()
    LaunchedEffect(Unit) { vm.connect() }
    DisposableEffect(Unit) { onDispose { vm.disconnect() } }

    var line by remember { mutableStateOf("") }
    val scroll = rememberScrollState()
    LaunchedEffect(ui.text) { scroll.scrollTo(scroll.maxValue) }

    fun submit() {
        vm.sendLine(line)
        line = ""
    }

    AppScaffold(title = "Terminal", onBack = onBack) { padding ->
        Column(
            Modifier
                .fillMaxSize()
                .padding(padding)
                .imePadding(),
        ) {
            ErrorText(ui.error)
            Box(
                Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp)
                    .background(ScreenInk, PanelShape),
            ) {
                SelectionContainer {
                    Text(
                        ui.text.ifEmpty { ui.status },
                        color = if (ui.text.isEmpty()) ScreenDim else ScreenText,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 13.sp,
                        lineHeight = 18.sp,
                        modifier = Modifier
                            .fillMaxSize()
                            .verticalScroll(scroll)
                            .padding(horizontal = 16.dp, vertical = 14.dp),
                    )
                }
            }

            Row(
                Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                KeyChip("Tab") { vm.sendRaw("\t") }
                KeyChip("Ctrl+C") { vm.sendRaw("\u0003") }
                KeyChip("Ctrl+D") { vm.sendRaw("\u0004") }
                KeyChip("Esc") { vm.sendRaw("\u001B") }
                if (!ui.running) KeyChip("Reconnect", primary = true) { vm.restart() }
            }

            // The command bar: always on screen, above the keyboard.
            Row(
                Modifier
                    .fillMaxWidth()
                    .padding(start = 12.dp, end = 12.dp, bottom = 12.dp)
                    .background(MaterialTheme.colorScheme.surfaceContainerHigh, PanelShape)
                    .heightIn(min = 56.dp)
                    .padding(start = 18.dp, end = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("$", fontFamily = FontFamily.Monospace, fontSize = 16.sp, color = MaterialTheme.colorScheme.primary)
                Box(Modifier.weight(1f).padding(horizontal = 10.dp)) {
                    if (line.isEmpty()) {
                        Text("Type a command", color = MaterialTheme.colorScheme.onSurfaceVariant, fontFamily = FontFamily.Monospace, fontSize = 15.sp)
                    }
                    BasicTextField(
                        value = line,
                        onValueChange = { line = it },
                        singleLine = true,
                        textStyle = TextStyle(fontFamily = FontFamily.Monospace, fontSize = 15.sp, color = MaterialTheme.colorScheme.onSurface),
                        cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                        keyboardActions = KeyboardActions(onSend = { submit() }),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
                Box(
                    Modifier
                        .size(44.dp)
                        .background(MaterialTheme.colorScheme.primary, PanelShape)
                        .semantics { contentDescription = "Send command" }
                        .clickable(role = Role.Button) { submit() },
                    contentAlignment = Alignment.Center,
                ) { GlyphIcon(Glyph.Send, MaterialTheme.colorScheme.onPrimary) }
            }
        }
    }
}

@Composable
private fun KeyChip(label: String, primary: Boolean = false, onClick: () -> Unit) {
    val bg = if (primary) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surfaceContainerHigh
    val fg = if (primary) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface
    Text(
        label,
        color = fg,
        style = MaterialTheme.typography.labelLarge,
        modifier = Modifier
            .background(bg, MaterialTheme.shapes.small)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 10.dp),
    )
}