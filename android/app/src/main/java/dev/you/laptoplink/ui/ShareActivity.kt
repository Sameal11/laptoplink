package dev.you.laptoplink.ui

import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.OpenableColumns
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.Text
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.lifecycleScope
import com.google.protobuf.ByteString
import dev.you.laptoplink.crypto.Approver
import dev.you.laptoplink.net.AgentClient
import dev.you.laptoplink.net.AgentClients
import dev.you.laptoplink.net.ApprovalMethods
import dev.you.laptoplink.net.userMessage
import dev.you.laptoplink.proto.Link
import dev.you.laptoplink.proto.UploadChunk
import dev.you.laptoplink.proto.UploadHeader
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.launch

/**
 * Target of Android's Share menu: sends links and files to the laptop.
 * A link needs no fingerprint. Each file asks for one (the agent requires it).
 */
class ShareActivity : FragmentActivity() {
    private var message by mutableStateOf("Sending to laptop...")
    private var started = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            LaptopLinkTheme {
                Column(Modifier.fillMaxSize().padding(24.dp), verticalArrangement = Arrangement.Center) {
                    Text(message)
                    Button(onClick = { finish() }, modifier = Modifier.padding(top = 16.dp)) { Text("Close") }
                }
            }
        }
    }

    override fun onResume() {
        super.onResume()
        Approver.attach(this)
        if (!started) {
            started = true
            lifecycleScope.launch {
                message = try {
                    send(intent)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    "Not sent: " + e.userMessage()
                }
            }
        }
    }

    override fun onPause() {
        Approver.detach(this)
        super.onPause()
    }

    private suspend fun send(intent: Intent): String {
        val client = AgentClients.get(this)
        val uris = streamUris(intent)
        if (uris.isEmpty()) {
            val text = intent.getStringExtra(Intent.EXTRA_TEXT).orEmpty()
            val url = Regex("https?://\\S+").find(text)?.value ?: return "Nothing to send: no http(s) link in the shared text"
            client.inbox.sendLink(Link.newBuilder().setUrl(url).build())
            return "Link sent to the laptop"
        }
        var sent = 0
        for (uri in uris) {
            sendFile(client, uri)
            sent++
        }
        return "Sent $sent file(s) to Downloads/LaptopLink on the laptop"
    }

    @Suppress("DEPRECATION")
    private fun streamUris(intent: Intent): List<Uri> = when (intent.action) {
        Intent.ACTION_SEND -> listOfNotNull(
            if (Build.VERSION.SDK_INT >= 33) intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
            else intent.getParcelableExtra<Uri>(Intent.EXTRA_STREAM),
        )
        Intent.ACTION_SEND_MULTIPLE ->
            (if (Build.VERSION.SDK_INT >= 33) intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java)
            else intent.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM)).orEmpty()
        else -> emptyList()
    }

    private suspend fun sendFile(client: AgentClient, uri: Uri) {
        var name = "file"
        var size = 0L
        contentResolver.query(uri, null, null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                val n = c.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                val s = c.getColumnIndex(OpenableColumns.SIZE)
                if (n >= 0) name = c.getString(n) ?: name
                if (s >= 0 && !c.isNull(s)) size = c.getLong(s)
            }
        }
        name = name.substringAfterLast('/').substringAfterLast('\\').trimStart('.').ifEmpty { "file" }
        message = "Sending $name..."
        client.withApproval(ApprovalMethods.INBOX_RECEIVE, "Send $name to the laptop") { md ->
            client.inbox.receive(chunks(uri, name, size), md)
        }
    }

    private fun chunks(uri: Uri, name: String, size: Long): Flow<UploadChunk> = flow {
        emit(UploadChunk.newBuilder().setHeader(UploadHeader.newBuilder().setPath(name).setSize(size)).build())
        val input = contentResolver.openInputStream(uri) ?: throw IllegalStateException("Cannot open the shared file")
        input.use { s ->
            val buf = ByteArray(256 * 1024)
            while (true) {
                val n = s.read(buf)
                if (n < 0) break
                emit(UploadChunk.newBuilder().setData(ByteString.copyFrom(buf, 0, n)).build())
            }
        }
    }.flowOn(Dispatchers.IO)
}
