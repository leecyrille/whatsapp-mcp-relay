package app.warelay.dash

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.os.Build
import org.json.JSONObject
import java.io.File
import java.security.MessageDigest

/**
 * Keeps the app up to date from the home PC's relay, which offers the newest APK (/api/update/android).
 * The download is checked against the relay's SHA-256, and Android also refuses any APK not signed with
 * this app's own key. After the first self-update, later ones install without a tap where Android allows it.
 */
object Updater {
    private const val EVERY_MS = 6 * 60 * 60 * 1000L
    @Volatile private var busy = false

    fun maybeCheck(context: Context, force: Boolean = false) {
        val prefs = Prefs(context)
        val now = System.currentTimeMillis()
        if (busy || (!force && now - prefs.lastUpdateCheck < EVERY_MS)) return
        prefs.lastUpdateCheck = now
        busy = true
        try {
            check(context)
        } catch (_: Exception) {
            // Try again at the next check.
        } finally {
            busy = false
        }
    }

    private fun check(context: Context) {
        val relay = Relay(context)
        val r = relay.request("GET", "/api/update/android")
        if (r.status != 200) return
        val info = JSONObject(r.text)
        val code = info.optLong("version_code")
        if (code <= BuildConfig.VERSION_CODE) return
        val name = info.getString("file")
        val sha = info.getString("sha256").lowercase()
        val dir = File(context.cacheDir, "updates").apply { mkdirs() }
        val apk = File(dir, "update.apk")
        val c = relay.open("/download/" + android.net.Uri.encode(name), timeoutMs = 120_000)
        if (c.responseCode != 200) return
        c.inputStream.use { input -> apk.outputStream().use { input.copyTo(it) } }
        val got = MessageDigest.getInstance("SHA-256").digest(apk.readBytes()).joinToString("") { "%02x".format(it) }
        if (got != sha) {
            apk.delete()
            return
        }
        install(context, apk)
    }

    private fun install(context: Context, apk: File) {
        val installer = context.packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        params.setAppPackageName(context.packageName)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
        }
        val id = installer.createSession(params)
        installer.openSession(id).use { s ->
            s.openWrite("app.apk", 0, apk.length()).use { out -> apk.inputStream().use { it.copyTo(out) }; s.fsync(out) }
            val done = PendingIntent.getBroadcast(context, id, Intent(context, UpdateReceiver::class.java),
                PendingIntent.FLAG_MUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            s.commit(done.intentSender)
        }
    }
}
