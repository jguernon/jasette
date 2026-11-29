package ca.jasette.android

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject

/*
 * « Autres serveurs » (Other servers): besides the main Jasette server (or
 * this device), extra servers paired the same way (§3 of PROTOCOLE.md), each
 * serving the services the user routes to it (e.g. iMessage from a Mac).
 *
 * - each service is served by exactly one connection: the extra server that
 *   has it in its routes and still advertises it, otherwise the main server
 *   (or this device's bridge);
 * - the marks (§5.5) live on the main server only: the extra servers'
 *   `marques` frames are ignored and nothing is ever sent to them;
 * - one ConnexionServeur per server, each reconnecting on its own.
 *
 * The routing logic is kept in pure functions ([Routage]) for the unit tests.
 */

/** An extra server: its credentials, its name, what it offers, what it serves here. */
data class AutreServeur(
    val config: ConfigServeur,
    /** Display name (default: the address's host). */
    val nom: String,
    /** The services (keys) it advertised at its last `auth ok`. */
    val offerts: List<String>,
    /** The services (keys) the user routes to it. */
    val routes: List<String>,
    /** Just paired, its services not known yet: the routes get pre-checked at its first `auth ok`. */
    val nouveau: Boolean = false,
) {
    /** Its identity: the pinned certificate fingerprint (a server is paired once). */
    val id get() = config.empreinte

    fun json(): JSONObject = JSONObject()
        .put("adresse", config.adresse).put("empreinte", config.empreinte)
        .put("jeton", config.jeton).put("nom_appareil", config.nomAppareil)
        .put("nom", nom).put("offerts", JSONArray(offerts)).put("routes", JSONArray(routes))
        .put("nouveau", nouveau)

    companion object {
        private const val PREFS = "serveurs_autres"
        private const val CLE = "liste"

        fun de(o: JSONObject): AutreServeur? {
            val adresse = o.optString("adresse")
            val empreinte = o.optString("empreinte")
            val jeton = o.optString("jeton")
            if (adresse.isEmpty() || empreinte.length != 64 || jeton.isEmpty()) return null
            fun liste(k: String) = o.optJSONArray(k)?.let { a -> (0 until a.length()).map { a.optString(it) }.filter { it.isNotEmpty() } }
                ?: emptyList()
            return AutreServeur(
                ConfigServeur(adresse, empreinte, jeton, o.optString("nom_appareil")),
                o.optString("nom").ifEmpty { Routage.nomParDefaut(adresse) },
                liste("offerts"),
                liste("routes"),
                o.optBoolean("nouveau"),
            )
        }

        /** The list as kept (a JSON array); an unreadable entry is skipped. */
        fun lireJson(texte: String): List<AutreServeur> = try {
            val a = JSONArray(texte)
            (0 until a.length()).mapNotNull { i -> a.optJSONObject(i)?.let { de(it) } }.distinctBy { it.id }
        } catch (_: Exception) {
            emptyList()
        }

        fun ecrireJson(l: List<AutreServeur>): String = JSONArray(l.map { it.json() }).toString()

        /** Kept like the main server's config: app private preferences (MODE_PRIVATE). */
        fun lire(ctx: Context): List<AutreServeur> =
            lireJson(ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString(CLE, "[]") ?: "[]")

        fun garder(ctx: Context, l: List<AutreServeur>) {
            val e = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
            if (l.isEmpty()) e.clear() else e.putString(CLE, ecrireJson(l))
            e.commit()
        }
    }
}

/** An extra server's link, for its card: connected, or the error keeping it down (null: connecting). */
data class EtatLien(val connecte: Boolean, val erreur: String?)

/** Which connection serves what (pure functions). */
object Routage {
    /** The extra server serving [s] (routed to it and still advertised), or null: main server / this device. */
    fun serveurDe(s: Service, autres: List<AutreServeur>): AutreServeur? =
        autres.firstOrNull { s.cle in it.routes && s.cle in it.offerts }

    /** The extra server serving the conversation [id] (by its prefix), or null. */
    fun serveurDeConv(id: String, autres: List<AutreServeur>): AutreServeur? = serveurDe(Service.de(id), autres)

    /**
     * « Utiliser ce serveur pour [cle] »: checked on [id], it is unchecked on
     * the others (a service goes to one extra server at most).
     */
    fun router(autres: List<AutreServeur>, id: String, cle: String, oui: Boolean): List<AutreServeur> = autres.map { a ->
        if (a.id == id && oui) a.copy(routes = if (cle in a.routes) a.routes else a.routes + cle)
        else if (cle in a.routes && (a.id == id || oui)) a.copy(routes = a.routes - cle)
        else a
    }

    /**
     * A newly paired server: the services it advertises that the main server
     * (or this device, [principaux]) doesn't offer and no other extra server
     * serves yet are pre-checked. Unknown keys are left out.
     */
    fun routesInitiales(offerts: List<String>, principaux: List<String>, autres: List<AutreServeur>): List<String> =
        offerts.distinct().filter { c -> Service.deCle(c) != null && c !in principaux && autres.none { c in it.routes } }

    /** The services to show: those of the main server ([base]) plus those served by extra servers, in order. */
    fun servicesVisibles(base: List<Service>, autres: List<AutreServeur>): List<Service> =
        Service.entries.filter { it in base || serveurDe(it, autres) != null }

    /** The services an extra server's card can route: the known ones it advertises. */
    fun routables(a: AutreServeur): List<Service> = Service.entries.filter { it.cle in a.offerts }

    /** The default display name: the address's host. */
    fun nomParDefaut(adresse: String): String = try {
        hotePort(adresse).first
    } catch (_: Exception) {
        adresse.trim()
    }
}
