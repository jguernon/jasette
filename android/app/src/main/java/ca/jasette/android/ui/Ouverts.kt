package ca.jasette.android.ui

import android.annotation.SuppressLint
import android.content.Intent
import android.net.Uri
import android.webkit.CookieManager
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import ca.jasette.android.Depot
import ca.jasette.android.Etat
import ca.jasette.android.FormReseau
import ca.jasette.android.Ouverts
import ca.jasette.android.Service
import ca.jasette.android.t
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/*
 * Settings → Accounts: the login forms of the open-protocol bridges (IRC,
 * Matrix, Mastodon, XMPP, Zulip) and GroupMe's pasted token
 * (pont-irc/INTEGRATION.md §4, pont-slack/INTEGRATION.md §4). The fields are
 * those of each bridge's `login` (its main.go header). Nothing is kept here:
 * the bridge keeps what it needs (0600).
 *
 * [plateforme]: "" (the first login), "compte:nouveau" (one more account),
 * "compte:<id>" (signs in again to one), "jeton" (GroupMe), "reseau" (IRC, one
 * more network) or "reseau:<id>" (IRC, « Modifier »).
 */

/** Is this login screen one of these forms (rather than a web page)? */
fun formulaireOuvert(s: Service, plateforme: String): Boolean =
    s == Service.IRC || s == Service.MATRIX || s == Service.MASTODON || s == Service.XMPP || s == Service.ZULIP ||
        (s == Service.GROUPME && plateforme == "jeton")

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ConnexionOuverte(service: Service, plateforme: String, fini: () -> Unit) {
    val etat = Depot.etat(service)
    // Adding or editing an IRC network: the service is already connected.
    val ajoutReseau = service == Service.IRC && plateforme.startsWith("reseau")
    val dejaConnecte = remember { etat.associe }
    // One more account, or one to sign in to again: the form closes on its `paired`.
    val compte = plateforme.substringAfter("compte:", "").ifEmpty { null }
    val reussisAvant = remember { Ouverts.ajoutsReussis }
    DisposableEffect(plateforme) {
        Ouverts.ouvrirFormulaire(compte)
        onDispose { Ouverts.ouvrirFormulaire(null) }
    }
    LaunchedEffect(Ouverts.ajoutsReussis) { if (Ouverts.ajoutsReussis > reussisAvant) fini() }
    LaunchedEffect(etat) { if (etat.associe && !ajoutReseau && !dejaConnecte) fini() }
    // Mastodon and Matrix SSO: the web page takes the whole screen.
    var pageSso by remember { mutableStateOf<Pair<String, String>?>(null) }
    val autorisation = if (service == Service.MASTODON) Ouverts.mastodonAdresse else null
    var codeAMain by rememberSaveable { mutableStateOf(false) }

    val titre = when {
        ajoutReseau && plateforme.contains(':') -> t("Modifier le réseau")
        ajoutReseau -> t("Ajouter un réseau")
        compte == "nouveau" -> t("Ajouter un compte %s").replace("%s", service.court)
        else -> t("Connecter %s").replace("%s", service.court)
    }
    Scaffold(
        containerColor = P.ecran,
        topBar = {
            BarreHaut(
                navigationIcon = { IconButton(onClick = fini) { Icon(Icons.Filled.Close, t("Fermer")) } },
                title = { Text(titre, fontWeight = FontWeight.Bold) },
                colors = barreCouleurs(),
            )
        },
    ) { marges ->
        val sso = pageSso
        if (sso != null) {
            // Matrix: the homeserver's SSO page; its redirect gives a one-time token.
            Column(Modifier.fillMaxSize().padding(marges)) {
                PageWeb(sso.second, neuve = compte != null) { url ->
                    val jeton = Ouverts.jetonSso(url) ?: return@PageWeb false
                    pageSso = null
                    Ouverts.matrixSso(sso.first, jeton)
                    true
                }
            }
            return@Scaffold
        }
        if (autorisation != null && !codeAMain) {
            // Mastodon: the instance's authorization page; its native page gives the code.
            Column(Modifier.fillMaxSize().padding(marges)) {
                TextButton(onClick = { codeAMain = true }, modifier = Modifier.padding(horizontal = 8.dp)) {
                    Text(t("Coller le code à la place"), color = P.accent)
                }
                PageWeb(autorisation, neuve = compte != null) { url ->
                    val code = Ouverts.codeMastodon(url, autorisation) ?: return@PageWeb false
                    Ouverts.mastodonCode(code)
                    true
                }
            }
            return@Scaffold
        }
        Column(
            Modifier.fillMaxSize().padding(marges).defilementAvecOmbre().navigationBarsPadding().imePadding().padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Column(Modifier.widthIn(max = 520.dp).fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                when (service) {
                    Service.IRC -> FormIrc(plateforme.substringAfter(':', "").takeIf { plateforme.contains(':') }, fini)
                    Service.MATRIX -> FormMatrix { serveur, adresse -> pageSso = serveur to adresse }
                    Service.MASTODON -> FormMastodon(autorisation, codeAMain) { codeAMain = false }
                    Service.XMPP -> FormXmpp()
                    Service.ZULIP -> FormZulip()
                    else -> FormJetonGroupme()
                }
                if (if (compte != null) Ouverts.ajoutEnCours else etat == Etat.ASSOCIATION || etat == Etat.CONNEXION) {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.Center) { CircularProgressIndicator(color = P.accent) }
                }
                Depot.erreur?.let { Text(it, color = P.danger, fontSize = 14.sp) }
            }
        }
    }
}

/** A text field of these forms. */
@Composable
private fun Champ(
    valeur: String,
    changer: (String) -> Unit,
    libelle: String,
    secret: Boolean = false,
    clavier: KeyboardType = KeyboardType.Text,
) {
    OutlinedTextField(
        valeur, changer,
        label = { Text(libelle) },
        singleLine = true,
        visualTransformation = if (secret) PasswordVisualTransformation() else androidx.compose.ui.text.input.VisualTransformation.None,
        keyboardOptions = KeyboardOptions(keyboardType = if (secret) KeyboardType.Password else clavier, autoCorrectEnabled = false),
        shape = formeChamp,
        colors = couleursChamp(),
        modifier = Modifier.fillMaxWidth(),
    )
}

@Composable
private fun CarteForm(contenu: @Composable () -> Unit) {
    Column(
        Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) { contenu() }
}

@Composable
private fun Explication(texte: String) = Text(texte, color = P.texte, fontSize = 14.sp)

@Composable
private fun Note(texte: String) = Text(texte, color = P.textePale, fontSize = 12.sp)

@Composable
private fun Envoyer(texte: String, actif: Boolean, onClick: () -> Unit) {
    Button(
        onClick = onClick, enabled = actif, shape = formeBouton,
        colors = ButtonDefaults.buttonColors(containerColor = P.accentPlein, contentColor = P.surAccent),
    ) { Text(texte) }
}

/** A choice chip (preset network, Mastodon instance…). */
@Composable
private fun PuceChoix(texte: String, choisie: Boolean, onClick: () -> Unit) {
    Text(
        texte,
        color = if (choisie) P.surAccent else P.texteFort,
        fontSize = 14.sp,
        modifier = Modifier
            .let { if (choisie) it.carte(18.dp, fond = P.accentPlein, bord = P.accentPlein) else it.carte(18.dp) }
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 8.dp),
    )
}

// ---- IRC ----

/** « Ajouter un réseau » (pont-irc/main.go): preset or host/port/TLS, nicks, SASL, server password. [modifie]: the edited network's id. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun FormIrc(modifie: String?, fini: () -> Unit) {
    val existant = modifie?.let { id -> Ouverts.reseaux.firstOrNull { it.id == id } }
    val presetExistant = when {
        existant == null -> "libera"
        existant.preset.isNotEmpty() -> existant.preset
        existant.hote.equals("irc.libera.chat", true) -> "libera"
        existant.hote.equals("irc.oftc.net", true) -> "oftc"
        else -> ""
    }
    var preset by rememberSaveable { mutableStateOf(presetExistant) }
    var nom by rememberSaveable { mutableStateOf(existant?.nom.orEmpty()) }
    var hote by rememberSaveable { mutableStateOf(existant?.hote.orEmpty()) }
    var port by rememberSaveable { mutableStateOf(existant?.port?.takeIf { it > 0 }?.toString() ?: "6697") }
    var tls by rememberSaveable { mutableStateOf(existant?.tls ?: true) }
    var pseudo by rememberSaveable { mutableStateOf(existant?.pseudo.orEmpty()) }
    var pseudoAlt by rememberSaveable { mutableStateOf(existant?.pseudoAlt.orEmpty()) }
    var saslUtil by rememberSaveable { mutableStateOf("") }
    var saslMdp by remember { mutableStateOf("") }
    var mdpServeur by remember { mutableStateOf("") }
    CarteForm {
        Explication(t("IRC n'a pas de compte : choisis un réseau et un pseudo. Le compte NickServ (SASL) est facultatif, mais certains salons l'exigent."))
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            PuceChoix("Libera.Chat", preset == "libera") { preset = "libera" }
            PuceChoix("OFTC", preset == "oftc") { preset = "oftc" }
            PuceChoix(t("Autre"), preset == "") { preset = "" }
        }
        if (preset == "") {
            Champ(nom, { nom = it.take(60) }, t("Nom du réseau"))
            Champ(hote, { hote = it.trim().take(200) }, t("Serveur (hôte)"), clavier = KeyboardType.Uri)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box1 { Champ(port, { v -> port = v.filter { it.isDigit() }.take(5) }, t("Port"), clavier = KeyboardType.Number) }
                Spacer(Modifier.width(12.dp))
                Text("TLS", color = P.texteFort)
                Spacer(Modifier.width(8.dp))
                Interrupteur(tls) {
                    tls = it
                    if (port == "6697" && !it) port = "6667" else if (port == "6667" && it) port = "6697"
                }
            }
        }
        Champ(pseudo, { pseudo = it.trim().take(30) }, t("Pseudo"))
        Champ(pseudoAlt, { pseudoAlt = it.trim().take(30) }, t("Pseudo de rechange (facultatif)"))
        Champ(saslUtil, { saslUtil = it.trim().take(60) }, t("Compte NickServ / SASL (facultatif)"))
        Champ(saslMdp, { saslMdp = it.take(200) }, t("Mot de passe SASL"), secret = true)
        Champ(mdpServeur, { mdpServeur = it.take(200) }, t("Mot de passe du serveur (facultatif)"), secret = true)
        if (existant != null) Note(t("Les mots de passe ne sont jamais affichés : retape-les s'il y en a."))
        val portOk = port.toIntOrNull()?.let { it in 1..65535 } == true
        val ok = pseudo.isNotEmpty() && (preset.isNotEmpty() || (hote.contains('.') && portOk))
        Envoyer(if (existant != null) t("Enregistrer") else t("Se connecter"), ok) {
            val id = existant?.id ?: if (preset.isNotEmpty()) preset else FormReseau.idDe(nom.ifBlank { hote })
            Ouverts.ajouterReseau(
                FormReseau(preset, id, nom, hote, port.toIntOrNull() ?: 6697, tls, pseudo, pseudoAlt, saslUtil, saslMdp, mdpServeur),
            )
            // Another network (IRC already connected): its state shows in Settings.
            if (Depot.etat(Service.IRC).associe) fini()
        }
    }
    Note(t("Les mots de passe sont gardés par le pont IRC (IRC n'a pas de jeton)."))
}

@Composable
private fun androidx.compose.foundation.layout.RowScope.Box1(contenu: @Composable () -> Unit) {
    androidx.compose.foundation.layout.Box(Modifier.weight(1f)) { contenu() }
}

// ---- Matrix ----

/** Homeserver + user + password, or single sign-on ([sso]: the client API address and the SSO page). */
@Composable
private fun FormMatrix(sso: (String, String) -> Unit) {
    var serveur by rememberSaveable { mutableStateOf("matrix.org") }
    var utilisateur by rememberSaveable { mutableStateOf("") }
    var mdp by remember { mutableStateOf("") }
    var cherche by remember { mutableStateOf(false) }
    val portee = rememberCoroutineScope()
    CarteForm {
        Explication(t("Ton serveur d'accueil (homeserver), ton identifiant Matrix et ton mot de passe. Jasette devient un appareil de plus de ton compte."))
        Champ(serveur, { serveur = it.trim().take(200) }, t("Serveur d'accueil"), clavier = KeyboardType.Uri)
        Champ(utilisateur, { utilisateur = it.trim().take(200) }, t("Utilisateur (@toi:matrix.org)"))
        Champ(mdp, { mdp = it.take(500) }, t("Mot de passe"), secret = true)
        Envoyer(t("Se connecter"), utilisateur.isNotEmpty() && mdp.isNotEmpty() && (serveur.isNotEmpty() || utilisateur.contains(':'))) {
            Ouverts.matrixConnexion(serveur, utilisateur, mdp)
            mdp = ""
        }
        Text(t("Ton serveur passe par un fournisseur d'identité ?"), color = P.texte, fontSize = 14.sp)
        OutlinedButton(
            shape = formeBouton, enabled = serveur.isNotEmpty() && !cherche,
            onClick = {
                cherche = true
                portee.launch {
                    val base = withContext(Dispatchers.IO) { adresseMatrix(serveur) }
                    cherche = false
                    sso(base, base + "/_matrix/client/v3/login/sso/redirect?redirectUrl=" + Uri.encode(Ouverts.RETOUR_SSO))
                }
            },
        ) { Text(t("Se connecter avec SSO")) }
    }
    Note(t("Messages chiffrés : après la connexion, Jasette te demandera ta clé de récupération (Réglages > Comptes)."))
}

/** The homeserver's client API address (follows .well-known), like connexion/jasette-connexion-matrix.py. */
private fun adresseMatrix(serveur: String): String {
    val s = serveur.trim().trimEnd('/')
    if (s.startsWith("https://") || s.startsWith("http://")) return s
    val base = "https://$s"
    return runCatching {
        val c = java.net.URL("$base/.well-known/matrix/client").openConnection() as java.net.HttpURLConnection
        c.connectTimeout = 15000
        c.readTimeout = 15000
        try {
            val texte = c.inputStream.use { it.readBytes().take(65536).toByteArray().decodeToString() }
            org.json.JSONObject(texte).optJSONObject("m.homeserver")?.optString("base_url").orEmpty()
                .takeIf { it.startsWith("https://") }?.trimEnd('/')
        } finally {
            c.disconnect()
        }
    }.getOrNull() ?: base
}

// ---- Mastodon ----

/** The instance, then its authorization page (or, by hand, its code). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun FormMastodon(autorisation: String?, codeAMain: Boolean, retourPage: () -> Unit) {
    var instance by rememberSaveable { mutableStateOf("") }
    var code by remember { mutableStateOf("") }
    val ctx = LocalContext.current
    if (autorisation != null && codeAMain) {
        CarteForm {
            Explication(t("Ouvre cette adresse dans un navigateur, autorise Jasette, puis colle le code affiché."))
            SelectionContainer { Text(autorisation, color = P.accent, fontSize = 13.sp) }
            OutlinedButton(shape = formeBouton, onClick = {
                runCatching { ctx.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(autorisation))) }
            }) { Text(t("Ouvrir dans le navigateur")) }
            Champ(code, { code = it.trim().take(500) }, t("Code d'autorisation"))
            Envoyer(t("Continuer"), code.isNotEmpty()) {
                Ouverts.mastodonCode(code)
                code = ""
            }
            TextButton(onClick = retourPage) { Text(t("Revenir à la page"), color = P.accent) }
        }
        return
    }
    CarteForm {
        Explication(t("Ton instance Mastodon (ou compatible). Jasette n'affiche que tes messages privés."))
        Champ(instance, { instance = it.trim().take(200) }, t("Instance"), clavier = KeyboardType.Uri)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            for (i in listOf("mastodon.social", "mstdn.ca", "piaille.fr", "mastodon.online")) {
                PuceChoix(i, Ouverts.instanceDe(instance) == i) { instance = i }
            }
        }
        Envoyer(t("Continuer"), Ouverts.instanceDe(instance).contains('.')) { Ouverts.mastodonConnexion(instance) }
    }
    Note(t("Ton instance te demandera d'autoriser Jasette ; Jasette ne voit jamais ton mot de passe."))
}

// ---- XMPP ----

@Composable
private fun FormXmpp() {
    var jid by rememberSaveable { mutableStateOf("") }
    var mdp by remember { mutableStateOf("") }
    var avance by rememberSaveable { mutableStateOf(false) }
    var serveur by rememberSaveable { mutableStateOf("") }
    CarteForm {
        Explication(t("Ton adresse XMPP (Jabber) et ton mot de passe."))
        Champ(jid, { jid = it.trim().take(300) }, t("Adresse (toi@exemple.org)"), clavier = KeyboardType.Email)
        Champ(mdp, { mdp = it.take(500) }, t("Mot de passe"), secret = true)
        if (avance) {
            Champ(serveur, { serveur = it.trim().take(200) }, t("Serveur:port (facultatif)"), clavier = KeyboardType.Uri)
        } else {
            TextButton(onClick = { avance = true }) { Text(t("Avancé"), color = P.accent) }
        }
        Envoyer(t("Se connecter"), jid.contains('@') && mdp.isNotEmpty()) {
            Ouverts.xmppConnexion(jid, mdp, serveur)
            mdp = ""
        }
    }
    Note(t("XMPP n'a pas de jeton : le pont garde ton mot de passe, comme tout client XMPP. Les messages chiffrés OMEMO ne sont pas encore lisibles."))
}

// ---- Zulip ----

@Composable
private fun FormZulip() {
    var serveur by rememberSaveable { mutableStateOf("") }
    var email by rememberSaveable { mutableStateOf("") }
    var parCle by rememberSaveable { mutableStateOf(true) }
    var secret by remember { mutableStateOf("") }
    CarteForm {
        Explication(t("L'adresse de ton organisation Zulip, ton courriel, et ta clé API ou ton mot de passe."))
        Champ(serveur, { serveur = it.trim().take(300) }, t("Adresse du serveur (https://…)"), clavier = KeyboardType.Uri)
        Champ(email, { email = it.trim().take(300) }, t("Courriel"), clavier = KeyboardType.Email)
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(t("Avec une clé API"), color = P.texteFort, modifier = Modifier.weight(1f))
            Interrupteur(parCle) { parCle = it }
        }
        Champ(secret, { secret = it.take(500) }, if (parCle) t("Clé API") else t("Mot de passe"), secret = true)
        if (parCle) Note(t("Zulip : Paramètres personnels > Compte et confidentialité > Clé API."))
        else Note(t("Le mot de passe est échangé une fois contre une clé API ; il n'est jamais gardé."))
        Envoyer(t("Se connecter"), serveur.contains('.') && email.contains('@') && secret.isNotEmpty()) {
            Ouverts.zulipConnexion(serveur, email, secret, parCle)
            secret = ""
        }
    }
}

// ---- GroupMe ----

@Composable
private fun FormJetonGroupme() {
    var jeton by remember { mutableStateOf("") }
    CarteForm {
        Explication(t("Colle le jeton d'accès affiché sur dev.groupme.com (« Access Token », en haut à droite, après connexion). Ne le donne à personne : il ouvre ton compte."))
        Champ(jeton, { v -> jeton = v.trim().trim('"').take(200) }, t("Jeton GroupMe"), secret = true)
        Envoyer(t("Se connecter"), jeton.length >= 20 && jeton.none { it.isWhitespace() }) {
            Ouverts.groupmeJeton(jeton)
            jeton = ""
        }
    }
}

// ---- A web page (Mastodon authorization, Matrix SSO) ----

/**
 * A WebView on [adresse]; [surAdresse] sees each address the page goes to
 * and returns true when it caught what it waited for (the page then stops).
 * [neuve]: one more account, so the site must not find the first one's session.
 */
@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun PageWeb(adresse: String, neuve: Boolean = false, surAdresse: (String) -> Boolean) {
    val etat = remember { object { var vue: WebView? = null; var fini = false } }
    fun voir(url: String?): Boolean {
        if (etat.fini || url == null) return etat.fini
        if (surAdresse(url)) {
            etat.fini = true
            return true
        }
        return false
    }
    DisposableEffect(Unit) {
        onDispose {
            CookieManager.getInstance().flush()
            etat.vue?.destroy()
        }
    }
    AndroidView(
        modifier = Modifier.fillMaxSize(),
        factory = { ctx ->
            WebView(ctx).apply {
                etat.vue = this
                settings.javaScriptEnabled = true
                settings.domStorageEnabled = true
                CookieManager.getInstance().setAcceptCookie(true)
                if (neuve) oublierCookies(adresse)
                webViewClient = object : WebViewClient() {
                    override fun shouldOverrideUrlLoading(view: WebView?, request: WebResourceRequest?): Boolean =
                        voir(request?.url?.toString())
                    override fun onPageStarted(view: WebView?, url: String?, favicon: android.graphics.Bitmap?) {
                        if (voir(url)) view?.stopLoading()
                    }
                    override fun doUpdateVisitedHistory(view: WebView?, url: String?, reload: Boolean) {
                        voir(url)
                    }
                }
                loadUrl(adresse)
            }
        },
    )
}

/** Expires the cookies [adresse]'s site would get. */
private fun oublierCookies(adresse: String) {
    val m = CookieManager.getInstance()
    val hote = Uri.parse(adresse).host ?: return
    for (c in m.getCookie(adresse).orEmpty().split(';')) {
        val nom = c.substringBefore('=').trim()
        if (nom.isEmpty()) continue
        m.setCookie(adresse, "$nom=; Max-Age=0; Path=/; Secure")
        m.setCookie(adresse, "$nom=; Max-Age=0; Path=/; Secure; Domain=$hote")
    }
    m.flush()
}

// ---- Settings → Accounts: several accounts, IRC networks, Matrix recovery key ----

/**
 * The accounts of a service that can have several: one row each when there are
 * two or more, and « Ajouter un autre compte ». Nothing with an older bridge.
 */
@Composable
fun ComptesService(service: Service, connecter: (Service, String) -> Unit) {
    val l = Ouverts.comptes[service].orEmpty()
    if (l.isEmpty()) return
    var aRetirer by remember { mutableStateOf<ca.jasette.android.CompteServ?>(null) }
    Column(
        Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text(t("Comptes %s").replace("%s", nomCompte(service)), color = P.texteFort, fontWeight = FontWeight.SemiBold)
        for (c in l) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                PastilleEtat(c.etat)
                Spacer(Modifier.width(8.dp))
                Column(Modifier.weight(1f)) {
                    val nom = if (l.size > 1) c.libelle else if (service == Service.CLAUDE && c.nom == service.titre) t("IA") else c.nom.ifEmpty { c.adresse }
                    Text(nom, color = P.texteFort, fontSize = 15.sp)
                    Text(listOf(c.adresse.takeUnless { l.size > 1 }.orEmpty(), c.etat.texte).filter { it.isNotEmpty() }.joinToString(" · "), color = P.textePale, fontSize = 13.sp)
                }
                if (c.etat == Etat.NON_ASSOCIE) {
                    TextButton(onClick = { connecter(service, "compte:${c.id}") }) { Text(t("Reconnecter"), color = P.accent) }
                }
                // A single one: « Déconnecter » is on the service's own card (or on the server).
                if (l.size > 1) TextButton(onClick = { aRetirer = c }) { Text(t("Déconnecter"), color = P.danger) }
            }
        }
        OutlinedButton(shape = formeBouton, onClick = { connecter(service, "compte:nouveau") }) { Text(t("Ajouter un autre compte")) }
    }
    aRetirer?.let { c ->
        androidx.compose.material3.AlertDialog(
            onDismissRequest = { aRetirer = null },
            containerColor = P.menu,
            title = { Text(t("Déconnecter ce compte ?"), color = P.texteFort) },
            text = { Text(c.libelle, color = P.texte) },
            confirmButton = {
                TextButton(shape = formeBouton, onClick = {
                    aRetirer = null
                    Ouverts.deconnecterCompte(service, c.id)
                }) { Text(t("Déconnecter"), color = P.danger) }
            },
            dismissButton = { TextButton(shape = formeBouton, onClick = { aRetirer = null }) { Text(t("Annuler"), color = P.texte) } },
        )
    }
}


/** The IRC networks (`reseaux`): state dot, current nick, error; « Modifier » and « Retirer ». */
@Composable
fun ReseauxIrc(ajouter: () -> Unit, modifier: (String) -> Unit) {
    val l = Ouverts.reseaux
    var aRetirer by remember { mutableStateOf<String?>(null) }
    Column(
        Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text(t("Réseaux IRC"), color = P.texteFort, fontWeight = FontWeight.SemiBold)
        for (r in l) {
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    val e = when (r.etat) {
                        "connecte" -> Etat.PRET
                        "connexion" -> Etat.CONNEXION
                        else -> Etat.NON_ASSOCIE
                    }
                    PastilleEtat(e)
                    Spacer(Modifier.width(8.dp))
                    Column(Modifier.weight(1f)) {
                        Text(r.nom.ifEmpty { r.hote.ifEmpty { r.id } }, color = P.texteFort, fontSize = 15.sp)
                        Text(
                            r.pseudoActuel.ifEmpty { r.pseudo } + (if (r.hote.isNotEmpty()) " · ${r.hote}" else ""),
                            color = P.textePale, fontSize = 13.sp,
                        )
                    }
                    TextButton(onClick = { modifier(r.id) }) { Text(t("Modifier"), color = P.accent) }
                    TextButton(onClick = { aRetirer = r.id }) { Text(t("Retirer"), color = P.danger) }
                }
                if (r.erreur.isNotEmpty()) Text(t(r.erreur), color = P.danger, fontSize = 13.sp)
            }
        }
        OutlinedButton(shape = formeBouton, onClick = ajouter) { Text(t("Ajouter un réseau")) }
    }
    aRetirer?.let { id ->
        androidx.compose.material3.AlertDialog(
            onDismissRequest = { aRetirer = null },
            containerColor = P.menu,
            title = { Text(t("Retirer ce réseau ?"), color = P.texteFort) },
            text = { Text(t("Jasette le quitte et oublie ses salons et ses conversations."), color = P.texte) },
            confirmButton = {
                TextButton(shape = formeBouton, onClick = {
                    aRetirer = null
                    Ouverts.retirerReseau(id)
                }) { Text(t("Retirer"), color = P.danger) }
            },
            dismissButton = { TextButton(shape = formeBouton, onClick = { aRetirer = null }) { Text(t("Annuler"), color = P.texte) } },
        )
    }
}

/** Matrix, `chiffrement` needs_key: « Saisir la clé de récupération » → `cle_recuperation`. */
@Composable
fun CleMatrix() {
    var ouvert by rememberSaveable { mutableStateOf(false) }
    var cle by remember { mutableStateOf("") }
    Column(
        Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text(t("Messages chiffrés de Matrix"), color = P.texteFort, fontWeight = FontWeight.SemiBold)
        Text(
            t("Pour lire tes anciens messages chiffrés, entre la clé de récupération de ton compte (Element : Paramètres > Sécurité)."),
            color = P.texte, fontSize = 14.sp,
        )
        // Several accounts: the one the key is for.
        Ouverts.comptes[Service.MATRIX]?.takeIf { it.size > 1 }?.firstOrNull { it.besoinCle }?.let {
            Text(it.adresse.ifEmpty { it.nom }, color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
        }
        if (!ouvert) {
            BoutonAccent(t("Saisir la clé de récupération")) { ouvert = true }
        } else {
            Champ(cle, { cle = it.take(200) }, t("Clé de récupération"), secret = true)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Envoyer(t("Valider"), cle.isNotBlank() && !Ouverts.cleEnCours) {
                    Ouverts.cleRecuperation(cle)
                    cle = ""
                }
                if (Ouverts.cleEnCours) {
                    Spacer(Modifier.width(12.dp))
                    CircularProgressIndicator(Modifier.size(22.dp), color = P.accent)
                }
            }
        }
        Ouverts.cleErreur?.let { Text(t(it), color = P.danger, fontSize = 13.sp) }
    }
}
