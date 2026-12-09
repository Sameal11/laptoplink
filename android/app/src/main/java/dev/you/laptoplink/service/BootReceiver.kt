package dev.you.laptoplink.service

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import dev.you.laptoplink.net.DeviceStore

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_BOOT_COMPLETED) return
        if (!DeviceStore.get(context).isPaired()) return
        try {
            AgentService.start(context)
        } catch (e: Exception) {
            // Foreground service start can be refused by the system; the app starts it on next launch.
        }
    }
}
