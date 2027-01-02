package ca.jasette.android.ui

import ca.jasette.android.t
import android.annotation.SuppressLint
import android.os.Handler
import android.os.Looper
import android.webkit.CookieManager
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.OutlinedTextField
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import androidx.webkit.WebSettingsCompat
import androidx.webkit.WebViewFeature
import ca.jasette.android.Depot
import ca.jasette.android.Service

/**
 * The login window: the same page as the desktop's Python scripts
 * (connexion/jasette-connexion.py and jasette-connexion-meta.py), the same
 * required cookies, read by CookieManager, then sent to the bridge
 * ("google" for Google, "login" for Meta).
 *
 * The WebView's cookies stay in the app's private storage: the
 * service remembers the account next time.
 */
internal object Pages {
    // Google: the same path as messages.google.com.
    const val GOOGLE = "https://accounts.google.com/AccountChooser?continue=https://messages.google.com/web/config"
    val GOOGLE_VOULUS = setOf("SID", "HSID", "SSID", "APISID", "SAPISID", "OSID", "__Secure-1PSIDTS")
    val GOOGLE_REQUIS = setOf("SID", "HSID", "SSID", "APISID", "SAPISID", "OSID")
    val GOOGLE_DOMAINES = listOf("https://messages.google.com/", "https://www.google.com/", "https://accounts.google.com/")
    // Google sometimes refuses "embedded" browsers: we present ourselves as Firefox.
    const val AGENT_GOOGLE = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"

    val META_DEBUT = mapOf(
        "messenger" to "https://www.messenger.com/?no_redirect=true",
        "facebook" to "https://www.facebook.com/messages/",
        "instagram" to "https://www.instagram.com/direct/inbox/",
    )
    val META_DOMAINES = mapOf(
        "messenger" to listOf("https://www.messenger.com/", "https://messenger.com/", "https://www.facebook.com/"),
        "facebook" to listOf("https://www.facebook.com/", "https://facebook.com/", "https://www.messenger.com/"),
        "instagram" to listOf("https://www.instagram.com/", "https://instagram.com/"),
    )
    val META_VOULUS = setOf(
        "c_user", "xs", "datr", "fr", "sb", "wd", "dpr", "presence",
        "sessionid", "csrftoken", "ds_user_id", "mid", "ig_did", "rur", "shbid", "shbts",
    )
    val META_REQUIS = mapOf(
        "messenger" to setOf("c_user", "xs", "datr"),
        "facebook" to setOf("c_user", "xs", "datr"),
        "instagram" to setOf("sessionid", "csrftoken", "ds_user_id"),
    )
    // The bridge talks to Meta as Chrome (desktop: messenger.com refuses mobiles).
    const val AGENT_META = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) " +
        "Chrome/141.0.0.0 Safari/537.36"

    // X: the same page and the same cookies as connexion/jasette-connexion-x.py.
    const val X_DEBUT = "https://x.com/i/flow/login"
    val X_DOMAINES = listOf("https://x.com/", "https://twitter.com/", "https://api.x.com/")
    val X_REQUIS = setOf("auth_token", "ct0")
    // twid gives the account id; the others make the bridge look like the browser.
    val X_VOULUS = X_REQUIS + setOf(
        "twid", "kdt", "att", "guest_id", "guest_id_ads", "guest_id_marketing",
        "personalization_id", "lang", "dnt", "d_prefs", "__cf_bm", "gt",
    )

    fun estX(url: String) = listOf(
        "https://x.com/", "https://www.x.com/", "https://twitter.com/",
        "https://www.twitter.com/", "https://mobile.x.com/", "https://mobile.twitter.com/",
    ).any { url.startsWith(it) }

    // Reddit: the same page and the same cookies as connexion/jasette-connexion-reddit.py.
    // Once logged in, the chat page, so that Reddit sets its chat cookies there.
    const val REDDIT_DEBUT = "https://www.reddit.com/login/"
    const val REDDIT_CHAT = "https://www.reddit.com/chat/"
    val REDDIT_DOMAINES = listOf("https://www.reddit.com/", "https://reddit.com/", "https://chat.reddit.com/")
    val REDDIT_REQUIS = setOf("reddit_session")
    val REDDIT_VOULUS = REDDIT_REQUIS + setOf("csrf_token", "token_v2", "loid", "session_tracker", "edgebucket", "rdt", "csv")

    // TikTok: the same page as connexion/jasette-connexion-tiktok.py.
    const val TIKTOK_DEBUT = "https://www.tiktok.com/login"
    val TIKTOK_DOMAINES = listOf("https://www.tiktok.com/", "https://tiktok.com/")
    val TIKTOK_REQUIS = setOf("sessionid")
    val TIKTOK_VOULUS = TIKTOK_REQUIS + setOf(
        "sessionid_ss", "sid_tt", "sid_guard", "uid_tt", "uid_tt_ss", "sid_ucp_v1", "ssid_ucp_v1", "tt_session_tlb_tag",
        "ttwid", "msToken", "odin_tt", "tt_csrf_token", "tt_chain_token", "s_v_web_id", "cmpl_token", "multi_sids",
        "passport_csrf_token", "passport_csrf_token_default", "passport_auth_status", "passport_auth_status_ss",
        "store-idc", "store-country-code", "store-country-code-src", "tt-target-idc", "tt-target-idc-sign",
    )
    // How long (ms) to wait, once logged in, for the page and its « web id » before doing without.
    const val TIKTOK_PATIENCE = 12_000L
    // What the page knows about this browser (the website's own start-up data), as on desktop.
    const val TIKTOK_PORTRAIT = """
(() => {
  const r = { langue: navigator.language || "" };
  try { r.fuseau = Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch (e) {}
  try {
    const d = JSON.parse(document.getElementById("__UNIVERSAL_DATA_FOR_REHYDRATION__").textContent);
    const c = d["__DEFAULT_SCOPE__"]["webapp.app-context"];
    r.wid = String(c.wid || ""); r.region = String(c.region || "");
  } catch (e) {}
  return JSON.stringify(r);
})()
"""

    fun estTiktok(url: String) = url.startsWith("https://www.tiktok.com/") || url.startsWith("https://tiktok.com/")

    fun tiktokConnecte(url: String): Boolean {
        if (!estTiktok(url)) return false
        val chemin = url.removePrefix("https://www.tiktok.com").removePrefix("https://tiktok.com")
        return listOf("/login", "/signup").none { chemin.startsWith(it) }
    }

    // LinkedIn: the same page and the same cookies as connexion/jasette-connexion-linkedin.py.
    const val LINKEDIN_DEBUT = "https://www.linkedin.com/login"
    val LINKEDIN_DOMAINES = listOf("https://www.linkedin.com/", "https://linkedin.com/")
    val LINKEDIN_REQUIS = setOf("li_at", "JSESSIONID")
    val LINKEDIN_VOULUS = LINKEDIN_REQUIS + setOf(
        "bcookie", "bscookie", "lidc", "li_mc", "liap", "li_rm", "lang", "li_theme", "li_theme_set",
        "timezone", "li_sugr", "UserMatchHistory", "AnalyticsSyncHistory", "lms_ads", "lms_analytics", "fptctx2", "__cf_bm",
    )
    // The pages where login isn't finished.
    private val LINKEDIN_EN_COURS = listOf("/login", "/checkpoint", "/uas/", "/authwall", "/signup")

    fun linkedinConnecte(url: String): Boolean {
        val chemin = when {
            url.startsWith("https://www.linkedin.com/") -> url.removePrefix("https://www.linkedin.com")
            url.startsWith("https://linkedin.com/") -> url.removePrefix("https://linkedin.com")
            else -> return false
        }
        return LINKEDIN_EN_COURS.none { chemin.startsWith(it) }
    }

    // Threads: the same page and the same cookies as connexion/jasette-connexion-threads.py.
    // Only threads.com's, never instagram.com's, even when the login goes through Instagram's page.
    const val THREADS_DEBUT = "https://www.threads.com/login"
    val THREADS_DOMAINES = listOf("https://www.threads.com/")
    val THREADS_REQUIS = setOf("sessionid", "csrftoken", "ds_user_id")
    val THREADS_VOULUS = THREADS_REQUIS + setOf("mid", "ig_did", "rur", "datr", "ig_nrcb", "ps_l", "ps_n", "wd", "dpr")
    private val THREADS_EN_COURS = listOf(
        "/login", "/challenge", "/checkpoint", "/accounts", "/auth_platform", "/consent", "/oauth", "/signup", "/two_factor",
    )

    /** On threads.com, outside the login and verification pages. */
    fun threadsConnecte(url: String): Boolean {
        val m = Regex("^https://(?:www\\.)?threads\\.com(/[^?#]*)?(?:[?#].*)?$").find(url) ?: return false
        val chemin = m.groupValues[1].ifEmpty { "/" }
        return THREADS_EN_COURS.none { chemin == it || chemin.startsWith("$it/") }
    }

    fun estReddit(url: String) = listOf(
        "https://www.reddit.com/", "https://reddit.com/", "https://old.reddit.com/",
        "https://new.reddit.com/", "https://chat.reddit.com/", "https://sh.reddit.com/",
    ).any { url.startsWith(it) }

    // Slack: the web client (connexion/jasette-connexion-slack.py): the d cookie
    // and, per workspace, the xoxc- token kept in localStorage.localConfig_v2.
    const val SLACK_DEBUT = "https://app.slack.com/"
    val SLACK_DOMAINES = listOf("https://app.slack.com/", "https://slack.com/")
    val SLACK_VOULUS = setOf("d", "d-s")
    const val SLACK_EQUIPES = """
(() => {
  try {
    const c = JSON.parse(localStorage.getItem("localConfig_v2") || "{}");
    const l = [];
    for (const [id, t] of Object.entries(c.teams || {})) {
      if (!t || typeof t.token !== "string" || !t.token.startsWith("xoxc-")) continue;
      l.push({id: t.id || id, token: t.token, name: t.name || "", domain: t.domain || "", url: t.url || ""});
    }
    return JSON.stringify(l);
  } catch (e) {
    return "[]";
  }
})()
"""

    fun estSlack(url: String) = url.startsWith("https://app.slack.com/") || Regex("^https://[a-z0-9-]+\\.slack\\.com/").containsMatchIn(url)

    // GroupMe: the web app's access token (connexion/jasette-connexion-groupme.py).
    const val GROUPME_DEBUT = "https://web.groupme.com/"
    val GROUPME_DOMAINES = listOf("https://web.groupme.com/", "https://groupme.com/")
    const val GROUPME_JETON = """
(() => {
  try {
    return localStorage.getItem("access_token") || sessionStorage.getItem("access_token") || "";
  } catch (e) {
    return "";
  }
})()
"""

    fun estGroupme(url: String) = Regex("^https://([a-z0-9-]+\\.)?groupme\\.com/").containsMatchIn(url)

    fun plateformeDe(url: String): String? = when {
        url.startsWith("https://www.instagram.com/") || url.startsWith("https://instagram.com/") -> "instagram"
        url.startsWith("https://www.facebook.com/") || url.startsWith("https://facebook.com/") -> "facebook"
        url.startsWith("https://www.messenger.com/") || url.startsWith("https://messenger.com/") -> "messenger"
        else -> null
    }
}

/** The cookies wanted for these addresses (the first found wins, as on desktop). */
/**
 * Forgets the login window's session for [service] (Messenger, Instagram, Threads or TikTok, each its own sites):
 * its cookies are expired, for the host and for its whole domain. Otherwise
 * the window finds the old session again and closes at once on it, with no
 * way to sign in afresh or with another account. Nothing for the other
 * services.
 */
fun oublierSessionFenetre(service: Service) {
    val domaines = when (service) {
        Service.INSTAGRAM -> Pages.META_DOMAINES.getValue("instagram")
        Service.MESSENGER -> Pages.META_DOMAINES.getValue("messenger")
        Service.X -> Pages.X_DOMAINES
        Service.LINKEDIN -> Pages.LINKEDIN_DOMAINES
        Service.SLACK -> Pages.SLACK_DOMAINES
        Service.GROUPME -> Pages.GROUPME_DOMAINES
        Service.REDDIT -> Pages.REDDIT_DOMAINES
        Service.THREADS -> Pages.THREADS_DOMAINES
        Service.TIKTOK -> Pages.TIKTOK_DOMAINES
        else -> return
    }
    try {
        val cm = CookieManager.getInstance()
        for (url in domaines) {
            val hote = android.net.Uri.parse(url).host ?: continue
            val domaine = "." + hote.removePrefix("www.")
            for (morceau in (cm.getCookie(url) ?: continue).split(";")) {
                val nom = morceau.substringBefore('=').trim()
                if (nom.isEmpty()) continue
                cm.setCookie(url, "$nom=; Max-Age=0; Path=/")
                cm.setCookie(url, "$nom=; Max-Age=0; Path=/; Domain=$domaine")
            }
        }
        cm.flush()
    } catch (e: Exception) {
        android.util.Log.w("jasette", "cookies de ${service.court} : ${e.message}")
    }
}

private fun lireCookies(domaines: List<String>, voulus: Set<String>): Map<String, String> {
    val cm = CookieManager.getInstance()
    val trouves = LinkedHashMap<String, String>()
    for (url in domaines) {
        val brut = cm.getCookie(url) ?: continue
        for (morceau in brut.split(";")) {
            val i = morceau.indexOf('=')
            if (i <= 0) continue
            val nom = morceau.substring(0, i).trim()
            if (nom in voulus && nom !in trouves) trouves[nom] = morceau.substring(i + 1).trim()
        }
    }
    return trouves
}

/** The result of `evaluateJavascript` (a JSON value) as a string, or "". */
private fun chaineJs(r: String?): String =
    runCatching { org.json.JSONTokener(r ?: "").nextValue() as? String }.getOrNull().orEmpty()

private val ID_EQUIPE = Regex("^[TE][A-Z0-9]{1,30}$")
private val DOMAINE_SLACK = Regex("^[a-z0-9][a-z0-9-]{0,62}$")

/** The Slack workspaces read from the page, checked like the Linux window's `equipes_valides`. */
internal fun equipesSlack(brut: String): List<org.json.JSONObject> {
    val l = runCatching { org.json.JSONArray(brut) }.getOrNull() ?: return emptyList()
    val vus = HashSet<String>()
    val sortie = ArrayList<org.json.JSONObject>()
    for (i in 0 until l.length()) {
        val o = l.optJSONObject(i) ?: continue
        val id = o.optString("id")
        val jeton = o.optString("token")
        if (!ID_EQUIPE.matches(id) || !jeton.startsWith("xoxc-") || !vus.add(id)) continue
        if (jeton.any { it in " \r\n&;" }) continue
        val domaine = o.optString("domain").lowercase()
        sortie.add(
            org.json.JSONObject().put("id", id).put("token", jeton).put("name", o.optString("name").take(200))
                .put("domain", if (DOMAINE_SLACK.matches(domaine)) domaine else "").put("url", o.optString("url").take(300)),
        )
    }
    return sortie
}

/** What the tiktok.com page says about this browser → the `jasette_*` fields of `login`. */
internal fun portraitTiktok(brut: String): Map<String, String> {
    val o = runCatching { org.json.JSONObject(brut) }.getOrNull() ?: return emptyMap()
    val sortie = LinkedHashMap<String, String>()
    for (champ in listOf("wid", "region", "langue", "fuseau")) {
        (o.opt(champ) as? String)?.take(100)?.takeIf { it.isNotEmpty() }?.let { sortie["jasette_$champ"] = it }
    }
    return sortie
}

private val JETON_GROUPME = Regex("^[A-Za-z0-9_-]{20,200}$")

/** Instagram's account id, at the start of its session cookie (« 123%3Aabc… »), or null. */
internal fun idDeSessionInstagram(sessionid: String?): String? {
    val brut = sessionid?.trim()?.trim('"') ?: return null
    val decode = runCatching { java.net.URLDecoder.decode(brut, "UTF-8") }.getOrDefault(brut)
    return decode.substringBefore(':').takeIf { it.isNotEmpty() && it.length <= 20 && it.all(Char::isDigit) }
}

@SuppressLint("SetJavaScriptEnabled")
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Connexion(service: Service, plateforme: String, fini: () -> Unit) {
    val cible = plateforme.removePrefix("compte:").takeIf { plateforme.startsWith("compte:") }
    // X: once the cookies are read, the web window gives way to the X Chat code.
    var cookiesX by remember { mutableStateOf<Map<String, String>?>(null) }
    val c = cookiesX
    if (c != null) {
        CodeXChat(c, fini)
        return
    }
    val principal = remember { Handler(Looper.getMainLooper()) }
    val contexteJs = androidx.compose.ui.platform.LocalContext.current
    val botguardJs = remember { contexteJs.assets.open("botguard.js").bufferedReader().use { it.readText() } }
    val etat = remember { object { var fini = false; var vue: WebView? = null; var chatOuvert = false; var chatCharge = false
        // TikTok: what the page says about this browser, and since when the session exists (ms).
        var portrait = emptyMap<String, String>(); var depuis = 0L
        // The session the window already had when it opened (perhaps closed by TikTok since).
        var ancienne: String? = null } }
    // Slack: the workspaces opened so far (several allowed), until « Terminer ».
    var equipes by remember { mutableStateOf<List<org.json.JSONObject>>(emptyList()) }
    var avisSlack by remember { mutableStateOf<String?>(null) }
    // Messenger and Instagram: once logged in (session cookie there), what is
    // still missing, said at the top instead of a window that seems stuck.
    var manquantsMeta by remember { mutableStateOf<List<String>>(emptyList()) }

    fun terminerSlack() {
        if (etat.fini || equipes.isEmpty()) return
        val c = lireCookies(Pages.SLACK_DOMAINES, Pages.SLACK_VOULUS)
        if (!c.containsKey("d")) {
            avisSlack = t("Session Slack pas encore prête : réessaie dans un instant.")
            return
        }
        etat.fini = true
        ca.jasette.android.Ouverts.slackConnexion(c, org.json.JSONArray(equipes), Pages.AGENT_GOOGLE)
        fini()
    }

    // Checks the cookies: on Google, once on messages.google.com;
    // on Meta, as soon as the required cookies exist (the login page has the
    // same address as the inbox).
    fun verifier() {
        if (etat.fini) return
        val url = etat.vue?.url ?: return
        if (service == Service.SLACK) {
            if (!Pages.estSlack(url)) return
            etat.vue?.evaluateJavascript(Pages.SLACK_EQUIPES) { r ->
                val lues = equipesSlack(chaineJs(r))
                if (lues.isEmpty()) return@evaluateJavascript
                // A renewed token replaces the old one; a new workspace is added.
                val l = equipes.toMutableList()
                for (e in lues) {
                    val i = l.indexOfFirst { it.optString("id") == e.optString("id") }
                    if (i >= 0) l[i] = e else l.add(e)
                }
                if (l.map { it.toString() } != equipes.map { it.toString() }) equipes = l
            }
        } else if (service == Service.GROUPME) {
            if (!Pages.estGroupme(url)) return
            etat.vue?.evaluateJavascript(Pages.GROUPME_JETON) { r ->
                if (etat.fini) return@evaluateJavascript
                val jeton = chaineJs(r).takeIf { JETON_GROUPME.matches(it) }
                    ?: lireCookies(Pages.GROUPME_DOMAINES, setOf("token"))["token"]?.takeIf { JETON_GROUPME.matches(it) }
                    ?: return@evaluateJavascript
                etat.fini = true
                Depot.connecterMeta(Service.GROUPME, mapOf("token" to jeton), "groupme")
                fini()
            }
        } else if (service == Service.TIKTOK) {
            if (!Pages.estTiktok(url)) return
            // The « web id » is already there on the login page; the next one may not have it.
            etat.vue?.evaluateJavascript(Pages.TIKTOK_PORTRAIT) { r ->
                if (etat.fini) return@evaluateJavascript
                etat.portrait = etat.portrait + portraitTiktok(chaineJs(r))
                val c = lireCookies(Pages.TIKTOK_DOMAINES, Pages.TIKTOK_VOULUS)
                if (etat.ancienne == null) etat.ancienne = c["sessionid"].orEmpty()
                if (!c.keys.containsAll(Pages.TIKTOK_REQUIS)) return@evaluateJavascript
                // Still on the login page with an old session: TikTok wants a new login.
                val connecte = Pages.tiktokConnecte(etat.vue?.url.orEmpty())
                if (!connecte && c["sessionid"] == etat.ancienne) return@evaluateJavascript
                val maintenant = android.os.SystemClock.elapsedRealtime()
                if (etat.depuis == 0L) etat.depuis = maintenant
                val pret = connecte && "jasette_wid" in etat.portrait
                if (!pret && maintenant - etat.depuis < Pages.TIKTOK_PATIENCE) return@evaluateJavascript
                etat.fini = true
                // This WebView's user agent: the bridge reuses it (not a cookie).
                Depot.connecterMeta(Service.TIKTOK, c + etat.portrait + ("jasette_user_agent" to Pages.AGENT_META), "tiktok")
                fini()
            }
        } else if (service == Service.LINKEDIN) {
            // Logged in: li_at and JSESSIONID, outside the login and verification pages.
            if (!Pages.linkedinConnecte(url)) return
            val c = lireCookies(Pages.LINKEDIN_DOMAINES, Pages.LINKEDIN_VOULUS)
            if (!c.keys.containsAll(Pages.LINKEDIN_REQUIS)) return
            etat.fini = true
            // This WebView's user agent: the bridge reuses it (not a cookie).
            Depot.connecterMeta(Service.LINKEDIN, c + ("jasette_user_agent" to Pages.AGENT_META), "linkedin")
            fini()
        } else if (service == Service.THREADS) {
            if (!Pages.threadsConnecte(url)) return
            val c = lireCookies(Pages.THREADS_DOMAINES, Pages.THREADS_VOULUS).toMutableMap()
            // As for Instagram: a WebView may not get ds_user_id, the account id that starts the session cookie.
            if ("ds_user_id" !in c) idDeSessionInstagram(c["sessionid"])?.let { c["ds_user_id"] = it }
            if (!c.keys.containsAll(Pages.THREADS_REQUIS)) return
            etat.fini = true
            // This WebView's user agent: the bridge reuses it (not a cookie).
            Depot.connecterMeta(Service.THREADS, c + ("jasette_user_agent" to Pages.AGENT_META), "threads")
            fini()
        } else if (service == Service.REDDIT) {
            if (!Pages.estReddit(url)) return
            val c = lireCookies(Pages.REDDIT_DOMAINES, Pages.REDDIT_VOULUS)
            if (!c.keys.containsAll(Pages.REDDIT_REQUIS)) return
            // Logged in: first the chat page (csrf_token and token_v2 cookies up to date).
            if (!etat.chatOuvert) {
                etat.chatOuvert = true
                if (!url.startsWith(Pages.REDDIT_CHAT)) {
                    principal.post { etat.vue?.loadUrl(Pages.REDDIT_CHAT) }
                    return
                }
                etat.chatCharge = true
            }
            if (!etat.chatCharge || (!c.containsKey("csrf_token") && !c.containsKey("token_v2"))) return
            etat.fini = true
            Depot.connecterMeta(Service.REDDIT, c, "reddit")
            fini()
        } else if (service == Service.X) {
            if (!Pages.estX(url)) return
            val c = lireCookies(Pages.X_DOMAINES, Pages.X_VOULUS)
            // Logged in (not just a visitor): auth_token and ct0, and no longer on the login page.
            if (c.keys.containsAll(Pages.X_REQUIS) && !url.contains("/i/flow/login")) {
                etat.fini = true
                principal.post { cookiesX = c }
            }
        } else if (service == Service.GOOGLE) {
            if (!url.startsWith("https://messages.google.com/")) return
            val c = lireCookies(Pages.GOOGLE_DOMAINES, Pages.GOOGLE_VOULUS)
            if (!c.keys.containsAll(Pages.GOOGLE_REQUIS)) return
            // The token Google may ask for at pairing: made by the page (assets/botguard.js),
            // awaited 15 seconds at most; the timer checks again.
            val maintenant = android.os.SystemClock.elapsedRealtime()
            if (etat.depuis == 0L) etat.depuis = maintenant
            etat.vue?.evaluateJavascript("$botguardJs\nwindow.__jasetteBotguard") { r ->
                if (etat.fini) return@evaluateJavascript
                val jeton = chaineJs(r)
                if (jeton.isEmpty()) {
                    if (maintenant - etat.depuis < 15_000) {
                        principal.postDelayed({ verifier() }, 400)
                        return@evaluateJavascript
                    }
                }
                etat.fini = true
                Depot.connecterGoogle(c, jeton)
                fini()
            }
        } else {
            val plat = Pages.plateformeDe(url) ?: return
            if ((service == Service.INSTAGRAM) != (plat == "instagram")) return
            val c = lireCookies(Pages.META_DOMAINES.getValue(plat), Pages.META_VOULUS).toMutableMap()
            // Instagram in a WebView may not get ds_user_id: it is the account
            // id that starts the session cookie (« 123456%3A… »).
            if (plat == "instagram" && "ds_user_id" !in c) idDeSessionInstagram(c["sessionid"])?.let { c["ds_user_id"] = it }
            // The names only, never a value: tells in logcat why a window stays open.
            android.util.Log.i("jasette", "connexion $plat : cookies ${c.keys.sorted()}")
            val requis = Pages.META_REQUIS.getValue(plat)
            val session = if (plat == "instagram") "sessionid" else "c_user"
            manquantsMeta = if (session in c) requis.filter { it !in c }.sorted() else emptyList()
            if (c.keys.containsAll(requis)) {
                etat.fini = true
                Depot.connecterMeta(service, c, plat, cible)
                fini()
            }
        }
    }

    // Timer: recheck every 2 seconds.
    DisposableEffect(Unit) {
        val tic = object : Runnable {
            override fun run() {
                verifier()
                if (!etat.fini) principal.postDelayed(this, 2000)
            }
        }
        principal.postDelayed(tic, 2000)
        onDispose {
            principal.removeCallbacks(tic)
            CookieManager.getInstance().flush()
            etat.vue?.destroy()
        }
    }

    val titre = when (service) {
        Service.GOOGLE -> t("Connexion à Google")
        Service.MESSENGER -> if (plateforme == "facebook") t("Connexion à Facebook") else t("Connexion à Messenger")
        Service.INSTAGRAM -> t("Connexion à Instagram")
        Service.THREADS -> t("Connexion à Threads")
        Service.X -> t("Connexion à X")
        Service.REDDIT -> t("Connexion à Reddit")
        Service.TIKTOK -> t("Connexion à TikTok")
        Service.LINKEDIN -> t("Connexion à LinkedIn")
        Service.SLACK -> t("Connexion à Slack")
        Service.GROUPME -> t("Connexion à GroupMe")
        // WhatsApp and Signal pair by code (Association.kt): never here.
        else -> service.court
    }
    Scaffold(
        containerColor = P.fond,
        topBar = {
            BarreHaut(
                navigationIcon = { IconButton(onClick = fini) { Icon(Icons.Filled.Close, t("Fermer")) } },
                title = { Text(titre) },
                actions = {
                    // Slack: as many workspaces as wanted, then « Terminer ».
                    if (service == Service.SLACK) {
                        androidx.compose.material3.TextButton(onClick = { terminerSlack() }, enabled = equipes.isNotEmpty()) {
                            Text(
                                if (equipes.size <= 1) t("Terminer") else t("Terminer (%d espaces)").replace("%d", "${equipes.size}"),
                                color = if (equipes.isNotEmpty()) P.accent else P.textePale,
                            )
                        }
                    }
                },
                colors = barreCouleurs(),
            )
        },
    ) { marges ->
        Column(Modifier.fillMaxSize().padding(marges)) {
        if (manquantsMeta.isNotEmpty()) {
            Text(
                t("Connecté, mais il manque encore : %s. Ouvre ta boîte de messages dans la page, ou réessaie.").replace("%s", manquantsMeta.joinToString(", ")),
                color = P.danger, fontSize = 13.sp,
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
            )
        }
        if (service == Service.SLACK) {
            Text(
                avisSlack ?: if (equipes.isEmpty()) {
                    t("Connecte-toi à Slack. Tu peux ouvrir plusieurs espaces de travail, puis touche « Terminer ».")
                } else {
                    equipes.joinToString(", ") { e -> e.optString("name").ifEmpty { e.optString("domain").ifEmpty { e.optString("id") } } }
                },
                color = if (avisSlack != null) P.danger else P.texte, fontSize = 13.sp,
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
            )
        }
        AndroidView(
            modifier = Modifier.fillMaxSize(),
            factory = { ctx ->
                // Only the sign-in WebView session. Active accounts live on the bridge.
                if (cible != null) oublierSessionFenetre(service)
                WebView(ctx).apply {
                    etat.vue = this
                    settings.javaScriptEnabled = true
                    settings.domStorageEnabled = true
                    settings.useWideViewPort = true
                    settings.loadWithOverviewMode = true
                    settings.userAgentString = if (service == Service.GOOGLE || service == Service.SLACK || service == Service.GROUPME) Pages.AGENT_GOOGLE else Pages.AGENT_META
                    // Without the X-Requested-With header, the page doesn't know it is in a WebView.
                    if (WebViewFeature.isFeatureSupported(WebViewFeature.REQUESTED_WITH_HEADER_ALLOW_LIST)) {
                        WebSettingsCompat.setRequestedWithHeaderOriginAllowList(settings, emptySet())
                    }
                    val cm = CookieManager.getInstance()
                    cm.setAcceptCookie(true)
                    cm.setAcceptThirdPartyCookies(this, true)
                    webViewClient = object : WebViewClient() {
                        override fun onPageFinished(view: WebView?, url: String?) {
                            if (etat.chatOuvert && url?.startsWith(Pages.REDDIT_CHAT) == true) etat.chatCharge = true
                            verifier()
                        }
                        override fun doUpdateVisitedHistory(view: WebView?, url: String?, reload: Boolean) = verifier()
                    }
                    loadUrl(
                        when (service) {
                            Service.GOOGLE -> Pages.GOOGLE
                            Service.THREADS -> Pages.THREADS_DEBUT
                            Service.X -> Pages.X_DEBUT
                            Service.REDDIT -> Pages.REDDIT_DEBUT
                            Service.TIKTOK -> Pages.TIKTOK_DEBUT
                            Service.LINKEDIN -> Pages.LINKEDIN_DEBUT
                            Service.SLACK -> Pages.SLACK_DEBUT
                            Service.GROUPME -> Pages.GROUPME_DEBUT
                            else -> Pages.META_DEBUT.getValue(if (cible != null) service.cle else plateforme)
                        },
                    )
                }
            },
        )
        }
    }
}

/**
 * X, second step: the X Chat access code (4 digits), sent with the
 * cookies in a single `login`. A single try: X locks X Chat after
 * a few wrong codes, so nothing is resent automatically.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun CodeXChat(cookies: Map<String, String>, fini: () -> Unit) {
    var code by remember { mutableStateOf("") }
    Scaffold(
        containerColor = P.ecran,
        topBar = {
            BarreHaut(
                navigationIcon = { IconButton(onClick = fini) { Icon(Icons.Filled.Close, t("Fermer")) } },
                title = { Text(t("Code d'accès X Chat")) },
                colors = barreCouleurs(),
            )
        },
    ) { marges ->
        Column(
            Modifier.fillMaxSize().padding(marges).defilementAvecOmbre().imePadding().padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Column(
                Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(
                    t("X chiffre tes messages privés. Pour que Jasette puisse les lire, entre le code d'accès (4 chiffres) choisi dans X Chat. Jasette ne le garde pas."),
                    color = P.texte, fontSize = 14.sp,
                )
                Text(t("X verrouille X Chat après quelques codes faux."), color = P.danger, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                OutlinedTextField(
                    code, { v -> code = v.filter { it.isDigit() }.take(4) },
                    label = { Text(t("Code d'accès")) },
                    singleLine = true,
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword),
                    shape = formeChamp,
                    colors = couleursChamp(),
                )
                Button(
                    onClick = {
                        Depot.connecterX(cookies, code)
                        fini()
                    },
                    enabled = code.length == 4,
                    shape = formeBouton,
                    colors = ButtonDefaults.buttonColors(containerColor = P.accentPlein, contentColor = P.surAccent),
                ) { Text(t("Continuer")) }
                Text(
                    t("Pas encore de code ? Active d'abord X Chat dans l'application X ou sur x.com/messages."),
                    color = P.textePale, fontSize = 13.sp,
                )
            }
        }
    }
}
