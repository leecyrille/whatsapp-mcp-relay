package app.warelay.dash

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

/** Starts listening again after the phone restarts or the app updates itself. */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        AlertService.start(context)
    }
}
