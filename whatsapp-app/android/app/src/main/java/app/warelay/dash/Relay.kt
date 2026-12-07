package app.warelay.dash

import android.content.Context
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URL

/** Plain HTTP to the relay, signed in with the Access cookie. Call off the main thread. */
class Relay(private val context: Context) {
    private val prefs = Prefs(context)

    class Response(val status: Int, val body: ByteArray, val type: String?) {
        val text: String get() = String(body, Charsets.UTF_8)
    }

    fun open(path: String, method: String = "GET", timeoutMs: Int = 20_000): HttpURLConnection {
        val c = URL(prefs.relayUrl + path).openConnection() as HttpURLConnection
        c.requestMethod = method
        c.connectTimeout = 15_000
        c.readTimeout = timeoutMs
        c.instanceFollowRedirects = false
        c.setRequestProperty("X-WA-Client", "android/" + BuildConfig.VERSION_NAME)
        c.setRequestProperty("User-Agent", "WA-Relay-Dashboards/" + BuildConfig.VERSION_NAME + " (Android)")
        prefs.cookie?.let { c.setRequestProperty("Cookie", "CF_Authorization=$it") }
        return c
    }

    fun request(method: String, path: String, body: String? = null): Response {
        return try {
            val c = open(path, method)
            if (body != null && method != "GET") {
                c.doOutput = true
                c.setRequestProperty("Content-Type", "application/json; charset=utf-8")
                c.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
            }
            val status = c.responseCode
            // Access answers an expired login with a redirect to its sign-in page.
            if (status in 300..399) return Response(401, ByteArray(0), null).also { signedOut() }
            val stream: InputStream? = if (status >= 400) c.errorStream else c.inputStream
            val bytes = stream?.use { readAll(it) } ?: ByteArray(0)
            if (status == 401 || status == 403) signedOut()
            Response(status, bytes, c.contentType)
        } catch (e: Exception) {
            Response(0, (e.message ?: "network error").toByteArray(), null)
        }
    }

    private fun signedOut() {
        if (prefs.cookie != null) {
            prefs.cookie = null
            Notifier(context).signInNeeded()
        }
    }

    companion object {
        fun readAll(s: InputStream): ByteArray {
            val out = ByteArrayOutputStream()
            val buf = ByteArray(16 * 1024)
            while (true) {
                val n = s.read(buf)
                if (n < 0) break
                out.write(buf, 0, n)
            }
            return out.toByteArray()
        }
    }
}
