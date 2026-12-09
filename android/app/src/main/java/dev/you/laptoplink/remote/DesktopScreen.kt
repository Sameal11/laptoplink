package dev.you.laptoplink.remote

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import dev.you.laptoplink.ui.AppScaffold
import dev.you.laptoplink.ui.ErrorText

/**
 * The laptop screen. Drag to move the cursor (like a trackpad), tap to click, long-press for a right click,
 * double-tap to double-click. The buttons below add scrolling, dragging and special keys.
 */
@Composable
fun DesktopScreen(onBack: () -> Unit, vm: DesktopViewModel = viewModel()) {
    val ui by vm.ui.collectAsStateWithLifecycle()
    LaunchedEffect(Unit) { vm.connect() }
    DisposableEffect(Unit) { onDispose { vm.disconnect() } }

    var box by remember { mutableStateOf(IntSize.Zero) }
    val scale = if (ui.width > 0 && ui.height > 0 && box.width > 0 && box.height > 0) {
        minOf(box.width.toFloat() / ui.width, box.height.toFloat() / ui.height)
    } else {
        1f
    }
    var typed by remember { mutableStateOf("") }

    AppScaffold(title = "Laptop screen", onBack = onBack) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            if (!ui.connected || ui.error != null) {
                Text(ui.status, modifier = Modifier.padding(horizontal = 12.dp, vertical = 4.dp))
                ErrorText(ui.error)
            }
            Box(
                Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .background(Color.Black)
                    .onSizeChanged { box = it }
                    .pointerInput(Unit) {
                        detectTapGestures(
                            onTap = { vm.click(1) },
                            onDoubleTap = { vm.doubleClick() },
                            onLongPress = { vm.click(4) },
                        )
                    }
                    .pointerInput(scale) {
                        detectDragGestures { change, drag ->
                            change.consume()
                            vm.moveBy(drag.x / scale * 1.5f, drag.y / scale * 1.5f)
                        }
                    },
            ) {
                Canvas(Modifier.fillMaxSize()) {
                    @Suppress("UNUSED_VARIABLE")
                    val redraw = ui.frame // reading it makes the canvas redraw on every update
                    val bmp = vm.bitmap ?: return@Canvas
                    val w = (bmp.width * scale).toInt()
                    val h = (bmp.height * scale).toInt()
                    val ox = (size.width.toInt() - w) / 2
                    val oy = (size.height.toInt() - h) / 2
                    drawImage(
                        image = bmp.asImageBitmap(),
                        dstOffset = IntOffset(ox, oy),
                        dstSize = IntSize(w, h),
                        filterQuality = FilterQuality.Low,
                    )
                    val c = Offset(ox + ui.cursorX * scale, oy + ui.cursorY * scale)
                    drawCircle(Color.Black, radius = 9f, center = c, style = Stroke(width = 5f))
                    drawCircle(Color.White, radius = 7f, center = c, style = Stroke(width = 3f))
                }
            }

            Row(
                Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                OutlinedButton(onClick = { vm.click(1) }) { Text("Click") }
                OutlinedButton(onClick = { vm.click(4) }) { Text("Right") }
                Toggle("Drag", ui.dragging) { vm.toggleDrag() }
                OutlinedButton(onClick = { vm.scroll(true) }) { Text("Scroll ↑") }
                OutlinedButton(onClick = { vm.scroll(false) }) { Text("Scroll ↓") }
                Toggle("Ctrl", ui.ctrl) { vm.toggleCtrl() }
                Toggle("Alt", ui.alt) { vm.toggleAlt() }
                Toggle("Super", ui.superKey) { vm.toggleSuper() }
            }
            Row(
                Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                OutlinedButton(onClick = { vm.key(KeySyms.ESCAPE) }) { Text("Esc") }
                OutlinedButton(onClick = { vm.key(KeySyms.TAB) }) { Text("Tab") }
                OutlinedButton(onClick = { vm.key(KeySyms.BACKSPACE) }) { Text("Bksp") }
                OutlinedButton(onClick = { vm.key(KeySyms.DELETE) }) { Text("Del") }
                OutlinedButton(onClick = { vm.key(KeySyms.LEFT) }) { Text("←") }
                OutlinedButton(onClick = { vm.key(KeySyms.UP) }) { Text("↑") }
                OutlinedButton(onClick = { vm.key(KeySyms.DOWN) }) { Text("↓") }
                OutlinedButton(onClick = { vm.key(KeySyms.RIGHT) }) { Text("→") }
                OutlinedButton(onClick = { vm.key(KeySyms.HOME) }) { Text("Home") }
                OutlinedButton(onClick = { vm.key(KeySyms.END) }) { Text("End") }
            }
            OutlinedTextField(
                value = typed,
                onValueChange = { v ->
                    if (v.isNotEmpty()) vm.type(v)
                    typed = ""
                },
                placeholder = { Text("Type here to send keys") },
                singleLine = true,
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                keyboardActions = KeyboardActions(onSend = { vm.key(KeySyms.RETURN) }),
                modifier = Modifier.fillMaxWidth().padding(8.dp),
            )
        }
    }
}

@Composable
private fun Toggle(label: String, on: Boolean, onClick: () -> Unit) {
    if (on) Button(onClick = onClick) { Text(label) } else OutlinedButton(onClick = onClick) { Text(label) }
}
