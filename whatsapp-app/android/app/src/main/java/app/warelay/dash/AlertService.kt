package app.warelay.dash

import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import org.json.JSONObject
import java.io.BufferedReader
import java.io.InputStreamReader
import kotlin.concurrent.thread

/**
 * Holds one live connection to the home PC's relay and turns new cards into notifications, so they arrive
 * with the app closed. No Google services are involved: the phone talks only to your own relay.
 */
class AlertService : Service() {
    @Volatile private var running = false
    private var worker: Thread? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val n = NotificationCompat.Builder(this, Notifier.CH_SERVICE)
            .setSmallIcon(R.drawable.ic_stat)
            .setContentTitle("Listening for new cards")
            .setPriority(NotificationCompat.PRIORITY_MIN)
            .setOngoing(true)
            .build()
        ServiceCompat.startForeground(this, 7, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_REMOTE_MESSAGING)
        if (!running) {
            running = true
            worker = thread(name = "dash-events") { loop() }
        }
        return START_STICKY
    }

    override fun onDestroy() {
        running = false
        worker?.interrupt()
        super.onDestroy()
    }

    private fun loop() {
        val prefs = Prefs(this)
        val relay = Relay(this)
        val notifier = Notifier(this)
        var wait = 2_000L
        while (running) {
            if (!prefs.signedIn) {
                stopSelf()
                return
            }
            Updater.maybeCheck(this)
            try {
                refreshChannels(relay, notifier)
                val c = relay.open("/api/events", timeoutMs = 120_000)
                c.setRequestProperty("Accept", "text/event-stream")
                val status = c.responseCode
                if (status == 401 || status == 403 || status in 300..399) {
                    prefs.cookie = null
                    notifier.signInNeeded()
                    stopSelf()
                    return
                }
                if (status != 200) throw IllegalStateException("status $status")
                wait = 2_000L
                BufferedReader(InputStreamReader(c.inputStream, Charsets.UTF_8)).use { r ->
                    val data = StringBuilder()
                    while (running) {
                        val line = r.readLine() ?: break
                        when {
                            line.startsWith("data:") -> data.append(line.removePrefix("data:").trimStart())
                            line.isEmpty() && data.isNotEmpty() -> {
                                handle(data.toString(), relay, notifier)
                                data.setLength(0)
                            }
                        }
                    }
                }
            } catch (_: InterruptedException) {
                return
            } catch (_: Exception) {
                // Dropped or unreachable: try again, waiting longer each time up to two minutes.
            }
            try {
                Thread.sleep(wait)
            } catch (_: InterruptedException) {
                return
            }
            wait = (wait * 2).coerceAtMost(120_000L)
        }
    }

    private fun refreshChannels(relay: Relay, notifier: Notifier) {
        val r = relay.request("GET", "/api/dash/boards")
        if (r.status != 200) return
        val b = JSONObject(r.text)
        notifier.syncChannels(b.optJSONArray("dashboards") ?: return, b.optJSONArray("sounds") ?: org.json.JSONArray())
    }

    private fun handle(json: String, relay: Relay, notifier: Notifier) {
        val ev = runCatching { JSONObject(json) }.getOrNull() ?: return
        if (ev.optString("type") != "dash") return
        DashApp.publish(json)
        when (ev.optString("op")) {
            "boards" -> notifier.syncChannels(ev.optJSONArray("dashboards") ?: return, ev.optJSONArray("sounds") ?: org.json.JSONArray())
            "alert" -> {
                val card = ev.optJSONObject("card") ?: return
                // A board made after the last refresh has no channel yet.
                if (Prefs(this).channelFor(card.optString("dashboard")) == null) refreshChannels(relay, notifier)
                notifier.alert(card, ev.optJSONObject("board"))
            }
            "card" -> {
                val card = ev.optJSONObject("card") ?: return
                val status = card.optString("status")
                if (status != "open" || card.optString("seen_at").isNotBlank()) notifier.cancel(card.getString("id"))
            }
            "removed" -> notifier.cancel(ev.optString("id"))
        }
    }

    companion object {
        fun start(context: Context) {
            if (Prefs(context).signedIn) ContextCompat.startForegroundService(context, Intent(context, AlertService::class.java))
        }
    }
}
