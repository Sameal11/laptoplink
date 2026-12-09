package dev.you.laptoplink.plugins

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.ApprovalMethods
import dev.you.laptoplink.net.callMaybeApproved
import dev.you.laptoplink.net.userMessage
import dev.you.laptoplink.proto.ClipboardContent
import dev.you.laptoplink.proto.CommandInfo
import dev.you.laptoplink.proto.Empty
import dev.you.laptoplink.proto.MediaCommand
import dev.you.laptoplink.proto.MediaState
import dev.you.laptoplink.proto.NotificationEvent
import dev.you.laptoplink.proto.RunRequest
import dev.you.laptoplink.proto.VolumeRequest
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

data class ControlsUi(
    val media: MediaState? = null,
    val commands: List<CommandInfo> = emptyList(),
    val notifications: List<NotificationEvent> = emptyList(),
    val message: String? = null,
    val error: String? = null,
)

class ControlsViewModel(app: Application) : AndroidViewModel(app) {
    private val _ui = MutableStateFlow(ControlsUi())
    val ui: StateFlow<ControlsUi> = _ui.asStateFlow()

    private fun update(f: (ControlsUi) -> ControlsUi) {
        _ui.value = f(_ui.value)
    }

    private fun client() = AgentClients.get(getApplication())

    init {
        refreshCommands()
        viewModelScope.launch { mirrorNotifications() }
    }

    /** Runs an action and shows its result or error. */
    private fun act(okMessage: String? = null, block: suspend () -> Unit) {
        viewModelScope.launch {
            try {
                block()
                update { it.copy(error = null, message = okMessage) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                update { it.copy(error = e.userMessage(), message = null) }
            }
        }
    }

    private suspend fun pollMedia() {
        while (true) {
            try {
                val s = client().media.getState(Empty.getDefaultInstance())
                update { it.copy(media = s) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // Media is optional: leave the old state.
            }
            delay(3_000)
        }
    }

    private suspend fun mirrorNotifications() {
        while (true) {
            try {
                client().notifications.subscribe(Empty.getDefaultInstance()).collect { event ->
                    update { it.copy(notifications = (listOf(event) + it.notifications).take(50)) }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // No permission or no dbus-monitor: try again later.
            }
            delay(10_000)
        }
    }

    fun refreshCommands() = act {
        val list = client().commands.list(Empty.getDefaultInstance()).commandsList
        update { it.copy(commands = list) }
    }

    fun media(action: MediaCommand.Action) = act {
        val s = client().media.control(MediaCommand.newBuilder().setAction(action).build())
        update { it.copy(media = s) }
    }

    fun setVolume(v: Float) = act {
        val s = client().media.setVolume(VolumeRequest.newBuilder().setVolume(v.toDouble()).build())
        update { it.copy(media = s) }
    }

    fun lock() = act("Laptop locked") { client().system.lock(Empty.getDefaultInstance()) }
    fun unlock() = act("Laptop unlocked") {
        val c = client()
        c.withApproval(ApprovalMethods.UNLOCK, "Unlock the laptop") { md -> c.system.unlock(Empty.getDefaultInstance(), md) }
    }

    fun suspendLaptop() = act("Laptop is suspending") { client().system.suspend(Empty.getDefaultInstance()) }

    fun poweroff() = act("Shutting down") {
        val c = client()
        c.withApproval(ApprovalMethods.POWEROFF, "Shut down the laptop") { md -> c.system.poweroff(Empty.getDefaultInstance(), md) }
    }

    fun sendClipboard(text: String) = act("Sent to the laptop clipboard") {
        client().clipboard.set(ClipboardContent.newBuilder().setText(text).build())
    }

    fun fetchClipboard(onText: (String) -> Unit) = act("Copied to this phone") {
        val c = client()
        val reply = c.withApproval(ApprovalMethods.CLIPBOARD_GET, "Read the laptop clipboard") { md ->
            c.clipboard.get(Empty.getDefaultInstance(), md)
        }
        onText(reply.text)
    }

    fun runCommand(cmd: CommandInfo) = act("Ran ${cmd.name}") {
        val c = client()
        val reply = c.callMaybeApproved(ApprovalMethods.COMMANDS_RUN, "Run ${cmd.name}") { md ->
            c.commands.run(RunRequest.newBuilder().setName(cmd.name).build(), md)
        }
        update { it.copy(message = "${cmd.name}: exit ${reply.exitCode} ${reply.output.take(200)}".trim()) }
    }
}
