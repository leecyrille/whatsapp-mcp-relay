package app.warelay.dash

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import androidx.core.app.RemoteInput
import org.json.JSONArray
import org.json.JSONObject
import kotlin.concurrent.thread

/** Answers from a notification: a reply (typed, a suggested choice, or spoken in the car), a button, or read. */
class ActionReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val card = intent.getStringExtra(EXTRA_CARD) ?: return
        val pending = goAsync()
        val text = RemoteInput.getResultsFromIntent(intent)?.getCharSequence(KEY_TEXT)?.toString()?.trim()
        val button = intent.getStringExtra(EXTRA_BUTTON)
        thread {
            try {
                val relay = Relay(context)
                val notifier = Notifier(context)
                when (intent.action) {
                    READ -> {
                        relay.request("POST", "/api/dash/seen", JSONObject().put("ids", JSONArray().put(card)).toString())
                        notifier.cancel(card)
                    }
                    PRESS, REPLY -> {
                        var body = JSONObject().put("button", button ?: "").put("text", "")
                        if (intent.action == REPLY) {
                            if (text.isNullOrBlank()) return@thread
                            body = answerFor(relay, card, text)
                        }
                        val r = relay.request("POST", "/api/dash/cards/$card/respond", body.toString())
                        val error = if (r.status in 200..299) "" else runCatching { JSONObject(r.text).optString("error") }.getOrNull()
                            ?.ifBlank { null } ?: if (r.status == 0) "Can't reach the home PC." else "Error ${r.status}"
                        notifier.done(card, error, r.status !in 200..299)
                    }
                }
            } finally {
                pending.finish()
            }
        }
    }

    /** A reply that names one of the card's options ("2", "option two", or its label) presses that option. */
    private fun answerFor(relay: Relay, card: String, text: String): JSONObject {
        val plain = JSONObject().put("button", "").put("text", text)
        val r = relay.request("GET", "/api/dash/cards/$card")
        if (r.status != 200) return plain
        val buttons = runCatching { JSONObject(r.text).optJSONArray("buttons") }.getOrNull() ?: return plain
        val said = text.lowercase().replace(Regex("[^a-z0-9 ]"), " ").trim().replace(Regex("\\s+"), " ")
        for (i in 0 until buttons.length()) {
            val b = buttons.getJSONObject(i)
            val label = b.getString("label").lowercase().replace(Regex("[^a-z0-9 ]"), " ").trim().replace(Regex("\\s+"), " ")
            if (said == label || said == label.take(40).trim()) return JSONObject().put("button", b.getString("id")).put("text", "")
        }
        val n = number(said)
        if (n != null && n in 1..buttons.length()) {
            return JSONObject().put("button", buttons.getJSONObject(n - 1).getString("id")).put("text", "")
        }
        return plain
    }

    private fun number(said: String): Int? {
        val words = listOf("zero", "one", "two", "three", "four", "five", "six", "seven", "eight")
        val m = Regex("^(?:option |number |choice )?(\\w+)$").find(said) ?: return null
        val w = m.groupValues[1]
        return w.toIntOrNull() ?: words.indexOf(w).takeIf { it > 0 } ?: when (w) {
            "first" -> 1; "second" -> 2; "third" -> 3; "fourth" -> 4; else -> null
        }
    }

    companion object {
        const val REPLY = "app.warelay.dash.REPLY"
        const val READ = "app.warelay.dash.READ"
        const val PRESS = "app.warelay.dash.PRESS"
        const val EXTRA_CARD = "card"
        const val EXTRA_BUTTON = "button"
        const val KEY_TEXT = "text"
    }
}
