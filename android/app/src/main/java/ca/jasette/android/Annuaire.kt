package ca.jasette.android

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import org.json.JSONObject

/*
 * The channel directory (pont-irc/SALONS.md): `serveurs_salons`,
 * `chercher_salons` → `salons`, `rejoindre_salon` → `salon_rejoint`,
 * `quitter_salon` → `salon_quitte`. Answers go to every client of a Jasette
 * server: only those carrying a `req` sent from here are taken. One
 * « Découvrir » sheet at a time (ui/Decouvrir.kt).
 */

/** A place one can search (`serveurs_salons` item): IRC network, Matrix server, XMPP MUC service, Zulip realm. */
data class LieuSalons(val id: String, val nom: String, val parDefaut: Boolean, val connecte: Boolean)

/** A `salons` item; [id] unprefixed (what `rejoindre_salon` takes). */
data class Salon(
    val id: String,
    val nom: String,
    val alias: String,
    val sujet: String,
    /** -1: unknown. */
    val membres: Int,
    val rejoint: Boolean,
    val besoinCle: Boolean,
    val surInvitation: Boolean,
    val parentNom: String,
) {
    companion object {
        fun de(o: JSONObject, prefixe: String) = Salon(
            id = o.chaine("id").removePrefix(prefixe),
            nom = o.chaine("name"),
            alias = o.chaine("alias"),
            sujet = o.chaine("topic"),
            membres = if (o.has("members")) o.optInt("members", -1) else -1,
            rejoint = o.optBoolean("joined"),
            besoinCle = o.optBoolean("needs_key"),
            surInvitation = o.optBoolean("invite_only"),
            parentNom = o.chaine("parent_name"),
        )
    }
}

/** A join that asks for a password (`cle_requise`): retried with it. */
data class DemandeCle(val id: String, val nom: String, val serveur: String, val titre: String)

object Annuaire {
    /** The open sheet's service, or null. */
    var service by mutableStateOf<Service?>(null)
        private set
    var lieux by mutableStateOf<List<LieuSalons>>(emptyList())
        private set
    /** The chosen place's id ("" : the bridge's default). */
    var lieu by mutableStateOf("")
    var resultats by mutableStateOf<List<Salon>>(emptyList())
        private set
    /** The `next` cursor ("" : no more pages). */
    var suivant by mutableStateOf("")
        private set
    var total by mutableStateOf(-1)
        private set
    var partiel by mutableStateOf(false)
        private set
    /** A search is running (its first page, or « Plus »). */
    var cherche by mutableStateOf(false)
        private set
    var erreur by mutableStateOf<String?>(null)
        private set
    var demandeCle by mutableStateOf<DemandeCle?>(null)
        private set
    /** Joins and leaves in progress, by unprefixed id / conversation id. */
    var enCours by mutableStateOf<Set<String>>(emptySet())
        private set
    /** Conversation id (prefixed) to open, set by `salon_rejoint`. */
    var aOuvrir by mutableStateOf<String?>(null)

    private var seq = 0
    /** What each `req` sent from here was: "lieux", "chercher", "rejoindre:<id>", "quitter:<conv>". */
    private val requetes = HashMap<String, String>()
    private var reqRecherche = ""
    private var requete = ""

    private fun req(nature: String): String {
        seq++
        val r = "jasette-annuaire-$seq"
        requetes[r] = nature
        if (requetes.size > 200) requetes.keys.take(100).forEach { requetes.remove(it) }
        return r
    }

    fun ouvrir(s: Service) {
        service = s
        lieux = emptyList()
        lieu = ""
        resultats = emptyList()
        suivant = ""
        total = -1
        partiel = false
        erreur = null
        demandeCle = null
        requete = ""
        reqRecherche = ""
        if (s.rechercheSalons) Depot.commande(s, JSONObject().put("cmd", "serveurs_salons").put("req", req("lieux")))
    }

    fun fermer() {
        service = null
        demandeCle = null
        cherche = false
    }

    /** A search ([plus]: the next page of the same search). */
    fun chercher(texte: String, plus: Boolean = false) {
        val s = service ?: return
        if (!s.rechercheSalons || (plus && suivant.isEmpty())) return
        requete = texte.trim()
        // Telegram has no « most populated » list: nothing to ask without a query.
        if (s == Service.TELEGRAM && requete.length < 2) {
            reqRecherche = ""
            cherche = false
            erreur = null
            resultats = emptyList()
            suivant = ""
            return
        }
        val r = req("chercher")
        reqRecherche = r
        cherche = true
        erreur = null
        if (!plus) {
            resultats = emptyList()
            suivant = ""
        }
        val o = JSONObject().put("cmd", "chercher_salons").put("text", requete).put("limit", 50)
            .put("cursor", if (plus) suivant else "").put("req", r)
        if (lieu.isNotEmpty()) o.put("server", lieu)
        Depot.commande(s, o)
    }

    /** Joins a found channel ([id]) or one typed by name ([nom], in the chosen place). */
    fun rejoindre(id: String = "", nom: String = "", motDePasse: String = "") {
        val s = service ?: return
        val o = JSONObject().put("cmd", "rejoindre_salon")
        val cle = id.ifEmpty { "nom:" + nom.trim() }
        if (id.isNotEmpty()) {
            o.put("id", id)
        } else {
            if (nom.isBlank()) return
            o.put("name", nom.trim())
            if (lieu.isNotEmpty()) o.put("server", lieu)
        }
        if (motDePasse.isNotEmpty()) o.put("password", motDePasse)
        o.put("req", req("rejoindre:$cle"))
        demandeCle = null
        erreur = null
        enCours = enCours + cle
        Depot.commande(s, o)
    }

    /** The password prompt closed without trying. */
    fun annulerCle() {
        demandeCle = null
    }

    /** « Quitter le salon » ([conv]: prefixed conversation or parent id, Zulip `z:s12`). */
    fun quitter(conv: String) {
        val s = Service.de(conv)
        val brut = conv.removePrefix(s.prefixe)
        enCours = enCours + brut
        Depot.commande(s, JSONObject().put("cmd", "quitter_salon").put("conv", brut).put("req", req("quitter:$brut")))
    }

    /** The answers (ids already prefixed by Depot). True: a directory event (ours or another client's). */
    fun recevoir(v: JSONObject, s: Service): Boolean {
        val ev = v.chaine("ev")
        val r = v.chaine("req")
        val nature = requetes[r]
        when (ev) {
            "serveurs_salons" -> {
                if (nature != "lieux" || service != s) return true
                requetes.remove(r)
                val items = v.optJSONArray("items")
                lieux = (0 until (items?.length() ?: 0)).mapNotNull { items!!.optJSONObject(it) }.map {
                    LieuSalons(it.chaine("id").removePrefix(s.prefixe), it.chaine("name"), it.optBoolean("default"), it.optBoolean("connected", true))
                }
                if (lieu.isEmpty() || lieux.none { it.id == lieu }) lieu = (lieux.firstOrNull { it.parDefaut } ?: lieux.firstOrNull())?.id ?: ""
                return true
            }
            "salons" -> {
                if (r != reqRecherche || service != s) return true
                requetes.remove(r)
                cherche = false
                val items = v.optJSONArray("items")
                val nouveaux = (0 until (items?.length() ?: 0)).mapNotNull { items!!.optJSONObject(it) }.map { Salon.de(it, s.prefixe) }
                resultats = (resultats + nouveaux).distinctBy { it.id }
                suivant = v.chaine("next")
                total = if (v.has("total")) v.optInt("total", -1) else -1
                partiel = v.optBoolean("partial")
                return true
            }
            "salon_rejoint" -> {
                if (nature == null) return true
                requetes.remove(r)
                val cle = nature.removePrefix("rejoindre:")
                enCours = enCours - cle
                val conv = v.chaine("conv")
                resultats = resultats.map { if (it.id == cle || it.id == v.chaine("id")) it.copy(rejoint = true) else it }
                // Zulip: the stream (s12) has no conversation of its own: its topics open from the Groups tab.
                if (conv.isNotEmpty() && Depot.conv(conv) != null) aOuvrir = conv
                return true
            }
            "salon_quitte" -> {
                if (nature == null) return true
                requetes.remove(r)
                val conv = v.chaine("conv").removePrefix(s.prefixe)
                enCours = enCours - nature.removePrefix("quitter:")
                resultats = resultats.map { if (it.id == conv) it.copy(rejoint = false) else it }
                return true
            }
            "error" -> {
                val ou = v.chaine("where")
                if (ou !in OU) return false
                if (nature == null) return true
                requetes.remove(r)
                val code = v.chaine("code")
                val attente = v.optInt("wait", 0)
                // FLOOD_WAIT: « Telegram demande d'attendre N s ».
                fun texte() = if (code == "limite" && attente > 0) {
                    t("%s demande d'attendre %d s.").replace("%s", s.court).replace("%d", "$attente")
                } else {
                    texteErreur(code, v.chaine("text"))
                }
                when {
                    nature == "lieux" -> {
                        if (code == "non_pris_en_charge") erreur = texteErreur(code, v.chaine("text"))
                    }
                    nature == "chercher" -> {
                        if (r == reqRecherche) {
                            cherche = false
                            erreur = texte()
                        }
                    }
                    nature.startsWith("rejoindre:") -> {
                        val cle = nature.removePrefix("rejoindre:")
                        enCours = enCours - cle
                        if (code == "cle_requise") {
                            val salon = resultats.firstOrNull { it.id == cle }
                            demandeCle = if (cle.startsWith("nom:")) {
                                DemandeCle("", cle.removePrefix("nom:"), lieu, cle.removePrefix("nom:"))
                            } else {
                                DemandeCle(cle, "", "", salon?.nom ?: cle)
                            }
                        }
                        erreur = texte()
                    }
                    nature.startsWith("quitter:") -> {
                        enCours = enCours - nature.removePrefix("quitter:")
                        Depot.erreur = "${s.court} : ${texte()}"
                    }
                }
                return true
            }
        }
        return false
    }

    private val OU = setOf("serveurs_salons", "chercher_salons", "rejoindre_salon", "quitter_salon")

    /** The French reference text of each error code (SALONS.md §4), translated by [texteErreur]. */
    val CODES: Map<String, String> = mapOf(
        "introuvable" to "Salon introuvable.",
        "sur_invitation" to "Ce salon est sur invitation seulement.",
        "banni" to "Tu es banni de ce salon.",
        "inscription_requise" to "Ce réseau exige un pseudo enregistré (NickServ).",
        "cle_requise" to "Ce salon demande un mot de passe.",
        "complet" to "Ce salon est plein.",
        "limite" to "Trop de salons ou de demandes : réessaie plus tard.",
        "non_connecte" to "Pas connecté à ce serveur.",
        "refuse" to "Refusé par le serveur.",
        "non_pris_en_charge" to "Ce service n'a pas de salons publics.",
        "demande_envoyee" to "Demande envoyée : un administrateur doit l'accepter.",
        "lien_invalide" to "Ce lien d'invitation est expiré ou invalide.",
    )

    /**
     * An error in the UI language: the code's text; the bridge's own (French)
     * text is added for « refusé » or an unknown code, and in French.
     */
    fun texteErreur(code: String, texte: String): String {
        val connu = CODES[code] ?: return texte.ifEmpty { t("Erreur") }.let { t(it) }
        return when {
            texte.isEmpty() -> t(connu)
            code == "refuse" -> "${t(connu)} ($texte)"
            else -> t(connu)
        }
    }
}
