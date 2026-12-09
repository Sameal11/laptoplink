package dev.you.laptoplink.files

import android.app.Application
import android.net.Uri
import android.provider.OpenableColumns
import androidx.core.content.FileProvider
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.google.protobuf.ByteString
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.ApprovalMethods
import dev.you.laptoplink.net.callMaybeApproved
import dev.you.laptoplink.net.userMessage
import dev.you.laptoplink.proto.DownloadRequest
import dev.you.laptoplink.proto.Empty
import dev.you.laptoplink.proto.FileEntry
import dev.you.laptoplink.proto.ListRequest
import dev.you.laptoplink.proto.Root
import dev.you.laptoplink.proto.UploadChunk
import dev.you.laptoplink.proto.UploadHeader
import java.io.File
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.launch

/** A downloaded file ready for the share sheet. */
data class ShareRequest(val uri: Uri, val mime: String, val name: String)

data class FilesUi(
    val roots: List<Root> = emptyList(),
    val path: String? = null, // null = the list of roots
    val entries: List<FileEntry> = emptyList(),
    val writable: Boolean = false,
    val busy: Boolean = false,
    val message: String? = null,
    val error: String? = null,
    val share: ShareRequest? = null,
)

class FilesViewModel(app: Application) : AndroidViewModel(app) {
    private val _ui = MutableStateFlow(FilesUi())
    val ui: StateFlow<FilesUi> = _ui.asStateFlow()

    private fun update(f: (FilesUi) -> FilesUi) {
        _ui.value = f(_ui.value)
    }

    private fun rootFor(path: String): Root? =
        _ui.value.roots.filter { path == it.path || path.startsWith(it.path.trimEnd('/') + "/") }
            .maxByOrNull { it.path.length }

    fun loadRoots() {
        viewModelScope.launch {
            update { it.copy(busy = true, error = null) }
            try {
                val roots = AgentClients.get(getApplication()).files.roots(Empty.getDefaultInstance()).rootsList
                update { it.copy(roots = roots, path = null, entries = emptyList(), busy = false) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                update { it.copy(busy = false, error = e.userMessage()) }
            }
        }
    }

    fun open(path: String) {
        viewModelScope.launch {
            update { it.copy(busy = true, error = null, message = null) }
            try {
                val client = AgentClients.get(getApplication())
                val reply = client.callMaybeApproved(ApprovalMethods.FILES_LIST, "Open ${path.substringAfterLast('/')}") { md ->
                    client.files.list(ListRequest.newBuilder().setPath(path).build(), md)
                }
                val root = rootFor(reply.path) ?: rootFor(path)
                update { it.copy(path = path, entries = reply.entriesList, writable = root?.writable == true, busy = false) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                update { it.copy(busy = false, error = e.userMessage()) }
            }
        }
    }

    /** Goes one folder up, or back to the root list when already at a root. */
    fun up(): Boolean {
        val p = _ui.value.path ?: return false
        if (_ui.value.roots.any { it.path == p }) {
            loadRoots()
        } else {
            open(p.substringBeforeLast('/', "/").ifEmpty { "/" })
        }
        return true
    }

    fun download(entry: FileEntry) {
        val dir = _ui.value.path ?: return
        val remote = dir.trimEnd('/') + "/" + entry.name
        viewModelScope.launch {
            update { it.copy(busy = true, error = null, message = "Downloading ${entry.name}") }
            try {
                val app = getApplication<Application>()
                val client = AgentClients.get(app)
                val target = File(File(app.cacheDir, "downloads").also { it.mkdirs() }, safeName(entry.name))
                var written = 0L
                client.callMaybeApproved(ApprovalMethods.FILES_DOWNLOAD, "Download ${entry.name}") { md ->
                    written = 0L
                    target.outputStream().use { out ->
                        client.files.download(DownloadRequest.newBuilder().setPath(remote).build(), md).collect { chunk ->
                            out.write(chunk.data.toByteArray())
                            written += chunk.data.size()
                        }
                    }
                }
                val uri = FileProvider.getUriForFile(app, app.packageName + ".fileprovider", target)
                val mime = app.contentResolver.getType(uri) ?: "application/octet-stream"
                update { it.copy(busy = false, message = "Downloaded ${entry.name} ($written bytes)", share = ShareRequest(uri, mime, entry.name)) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                update { it.copy(busy = false, message = null, error = e.userMessage()) }
            }
        }
    }

    fun shareHandled() = update { it.copy(share = null) }

    fun upload(uri: Uri) {
        val dir = _ui.value.path ?: return
        viewModelScope.launch {
            update { it.copy(busy = true, error = null, message = "Uploading") }
            try {
                val app = getApplication<Application>()
                val client = AgentClients.get(app)
                var name = "upload"
                var size = 0L
                app.contentResolver.query(uri, null, null, null, null)?.use { c ->
                    if (c.moveToFirst()) {
                        val n = c.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                        val s = c.getColumnIndex(OpenableColumns.SIZE)
                        if (n >= 0) name = c.getString(n) ?: name
                        if (s >= 0 && !c.isNull(s)) size = c.getLong(s)
                    }
                }
                name = safeName(name)
                val dest = dir.trimEnd('/') + "/" + name
                val reply = client.withApproval(ApprovalMethods.FILES_UPLOAD, "Upload $name") { md ->
                    client.files.upload(uploadFlow(app, uri, dest, size), md)
                }
                update { it.copy(busy = false, message = "Uploaded $name (${reply.bytesWritten} bytes)") }
                open(dir)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                update { it.copy(busy = false, message = null, error = e.userMessage()) }
            }
        }
    }

    private fun uploadFlow(app: Application, uri: Uri, dest: String, size: Long): Flow<UploadChunk> = flow {
        emit(
            UploadChunk.newBuilder()
                .setHeader(UploadHeader.newBuilder().setPath(dest).setSize(size).setOverwrite(false))
                .build(),
        )
        val input = app.contentResolver.openInputStream(uri) ?: throw IllegalStateException("Cannot open the selected file")
        input.use { stream ->
            val buf = ByteArray(CHUNK)
            while (true) {
                val n = stream.read(buf)
                if (n < 0) break
                emit(UploadChunk.newBuilder().setData(ByteString.copyFrom(buf, 0, n)).build())
            }
        }
    }.flowOn(Dispatchers.IO)

    /** Keeps only a plain file name; never a path. */
    private fun safeName(name: String): String {
        val n = name.substringAfterLast('/').substringAfterLast('\\').trim().trimStart('.')
        return n.ifEmpty { "file" }
    }

    companion object {
        private const val CHUNK = 256 * 1024
    }
}
