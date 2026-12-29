package app.warelay.dash

import android.app.Application
import android.os.Handler
import android.os.Looper
import java.util.concurrent.CopyOnWriteArraySet

class DashApp : Application() {
    override fun onCreate() {
        super.onCreate()
        Notifier(this).baseChannels()
    }

    companion object {
        /** The open screen listens here for live changes the background connection receives. */
        val listeners = CopyOnWriteArraySet<(String) -> Unit>()
        private val main = Handler(Looper.getMainLooper())

        fun publish(json: String) {
            main.post { listeners.forEach { it(json) } }
        }
    }
}
