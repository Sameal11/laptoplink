package dev.you.laptoplink.files

import android.app.Application
import android.net.Uri
import android.provider.OpenableColumns
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.google.protobuf.ByteString
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.ApprovalMethods
import dev.you.laptoplink.net.callMaybeApproved
import dev.you.laptoplink.net.userMessage
import dev.you.laptoplink.proto.Link
import dev.you.laptoplink.proto.UploadChunk
import dev.you.laptoplink.proto.UploadHeader
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.launch

data class SendUi(val busy: Boolean = false, val message: String? = null, val isError: Boolean = false)

/** Phone -> laptop: files land in the laptop's inbox folder; links open on the laptop. */
class SendViewModel(app: Application) : AndroidViewModel(app) {
    private val _ui = MutableStateFlow(SendUi())
    val ui: StateFlow<SendUi> = _ui.asStateFlow()

    fun sendFiles(uris: List<Uri>) {
        if (uris.isEmpty()) return
        launch {
            val c = AgentClients.get(getApplication())
            var n = 0
            for (uri in uris) {
                val (name, size) = describe(uri)
                _ui.value = SendUi(busy = true, message = "Sending $name (${n + 1}/${uris.size})")
                c.callMaybeApproved(ApprovalMethods.INBOX_RECEIVE, "Send $name to the laptop") { md ->
                    c.inbox.receive(chunks(uri, name, size), md)
                }
                n++
            }
            SendUi(message = "Sent $n file(s) to the laptop's LaptopLink folder")
        }
    }

    fun sendLink(url: String) {
        val u = url.trim()
        if (!Regex("^https?://\\S+$").matches(u)) {
            _ui.value = SendUi(message = "Enter a full http(s) link", isError = true)
            return
        }
        launch {
            AgentClients.get(getApplication()).inbox.sendLink(Link.newBuilder().setUrl(u).build())
            SendUi(message = "Link sent to the laptop")
        }
    }

    private fun launch(block: suspend () -> SendUi) {
        viewModelScope.launch {
            _ui.value = SendUi(busy = true, message = "Sending")
            _ui.value = try {
                block()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                SendUi(message = "Not sent: " + e.userMessage(), isError = true)
            }
        }
    }

    private fun describe(uri: Uri): Pair<String, Long> {
        var name = "file"
        var size = 0L
        getApplication<Application>().contentResolver.query(uri, null, null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                val n = c.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                val s = c.getColumnIndex(OpenableColumns.SIZE)
                if (n >= 0) name = c.getString(n) ?: name
                if (s >= 0 && !c.isNull(s)) size = c.getLong(s)
            }
        }
        name = name.substringAfterLast('/').substringAfterLast('\\').trimStart('.').ifEmpty { "file" }
        return name to size
    }

    private fun chunks(uri: Uri, name: String, size: Long): Flow<UploadChunk> = flow {
        emit(UploadChunk.newBuilder().setHeader(UploadHeader.newBuilder().setPath(name).setSize(size)).build())
        val input = getApplication<Application>().contentResolver.openInputStream(uri)
            ?: throw IllegalStateException("Cannot open the file")
        input.use { s ->
            val buf = ByteArray(256 * 1024)
            while (true) {
                val k = s.read(buf)
                if (k < 0) break
                emit(UploadChunk.newBuilder().setData(ByteString.copyFrom(buf, 0, k)).build())
            }
        }
    }.flowOn(Dispatchers.IO)
}
