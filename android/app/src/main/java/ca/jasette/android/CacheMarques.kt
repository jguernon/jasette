package ca.jasette.android

import android.content.Context
import android.content.SharedPreferences
import android.util.Log
import androidx.compose.runtime.mutableStateMapOf
import org.json.JSONObject
import java.io.File
import java.security.MessageDigest

/**
 * The local cache of marked conversations (Head, favorites, pins): enough
 * to show them when their service is disconnected, not ready yet, or
 * removed by the server (absent from `auth ok`). Without it, these marks
 * stayed in [Marques] but disappeared from the screen.
 *
 * For each marked id: the name, the service (deduced from the id), the photo
 * (copied into the app's private files: the original, a bridge's
 * or from a server's cache, may be erased), the date and the preview.
 * Updated every time the conversation arrives from its service ([noter]),
 * kept in private preferences with commit(). An id that is no longer
 * marked leaves it ([synchroniser]). Everything happens on the main thread.
 */
object CacheMarques {
    private const val PREFS = "cache_marques"
    private const val CLE = "fiches"
    private var prefs: SharedPreferences? = null
    private var dossier: File? = null

    /** What we keep of a marked conversation. */
    data class Fiche(
        val id: String,
        val nom: String,
        val apercu: String,
        val deMoi: Boolean,
        val temps: Long,
        val groupe: Boolean,
        val couleur: String,
        val numero: String,
        /** The private copy of the photo, or "". */
        val avatar: String,
        /** The original path of the copied photo (to copy it again only if it changes). */
        val avatarSource: String,
    ) {
        fun json(): JSONObject = JSONObject().put("id", id).put("nom", nom).put("apercu", apercu)
            .put("de_moi", deMoi).put("temps", temps).put("groupe", groupe).put("couleur", couleur)
            .put("numero", numero).put("avatar", avatar).put("avatar_source", avatarSource)

        /** A conversation to show in place of the real one (read-only, never unread). */
        fun conv() = Conv(
            id = id, name = nom, preview = apercu, fromMe = deMoi, time = temps, unread = false,
            group = groupe, rcs = false, color = couleur, members = emptyList(), readOnly = false,
            archived = false, e2ee = false, number = numero,
        )

        companion object {
            fun de(o: JSONObject) = Fiche(
                id = o.chaine("id"), nom = o.chaine("nom"), apercu = o.chaine("apercu"),
                deMoi = o.optBoolean("de_moi"), temps = o.optLong("temps"), groupe = o.optBoolean("groupe"),
                couleur = o.chaine("couleur"), numero = o.chaine("numero"), avatar = o.chaine("avatar"),
                avatarSource = o.chaine("avatar_source"),
            )
        }
    }

    /** id → card, Compose state: the screen follows the changes. */
    val fiches = mutableStateMapOf<String, Fiche>()

    fun charger(ctx: Context) {
        val app = ctx.applicationContext
        val p = app.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        prefs = p
        dossier = File(app.filesDir, "marques-avatars")
        fiches.clear()
        try {
            val o = JSONObject(p.getString(CLE, "{}") ?: "{}")
            for (k in o.keys()) {
                val f = Fiche.de(o.getJSONObject(k))
                if (f.id.isNotEmpty()) fiches[f.id] = f
            }
        } catch (e: Exception) {
            Log.w("jasette", "cache des marques illisible : ignoré", e)
        }
        synchroniser()
    }

    /** commit(): writes immediately (like the marks themselves). */
    private fun garder() {
        val o = JSONObject()
        for ((k, f) in fiches) o.put(k, f.json())
        prefs?.edit()?.putString(CLE, o.toString())?.commit()
    }

    // A manually linked or edited phone contact also needs its Google number
    // when the local SMS provider takes over. Never cache a local SMS preview.
    private fun marque(id: String) = id in Marques.head || id in Marques.favoris || id in Marques.epingles ||
        (id.toLongOrNull() != null && (id in Marques.contactsPerso || Marques.personnes.any { id in it.convs }))

    internal val retours = mutableStateMapOf<String, String>()
    private var serveur: SharedPreferences? = null

    internal fun chargerRetours(ctx: Context) {
        val p = RelaisSms.prefs(ctx)
        serveur = p
        retours.clear()
        val o = runCatching { JSONObject(p.getString("retours_sms", "{}") ?: "{}") }.getOrNull() ?: return
        for (id in o.keys()) retours[id] = o.chaine(id)
    }

    internal fun empreinteNumero(n: String) = empreinte("tel:$n")

    /** Only device-local references for actual marks, discarded with the pairing.
     * They can restore a Google card, never authorize a relay or open an SMS. */
    private fun retenirRetours() {
        val p = serveur ?: return
        val ids = idsContacts().filter { it.startsWith("sms:") || SmsJson.threadDe(it) != null }
        if (ids.isEmpty() && retours.isEmpty()) return
        val resultat = retours.filterKeys { it in ids }.toMutableMap()
        if (Depot.smsActif) {
            for (id in ids) {
                val cible = Depot.filLocal(id)
                if (!Depot.estSms(cible)) continue
                val c = Depot.conv(cible) ?: continue
                val n = LiensSms.numero(c) ?: continue
                if (!Marques.estPrivee(cible) && !Marques.estEcartee(cible)) resultat[id] = empreinteNumero(n)
            }
        }
        if (resultat == retours.toMap()) return
        retours.clear()
        retours.putAll(resultat)
        p.edit().putString("retours_sms", JSONObject(resultat as Map<*, *>).toString()).apply()
    }

    private fun idsContacts() = marques() + Marques.personnes.flatMap { it.convs } + Marques.contactsPerso.keys +
        Marques.personnesRefus.flatMap { listOf(it.first, it.second) }

    /** All marked ids, without duplicates. */
    fun marques(): List<String> = (Marques.head + Marques.favoris + Marques.epingles).distinct()

    /** The stand-in conversation for a marked id, or null if it was never seen. */
    fun conv(id: String): Conv? = if (SmsJson.threadDe(id) != null) null else fiches[id]?.conv()

    /** An id's kept photo, if its copy still exists. */
    fun avatar(id: String): String? = fiches[id]?.avatar?.takeIf { it.isNotEmpty() && File(it).isFile }

    /**
     * The marks changed (here or by the server): ids that are no longer
     * marked leave the cache (and their photo is erased); those that just
     * became marked and whose conversation is loaded enter it.
     */
    fun synchroniser() {
        var change = false
        for (id in fiches.keys.toList()) {
            if (!marque(id)) {
                fiches.remove(id)?.avatar?.takeIf { it.isNotEmpty() }?.let { File(it).delete() }
                change = true
            }
        }
        for (id in idsContacts().distinct()) {
            if (!marque(id)) continue
            val c = Depot.conv(id) ?: Depot.fichesGoogle[id] ?: continue
            if (maj(c)) change = true
        }
        if (change) garder()
        retenirRetours()
    }

    /** Conversations just arrived (or changed): the marked ones are recorded. */
    fun noter(convs: Collection<Conv>) {
        var change = false
        for (c in convs) if (marque(c.id) && maj(c)) change = true
        if (change) garder()
        retenirRetours()
    }

    /** A conversation's photo just arrived. */
    fun noterAvatar(id: String) {
        if (!marque(id)) return
        val c = Depot.conv(id) ?: Depot.fichesGoogle[id] ?: return
        if (maj(c)) garder()
    }

    /** Updates [c]'s card; true if it changed. */
    private fun maj(c: Conv): Boolean {
        if (SmsJson.threadDe(c.id) != null) return false
        val avant = fiches[c.id]
        var avatar = avant?.avatar.orEmpty()
        var source = avant?.avatarSource.orEmpty()
        val photo = Depot.avatars[c.id]
        if (!photo.isNullOrEmpty() && (photo != source || avatar.isEmpty() || !File(avatar).isFile)) {
            copier(c.id, photo)?.let {
                avatar = it
                source = photo
            }
        }
        val f = Fiche(
            id = c.id,
            // An empty name (conversation not named yet) doesn't replace a known name.
            nom = c.name.ifEmpty { c.members.joinToString(", ") }.ifEmpty { avant?.nom.orEmpty() },
            apercu = if (c.id in Marques.head || c.id in Marques.favoris || c.id in Marques.epingles) c.preview else "", deMoi = c.fromMe,
            temps = if (c.time > 0) c.time else avant?.temps ?: 0L,
            groupe = c.group, couleur = c.color, numero = c.number.ifEmpty { LiensSms.numero(c) ?: avant?.numero.orEmpty() },
            avatar = avatar, avatarSource = source,
        )
        if (f == avant) return false
        fiches[c.id] = f
        return true
    }

    /** Copies photo [chemin] into the private files; the copy's path, or null. */
    private fun copier(id: String, chemin: String): String? {
        val d = dossier ?: return null
        return try {
            val src = File(chemin)
            if (!src.isFile) return null
            d.mkdirs()
            val dest = File(d, empreinte(id) + ".img")
            val tmp = File(d, empreinte(id) + ".tmp")
            src.copyTo(tmp, overwrite = true)
            if (!tmp.renameTo(dest)) {
                tmp.copyTo(dest, overwrite = true)
                tmp.delete()
            }
            // The image decoder keeps its images by path: the new photo must be reread.
            ca.jasette.android.ui.oublierImage(dest.path)
            dest.path
        } catch (e: Exception) {
            Log.w("jasette", "photo d'une marque : copie impossible", e)
            null
        }
    }

    private fun empreinte(id: String): String =
        MessageDigest.getInstance("SHA-1").digest(id.toByteArray()).joinToString("") { "%02x".format(it) }
}
