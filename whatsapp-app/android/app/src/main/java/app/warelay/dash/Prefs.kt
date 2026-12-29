package app.warelay.dash

import android.content.Context

/** What the app keeps between runs: the relay's address and the Access sign-in cookie. */
class Prefs(context: Context) {
    private val p = context.getSharedPreferences("dash", Context.MODE_PRIVATE)

    var relayUrl: String
        get() = p.getString("relay", null)?.takeIf { it.isNotBlank() } ?: BuildConfig.RELAY_URL
        set(v) = p.edit().putString("relay", v.trim().trimEnd('/')).apply()

    /** The CF_Authorization cookie from signing in, sent with every request. */
    var cookie: String?
        get() = p.getString("cookie", null)
        set(v) = p.edit().putString("cookie", v).apply()

    var askedBattery: Boolean
        get() = p.getBoolean("askedBattery", false)
        set(v) = p.edit().putBoolean("askedBattery", v).apply()

    var lastUpdateCheck: Long
        get() = p.getLong("lastUpdateCheck", 0)
        set(v) = p.edit().putLong("lastUpdateCheck", v).apply()

    /** Channel ids made for each dashboard, so a changed sound gets a new channel. */
    fun channelFor(board: String): String? = p.getString("ch-$board", null)
    fun setChannelFor(board: String, id: String?) = p.edit().putString("ch-$board", id).apply()

    val signedIn: Boolean get() = relayUrl.isNotBlank() && !cookie.isNullOrBlank()
}
