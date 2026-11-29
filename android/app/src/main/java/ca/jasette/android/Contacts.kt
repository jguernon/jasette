package ca.jasette.android

import android.Manifest
import android.content.Context
import android.content.SharedPreferences
import android.content.pm.PackageManager
import android.database.ContentObserver
import android.os.Handler
import android.os.Looper
import android.provider.ContactsContract
import android.provider.ContactsContract.CommonDataKinds.Phone as P
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** A phone contact's number. */
data class NumeroTel(
    /** As written in the address book (for display). */
    val brut: String,
    /** Digits only. */
    val chiffres: String,
    /** The last 10 digits: the key for North America. */
    val cle: String,
    /** The address book's +E.164 number, if known. */
    val e164: String?,
    val mobile: Boolean,
)

/** A phone contact: name, numbers, photos (content:// URIs, read by the ContentResolver). */
data class ContactTel(
    val id: Long,
    val nom: String,
    val numeros: List<NumeroTel>,
    /** PHOTO_THUMBNAIL_URI: the small photo (lists). */
    val photo: String?,
    /** PHOTO_URI: the large photo (big avatars). */
    val grande: String?,
)

/** A person found among the phone's contacts (one row per number). */
data class ContactTrouve(
    val nom: String,
    /** The displayed number (« Contact · numéro »). */
    val numero: String,
    /** The number sent in Google Messages' `new` command. */
    val envoi: String,
    val cle: String,
    val photo: String?,
)

/**
 * The phone's contacts (ContactsContract), read in the background and kept
 * in memory. They never leave the phone: neither the Jasette server nor
 * the bridges receive them (only the chosen number goes out, in `new`). Nothing
 * personal (name, number) is written to the logs.
 *
 * The choices (« Utiliser les photos de mes contacts », « Aussi pour Messenger
 * et Instagram ») live in the private "contacts" preferences.
 */
object Contacts {
    private const val PREFS = "contacts"
    private const val CLE_PHOTOS = "photos"
    private const val CLE_META = "meta"
    /** The system dialog has already been shown (to say "refused"). */
    private const val CLE_DEMANDEE = "demandee"
    /** « Nouveau message » has already offered access once. */
    private const val CLE_NOUVEAU = "nouveau_propose"

    private var appli: Context? = null
    private var prefs: SharedPreferences? = null
    private val portee = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var chargement: Job? = null
    private var observateur: ContentObserver? = null

    /** Is the READ_CONTACTS permission granted? */
    var permis by mutableStateOf(false)
        private set
    private var demandee by mutableStateOf(false)
    private var prefPhotos by mutableStateOf(true)
    private var prefMeta by mutableStateOf(false)

    /** All contacts, sorted by name. */
    var liste by mutableStateOf<List<ContactTel>>(emptyList())
        private set
    /** Contacts by number key (last 10 digits). */
    private var parCle by mutableStateOf<Map<String, List<ContactTel>>>(emptyMap())
    /** Contacts by folded name (no accents or case). */
    private var parNom by mutableStateOf<Map<String, List<ContactTel>>>(emptyMap())

    /** The system refused access (the dialog was shown, the permission is missing). */
    val refusee: Boolean get() = demandee && !permis

    /** « Utiliser les photos de mes contacts »: on by default once the permission is granted. */
    val photosActives: Boolean get() = permis && prefPhotos

    /** « Aussi pour Messenger et Instagram (par le nom) »: off by default. */
    val metaActives: Boolean get() = photosActives && prefMeta

    /** At UI launch: reads the choices; loads the contacts if allowed. Asks nothing. */
    fun demarrer(ctx: Context) {
        if (appli == null) {
            val a = ctx.applicationContext
            appli = a
            val p = a.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
            prefs = p
            prefPhotos = p.getBoolean(CLE_PHOTOS, true)
            prefMeta = p.getBoolean(CLE_META, false)
            demandee = p.getBoolean(CLE_DEMANDEE, false)
        }
        verifier()
    }

    /** The app returns to the foreground: the permission may have changed, the contacts too. */
    fun auPremierPlan(ctx: Context) {
        demarrer(ctx)
        if (permis) recharger(0)
    }

    /** Rereads the permission; attaches the observer and loads the first time it is there. */
    private fun verifier() {
        val a = appli ?: return
        val ok = a.checkSelfPermission(Manifest.permission.READ_CONTACTS) == PackageManager.PERMISSION_GRANTED
        val avant = permis
        permis = ok
        if (ok && observateur == null) {
            val o = object : ContentObserver(Handler(Looper.getMainLooper())) {
                override fun onChange(selfChange: Boolean) {
                    recharger(800)
                }
            }
            try {
                a.contentResolver.registerContentObserver(ContactsContract.Contacts.CONTENT_URI, true, o)
                observateur = o
            } catch (_: Throwable) {
            }
        } else if (!ok) {
            observateur?.let { runCatching { a.contentResolver.unregisterContentObserver(it) } }
            observateur = null
            liste = emptyList()
            parCle = emptyMap()
            parNom = emptyMap()
        }
        if (ok && !avant) recharger(0)
    }

    /** The system dialog answered. */
    fun apresDemande(ok: Boolean) {
        demandee = true
        prefs?.edit()?.putBoolean(CLE_DEMANDEE, true)?.commit()
        verifier()
        if (ok) choisirPhotos(true)
    }

    /** Should « Nouveau message » offer access (only once, never at startup)? */
    fun proposerAuNouveau(): Boolean {
        if (permis || prefs?.getBoolean(CLE_NOUVEAU, false) != false) return false
        prefs?.edit()?.putBoolean(CLE_NOUVEAU, true)?.commit()
        return true
    }

    fun choisirPhotos(oui: Boolean) {
        prefPhotos = oui
        prefs?.edit()?.putBoolean(CLE_PHOTOS, oui)?.commit()
    }

    fun choisirMeta(oui: Boolean) {
        prefMeta = oui
        prefs?.edit()?.putBoolean(CLE_META, oui)?.commit()
    }

    /** Rereads the contacts in the background; [attente] groups notifications that come in bursts. */
    private fun recharger(attente: Long) {
        val a = appli ?: return
        chargement?.cancel()
        chargement = portee.launch {
            if (attente > 0) delay(attente)
            val lus = try {
                lire(a)
            } catch (_: Throwable) {
                // Permission revoked meanwhile, provider missing…: nothing personal in the log.
                null
            } ?: return@launch
            val cles = HashMap<String, MutableList<ContactTel>>()
            val noms = HashMap<String, MutableList<ContactTel>>()
            for (c in lus) {
                for (n in c.numeros.distinctBy { it.cle }) cles.getOrPut(n.cle) { mutableListOf() }.add(c)
                val p = plier(c.nom).trim()
                if (p.isNotEmpty()) noms.getOrPut(p) { mutableListOf() }.add(c)
            }
            withContext(Dispatchers.Main) {
                // A photo may have changed behind the same URI: forget the decoded images.
                ca.jasette.android.ui.oublierImagesContenu()
                liste = lus
                parCle = cles
                parNom = noms
            }
        }
    }

    /** Reads the address book: the contacts (name, photos), then their numbers. */
    private fun lire(ctx: Context): List<ContactTel>? {
        if (ctx.checkSelfPermission(Manifest.permission.READ_CONTACTS) != PackageManager.PERMISSION_GRANTED) return null
        val cr = ctx.contentResolver
        data class Base(val nom: String, val photo: String?, val grande: String?)
        val bases = LinkedHashMap<Long, Base>()
        cr.query(
            ContactsContract.Contacts.CONTENT_URI,
            arrayOf(
                ContactsContract.Contacts._ID,
                ContactsContract.Contacts.DISPLAY_NAME_PRIMARY,
                ContactsContract.Contacts.PHOTO_THUMBNAIL_URI,
                ContactsContract.Contacts.PHOTO_URI,
            ),
            null, null,
            ContactsContract.Contacts.DISPLAY_NAME_PRIMARY + " COLLATE LOCALIZED ASC",
        )?.use { c ->
            while (c.moveToNext()) {
                val nom = c.getString(1)?.trim().orEmpty()
                if (nom.isEmpty()) continue
                bases[c.getLong(0)] = Base(nom, c.getString(2), c.getString(3) ?: c.getString(2))
            }
        }
        val numeros = HashMap<Long, MutableList<NumeroTel>>()
        cr.query(
            P.CONTENT_URI,
            arrayOf(P.CONTACT_ID, P.NUMBER, P.NORMALIZED_NUMBER, P.TYPE),
            null, null, null,
        )?.use { c ->
            while (c.moveToNext()) {
                val brut = c.getString(1)?.trim().orEmpty()
                val chiffres = chiffres(brut)
                if (chiffres.length < 3) continue
                val e164 = c.getString(2)?.takeIf { it.startsWith("+") }
                val type = c.getInt(3)
                val mobile = type == P.TYPE_MOBILE || type == P.TYPE_WORK_MOBILE
                numeros.getOrPut(c.getLong(0)) { mutableListOf() }
                    .add(NumeroTel(brut, chiffres, cle(chiffres), e164, mobile))
            }
        }
        return bases.map { (id, b) ->
            ContactTel(id, b.nom, numeros[id].orEmpty().distinctBy { it.chiffres }, b.photo, b.grande)
        }
    }

    /** The address book read right away (off the main thread); null without the permission. */
    fun lireMaintenant(ctx: Context): List<ContactTel>? = try {
        lire(ctx)
    } catch (_: Throwable) {
        null
    }

    /** The address book changed (Jasette just wrote to it): reread right away. */
    fun relire() {
        if (permis) recharger(0)
    }

    /** Digits only. */
    fun chiffres(s: String) = s.filter { it.isDigit() }

    /** A number's key: its last 10 digits (North America), otherwise all. */
    fun cle(chiffres: String) = if (chiffres.length > 10) chiffres.takeLast(10) else chiffres

    /** The key of a number written any which way; empty if there aren't enough digits. */
    fun cleDe(numero: String): String = chiffres(numero).let { if (it.length < 7) "" else cle(it) }

    /** Is [numero] in the phone's contacts (by its last 10 digits)? */
    fun connu(numero: String): Boolean = cleDe(numero).let { it.isNotEmpty() && parCle.containsKey(it) }

    /**
     * The contact photo to show for [conv], or null (the usual avatar is kept).
     * Google one-to-one: by number (last 10 digits). Messenger and Instagram:
     * by exact name (no accents or case), if a single contact has that name.
     */
    fun photoPour(conv: Conv, grande: Boolean = false): String? {
        if (!photosActives || conv.group) return null
        val c: ContactTel? = when (conv.service) {
            Service.GOOGLE -> {
                val numero = conv.number.ifEmpty { conv.members.singleOrNull()?.takeIf { estNumero(it) }.orEmpty() }
                val k = cleDe(numero)
                if (k.isEmpty()) null else parCle[k]?.firstOrNull { it.photo != null }
            }
            else -> {
                if (!metaActives) return null
                val p = plier(conv.name).trim()
                if (p.isEmpty()) null else parNom[p]?.singleOrNull()
            }
        }
        if (c == null) return null
        return if (grande) c.grande ?: c.photo else c.photo ?: c.grande
    }

    /**
     * The phone contacts matching [texte] (name without accents, or
     * number): one row per mobile number, otherwise the first; no duplicate numbers.
     */
    fun chercher(texte: String, max: Int = 8): List<ContactTrouve> {
        if (!permis) return emptyList()
        val brut = texte.trim()
        val q = plier(brut)
        if (q.length < 2) return emptyList()
        val parNumero = estNumero(brut)
        val qChiffres = chiffres(brut)
        val vus = HashSet<String>()
        val sortie = ArrayList<ContactTrouve>()
        for (c in liste) {
            if (c.numeros.isEmpty()) continue
            val rangs: List<NumeroTel> = when {
                parNumero && qChiffres.length >= 3 -> c.numeros.filter { it.chiffres.contains(qChiffres) }
                plier(c.nom).contains(q) -> c.numeros.filter { it.mobile }.ifEmpty { listOf(c.numeros.first()) }
                else -> emptyList()
            }
            for (n in rangs) {
                if (!vus.add(n.cle)) continue
                sortie += ContactTrouve(c.nom, n.brut, n.e164 ?: n.brut, n.cle, c.photo ?: c.grande)
                if (sortie.size >= max) return sortie
            }
        }
        return sortie
    }
}
