package dev.you.laptoplink.remote

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.google.protobuf.ByteString
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.ApprovalMethods
import dev.you.laptoplink.net.userMessage
import dev.you.laptoplink.proto.ShellIn
import dev.you.laptoplink.proto.ShellStart
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class TerminalUi(
    val text: String = "",
    val status: String = "Starting",
    val running: Boolean = false,
    val error: String? = null,
)

/** A shell on the laptop (Remote/Shell). The laptop runs it with TERM=dumb, so full-screen programs do not work. */
class TerminalViewModel(app: Application) : AndroidViewModel(app) {
    private val _ui = MutableStateFlow(TerminalUi())
    val ui: StateFlow<TerminalUi> = _ui.asStateFlow()

    private val term = TermText()
    private val outgoing = Channel<ShellIn>(Channel.UNLIMITED)
    private var job: Job? = null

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
        outgoing.close()
        super.onCleared()
    }

    private suspend fun session() {
        _ui.update { it.copy(status = "Waiting for your fingerprint", error = null) }
        try {
            val client = AgentClients.get(getApplication())
            outgoing.trySend(ShellIn.newBuilder().setStart(ShellStart.newBuilder().setRows(40).setCols(80)).build())
            val replies = client.withApproval(ApprovalMethods.SHELL, "Open a terminal on the laptop") { md ->
                client.remote.shell(outgoing.receiveAsFlow(), md)
            }
            _ui.update { it.copy(running = true, status = "Connected") }
            replies.collect { out ->
                if (out.data.size() > 0) {
                    term.feed(out.data.toByteArray())
                    _ui.update { it.copy(text = term.text()) }
                }
                if (out.exited) _ui.update { it.copy(running = false, status = "Shell ended (exit ${out.exitCode})") }
            }
            _ui.update { it.copy(running = false, status = if (it.status.startsWith("Shell ended")) it.status else "Disconnected") }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            _ui.update { it.copy(running = false, status = "Disconnected", error = e.userMessage()) }
        }
    }

    fun sendLine(line: String) = sendRaw(line + "\n")

    fun sendRaw(text: String) {
        outgoing.trySend(ShellIn.newBuilder().setData(ByteString.copyFromUtf8(text)).build())
    }

    /** Reconnects after the shell ended. */
    fun restart() {
        disconnect()
        connect()
    }
}
