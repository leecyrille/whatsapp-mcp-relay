package app.warelay.dash

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import android.webkit.CookieManager
import android.webkit.JavascriptInterface
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import org.json.JSONObject
import java.io.ByteArrayInputStream
import kotlin.concurrent.thread

/**
 * One screen: the dashboards, the same web screens as the desktop app, served from inside the app. Calls to
 * the relay go through [Bridge], which adds the sign-in, so the page itself never holds the login.
 */
class MainActivity : Activity() {
    private lateinit var web: WebView
    private lateinit var prefs: Prefs
    private val listener: (String) -> Unit = { json -> js("window.__waEvent && window.__waEvent(${JSONObject.quote(json)})") }
    private var pendingCard: String? = null
    private var mode = ""
    /** The bridge answers only the app's own pages, never a sign-in page or anything else loaded here. */
    @Volatile private var pageHost: String? = null

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        prefs = Prefs(this)
        web = WebView(this)
        web.settings.javaScriptEnabled = true
        web.settings.domStorageEnabled = true
        web.settings.mediaPlaybackRequiresUserGesture = false
        web.addJavascriptInterface(Bridge(), "WARelay")
        web.webViewClient = Client()
        CookieManager.getInstance().setAcceptCookie(true)
        setContentView(web)
        pendingCard = intent.getStringExtra(EXTRA_CARD)
        askPermissions()
        route()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        intent.getStringExtra(EXTRA_CARD)?.let { focus(it) }
    }

    override fun onResume() {
        super.onResume()
        DashApp.listeners.add(listener)
        if (mode == "dash") js("window.__waResume && window.__waResume()")
        thread { Updater.maybeCheck(this) }
    }

    override fun onPause() {
        DashApp.listeners.remove(listener)
        super.onPause()
    }

    @Deprecated("Deprecated in Java")
    override fun onBackPressed() {
        if (mode != "dash" && web.canGoBack()) web.goBack() else @Suppress("DEPRECATION") super.onBackPressed()
    }

    private fun route() {
        when {
            prefs.relayUrl.isBlank() -> askRelay()
            prefs.cookie.isNullOrBlank() -> login()
            else -> showDash()
        }
    }

    private fun askRelay() {
        mode = "setup"
        val html = """<!doctype html><meta name=viewport content="width=device-width,initial-scale=1">
            <body style="font:16px system-ui;padding:24px;background:#f3f5f7"><h2>Dashboards</h2>
            <p>Your relay's address, the same as in WA Relay on your PC:</p>
            <input id=u type=url placeholder="https://d.example.com" style="width:100%;font-size:17px;padding:12px;border:1px solid #ccc;border-radius:10px;box-sizing:border-box">
            <button onclick="WARelay.setRelay(document.getElementById('u').value)" style="margin-top:14px;width:100%;padding:13px;font-size:16px;border:0;border-radius:10px;background:#1f7a5c;color:#fff">Continue</button></body>"""
        web.loadDataWithBaseURL("https://dash.local/setup", html, "text/html", "utf-8", null)
    }

    private fun login() {
        mode = "login"
        web.loadUrl(prefs.relayUrl + "/login-ok")
    }

    private fun showDash() {
        mode = "dash"
        AlertService.start(this)
        web.loadUrl("https://dash.local/dash/dash.html")
    }

    private fun focus(id: String) {
        if (mode == "dash") js("window.__waFocus && window.__waFocus(${JSONObject.quote(id)})") else pendingCard = id
    }

    private fun js(code: String) = runOnUiThread { web.evaluateJavascript(code, null) }

    private fun askPermissions() {
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 1)
        }
        // A phone that's saving battery can cut the connection that brings new cards. Ask once to be let off.
        val pm = getSystemService(PowerManager::class.java)
        if (!prefs.askedBattery && !pm.isIgnoringBatteryOptimizations(packageName)) {
            prefs.askedBattery = true
            runCatching {
                @SuppressLint("BatteryLife")
                val i = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName"))
                startActivity(i)
            }
        }
    }

    private inner class Client : WebViewClient() {
        override fun onPageStarted(view: WebView, url: String, favicon: android.graphics.Bitmap?) {
            pageHost = Uri.parse(url).host
        }

        override fun onPageFinished(view: WebView, url: String) {
            if (mode == "login" && url.startsWith(prefs.relayUrl + "/login-ok")) {
                val cookie = CookieManager.getInstance().getCookie(prefs.relayUrl)
                    ?.split(";")?.map { it.trim() }?.firstOrNull { it.startsWith("CF_Authorization=") }
                    ?.removePrefix("CF_Authorization=")
                if (!cookie.isNullOrBlank()) {
                    prefs.cookie = cookie
                    showDash()
                }
            } else if (mode == "dash" && url.startsWith("https://dash.local/dash/")) {
                pendingCard?.let { id -> pendingCard = null; web.postDelayed({ focus(id) }, 1200) }
            }
        }

        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
            val url = request.url
            val host = url.host ?: return true
            val relayHost = Uri.parse(prefs.relayUrl).host
            // Sign-in pages (the relay and Cloudflare Access) stay inside; anything else opens in the browser.
            if (host == "dash.local" || host == relayHost || host.endsWith(".cloudflareaccess.com")) return false
            runCatching { startActivity(Intent(Intent.ACTION_VIEW, url)) }
            return true
        }

        override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest): WebResourceResponse? {
            val url = request.url
            if (url.host != "dash.local") return null
            val path = url.path ?: "/"
            if (path.startsWith("/dash/")) {
                val name = "dash/" + path.removePrefix("/dash/").ifBlank { "dash.html" }
                return runCatching {
                    WebResourceResponse(mime(name), if (mime(name).startsWith("text") || name.endsWith(".js")) "utf-8" else null, assets.open(name))
                }.getOrElse { WebResourceResponse("text/plain", "utf-8", 404, "Not found", null, ByteArrayInputStream(ByteArray(0))) }
            }
            if (path.startsWith("/media/")) {
                val id = path.removePrefix("/media/")
                val r = Relay(this@MainActivity).request("GET", "/api/dash/media/" + Uri.encode(id))
                if (r.status == 200) {
                    return WebResourceResponse(r.type?.substringBefore(';') ?: "application/octet-stream", null, ByteArrayInputStream(r.body))
                }
                return WebResourceResponse("text/plain", "utf-8", 404, "Not found", null, ByteArrayInputStream(ByteArray(0)))
            }
            return null
        }
    }

    private fun mime(name: String) = when (name.substringAfterLast('.')) {
        "html" -> "text/html"
        "js" -> "text/javascript"
        "css" -> "text/css"
        "svg" -> "image/svg+xml"
        "png" -> "image/png"
        "woff2" -> "font/woff2"
        "json" -> "application/json"
        else -> "application/octet-stream"
    }

    /** What the page can ask of the app. */
    private inner class Bridge {
        @JavascriptInterface
        fun call(id: String, method: String, path: String, body: String) {
            if (pageHost != "dash.local" || mode != "dash") return
            if (!path.startsWith("/api/dash")) {
                js("window.__waReply(${JSONObject.quote(id)}, 400, '{\"error\":\"not allowed\"}')")
                return
            }
            thread {
                val r = Relay(this@MainActivity).request(method, path, body.ifBlank { null })
                js("window.__waReply(${JSONObject.quote(id)}, ${r.status}, ${JSONObject.quote(if (r.status == 0) "" else r.text)})")
                if (r.status == 401 || r.status == 403) runOnUiThread { login() }
            }
        }

        @JavascriptInterface
        fun open(url: String) {
            if (pageHost != "dash.local") return
            if (url.startsWith("https://") || url.startsWith("http://") || url.startsWith("mailto:")) {
                runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url))) }
            }
        }

        @JavascriptInterface
        fun setRelay(url: String) {
            if (pageHost != "dash.local" || mode != "setup") return
            val u = url.trim().let { if (it.startsWith("https://")) it else "https://$it" }
            if (Uri.parse(u).host.isNullOrBlank()) return
            prefs.relayUrl = u
            runOnUiThread { route() }
        }
    }

    companion object {
        const val EXTRA_CARD = "card"
    }
}
