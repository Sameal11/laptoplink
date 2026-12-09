package dev.you.laptoplink.media

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.userMessage
import dev.you.laptoplink.proto.AudioDefault
import dev.you.laptoplink.proto.AudioMute
import dev.you.laptoplink.proto.AudioState
import dev.you.laptoplink.proto.AudioVolume
import dev.you.laptoplink.proto.Empty
import dev.you.laptoplink.proto.MediaCommand
import dev.you.laptoplink.proto.MediaState
import dev.you.laptoplink.proto.SeekRequest
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

data class MediaUi(
    val media: MediaState? = null,
    val audio: AudioState? = null,
    val error: String? = null,
)

/** Now playing (playerctl) plus system volume, mute and device choice (pactl). Polls while visible. */
class MediaViewModel(app: Application) : AndroidViewModel(app) {
    private val _ui = MutableStateFlow(MediaUi())
    val ui: StateFlow<MediaUi> = _ui.asStateFlow()

    private fun client() = AgentClients.get(getApplication())

    /** Poll until the calling composable leaves; paused while the user drags a slider (see screen). */
    suspend fun poll() {
        while (true) {
            refresh()
            delay(2_500)
        }
    }

    suspend fun refresh() {
        var media = _ui.value.media
        var audio = _ui.value.audio
        var err: String? = null
        try {
            media = client().media.getState(Empty.getDefaultInstance())
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            err = e.userMessage()
        }
        try {
            audio = client().audio.getState(Empty.getDefaultInstance())
            err = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            err = e.userMessage()
        }
        _ui.value = MediaUi(media, audio, err)
    }

    private fun run(block: suspend () -> Unit) {
        viewModelScope.launch {
            try {
                block()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _ui.value = _ui.value.copy(error = e.userMessage())
            }
        }
    }

    fun command(a: MediaCommand.Action) = run {
        _ui.value = _ui.value.copy(media = client().media.control(MediaCommand.newBuilder().setAction(a).build()))
    }

    fun seek(seconds: Double) = run {
        _ui.value = _ui.value.copy(media = client().media.seek(SeekRequest.newBuilder().setPositionSeconds(seconds).build()))
    }

    fun setVolume(input: Boolean, name: String, v: Double) = run {
        _ui.value = _ui.value.copy(
            audio = client().audio.setVolume(AudioVolume.newBuilder().setInput(input).setName(name).setVolume(v).build()),
        )
    }

    fun setMute(input: Boolean, name: String, muted: Boolean) = run {
        _ui.value = _ui.value.copy(
            audio = client().audio.setMute(AudioMute.newBuilder().setInput(input).setName(name).setMuted(muted).build()),
        )
    }

    fun setDefault(input: Boolean, name: String) = run {
        _ui.value = _ui.value.copy(
            audio = client().audio.setDefault(AudioDefault.newBuilder().setInput(input).setName(name).build()),
        )
    }
}
