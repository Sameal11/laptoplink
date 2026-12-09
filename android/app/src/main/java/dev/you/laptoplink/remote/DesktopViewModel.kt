package dev.you.laptoplink.remote

import android.app.Application
import android.graphics.Bitmap
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.google.protobuf.ByteString
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.ApprovalMethods
import dev.you.laptoplink.net.userMessage
import dev.you.laptoplink.proto.DesktopOut
import dev.you.laptoplink.proto.TunnelIn
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class DesktopUi(
    val status: String = "Starting",
    val connected: Boolean = false,
    val error: String? = null,
    val frame: Int = 0,
    val width: Int = 0,
    val height: Int = 0,
    val cursorX: Float = 0f,
    val cursorY: Float = 0f,
    val dragging: Boolean = false,
    val ctrl: Boolean = false,
    val alt: Boolean = false,
    val superKey: Boolean = false,
)

/** Runs a VNC session to the laptop through the agent's tunnel (Remote/Desktop). */
class DesktopViewModel(app: Application) : AndroidViewModel(app) {
    private val _ui = MutableStateFlow(DesktopUi())
    val ui: StateFlow<DesktopUi> = _ui.asStateFlow()

    private val lock = Any()

    @Volatile
    var bitmap: Bitmap? = null
        private set

    @Volatile
    private var rfb: RfbClient? = null
    private var job: Job? = null

    private val sink = object : FrameSink {
        override fun resize(width: Int, height: Int) {
            synchronized(lock) { bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888) }
            _ui.update {
                it.copy(width = width, height = height, cursorX = it.cursorX.coerceIn(0f, width - 1f), cursorY = it.cursorY.coerceIn(0f, height - 1f))
            }
        }

        override fun draw(x: Int, y: Int, w: Int, h: Int, argb: IntArray) {
            synchronized(lock) { bitmap?.setPixels(argb, 0, w, x, y, w, h) }
        }

        override fun copy(srcX: Int, srcY: Int, w: Int, h: Int, dstX: Int, dstY: Int) {
            synchronized(lock) {
                val b = bitmap ?: return
                val tmp = IntArray(w * h)
                b.getPixels(tmp, 0, w, srcX, srcY, w, h)
                b.setPixels(tmp, 0, w, dstX, dstY, w, h)
            }
        }

        override fun updated() {
            _ui.update { it.copy(frame = it.frame + 1) }
        }
    }

    fun connect() {
        if (job?.isActive == true) return
        job = viewModelScope.launch(Dispatchers.IO) { session() }
    }

    fun disconnect() {
        job?.cancel()
        job = null
    }

    override fun onCleared() {
        disconnect()
        super.onCleared()
    }

    private suspend fun session() {
        val outgoing = Channel<ByteArray>(Channel.UNLIMITED)
        val incoming = QueueInputStream()
        _ui.value = DesktopUi(status = "Waiting for your fingerprint")
        try {
            val client = AgentClients.get(getApplication())
            val requests = outgoing.receiveAsFlow().map { TunnelIn.newBuilder().setData(ByteString.copyFrom(it)).build() }
            val replies = client.withApproval(ApprovalMethods.DESKTOP, "Open the laptop screen") { md ->
                client.remote.desktop(requests, md)
            }
            coroutineScope {
                replies.collect { msg ->
                    when (msg.msgCase) {
                        DesktopOut.MsgCase.PASSWORD -> {
                            _ui.update { it.copy(status = "Logging in to the laptop screen") }
                            startRfb(this, msg.password, incoming, outgoing)
                        }
                        DesktopOut.MsgCase.DATA -> incoming.feed(msg.data.toByteArray())
                        else -> Unit
                    }
                }
            }
            _ui.update { it.copy(connected = false, status = "Disconnected") }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            _ui.update { it.copy(connected = false, status = "Disconnected", error = e.userMessage()) }
        } finally {
            incoming.finish()
            outgoing.close()
            rfb = null
        }
    }

    private fun startRfb(scope: CoroutineScope, password: String, input: QueueInputStream, outgoing: Channel<ByteArray>) {
        scope.launch(Dispatchers.IO) {
            try {
                val c = RfbClient(input, ChannelOutputStream(outgoing), password, sink)
                c.handshake()
                rfb = c
                _ui.update { it.copy(connected = true, status = "Connected to ${c.desktopName}", error = null) }
                c.run()
            } catch (e: Exception) {
                _ui.update { it.copy(connected = false, status = "Disconnected", error = e.message ?: "Connection lost") }
            } finally {
                rfb = null
                outgoing.close() // ends the tunnel
            }
        }
    }

    // ---- input ----

    private fun send(x: Float, y: Float, buttons: Int) {
        rfb?.pointer(x.toInt(), y.toInt(), buttons)
    }

    /** Trackpad movement in laptop pixels. */
    fun moveBy(dx: Float, dy: Float) {
        val s = _ui.value
        if (s.width == 0) return
        val nx = (s.cursorX + dx).coerceIn(0f, s.width - 1f)
        val ny = (s.cursorY + dy).coerceIn(0f, s.height - 1f)
        _ui.update { it.copy(cursorX = nx, cursorY = ny) }
        send(nx, ny, if (s.dragging) 1 else 0)
    }

    /** [mask] is 1 for left, 4 for right. */
    fun click(mask: Int) {
        val s = _ui.value
        send(s.cursorX, s.cursorY, mask)
        send(s.cursorX, s.cursorY, if (s.dragging) 1 else 0)
    }

    fun doubleClick() {
        click(1)
        click(1)
    }

    fun toggleDrag() {
        val on = !_ui.value.dragging
        _ui.update { it.copy(dragging = on) }
        val s = _ui.value
        send(s.cursorX, s.cursorY, if (on) 1 else 0)
    }

    fun scroll(up: Boolean) {
        val s = _ui.value
        val mask = if (up) 8 else 16
        send(s.cursorX, s.cursorY, mask)
        send(s.cursorX, s.cursorY, if (s.dragging) 1 else 0)
    }

    fun toggleCtrl() = _ui.update { it.copy(ctrl = !it.ctrl) }
    fun toggleAlt() = _ui.update { it.copy(alt = !it.alt) }
    fun toggleSuper() = _ui.update { it.copy(superKey = !it.superKey) }

    private fun heldModifiers(): IntArray {
        val s = _ui.value
        val m = ArrayList<Int>()
        if (s.ctrl) m.add(KeySyms.CONTROL_L)
        if (s.alt) m.add(KeySyms.ALT_L)
        if (s.superKey) m.add(KeySyms.SUPER_L)
        return m.toIntArray()
    }

    private fun clearModifiers() = _ui.update { it.copy(ctrl = false, alt = false, superKey = false) }

    /** Sends a special key (arrows, Enter, ...) with any toggled modifiers, then releases the modifiers. */
    fun key(keysym: Int) {
        rfb?.tap(keysym, *heldModifiers())
        clearModifiers()
    }

    /** Types text as key presses. Toggled modifiers apply to the first character only. */
    fun type(text: String) {
        val c = rfb ?: return
        var first = true
        text.codePoints().forEach { cp ->
            val mods = if (first) heldModifiers() else IntArray(0)
            c.tap(KeySyms.fromCodePoint(cp), *mods)
            first = false
        }
        clearModifiers()
    }
}
