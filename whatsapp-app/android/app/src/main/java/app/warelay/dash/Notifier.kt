package app.warelay.dash

import android.app.NotificationChannel
import android.app.NotificationChannelGroup
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.media.AudioAttributes
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.Person
import androidx.core.app.RemoteInput
import org.json.JSONArray
import org.json.JSONObject

/**
 * Phone notifications for new cards: a channel per dashboard with its own sound, in the messaging style
 * Android Auto reads aloud, with Reply (by voice in the car) and Mark as read, and the card's first option.
 */
class Notifier(private val context: Context) {
    private val nm = context.getSystemService(NotificationManager::class.java)
    private val prefs = Prefs(context)

    fun baseChannels() {
        nm.createNotificationChannelGroup(NotificationChannelGroup(GROUP, "Dashboards"))
        nm.createNotificationChannel(NotificationChannel(CH_SERVICE, "Staying connected", NotificationManager.IMPORTANCE_MIN).apply {
            description = "The quiet notice Android needs while the app listens for new cards."
            setShowBadge(false)
        })
        nm.createNotificationChannel(NotificationChannel(CH_APP, "Sign-in and updates", NotificationManager.IMPORTANCE_DEFAULT))
    }

    /** One channel per dashboard. A channel's sound can't change, so a new sound gets a new channel. */
    fun syncChannels(boards: JSONArray, sounds: JSONArray) {
        val soundMedia = HashMap<String, String?>()
        for (i in 0 until sounds.length()) {
            val s = sounds.getJSONObject(i)
            soundMedia[s.getString("id")] = s.optString("media").takeIf { it.isNotBlank() }
        }
        val wanted = HashSet<String>()
        for (i in 0 until boards.length()) {
            val b = boards.getJSONObject(i)
            val id = b.getString("id")
            val sound = b.optString("sound").ifBlank { "chime" }
            val muted = b.optBoolean("muted")
            val chId = "board-$id-${if (muted) "muted" else sound}"
            wanted += chId
            if (nm.getNotificationChannel(chId) == null) {
                val ch = NotificationChannel(chId, b.optString("icon", "").let { if (it.isBlank()) "" else "$it " } + b.getString("name"),
                    if (muted) NotificationManager.IMPORTANCE_LOW else NotificationManager.IMPORTANCE_HIGH)
                ch.group = GROUP
                ch.description = b.optString("description")
                ch.enableLights(true)
                runCatching { ch.lightColor = Color.parseColor(b.optString("color", "#3b7ddd")) }
                if (!muted) {
                    val uri = Sounds.uri(context, sound, soundMedia[sound])
                    ch.setSound(uri, AudioAttributes.Builder()
                        .setUsage(AudioAttributes.USAGE_NOTIFICATION_COMMUNICATION_INSTANT)
                        .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build())
                    ch.enableVibration(true)
                }
                nm.createNotificationChannel(ch)
            }
            prefs.setChannelFor(id, chId)
        }
        for (ch in nm.notificationChannels) {
            if (ch.id.startsWith("board-") && ch.id !in wanted) nm.deleteNotificationChannel(ch.id)
        }
    }

    fun alert(card: JSONObject, board: JSONObject?) {
        if (!NotificationManagerCompat.from(context).areNotificationsEnabled()) return
        val id = card.getString("id")
        val boardId = card.optString("dashboard")
        val boardName = board?.optString("name") ?: boardId
        val channel = prefs.channelFor(boardId) ?: CH_APP
        val agent = card.optString("agent_name").ifBlank { card.optString("agent").ifBlank { boardName } }

        val me = Person.Builder().setName("You").build()
        val sender = Person.Builder().setName(agent).setKey("agent:$agent").setBot(true).build()
        val style = NotificationCompat.MessagingStyle(me)
            .setConversationTitle(boardName)
            .setGroupConversation(true)
            .addMessage(spoken(card), System.currentTimeMillis(), sender)

        val buttons = card.optJSONArray("buttons") ?: JSONArray()
        val labels = (0 until buttons.length()).map { buttons.getJSONObject(it).getString("label") }
        val replyInput = RemoteInput.Builder(ActionReceiver.KEY_TEXT)
            .setLabel("Reply to $agent")
            .setChoices(labels.take(5).map { it.take(40) }.toTypedArray())
            .build()
        val reply = NotificationCompat.Action.Builder(R.drawable.ic_stat, "Reply", actionIntent(ActionReceiver.REPLY, id, null, true))
            .addRemoteInput(replyInput)
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_REPLY)
            .setShowsUserInterface(false)
            .setAllowGeneratedReplies(true)
            .build()
        val read = NotificationCompat.Action.Builder(R.drawable.ic_stat, "Mark as read", actionIntent(ActionReceiver.READ, id, null, false))
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_MARK_AS_READ)
            .setShowsUserInterface(false)
            .build()

        val open = PendingIntent.getActivity(context, id.hashCode(),
            Intent(context, MainActivity::class.java).putExtra(MainActivity.EXTRA_CARD, id).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)

        val b = NotificationCompat.Builder(context, channel)
            .setSmallIcon(R.drawable.ic_stat)
            .setStyle(style)
            .setContentTitle(card.optString("title"))
            .setContentText(card.optString("subtitle").ifBlank { facts(card) })
            .setCategory(NotificationCompat.CATEGORY_MESSAGE)
            .setPriority(if (card.optString("priority") == "urgent") NotificationCompat.PRIORITY_MAX else NotificationCompat.PRIORITY_HIGH)
            .setContentIntent(open)
            .setAutoCancel(true)
            .setGroup("board-$boardId")
            .setShortcutId(null)
            .addAction(reply)
            .addAction(read)
        runCatching { b.color = Color.parseColor(board?.optString("color") ?: "#3b7ddd") }
        // The phone shows three buttons; the first of the card's own options goes beside Reply and Mark as read.
        if (buttons.length() > 0) {
            val first = buttons.getJSONObject(0)
            if (!first.optBoolean("confirm")) {
                b.addAction(NotificationCompat.Action.Builder(R.drawable.ic_stat, first.getString("label").take(30),
                    actionIntent(ActionReceiver.PRESS, id, first.getString("id"), false)).setShowsUserInterface(false).build())
            }
        }
        NotificationManagerCompat.from(context).notify(TAG, id.hashCode(), b.build())
    }

    fun cancel(cardId: String) = NotificationManagerCompat.from(context).cancel(TAG, cardId.hashCode())

    /** Shows that an answer went, or why it didn't, on the card's notification. */
    fun done(cardId: String, text: String, failed: Boolean) {
        if (!failed) {
            cancel(cardId)
            return
        }
        val n = NotificationCompat.Builder(context, CH_APP)
            .setSmallIcon(R.drawable.ic_stat)
            .setContentTitle("Not sent")
            .setContentText(text)
            .setAutoCancel(true)
            .setContentIntent(PendingIntent.getActivity(context, cardId.hashCode(),
                Intent(context, MainActivity::class.java).putExtra(MainActivity.EXTRA_CARD, cardId), PendingIntent.FLAG_IMMUTABLE))
            .build()
        NotificationManagerCompat.from(context).notify(TAG, cardId.hashCode(), n)
    }

    fun signInNeeded() {
        if (!NotificationManagerCompat.from(context).areNotificationsEnabled()) return
        val n = NotificationCompat.Builder(context, CH_APP)
            .setSmallIcon(R.drawable.ic_stat)
            .setContentTitle("Sign in to see new cards")
            .setContentText("Your dashboards login ran out. Tap to sign in again.")
            .setAutoCancel(true)
            .setContentIntent(PendingIntent.getActivity(context, 1, Intent(context, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE))
            .build()
        NotificationManagerCompat.from(context).notify(TAG_APP, 1, n)
    }

    fun updateWaiting(confirm: Intent) {
        if (!NotificationManagerCompat.from(context).areNotificationsEnabled()) return
        val n = NotificationCompat.Builder(context, CH_APP)
            .setSmallIcon(R.drawable.ic_stat)
            .setContentTitle("Update ready")
            .setContentText("Tap to install the new Dashboards app.")
            .setAutoCancel(true)
            .setContentIntent(PendingIntent.getActivity(context, 2, confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
            .build()
        NotificationManagerCompat.from(context).notify(TAG_APP, 2, n)
    }

    private fun actionIntent(action: String, card: String, button: String?, mutable: Boolean): PendingIntent {
        val i = Intent(context, ActionReceiver::class.java).setAction(action)
            .putExtra(ActionReceiver.EXTRA_CARD, card).putExtra(ActionReceiver.EXTRA_BUTTON, button)
        val flags = PendingIntent.FLAG_UPDATE_CURRENT or if (mutable) PendingIntent.FLAG_MUTABLE else PendingIntent.FLAG_IMMUTABLE
        return PendingIntent.getBroadcast(context, (action + card).hashCode(), i, flags)
    }

    companion object {
        const val GROUP = "dashboards"
        const val CH_SERVICE = "service"
        const val CH_APP = "app"
        const val TAG = "card"
        const val TAG_APP = "app"

        fun facts(card: JSONObject): String {
            val f = card.optJSONArray("fields") ?: return ""
            return (0 until f.length()).joinToString(" · ") {
                val o = f.getJSONObject(it)
                "${o.optString("label")}: ${o.optString("value")}"
            }
        }

        /** What Android Auto reads out: the title, the key facts, the summary, and the options to choose from. */
        fun spoken(card: JSONObject): String {
            val parts = mutableListOf(card.optString("title"))
            card.optString("subtitle").takeIf { it.isNotBlank() }?.let { parts += it }
            facts(card).takeIf { it.isNotBlank() }?.let { parts += it }
            plain(card.optString("summary")).takeIf { it.isNotBlank() }?.let { parts += it.take(400) }
            val buttons = card.optJSONArray("buttons")
            if (buttons != null && buttons.length() > 0) {
                parts += "Options: " + (0 until buttons.length()).joinToString("; ") { "${it + 1}, ${buttons.getJSONObject(it).getString("label")}" }
            }
            return parts.joinToString("\n")
        }

        private fun plain(md: String) = md
            .replace(Regex("""\[([^\]]+)]\([^)]+\)"""), "$1")
            .replace(Regex("""[*_`#>]+"""), "")
            .replace(Regex("""\n{2,}"""), "\n")
            .trim()
    }
}
