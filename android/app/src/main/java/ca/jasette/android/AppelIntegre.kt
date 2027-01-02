package ca.jasette.android

import android.Manifest
import android.annotation.SuppressLint
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.os.Handler
import android.os.Looper
import android.webkit.*
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import org.json.JSONObject
import java.util.UUID

/** One foreground call. Only the native host knows which room to signal. */
object AppelIntegre {
    val services = setOf(Service.MATRIX, Service.XMPP, Service.SIGNAL, Service.TELEGRAM)
    private const val ORIGINE = "https://appel.jasette.invalid/"
    private var courant by mutableStateOf<Session?>(null)

    private class Session(val conv: String, val id: String, val video: Boolean, val entrant: Boolean) {
        val attente = ArrayDeque<String>()
        var page: WebView? = null
        val notice = when (Service.de(conv)) {
            Service.SIGNAL -> "Signal"
            Service.TELEGRAM -> "Telegram"
            else -> ""
        }
        var fini = notice.isNotEmpty()
        var autorise = !entrant
        fun recevoir(v: JSONObject) {
            val js = "receive($v);"
            if (page == null) { if (attente.size < 64) attente.add(js) }
            else page?.evaluateJavascript(js, null)
        }
        @JavascriptInterface fun postMessage(json: String) {
            Handler(Looper.getMainLooper()).post {
                if (courant !== this) return@post
                val v = runCatching { JSONObject(json) }.getOrNull() ?: return@post
                if (v.optString("action") == "close") fermer() else envoyer(v)
            }
        }
        fun envoyer(v: JSONObject) {
            if (courant !== this || fini) return
            val action = v.optString("action")
            if (action !in setOf("start", "accept", "reject", "hangup", "sdp", "alive")) return
            if (action == "accept") autorise = true
            if (action == "reject" || action == "hangup") fini = true
            Depot.commande(v.put("cmd", "call").put("conv", conv).put("call_id", id))
        }
        fun fermer() {
            if (courant !== this) return
            if (!fini) envoyer(JSONObject().put("action", if (autorise) "hangup" else "reject"))
            courant = null
        }
    }

    private fun ouvrir(s: Session, nom: String, delai: Long) {
        if (courant != null) return
        courant = s
        s.recevoir(JSONObject().put("action", "init").put("name", nom).put("incoming", s.entrant)
            .put("noticeService", s.notice).put("english", Langue.anglais).put("video", s.video).put("remaining", delai))
    }

    fun lancer(c: Conv, video: Boolean) {
        if (c.service !in setOf(Service.MATRIX, Service.XMPP) || c.group || c.large) return
        ouvrir(Session(c.id, UUID.randomUUID().toString(), video, false), c.name, 65000)
    }

    fun evenement(v: JSONObject) {
        val conv = v.optString("conv")
        val id = v.optString("call_id")
        val service = Service.de(conv)
        if (id.isBlank() || service !in services) return
        val action = v.optString("action")
        if ((service == Service.SIGNAL || service == Service.TELEGRAM) &&
            (!v.optBoolean("notice") || action !in setOf("ring", "end"))) return
        if (action == "ring") {
            if (Depot.visible) ouvrir(Session(conv, id, v.optBoolean("video"), true), v.optString("name"), v.optLong("remaining", 60000))
            return
        }
        val s = courant ?: return
        if (s.conv != conv || s.id != id) return
        if (action in setOf("end", "failed", "taken")) s.fini = true
        s.recevoir(v)
    }

    @SuppressLint("SetJavaScriptEnabled")
    @Composable
    fun Fenetre() {
        val s = courant ?: return
        key(s) {
            var demande by remember { mutableStateOf<PermissionRequest?>(null) }
            val permissions = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { result ->
                demande?.let { if (result.isNotEmpty() && result.values.all { it } && courant === s && !s.fini) it.grant(it.resources) else it.deny() }
                demande = null
            }
            Dialog(onDismissRequest = { s.fermer() }, properties = DialogProperties(usePlatformDefaultWidth = false, dismissOnClickOutside = false)) {
                AndroidView(modifier = Modifier.fillMaxSize(), factory = { ctx ->
                    WebView(ctx).apply {
                        setBackgroundColor(0xFF0B0E15.toInt())
                        settings.javaScriptEnabled = true
                        settings.allowFileAccess = false
                        settings.allowContentAccess = false
                        settings.mediaPlaybackRequiresUserGesture = false
                        addJavascriptInterface(s, "Jasette")
                        webViewClient = object : WebViewClient() {
                            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest) = true
                            override fun onPageFinished(view: WebView, url: String) {
                                if (url != ORIGINE || courant !== s) return
                                s.page = view
                                while (s.attente.isNotEmpty()) view.evaluateJavascript(s.attente.removeFirst(), null)
                            }
                        }
                        webChromeClient = object : WebChromeClient() {
                            // Android otherwise supplies a grey poster with a play icon.
                            override fun getDefaultVideoPoster(): Bitmap =
                                Bitmap.createBitmap(1, 1, Bitmap.Config.ARGB_8888)

                            override fun onPermissionRequest(r: PermissionRequest) {
                                if (courant !== s || s.fini || !s.autorise || demande != null || r.origin.toString().trimEnd('/') != ORIGINE.trimEnd('/')) {
                                    r.deny(); return
                                }
                                val needed = r.resources.map {
                                    when {
                                        it == PermissionRequest.RESOURCE_AUDIO_CAPTURE -> Manifest.permission.RECORD_AUDIO
                                        it == PermissionRequest.RESOURCE_VIDEO_CAPTURE && s.video -> Manifest.permission.CAMERA
                                        else -> { r.deny(); return }
                                    }
                                }
                                if (needed.all { ctx.checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED }) r.grant(r.resources)
                                else { demande = r; permissions.launch(needed.toTypedArray()) }
                            }
                            override fun onPermissionRequestCanceled(r: PermissionRequest) { if (demande === r) demande = null }
                        }
                        val html = ctx.assets.open("appel.html").bufferedReader().use { it.readText() }
                        loadDataWithBaseURL(ORIGINE, html, "text/html", "utf-8", null)
                    }
                }, onRelease = { view ->
                    demande?.deny()
                    demande = null
                    s.page = null
                    view.removeJavascriptInterface("Jasette")
                    view.destroy()
                    s.fermer()
                })
            }
        }
    }
}
