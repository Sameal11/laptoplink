package dev.you.laptoplink.service

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Environment
import android.provider.MediaStore
import android.webkit.MimeTypeMap
import androidx.core.app.NotificationCompat
import dev.you.laptoplink.R
import dev.you.laptoplink.net.AgentClient
import dev.you.laptoplink.proto.Empty
import dev.you.laptoplink.proto.FetchRequest
import dev.you.laptoplink.proto.InboxItem
import kotlinx.coroutines.CancellationException

/**
 * Receives links and files that the laptop queued with `agentctl send`.
 * Links become a notification that opens the link. Files are saved to Downloads/LaptopLink.
 */
object InboxReceiver {
    private const val CHANNEL = "transfers"
    private const val PREFS = "inbox_seen"

    suspend fun run(context: Context, client: AgentClient) {
        try {
            client.inbox.subscribe(Empty.getDefaultInstance()).collect { item ->
                if (markSeen(context, item.id)) {
                    try {
                        handle(context, client, item)
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        notify(context, item.id, "Could not receive ${item.name}", e.message ?: "error", null)
                    }
                }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // No files permission or the stream broke; the service loop reconnects.
        }
    }

    private suspend fun handle(context: Context, client: AgentClient, item: InboxItem) {
        when (item.kind) {
            InboxItem.Kind.LINK -> {
                val open = Intent(Intent.ACTION_VIEW, Uri.parse(item.url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                notify(context, item.id, "Link from laptop", item.url, open)
            }
            InboxItem.Kind.FILE -> {
                val name = item.name.substringAfterLast('/').substringAfterLast('\\').trimStart('.').ifEmpty { "file" }
                val mime = MimeTypeMap.getSingleton()
                    .getMimeTypeFromExtension(name.substringAfterLast('.', "").lowercase()) ?: "application/octet-stream"
                val resolver = context.contentResolver
                val values = ContentValues().apply {
                    put(MediaStore.Downloads.DISPLAY_NAME, name)
                    put(MediaStore.Downloads.MIME_TYPE, mime)
                    put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/LaptopLink")
                    put(MediaStore.Downloads.IS_PENDING, 1)
                }
                val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                    ?: throw IllegalStateException("Cannot create the file in Downloads")
                try {
                    val out = resolver.openOutputStream(uri) ?: throw IllegalStateException("Cannot write the file")
                    out.use { o ->
                        client.inbox.fetch(FetchRequest.newBuilder().setId(item.id).build()).collect { chunk ->
                            o.write(chunk.data.toByteArray())
                        }
                    }
                    val done = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
                    resolver.update(uri, done, null, null)
                } catch (e: Exception) {
                    resolver.delete(uri, null, null)
                    throw e
                }
                val view = Intent(Intent.ACTION_VIEW)
                    .setDataAndType(uri, mime)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_GRANT_READ_URI_PERMISSION)
                notify(context, item.id, "File from laptop", "$name saved in Downloads/LaptopLink", view)
            }
            else -> Unit
        }
    }

    private fun notify(context: Context, id: String, title: String, text: String, tap: Intent?) {
        val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        nm.createNotificationChannel(NotificationChannel(CHANNEL, "Transfers", NotificationManager.IMPORTANCE_DEFAULT))
        val b = NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat_laptop)
            .setContentTitle(title)
            .setContentText(text)
            .setStyle(NotificationCompat.BigTextStyle().bigText(text))
            .setAutoCancel(true)
        if (tap != null) {
            b.setContentIntent(
                PendingIntent.getActivity(context, id.hashCode() and 0x7FFFFFFF, tap, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT),
            )
        }
        nm.notify(0x10000 + (id.hashCode() and 0xFFFF), b.build())
    }

    /** Returns true the first time an id is seen (the agent re-sends pending items on every connect). */
    private fun markSeen(context: Context, id: String): Boolean {
        val sp = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val seen = sp.getStringSet("ids", emptySet()).orEmpty().toMutableList()
        if (id in seen) return false
        seen.add(id)
        sp.edit().putStringSet("ids", seen.takeLast(200).toSet()).apply()
        return true
    }
}
