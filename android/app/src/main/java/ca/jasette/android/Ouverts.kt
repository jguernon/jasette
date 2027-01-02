package ca.jasette.android

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import org.json.JSONArray
import org.json.JSONObject

/*
 * The bridges added after iMessage (pont-slack/INTEGRATION.md,
 * pont-irc/INTEGRATION.md): their logins and the events only they send
 * (`reseaux` for IRC, `chiffrement` and `cle_recuperation` for Matrix,
 * Mastodon's OAuth `login_step`). The channel directory is in Annuaire.kt.
 * Commands go through Depot.commande(service, …) with unprefixed ids.
 */

/** An IRC network of the `reseaux` event (never a password). */
data class ReseauIrc(
    val id: String,
    val nom: String,
    val hote: String,
    val port: Int,
    val tls: Boolean,
    val pseudo: String,
    val pseudoActuel: String,
    val pseudoAlt: String,
    val sasl: Boolean,
    /** "connexion", "connecte", "deconnecte" or "erreur". */
    val etat: String,
    val erreur: String,
    /** The preset it came from ("libera", "oftc"), or "". */
    val preset: String = "",
) {
    companion object {
        fun de(o: JSONObject, prefixe: String) = ReseauIrc(
            id = o.chaine("id").removePrefix(prefixe),
            nom = o.chaine("name"),
            hote = o.chaine("host"),
            port = o.optInt("port"),
            tls = o.optBoolean("tls", true),
            pseudo = o.chaine("nick"),
            pseudoActuel = o.chaine("current_nick"),
            pseudoAlt = o.chaine("alt_nick"),
            sasl = o.optBoolean("sasl"),
            etat = o.chaine("state"),
            erreur = o.chaine("error"),
            preset = o.chaine("preset"),
        )
    }
}

/** A network as typed in the « Ajouter un réseau » form (pont-irc/main.go: `reseau`). */
data class FormReseau(
    /** "libera", "oftc" or "" (Autre: [hote], [port], [tls]). */
    val preset: String,
    val id: String,
    val nom: String,
    val hote: String,
    val port: Int,
    val tls: Boolean,
    val pseudo: String,
    val pseudoAlt: String,
    val saslUtilisateur: String,
    val saslMotDePasse: String,
    val motDePasseServeur: String,
) {
    fun json(): JSONObject {
        val o = JSONObject().put("id", id).put("nick", pseudo.trim())
        if (preset.isNotEmpty()) {
            o.put("preset", preset)
        } else {
            o.put("host", hote.trim()).put("port", port).put("tls", tls)
            if (nom.isNotBlank()) o.put("name", nom.trim())
        }
        if (pseudoAlt.isNotBlank()) o.put("alt_nick", pseudoAlt.trim())
        if (saslUtilisateur.isNotBlank() && saslMotDePasse.isNotEmpty()) {
            o.put("sasl_user", saslUtilisateur.trim()).put("sasl_password", saslMotDePasse)
        }
        if (motDePasseServeur.isNotEmpty()) o.put("server_password", motDePasseServeur)
        return o
    }

    companion object {
        /** A network id from its name or host: lowercase letters and digits (« irc.example.org » → « irc-example-org »). */
        fun idDe(texte: String): String =
            plier(texte).replace(Regex("[^a-z0-9]+"), "-").trim('-').take(32).ifEmpty { "reseau" }
    }
}

/** One account of a service that can have several (Matrix, Mastodon, XMPP, Zulip). */
data class CompteServ(val id: String, val nom: String, val adresse: String, val etat: Etat, val besoinCle: Boolean, val rang: String = id) {
    val libelle get() = "$rang - ${adresse.trim().ifEmpty { nom.trim().ifEmpty { t("Compte") } }}"

    companion object {
        /** The items of the `comptes` event, their ids already prefixed or not. */
        fun lire(v: JSONObject, prefixe: String): List<CompteServ> {
            val items = v.optJSONArray("items") ?: return emptyList()
            return (0 until items.length()).mapNotNull { items.optJSONObject(it) }.map {
                CompteServ(
                    id = it.chaine("id").removePrefix(prefixe),
                    nom = it.chaine("name"),
                    adresse = it.chaine("address"),
                    etat = Etat.de(it.chaine("state"), Etat.NON_ASSOCIE),
                    besoinCle = it.optBoolean("needs_key"),
                )
            }.filter { it.id.toIntOrNull()?.let { n -> n > 0 && n.toString() == it.id } == true }.distinctBy { it.id }.mapIndexed { index, compte ->
                // Presentation only: keep the original bridge id for every command.
                compte.copy(rang = (index + 1).toString())
            }
        }
    }
}

object Ouverts {
    // ---- Several accounts (PROTOCOLE.md « Several accounts ») ----

    /** The known accounts of each service. Absent: a bridge from before, which has only one. */
    val comptes = mutableStateMapOf<Service, List<CompteServ>>()

    fun profils(s: Service) = comptes[s].orEmpty().takeIf { it.size > 1 }.orEmpty()
    fun numeros(s: Service): List<String?> = profils(s).map { it.id }.ifEmpty { listOf(null) }
    fun rang(s: Service, compte: String?): String? =
        if (compte == null) null else profils(s).firstOrNull { it.id == compte }?.rang
    fun nomFil(id: String, nom: String): String {
        val s = Service.de(id)
        if (profils(s).isEmpty()) return nom
        return rang(s, numeroCompte(id))?.let { "$nom ($it)" } ?: nom
    }

    /** The open form adds an account (« nouveau ») or signs in again to one (its id); null: the first login. */
    var versCompte: String? = null
    /** Waiting for the answer to that login. */
    var ajoutEnCours by mutableStateOf(false)
        private set
    /** Goes up when that login succeeded: the form closes. */
    var ajoutsReussis by mutableStateOf(0)
        private set

    fun ouvrirFormulaire(compte: String?) {
        versCompte = compte
        ajoutEnCours = false
        if (compte != null) {
            Depot.erreur = null
            mastodonAdresse = null
        }
    }

    private fun connexion(service: Service, o: JSONObject) {
        versCompte?.let {
            o.put("compte", it)
            ajoutEnCours = true
        }
        Depot.commande(service, o)
    }

    /** The accounts that can write with this service: null alone when there is nothing to choose. */
    fun comptesPour(service: Service): List<CompteServ?> {
        val l = comptes[service].orEmpty().filter { it.etat != Etat.NON_ASSOCIE }
        return if (l.size > 1) l else listOf(null)
    }

    /** [adresse] as seen by that account (« 2~@jo:matrix.org »; the first has no mark). */
    fun adressePour(c: CompteServ?, adresse: String): String =
        adresseDuProfil(c?.id, adresse)

    fun adresseDuService(service: Service, numero: String?, adresse: String) =
        adresseDuProfil(numero ?: comptes[service]?.singleOrNull()?.id, adresse)

    fun adresseDuProfil(numero: String?, adresse: String) =
        if (numero == null || numero == "1") adresse else "$numero~$adresse"

    fun deconnecterCompte(service: Service, id: String) {
        Depot.commande(service, JSONObject().put("cmd", "unpair").put("compte", id))
    }

    // ---- IRC ----

    /** The IRC networks (`reseaux` event). */
    var reseaux by mutableStateOf<List<ReseauIrc>>(emptyList())
        private set

    /** The first network (`login`) or another one (`ajouter_reseau`); « Modifier » sends the same id. */
    fun ajouterReseau(f: FormReseau) {
        Depot.erreur = null
        val premier = !Depot.etat(Service.IRC).associe
        val cmd = if (premier) "login" else "ajouter_reseau"
        Depot.commande(Service.IRC, JSONObject().put("cmd", cmd).put("reseau", f.json()))
    }

    fun retirerReseau(id: String) {
        Depot.commande(Service.IRC, JSONObject().put("cmd", "retirer_reseau").put("id", id))
    }

    fun demanderReseaux() {
        Depot.commande(Service.IRC, JSONObject().put("cmd", "reseaux"))
    }

    // ---- Matrix ----

    /** `chiffrement`: the recovery key is still needed. */
    var matrixBesoinCle by mutableStateOf(false)
        private set
    var matrixVerifie by mutableStateOf(false)
        private set
    /** A `cle_recuperation` sent, waiting for its answer. */
    var cleEnCours by mutableStateOf(false)
        private set
    var cleErreur by mutableStateOf<String?>(null)
        private set

    fun matrixConnexion(serveur: String, utilisateur: String, motDePasse: String) {
        Depot.erreur = null
        val o = JSONObject().put("cmd", "login").put("user", utilisateur.trim()).put("password", motDePasse)
        if (serveur.isNotBlank()) o.put("server", serveur.trim())
        connexion(Service.MATRIX, o)
    }

    /** Single sign-on: the one-time token caught by the SSO page (ui/Ouverts.kt). */
    fun matrixSso(serveur: String, jeton: String) {
        Depot.erreur = null
        connexion(Service.MATRIX, JSONObject().put("cmd", "login").put("server", serveur).put("login_token", jeton))
    }

    fun cleRecuperation(cle: String) {
        val c = cle.trim()
        if (c.isEmpty()) return
        cleEnCours = true
        cleErreur = null
        Depot.commande(Service.MATRIX, JSONObject().put("cmd", "cle_recuperation").put("key", c))
    }

    // ---- Mastodon ----

    /** The authorization page given by `login_step` (step "oauth"), until the code is sent. */
    var mastodonAdresse by mutableStateOf<String?>(null)
        private set

    fun mastodonConnexion(instance: String) {
        Depot.erreur = null
        mastodonAdresse = null
        connexion(Service.MASTODON, JSONObject().put("cmd", "login").put("server", instanceDe(instance)))
    }

    fun mastodonCode(code: String) {
        val c = code.trim()
        if (c.isEmpty()) return
        Depot.erreur = null
        mastodonAdresse = null
        connexion(Service.MASTODON, JSONObject().put("cmd", "login_code").put("code", c))
    }

    /** « https://mastodon.social/ » or « @jo@mastodon.social » → « mastodon.social ». */
    fun instanceDe(texte: String): String {
        var s = texte.trim().removePrefix("https://").removePrefix("http://")
        if (s.count { it == '@' } >= 1 && !s.contains('/')) s = s.substringAfterLast('@')
        return s.substringBefore('/').lowercase()
    }

    /**
     * The out-of-band code if [url] is the instance's native page
     * (`https://<hôte>/oauth/authorize/native?code=…`, the host of [autorisation]
     * only), like connexion/jasette-connexion-mastodon.py.
     */
    fun codeMastodon(url: String, autorisation: String): String? {
        val u = runCatching { java.net.URI(url) }.getOrNull() ?: return null
        val a = runCatching { java.net.URI(autorisation) }.getOrNull() ?: return null
        if (u.scheme != "https" || u.host == null || !u.host.equals(a.host, ignoreCase = true)) return null
        if (u.path?.trimEnd('/') != "/oauth/authorize/native") return null
        return parametre(u.rawQuery, "code")
    }

    // ---- Matrix SSO ----

    /** Where the SSO page sends back (never loaded), as connexion/jasette-connexion-matrix.py. */
    const val RETOUR_SSO = "http://localhost/jasette-matrix-sso"

    /** The `loginToken` of the SSO redirect, if [url] is it. */
    fun jetonSso(url: String): String? =
        if (!url.startsWith(RETOUR_SSO)) null else parametre(runCatching { java.net.URI(url).rawQuery }.getOrNull(), "loginToken")

    /** A query parameter, decoded; null if absent or empty. */
    fun parametre(requete: String?, nom: String): String? {
        if (requete == null) return null
        for (p in requete.split('&')) {
            val i = p.indexOf('=')
            if (i <= 0) continue
            if (p.substring(0, i) == nom) {
                return runCatching { java.net.URLDecoder.decode(p.substring(i + 1), "UTF-8") }.getOrNull()?.takeIf { it.isNotEmpty() }
            }
        }
        return null
    }

    // ---- XMPP, Zulip, GroupMe ----

    fun xmppConnexion(jid: String, motDePasse: String, serveur: String) {
        Depot.erreur = null
        val o = JSONObject().put("cmd", "login").put("jid", jid.trim()).put("password", motDePasse)
        if (serveur.isNotBlank()) o.put("server", serveur.trim())
        connexion(Service.XMPP, o)
    }

    /** Zulip: the API key, or the password (exchanged once by the bridge for a key, never kept). */
    fun zulipConnexion(serveur: String, email: String, secret: String, parCle: Boolean) {
        Depot.erreur = null
        var s = serveur.trim().trimEnd('/')
        if (!s.startsWith("https://")) s = "https://" + s.removePrefix("http://")
        val o = JSONObject().put("cmd", "login").put("server", s).put("email", email.trim())
        o.put(if (parCle) "api_key" else "password", if (parCle) secret.trim() else secret)
        connexion(Service.ZULIP, o)
    }

    /** GroupMe: the token pasted from dev.groupme.com (« Access Token »). */
    fun groupmeJeton(jeton: String) {
        Depot.erreur = null
        Depot.commande(Service.GROUPME, JSONObject().put("cmd", "login").put("token", jeton.trim()))
    }

    /** Slack: the d cookie(s) and the workspaces read in the web window (pont-slack/main.go). */
    fun slackConnexion(cookies: Map<String, String>, equipes: JSONArray, agent: String) {
        val c = HashMap(cookies)
        c["jasette_equipes"] = equipes.toString()
        c["jasette_user_agent"] = agent
        Depot.connecterMeta(Service.SLACK, c, "slack")
    }

    // ---- « Nouveau message »: an address typed as is ----

    private val MATRIX_ID = Regex("^@[^:\\s]+:[^\\s]+$")
    private val FEDIVERS = Regex("^@[^@\\s]+@[^@\\s]+\\.[^@\\s]+$")
    private val JID = Regex("^[^@\\s/]+@[^@\\s/]+\\.[^@\\s/]+$")
    private val IRC_NICK = Regex("^[^/\\s]+/[^/\\s]+$")

    /**
     * The services that can open a conversation with [texte] typed as an
     * address (`new` resolves it): Matrix `@jo:matrix.org`, Mastodon
     * `@jo@mastodon.social`, XMPP `jo@example.org`, Zulip an email, IRC
     * `libera/nick` (or `libera/#channel`, which joins it).
     */
    fun adressesDirectes(texte: String): List<Service> {
        val q = texte.trim()
        if (q.length < 3) return emptyList()
        val l = ArrayList<Service>()
        if (IRC_NICK.matches(q)) l.add(Service.IRC)
        if (MATRIX_ID.matches(q)) l.add(Service.MATRIX)
        if (FEDIVERS.matches(q)) l.add(Service.MASTODON)
        if (JID.matches(q)) {
            l.add(Service.XMPP)
            l.add(Service.ZULIP)
        }
        return l
    }

    // ---- The events ----

    /**
     * An event from one of these bridges (ids already prefixed). True: handled
     * here (Depot does nothing more with it).
     */
    fun recevoir(v: JSONObject, service: Service): Boolean {
        if (Annuaire.recevoir(v, service)) return true
        when (v.chaine("ev")) {
            "state" -> {
                if (v.chaine("state") == "unpaired") oublier(service)
                return false
            }
            "comptes" -> {
                comptes[service] = CompteServ.lire(v, service.prefixe)
                return true
            }
            "paired" -> if (ajoutEnCours && versCompte != null) {
                ajoutEnCours = false
                versCompte = null
                mastodonAdresse = null
                ajoutsReussis++
                return true
            }
            "reseaux" -> if (service == Service.IRC) {
                val items = v.optJSONArray("items") ?: JSONArray()
                reseaux = (0 until items.length()).mapNotNull { items.optJSONObject(it) }.map { ReseauIrc.de(it, service.prefixe) }
                return true
            }
            "chiffrement" -> if (service == Service.MATRIX) {
                matrixBesoinCle = v.optBoolean("needs_key")
                matrixVerifie = v.optBoolean("verified")
                return true
            }
            "cle_recuperation" -> if (service == Service.MATRIX) {
                cleEnCours = false
                if (v.optBoolean("ok")) {
                    cleErreur = null
                    matrixBesoinCle = false
                    matrixVerifie = true
                } else {
                    cleErreur = v.chaine("error").ifEmpty { "Clé refusée" }
                }
                return true
            }
            "login_step" -> if (service == Service.MASTODON) {
                ajoutEnCours = false
                if (v.chaine("step") == "oauth") mastodonAdresse = v.chaine("url").takeIf { it.startsWith("https://") }
                return true
            }
            // Answers that need nothing here (IRC members, XMPP roster).
            "membres", "contacts" -> return true
            "error" -> {
                if (v.chaine("where") == "cle_recuperation") {
                    cleEnCours = false
                    cleErreur = v.chaine("text").ifEmpty { "Clé refusée" }
                    return true
                }
                if (v.chaine("where").startsWith("login")) {
                    ajoutEnCours = false
                    if (service == Service.MASTODON) mastodonAdresse = null
                }
            }
        }
        return false
    }

    /** The service was disconnected: its specific state goes. */
    fun oublier(service: Service) {
        when (service) {
            Service.IRC -> reseaux = emptyList()
            Service.MATRIX -> {
                matrixBesoinCle = false
                matrixVerifie = false
                cleEnCours = false
                cleErreur = null
            }
            Service.MASTODON -> mastodonAdresse = null
            else -> {}
        }
    }
}
