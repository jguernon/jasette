package ca.jasette.android

import android.Manifest
import android.app.Activity
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.database.ContentObserver
import android.database.Cursor
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.ContactsContract
import android.provider.Telephony
import android.telephony.SmsManager
import android.util.Log
import android.webkit.MimeTypeMap
import androidx.core.content.ContextCompat
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.util.concurrent.Executors

/**
 * « SMS du téléphone » (phone SMS): Google Messages replaced by the
 * device's own SMS and MMS (`Telephony.Sms` and
 * `Telephony.Mms` providers), without a Google account. It speaks the same protocol as the
 * Go bridges (one JSON command, one JSON news item; serveur/PROTOCOLE.md):
 * the list, the thread, the notifications and the Private list can't tell the
 * difference. The ids are described in [SmsJson].
 *
 * - Reading: one conversation per thread (`thread_id`); names come from the
 *   phone's contacts (PhoneLookup), otherwise the number.
 * - New items: a ContentObserver on content://mms-sms/ (not only
 *   SMS_RECEIVED); each change rereads the recent messages and emits
 *   `conversation` then `message` for what is new or has changed.
 * - Sending: SmsManager.sendMultipartTextMessage, to the thread's address (not
 *   groups). When Jasette is not the default SMS app, Android normally
 *   writes the sent message to the provider itself (API 19+), but some
 *   phones don't: if, a few seconds after "sent",
 *   no row matches it, Jasette keeps its own copy (in memory and
 *   in filesDir/sms/envoyes.json) and shows it in the thread. These copies are
 *   then only visible in Jasette, not in the Messages app.
 * - One-to-one MMS photos and short videos via the default SIM.
 * - RCS ("chat") messages don't go through these providers: they
 *   stay in Google's Messages app.
 * - As default, persist sends and read state. Device deletion requires a separate local confirmation.
 *
 * All the work is done on a single thread ([travail]); nothing personal
 * (number, text) is written to the logs.
 */
class PontSms(ctx: Context, private val surNouvelle: (JSONObject) -> Unit, private val exigeRole: Boolean = true) : Pont {
    override val nom = "sms"
    private val appli = ctx.applicationContext
    private val cr = appli.contentResolver
    private val travail = Executors.newSingleThreadExecutor { r -> Thread(r, "pont-sms") }
    private val principal = Handler(Looper.getMainLooper())
    @Volatile private var arrete = false
    private var observateur: ContentObserver? = null
    private var recepteur: BroadcastReceiver? = null

    // ---- State, touched only on the [travail] thread ----

    /** message id → signature (type and status) already seen. */
    private val vus = HashMap<String, String>()
    /** SMS row id → tmp_id of the Jasette send it represents. */
    private val tmpDe = HashMap<String, String>()
    private val envois = LinkedHashMap<String, Envoi>()
    private val noms = HashMap<String, String>()
    private val adresses = HashMap<Long, String>()
    private val lus = appli.getSharedPreferences("sms_lus", Context.MODE_PRIVATE)
    private val fichierLocaux = File(appli.filesDir, "sms/envoyes.json")
    /** Sends kept by Jasette: `Msg` (JSON) with the "thread" field. */
    private val locaux = ArrayList<JSONObject>()

    private class Envoi(
        val tmp: String, val thread: Long, val texte: String, val temps: Long, val parts: Int,
        var recus: Int = 0, var echec: Boolean = false, var ligne: String? = null,
    )

    private val relire = Runnable { executer { changement() } }

    init {
        executer { demarrer() }
    }

    private fun executer(f: () -> Unit) {
        if (arrete) return
        try {
            travail.execute {
                if (arrete || (exigeRole && !RoleSms.actif(appli))) return@execute
                try {
                    f()
                } catch (e: Exception) {
                    Log.w("jasette-sms", "erreur : ${e.javaClass.simpleName} ${e.message?.take(120)}")
                }
            }
        } catch (_: Exception) {
        }
    }

    private fun emettre(v: JSONObject) {
        if (!arrete) surNouvelle(v)
    }

    private fun etat(s: String) = emettre(JSONObject().put("ev", "state").put("state", s))

    private fun erreur(ou: String, texte: String) = emettre(JSONObject().put("ev", "error").put("where", ou).put("text", texte))

    private fun permis(p: String) = appli.checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED

    private fun demarrer() {
        etat("connecting")
        if (!permis(Manifest.permission.READ_SMS)) {
            etat("unpaired")
            erreur("sms", "SMS : l'accès aux messages texte n'est pas accordé. Touche « Utiliser les SMS du téléphone » pour le redonner.")
            return
        }
        lireLocaux()
        principal.post {
            if (arrete) return@post
            val o = object : ContentObserver(principal) {
                override fun onChange(selfChange: Boolean) = planifier(700)
            }
            try {
                cr.registerContentObserver(Uri.parse("content://mms-sms/"), true, o)
                observateur = o
            } catch (e: Exception) {
                Log.w("jasette-sms", "observateur : ${e.message}")
            }
            if (exigeRole) return@post // Manifest callbacks persist multipart results across process death.
            val r = object : BroadcastReceiver() {
                override fun onReceive(c: Context, i: Intent) {
                    val tmp = i.getStringExtra(EXTRA_TMP) ?: return
                    val ok = resultCode == Activity.RESULT_OK
                    executer { partieEnvoyee(tmp, ok) }
                }
            }
            ContextCompat.registerReceiver(appli, r, IntentFilter(ACTION_ENVOYE), ContextCompat.RECEIVER_NOT_EXPORTED)
            recepteur = r
        }
        // What already exists isn't "new": nothing is emitted on the first pass.
        scanner(emettre = false)
        etat("ready")
    }

    /** A change in content://mms-sms/: reread after [attente] ms (bursts are grouped). */
    private fun planifier(attente: Long) {
        if (arrete) return
        principal.removeCallbacks(relire)
        principal.postDelayed(relire, attente)
    }

    override fun envoyer(commande: JSONObject) {
        val c = JSONObject(commande.toString())
        executer { traiter(c) }
    }

    override fun vivant(): Boolean = !arrete

    override fun arreter() {
        if (arrete) return
        arrete = true
        principal.removeCallbacks(relire)
        principal.post {
            observateur?.let { runCatching { cr.unregisterContentObserver(it) } }
            observateur = null
            recepteur?.let { runCatching { appli.unregisterReceiver(it) } }
            recepteur = null
        }
        travail.shutdown()
    }

    // ---- Commands ----

    private fun traiter(c: JSONObject) {
        when (c.chaine("cmd")) {
            "conversations" -> {
                if (c.chaine("folder") == "archive") {
                    // No archives in the SMS provider (Jasette's go through Marques).
                    emettre(JSONObject().put("ev", "conversations").put("folder", "archive").put("items", JSONArray()))
                } else {
                    emettre(JSONObject().put("ev", "conversations").put("items", JSONArray(listeConvs(c.optInt("count", 50)))))
                }
            }
            "messages" -> messages(c.chaine("conv"), c.optInt("count", 60), c.optLong("before_time"))
            "send" -> envoyerSms(c.chaine("conv"), c.chaine("text"), c.chaine("tmp_id"), c.chaine("reaction_to"))
            "send_media" -> {
                try {
                    val thread = requireNotNull(SmsJson.threadDe(c.chaine("conv")))
                    val numero = requireNotNull(destinatairesDe(thread).singleOrNull()?.let(RelaisSms::numero))
                    envoyerMms(c, numero, File(c.chaine("path"))) {
                        adresses.clear()
                        destinatairesDe(thread).singleOrNull()?.let(RelaisSms::numero) == numero
                    }
                } catch (e: Exception) {
                    emettre(JSONObject().put("ev", "sent").put("ok", false).put("tmp_id", c.chaine("tmp_id")))
                    erreur("send_media", (e as? EnvoiMms.Refus)?.raison ?: t("Envoi du MMS impossible. Vérifie la carte SIM et l’appli SMS par défaut."))
                }
            }
            "download" -> telecharger(c.chaine("media_id"), c.chaine("mime"))
            "read" -> marquerLu(c.chaine("conv"))
            "search" -> chercher(c.chaine("text"))
            "new" -> nouvelleConv(c.chaine("number"))
            "delete" -> {
                erreur("delete", "Supprimer : seulement dans l'app SMS par défaut")
                emettre(JSONObject().put("ev", "conversations").put("items", JSONArray(listeConvs(50))))
            }
            // Nothing to do: no account, no typing state or archives on the SMS side.
            else -> {}
        }
    }

    // ---- Reading ----

    private fun requete(uri: Uri, colonnes: Array<String>?, selection: String?, args: Array<String>?, tri: String?): Cursor? =
        try {
            cr.query(uri, colonnes, selection, args, tri)
        } catch (e: Exception) {
            Log.w("jasette-sms", "requête ${uri.authority}${uri.path} : ${e.javaClass.simpleName}")
            null
        }

    private fun Cursor.chaine(col: String): String {
        val i = getColumnIndex(col)
        return if (i < 0 || isNull(i)) "" else getString(i) ?: ""
    }

    private fun Cursor.long(col: String): Long {
        val i = getColumnIndex(col)
        return if (i < 0 || isNull(i)) 0 else getLong(i)
    }

    private fun Cursor.entier(col: String, defaut: Int = 0): Int {
        val i = getColumnIndex(col)
        return if (i < 0 || isNull(i)) defaut else getInt(i)
    }

    private val uriFils = Uri.parse("content://mms-sms/conversations?simple=true")

    /** The threads, most recent first. */
    private fun listeConvs(count: Int): List<JSONObject> {
        val max = count.coerceAtLeast(250) // Match the relay window, including older favorites.
        val sortie = ArrayList<JSONObject>()
        requete(uriFils, null, null, null, "date DESC")?.use { c ->
            while (c.moveToNext() && sortie.size < max) {
                if (c.getColumnIndex("message_count") >= 0 && c.long("message_count") == 0L) continue
                convDe(c.long("_id"), c.chaine("recipient_ids"), c.entier("read", 1) == 0)?.let { sortie.add(it) }
            }
        }
        return sortie
    }

    /** The thread [thread], even empty (new conversation), or null if it doesn't exist. */
    private fun convPour(thread: Long): JSONObject? {
        requete(uriFils, null, "_id=?", arrayOf(thread.toString()), null)?.use { c ->
            if (c.moveToFirst()) return convDe(thread, c.chaine("recipient_ids"), c.entier("read", 1) == 0)
        }
        return null
    }

    private fun adressesDe(recipientIds: String): List<String> =
        recipientIds.split(' ').mapNotNull { it.trim().toLongOrNull() }.mapNotNull { adresse(it) }

    private fun destinatairesDe(thread: Long): List<String> {
        requete(uriFils, arrayOf("_id", "recipient_ids"), "_id=?", arrayOf(thread.toString()), null)?.use { c ->
            if (c.moveToFirst()) return adressesDe(c.chaine("recipient_ids"))
        }
        return emptyList()
    }

    private fun convDe(thread: Long, recipientIds: String, nonLuSysteme: Boolean): JSONObject? {
        val adr = adressesDe(recipientIds)
        val d = dernier(thread)
        val lu = lus.getLong(thread.toString(), 0)
        val temps = d?.temps ?: 0L
        val nonLu = nonLuSysteme && d != null && !d.deMoi && d.temps > lu
        return SmsJson.conv(thread, adr, adr.map { nomDe(it) }, d?.apercu.orEmpty(), d?.deMoi ?: false, temps, nonLu)
    }

    private class Dernier(val apercu: String, val deMoi: Boolean, val temps: Long)

    /** A thread's last message (SMS, MMS, or send kept by Jasette). */
    private fun dernier(thread: Long): Dernier? {
        var d: Dernier? = null
        requete(
            Telephony.Sms.CONTENT_URI, arrayOf("_id", "body", "date", "type"),
            "thread_id=? AND type<>3", arrayOf(thread.toString()), "date DESC",
        )?.use { c ->
            if (c.moveToFirst()) d = Dernier(c.chaine("body"), SmsJson.smsDeMoi(c.entier("type")), c.long("date"))
        }
        requete(
            Telephony.Mms.CONTENT_URI, arrayOf("_id", "date", "msg_box"),
            "thread_id=? AND msg_box<>3", arrayOf(thread.toString()), "date DESC",
        )?.use { c ->
            if (c.moveToFirst()) {
                val temps = c.long("date") * 1000
                if (d == null || temps > d.temps) {
                    val m = lireMms(c.long("_id"), thread, c.long("date"), c.entier("msg_box"), avecAdresse = false)
                    d = Dernier(SmsJson.apercuMms(m), SmsJson.mmsDeMoi(m.boite), temps)
                }
            }
        }
        for (l in locaux) {
            if (l.optLong("thread") != thread) continue
            val temps = l.optLong("time")
            if (d == null || temps > d.temps) d = Dernier(l.optString("text"), true, temps)
        }
        return d
    }

    private fun lireSms(c: Cursor) = LigneSms(
        id = c.long("_id"), thread = c.long("thread_id"), adresse = c.chaine("address"), corps = c.chaine("body"),
        date = c.long("date"), type = c.entier("type"), statut = c.entier("status", -1),
    )

    private val colonnesSms = arrayOf("_id", "thread_id", "address", "body", "date", "type", "status")
    private val colonnesMms = arrayOf("_id", "thread_id", "date", "msg_box")

    /** An MMS: its parts (text, attachments) and, if received, its sender. */
    private fun lireMms(id: Long, thread: Long, dateSec: Long, boite: Int, avecAdresse: Boolean = true): LigneMms {
        val textes = ArrayList<String>()
        val pieces = ArrayList<PieceMms>()
        requete(Uri.parse("content://mms/$id/part"), arrayOf("_id", "ct", "text", "name", "cl"), null, null, null)?.use { c ->
            while (c.moveToNext()) {
                val mime = c.chaine("ct").lowercase()
                when {
                    mime == "application/smil" -> {}
                    mime == "text/plain" -> c.chaine("text").let { if (it.isNotEmpty()) textes.add(it) }
                    mime.isNotEmpty() -> pieces.add(PieceMms(c.long("_id"), mime, c.chaine("name").ifEmpty { c.chaine("cl") }))
                }
            }
        }
        var de = ""
        if (avecAdresse && boite == 1) {
            // 137: the "From" address (PduHeaders.FROM).
            requete(Uri.parse("content://mms/$id/addr"), arrayOf("address", "type"), "type=137", null, null)?.use { c ->
                if (c.moveToFirst()) de = c.chaine("address")
            }
        }
        return LigneMms(id, thread, dateSec, boite, de, textes.joinToString("\n"), pieces)
    }

    /** A recipient's address (canonical_addresses table), kept in memory. */
    private fun adresse(id: Long): String? {
        adresses[id]?.let { return it }
        requete(Uri.parse("content://mms-sms/canonical-address/$id"), null, null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                val a = c.chaine("address")
                if (a.isNotEmpty()) {
                    adresses[id] = a
                    return a
                }
            }
        }
        return null
    }

    /** A number's name among the phone's contacts (if allowed), otherwise the number. */
    private fun nomDe(adresse: String): String {
        if (adresse.isEmpty()) return ""
        noms[adresse]?.let { return it }
        var nom = adresse
        if (permis(Manifest.permission.READ_CONTACTS)) {
            val uri = Uri.withAppendedPath(ContactsContract.PhoneLookup.CONTENT_FILTER_URI, Uri.encode(adresse))
            requete(uri, arrayOf(ContactsContract.PhoneLookup.DISPLAY_NAME), null, null, null)?.use { c ->
                if (c.moveToFirst()) c.chaine(ContactsContract.PhoneLookup.DISPLAY_NAME).let { if (it.isNotEmpty()) nom = it }
            }
        }
        noms[adresse] = nom
        return nom
    }

    /** `messages`: the [count] last messages of the thread (before [avant], in ms, if > 0), oldest to newest. */
    private fun messages(conv: String, count: Int, avant: Long) {
        emettre(historique(conv, count, avant))
    }

    private fun historique(conv: String, count: Int, avant: Long, distant: Boolean = false): JSONObject {
        val thread = SmsJson.threadDe(conv)
        if (thread == null) {
            return JSONObject().put("ev", "messages").put("conv", conv).put("items", JSONArray()).put("more", false)
        }
        val n = count.coerceIn(1, 500)
        val lignes = ArrayList<Pair<Long, () -> JSONObject?>>()
        val smsVus = ArrayList<LigneSms>()
        var sel = "thread_id=? AND type<>3"
        var args = arrayOf(thread.toString())
        if (avant > 0) {
            sel += " AND date<?"
            args += avant.toString()
        }
        val curseurSms = requete(Telephony.Sms.CONTENT_URI, colonnesSms, sel, args, "date DESC")
        curseurSms?.use { c ->
            while (c.moveToNext() && smsVus.size <= n) {
                val l = lireSms(c)
                smsVus.add(l)
                lignes.add(l.date to { SmsJson.msgSms(l, nomDe(l.adresse)) })
            }
        }
        var selM = "thread_id=? AND msg_box<>3"
        var argsM = arrayOf(thread.toString())
        if (avant > 0) {
            selM += " AND date<?"
            argsM += (avant / 1000).toString()
        }
        var nMms = 0
        val curseurMms = requete(Telephony.Mms.CONTENT_URI, colonnesMms, selM, argsM, "date DESC")
        curseurMms?.use { c ->
            while (c.moveToNext() && nMms <= n) {
                nMms++
                val id = c.long("_id")
                val date = c.long("date")
                val boite = c.entier("msg_box")
                lignes.add(date * 1000 to {
                    val m = lireMms(id, thread, date, boite)
                    SmsJson.msgMms(m, nomDe(m.de))
                })
            }
        }
        lignes.sortByDescending { it.first }
        val plus = lignes.size > n
        val gardees = lignes.take(n)
        val debut = if (plus) gardees.lastOrNull()?.first ?: 0L else 0L
        val items = ArrayList<JSONObject>()
        for ((_, f) in gardees) f()?.let { items.add(it) }
        // Sends kept by Jasette in the same period (those Android ended up writing are dropped).
        if (!distant) nettoyerLocaux(thread, smsVus)
        if (!distant) for (l in locaux) {
            if (l.optLong("thread") != thread) continue
            val t = l.optLong("time")
            if (t >= debut && (avant <= 0 || t < avant)) items.add(JSONObject(l.toString()).apply { remove("thread") })
        }
        items.sortBy { it.optLong("time") }
        val v = JSONObject().put("ev", "messages").put("conv", conv).put("items", JSONArray(items)).put("more", plus)
        // A failed query must never be treated as proof that a message was deleted.
        v.put("sms_snapshot", curseurSms != null && curseurMms != null)
        if (avant > 0) v.put("older", true)
        return v
    }

    // ---- New items (observer) ----

    /** Rereads recent messages; emits what is new or changed, otherwise the list (read elsewhere, deleted…). */
    private fun changement() {
        if (!scanner(emettre = true)) {
            relais?.let { runCatching { it.liste(100) } }
            emettre(JSONObject().put("ev", "conversations").put("items", JSONArray(listeConvs(50))))
        }
    }

    /**
     * The 40 most recent SMS and 20 MMS (by _id): those whose signature
     * changed since the last pass. Returns true if something was emitted.
     */
    private fun scanner(emettre: Boolean): Boolean {
        val nouveaux = ArrayList<JSONObject>()
        val fils = LinkedHashSet<Long>()
        requete(Telephony.Sms.CONTENT_URI, colonnesSms, "type<>3", null, "_id DESC")?.use { c ->
            var i = 0
            while (c.moveToNext() && i++ < 40) {
                val l = lireSms(c)
                val id = SmsJson.idSms(l.id)
                val sig = SmsJson.signatureSms(l)
                if (vus[id] == sig) continue
                vus[id] = sig
                if (!emettre) continue
                val m = SmsJson.msgSms(l, nomDe(l.adresse)) ?: continue
                if (SmsJson.smsDeMoi(l.type)) associerEnvoi(id, l)?.let { m.put("tmp_id", it) }
                nouveaux.add(m)
                relais?.let { runCatching { it.changement(l, m) } }
                fils.add(l.thread)
                // Android wrote this send: Jasette's copy is no longer needed.
                nettoyerLocaux(l.thread, listOf(l))
            }
        }
        requete(Telephony.Mms.CONTENT_URI, colonnesMms, "msg_box<>3", null, "_id DESC")?.use { c ->
            var i = 0
            while (c.moveToNext() && i++ < 20) {
                val idMms = c.long("_id")
                val boite = c.entier("msg_box")
                val id = SmsJson.idMms(idMms)
                val sig = "$boite"
                if (vus[id] == sig) continue
                vus[id] = sig
                if (!emettre) continue
                val thread = c.long("thread_id")
                val l = lireMms(idMms, thread, c.long("date"), boite)
                val m = SmsJson.msgMms(l, nomDe(l.de)) ?: continue
                tmpDe[id]?.let { m.put("tmp_id", it) }
                relais?.let { runCatching { it.changementMms(l, m) } }
                nouveaux.add(m)
                fils.add(thread)
            }
        }
        // Keep only the recent ones: forget everything, then reread the recent ones without emitting anything.
        if (vus.size > 2000) {
            vus.clear()
            scanner(emettre = false)
        }
        if (nouveaux.isEmpty()) return false
        // The conversation first (a new thread must exist for the notification), then the messages.
        for (f in fils) convPour(f)?.let { emettre(JSONObject().put("ev", "conversation").put("item", it)) }
        nouveaux.sortBy { it.optLong("time") }
        for (m in nouveaux) emettre(JSONObject().put("ev", "message").put("item", m))
        return true
    }

    // The phone remains the source of truth. The normal provider observer
    // supplies live changes. Remote reads never open a chat on the phone.
    @Volatile private var relais: Relais? = null

    internal fun couperRelais() { relais = null }

    internal fun ouvrirRelais(cle: String, cx: ConnexionServeur, publier: (JSONObject) -> Unit) {
        if (exigeRole) relais = Relais(cle, cx, publier)
    }

    internal fun commandeRelais(cmd: JSONObject) {
        val r = relais ?: return
        executer {
            if (!r.actif()) return@executer
            try {
                r.traiter(cmd)
            } catch (e: Exception) {
                if (cmd.chaine("cmd") == "download") {
                    r.transmettre(JSONObject().put("ev", "media").put("media_id", cmd.chaine("media_id")))
                    return@executer
                }
                if (cmd.chaine("cmd") in setOf("send", "send_media")) r.accuse(cmd.chaine("tmp_id"), false)
                r.transmettre(JSONObject().put("ev", "error").put("where", cmd.chaine("cmd"))
                    .put("text", (e as? EnvoiMms.Refus)?.raison ?: "Commande SMS/MMS refusée ou téléphone indisponible"))
            }
        }
    }

    private inner class Relais(val cle: String, val cx: ConnexionServeur, val publier: (JSONObject) -> Unit) {
        fun actif() = relais === this && !arrete && exigeRole && RoleSms.actif(appli) && RelaisSms.cle(appli) == cle

        fun transmettre(ev: JSONObject) {
            if (actif() && ev.toString().toByteArray().size < 3_900_000) publier(ev)
        }

        fun accuse(tmp: String, ok: Boolean) =
            transmettre(JSONObject().put("ev", "sent").put("tmp_id", tmp).put("ok", ok))

        private fun adresseFil(thread: Long): String? = destinatairesDe(thread).singleOrNull()?.takeIf { it.isNotBlank() }
        private fun id(thread: Long, adresse: String) = RelaisSms.id(cle, thread, adresse)

        private fun fiche(thread: Long, adresse: String, l: LigneSms?, nonLu: Boolean): JSONObject {
            val nom = nomDe(adresse)
            return JSONObject().put("id", id(thread, adresse)).put("name", nom.ifEmpty { adresse })
                .put("number", adresse).put("time", l?.date ?: System.currentTimeMillis())
                .put("preview", l?.corps.orEmpty().take(512)).put("from_me", l != null && SmsJson.smsDeMoi(l.type))
                .put("unread", nonLu).put("read_only", RelaisSms.numero(adresse) == null)
        }

        fun liste(count: Int) {
            val items = JSONArray()
            for (c in listeConvs(count)) {
                if (items.length() >= count.coerceIn(100, 250)) break
                val thread = SmsJson.threadDe(c.chaine("id")) ?: continue
                val adresse = adresseFil(thread) ?: continue
                if (c.optBoolean("group")) continue
                items.put(c.put("id", id(thread, adresse)).put("read_only", RelaisSms.numero(adresse) == null)
                    .put("preview", c.chaine("preview").take(512)))
            }
            transmettre(JSONObject().put("ev", "conversations").put("items", items))
        }

        fun changement(l: LigneSms, m: JSONObject) {
            if (!actif()) return
            val adresse = adresseFil(l.thread) ?: return
            val fiche = fiche(l.thread, adresse, l, l.type == 1)
            transmettre(JSONObject().put("ev", "conversation").put("item", fiche))
            val item = JSONObject(m.toString()).put("conv", fiche.getString("id"))
            transmettre(JSONObject().put("ev", "message").put("item", item))
        }

        // Bind each attachment to the phone, recipient, message and part.
        private fun distant(m: JSONObject, conv: String): JSONObject {
            val msg = JSONObject(m.toString()).put("conv", conv)
            tmpDe[msg.chaine("id")]?.let { msg.put("tmp_id", it) }
            val pieces = msg.optJSONArray("attachments") ?: return msg
            val liste = JSONArray()
            for (i in 0 until minOf(32, pieces.length())) {
                val p = pieces.getJSONObject(i)
                val part = SmsJson.pieceDe(p.chaine("media_id")) ?: continue
                if (p.chaine("mime") !in EnvoiMms.types) continue
                val mid = msg.chaine("id").removePrefix("mms.")
                liste.put(p.put("media_id", "$conv.$mid.$part"))
            }
            return msg.put("attachments", liste)
        }

        fun changementMms(l: LigneMms, m: JSONObject) {
            if (!actif()) return
            val adresse = adresseFil(l.thread) ?: return
            val conv = id(l.thread, adresse)
            val fiche = convPour(l.thread) ?: return
            transmettre(JSONObject().put("ev", "conversation").put("item", fiche.put("id", conv)))
            transmettre(JSONObject().put("ev", "message").put("item", distant(m, conv)))
        }

        private fun page(conv: String, thread: Long, count: Int, avant: Long) {
            val v = historique(SmsJson.idConv(thread), count.coerceIn(1, 100), avant, distant = true)
            val lignes = v.getJSONArray("items")
            val items = mutableListOf<JSONObject>()
            var taille = 0
            for (i in lignes.length() - 1 downTo 0) {
                val m = distant(lignes.getJSONObject(i), conv)
                taille += m.toString().toByteArray().size
                if (taille > 3_500_000) { v.put("more", true); break }
                items.add(m)
            }
            transmettre(v.put("conv", conv).put("items", JSONArray(items.asReversed())))
        }

        private fun piece(media: String) {
            val morceaux = media.split('.')
            require(morceaux.size == 4)
            val thread = requireNotNull(SmsJson.threadDe(morceaux[0]))
            val mid = morceaux[2].toLong()
            val part = morceaux[3].toLong()
            adresses.clear()
            val adresse = requireNotNull(adresseFil(thread))
            require(media == "${id(thread, adresse)}.$mid.$part")
            checkNotNull(requete(Telephony.Mms.CONTENT_URI, arrayOf("_id"),
                "_id=? AND thread_id=? AND msg_box<>3", arrayOf(mid.toString(), thread.toString()), null)).use {
                require(it.moveToFirst())
            }
            val p = lireMms(mid, thread, 0, 1, false).pieces.single { it.id == part && it.mime in EnvoiMms.types }
            val ext = MimeTypeMap.getSingleton().getExtensionFromMimeType(p.mime) ?: "bin"
            val f = File.createTempFile("mms-", ".$ext", appli.cacheDir)
            try {
                checkNotNull(cr.openInputStream(Uri.parse("content://mms/part/$part"))).use { entree ->
                    f.outputStream().use { sortie ->
                        val tampon = ByteArray(65536)
                        var taille = 0L
                        while (true) {
                            val n = entree.read(tampon)
                            if (n < 0) break
                            taille += n
                            require(taille <= EnvoiMms.MAX)
                            sortie.write(tampon, 0, n)
                        }
                    }
                }
                check(actif())
                val path = cx.deposerMms(f)
                transmettre(JSONObject().put("ev", "media").put("media_id", media).put("path", path))
            } finally { f.delete() }
        }

        fun traiter(c: JSONObject) {
            val cmd = c.chaine("cmd")
            when (cmd) {
                "conversations" -> return liste(c.optInt("count", 100))
                "new" -> {
                    val num = requireNotNull(RelaisSms.numero(c.chaine("number")))
                    val thread = Telephony.Threads.getOrCreateThreadId(appli, num)
                    val adresse = requireNotNull(adresseFil(thread))
                    transmettre(JSONObject().put("ev", "conversation").put("item", fiche(thread, adresse, null, false)).put("open", true))
                    return
                }
                "download" -> return piece(c.chaine("media_id"))
                "send", "send_media", "messages", "read" -> Unit
                else -> return
            }
            val conv = c.chaine("conv")
            val thread = requireNotNull(SmsJson.threadDe(conv.substringBefore('.')))
            // Re-read the recipient instead of trusting a cached Android address.
            if (cmd == "send" || cmd == "send_media") adresses.clear()
            val adresse = requireNotNull(adresseFil(thread))
            require(id(thread, adresse) == conv)
            when (cmd) {
                "messages" -> page(conv, thread, c.optInt("count", 60), c.optLong("before_time"))
                "read" -> {
                    val valeurs = android.content.ContentValues().apply { put("read", 1); put("seen", 1) }
                    cr.update(Telephony.Sms.CONTENT_URI, valeurs, "thread_id=? AND read=0", arrayOf(thread.toString()))
                    cr.update(Telephony.Mms.CONTENT_URI, valeurs, "thread_id=? AND read=0", arrayOf(thread.toString()))
                    convPour(thread)?.let { emettre(JSONObject().put("ev", "conversation").put("item", it)) }
                }
                "send_media" -> {
                    val tmp = c.chaine("tmp_id")
                    val f = cx.recevoirMms(c.chaine("path"))
                    try {
                        envoyerMms(c, requireNotNull(RelaisSms.numero(adresse)), f) {
                            adresses.clear()
                            actif() && adresseFil(thread) == adresse && RelaisSms.reserver(RelaisSms.prefs(appli), tmp)
                        }
                        accuse(tmp, true)
                    } finally { f.delete() }
                }
                "send" -> {
                    val tmp = c.chaine("tmp_id")
                    val texte = c.chaine("text")
                    val numero = requireNotNull(RelaisSms.numero(adresse))
                    require(texte.isNotBlank() && texte.length <= 1600 && permis(Manifest.permission.SEND_SMS))
                    require(RelaisSms.reserver(RelaisSms.prefs(appli), tmp) && actif())
                    val mid = SmsJson.idSms(EnvoiTelephone.envoyer(appli, numero, texte))
                    tmpDe[mid] = tmp
                    if (tmpDe.size > 200) tmpDe.remove(tmpDe.keys.first())
                    accuse(tmp, true)
                    // The outbox row is authoritative. A failed refresh cannot undo submission.
                    runCatching { scanner(emettre = true) }.onFailure { planifier(700) }
                }
            }
        }
    }

    // ---- Sending ----

    private fun envoyerMms(c: JSONObject, numero: String, f: File, autorise: () -> Boolean) {
        check(exigeRole && permis(Manifest.permission.SEND_SMS))
        val id = EnvoiMms.envoyer(appli, numero, f, c.chaine("mime"), c.chaine("text"), autorise)
        tmpDe[SmsJson.idMms(id)] = c.chaine("tmp_id")
        if (tmpDe.size > 200) tmpDe.remove(tmpDe.keys.first())
        runCatching { scanner(emettre = true) }.onFailure { planifier(700) }
    }

    private fun envoyerSms(conv: String, texte: String, tmp: String, destinataireReaction: String) {
        fun echec(raison: String) {
            emettre(JSONObject().put("ev", "sent").put("ok", false).put("tmp_id", tmp))
            erreur("send", raison)
        }
        val thread = SmsJson.threadDe(conv) ?: return echec("SMS : conversation inconnue")
        if (texte.isEmpty()) return
        if (!permis(Manifest.permission.SEND_SMS)) return echec("SMS : l'envoi n'est pas permis. Touche « Utiliser les SMS du téléphone » dans les réglages.")
        val dest = destinatairesDe(thread)
        if (dest.size != 1) return echec("Envoi aux groupes : pas encore en mode SMS")
        if (destinataireReaction.isNotEmpty() && numeroSms(dest.single()) != destinataireReaction) {
            return echec("Le destinataire du SMS a changé.")
        }
        try {
            if (exigeRole) {
                val id = SmsJson.idSms(EnvoiTelephone.envoyer(appli, dest.single(), texte))
                tmpDe[id] = tmp
                if (tmpDe.size > 200) tmpDe.remove(tmpDe.keys.first())
                scanner(emettre = true)
                return
            }
            val sm = if (Build.VERSION.SDK_INT >= 31) appli.getSystemService(SmsManager::class.java) else @Suppress("DEPRECATION") SmsManager.getDefault()
            val parties = sm.divideMessage(texte)
            envois[tmp] = Envoi(tmp, thread, texte, System.currentTimeMillis(), parties.size)
            val intentions = ArrayList<PendingIntent>()
            for (i in parties.indices) {
                val intent = Intent(ACTION_ENVOYE).setPackage(appli.packageName).putExtra(EXTRA_TMP, tmp).putExtra("part", i)
                intentions.add(
                    PendingIntent.getBroadcast(
                        appli, (tmp.hashCode() * 31) + i, intent,
                        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
                    ),
                )
            }
            sm.sendMultipartTextMessage(dest[0], null, parties, intentions, null)
        } catch (e: Exception) {
            envois.remove(tmp)
            Log.w("jasette-sms", "envoi : ${e.javaClass.simpleName}")
            echec("SMS non envoyé")
        }
    }

    /** An SMS row from me: is it a pending Jasette send? Returns its tmp_id. */
    private fun associerEnvoi(id: String, l: LigneSms): String? {
        tmpDe[id]?.let { return it }
        val e = envois.values.firstOrNull { it.ligne == null && it.thread == l.thread && it.texte == l.corps && l.date >= it.temps - 60_000 }
            ?: return null
        e.ligne = id
        tmpDe[id] = e.tmp
        if (tmpDe.size > 200) tmpDe.remove(tmpDe.keys.first())
        return e.tmp
    }

    /** The system answered for one part of an SMS. */
    private fun partieEnvoyee(tmp: String, ok: Boolean) {
        val e = envois[tmp] ?: return
        e.recus++
        if (!ok) e.echec = true
        if (e.recus < e.parts) return
        // Give Android time to write (or update) the row.
        principal.postDelayed({ executer { verifierEcrit(tmp) } }, 4000)
    }

    /**
     * A few seconds after the system's answer: is the send in the
     * SMS provider? Otherwise (Android didn't write it), Jasette keeps it.
     */
    private fun verifierEcrit(tmp: String) {
        scanner(emettre = true)
        val e = envois.remove(tmp) ?: return
        if (e.ligne != null) return
        if (e.echec) {
            emettre(JSONObject().put("ev", "sent").put("ok", false).put("tmp_id", tmp))
            erreur("send", "SMS non envoyé")
            return
        }
        val m = SmsJson.msgLocal(tmp, e.thread, e.texte, e.temps)
        locaux.add(JSONObject(m.toString()).put("thread", e.thread))
        ecrireLocaux()
        emettre(JSONObject().put("ev", "message").put("item", m))
    }

    // ---- Sends kept by Jasette ----

    private fun lireLocaux() {
        locaux.clear()
        try {
            if (!fichierLocaux.isFile) return
            val a = JSONArray(fichierLocaux.readText())
            for (i in 0 until a.length()) a.optJSONObject(i)?.let { locaux.add(it) }
        } catch (e: Exception) {
            Log.w("jasette-sms", "envoyes.json illisible : ${e.javaClass.simpleName}")
        }
    }

    private fun ecrireLocaux() {
        try {
            fichierLocaux.parentFile?.mkdirs()
            val tmp = File(fichierLocaux.path + ".tmp")
            tmp.writeText(JSONArray(locaux).toString())
            tmp.renameTo(fichierLocaux)
        } catch (e: Exception) {
            Log.w("jasette-sms", "envoyes.json : ${e.javaClass.simpleName}")
        }
    }

    private fun nettoyerLocaux(thread: Long, sms: List<LigneSms>) {
        if (locaux.isEmpty()) return
        val avant = locaux.size
        locaux.removeAll { l -> l.optLong("thread") == thread && sms.any { SmsJson.memeEnvoi(l, it) } }
        if (locaux.size != avant) ecrireLocaux()
    }

    // ---- The rest ----

    /** `download`: copies an MMS attachment into filesDir/media/sms, then `media` with its path. */
    private fun telecharger(mediaId: String, mime: String) {
        val v = JSONObject().put("ev", "media").put("media_id", mediaId)
        val id = SmsJson.pieceDe(mediaId)
        if (id == null) {
            emettre(v.put("path", ""))
            return
        }
        val ext = MimeTypeMap.getSingleton().getExtensionFromMimeType(mime) ?: "bin"
        val f = File(appli.filesDir, "media/sms/$id.$ext")
        try {
            if (!f.isFile || f.length() == 0L) {
                f.parentFile?.mkdirs()
                val tmp = File(f.path + ".part")
                cr.openInputStream(Uri.parse("content://mms/part/$id"))?.use { e -> tmp.outputStream().use { e.copyTo(it) } }
                    ?: throw IllegalStateException("pièce absente")
                tmp.renameTo(f)
            }
            emettre(v.put("path", f.path))
        } catch (e: Exception) {
            Log.w("jasette-sms", "pièce MMS : ${e.javaClass.simpleName}")
            emettre(v.put("path", ""))
        }
    }

    /** Only the default app also updates the shared read state. */
    private fun marquerLu(conv: String) {
        val thread = SmsJson.threadDe(conv) ?: return
        if (exigeRole && RoleSms.actif(appli)) {
            val valeurs = android.content.ContentValues().apply { put("read", 1); put("seen", 1) }
            for (uri in listOf(Telephony.Sms.CONTENT_URI, Telephony.Mms.CONTENT_URI)) {
                cr.update(uri, valeurs, "thread_id=? AND read=0", arrayOf(thread.toString()))
            }
        }
        lus.edit().putLong(thread.toString(), System.currentTimeMillis()).apply()
        convPour(thread)?.let { emettre(JSONObject().put("ev", "conversation").put("item", it)) }
    }

    /** `search`: the phone's contacts (already loaded by Contacts), one number per row. */
    private fun chercher(q: String) {
        val items = Contacts.chercher(q, 12).map {
            JSONObject().put("id", it.envoi).put("name", it.nom).put("number", it.numero)
        }
        emettre(JSONObject().put("ev", "search").put("query", q.trim()).put("items", JSONArray(items)))
    }

    /** `new`: a number's thread (created if it doesn't exist), opened. */
    private fun nouvelleConv(numero: String) {
        if (numero.isBlank()) return
        try {
            val thread = Telephony.Threads.getOrCreateThreadId(appli, numero.trim())
            val c = convPour(thread)
                ?: SmsJson.conv(thread, listOf(numero), listOf(nomDe(numero)), "", false, System.currentTimeMillis(), false)
            emettre(JSONObject().put("ev", "conversation").put("item", c).put("open", true))
        } catch (e: Exception) {
            Log.w("jasette-sms", "nouveau fil : ${e.javaClass.simpleName}")
            erreur("new", "Impossible d'ouvrir cette conversation SMS")
        }
    }

    companion object {
        private const val ACTION_ENVOYE = "ca.jasette.android.SMS_ENVOYE"
        private const val EXTRA_TMP = "tmp"

        /** The permissions of « Utiliser les SMS du téléphone » (READ_CONTACTS: the names). */
        val PERMISSIONS = arrayOf(
            Manifest.permission.READ_SMS,
            Manifest.permission.SEND_SMS,
            Manifest.permission.RECEIVE_SMS,
            Manifest.permission.RECEIVE_MMS,
            Manifest.permission.READ_CONTACTS,
        )
    }
}
