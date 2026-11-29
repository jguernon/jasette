package ca.jasette.android

import android.Manifest
import android.content.ContentProviderOperation
import android.content.Context
import android.content.pm.PackageManager
import android.provider.ContactsContract
import android.provider.ContactsContract.CommonDataKinds.Phone
import android.provider.ContactsContract.CommonDataKinds.Photo
import android.provider.ContactsContract.CommonDataKinds.StructuredName
import android.util.Log
import java.io.File
import java.util.concurrent.Executors

/*
 * « Enregistrer aussi dans les Contacts Google » (the card's pencil,
 * serveur/PROTOCOLE.md §5.5, "Règle des contacts perso"): Jasette writes
 * to the phone's address book (ContactsContract, WRITE_CONTACTS permission),
 * which syncs itself with the Google account. Only for a
 * person who has a phone number. Nothing personal in the log.
 */

/** What saving to Google Contacts will do. */
sealed class CibleContact {
    /** No known number for this person: nothing to do in the address book. */
    data object SansNumero : CibleContact()

    /** An address book contact already has this number: its display name and photo change. */
    data class Existant(val contactId: Long, val nom: String) : CibleContact()

    /** No contact for this number: a new one, in Google account [compte] (null: no Google account). */
    data class Nouveau(val numero: String, val compte: String?) : CibleContact()
}

object ContactsGoogle {
    const val TYPE_GOOGLE = "com.google"
    private const val PREFS = "contacts_google"
    private const val CLE_APPLIQUEES = "appliquees"
    private const val CLE_INIT = "init"
    private val fil = Executors.newSingleThreadExecutor { Thread(it, "contacts-google") }

    // ---- The logic (without Android: tested in ContactsGoogleTest) ----

    /**
     * The numbers (E.164) of [ids]'s person (the anchor first), in
     * order, no duplicates: Google Messages, WhatsApp, Signal, Telegram.
     */
    fun numeros(ids: List<String>, conv: (String) -> Conv?): List<String> =
        ids.mapNotNull { id -> conv(id)?.let { numeroDe(it.id, it.number, it.members.firstOrNull(), it.name) } }.distinct()

    /**
     * The target contact: for the first number of [numeros] that a contact
     * carries (same E.164, or same last 10 digits), the one whose name is
     * [nom] if there is one, otherwise the oldest (smallest id). None: a
     * new contact for the first number, in [compte].
     */
    fun cible(numeros: List<String>, contacts: List<ContactTel>, nom: String, compte: String?): CibleContact {
        if (numeros.isEmpty()) return CibleContact.SansNumero
        for (n in numeros) {
            val cle = Contacts.cle(Contacts.chiffres(n))
            val porteurs = contacts.filter { c -> c.numeros.any { it.e164 == n || it.cle == cle } }
            if (porteurs.isEmpty()) continue
            val c = porteurs.firstOrNull { mots(it.nom) == mots(nom) } ?: porteurs.minBy { it.id }
            return CibleContact.Existant(c.id, c.nom)
        }
        return CibleContact.Nouveau(numeros.first(), compte)
    }

    /** The main Google account: the one with the most contacts (on a tie, the first alphabetically). */
    fun comptePrincipal(comptes: Map<String, Int>): String? =
        comptes.entries.filter { it.key.isNotEmpty() }.sortedWith(compareByDescending<Map.Entry<String, Int>> { it.value }.thenBy { it.key }).firstOrNull()?.key

    /** An entry's signature: a name or photo change must be reapplied. */
    fun signature(cle: String, c: ContactPerso) = "$cle\u0001${c.nom}\u0001${c.photo}"

    /** Entries marked "google" not yet applied here. */
    fun aAppliquer(perso: Map<String, ContactPerso>, appliquees: Set<String>): List<Pair<String, ContactPerso>> =
        perso.filter { (k, c) -> c.google && signature(k, c) !in appliquees }.map { it.key to it.value }

    /** The conversations of [cle]'s person: those of its person (`personnes` mark), otherwise it alone. */
    fun groupeDe(cle: String, personnes: List<Personne>): List<String> =
        (personnes.firstOrNull { cle in it.convs }?.convs ?: listOf(cle)).let { l -> listOf(cle) + l.filter { it != cle } }

    // ---- Android ----

    /** The two permissions (read to find the contact, write to change it). */
    val PERMISSIONS = arrayOf(Manifest.permission.READ_CONTACTS, Manifest.permission.WRITE_CONTACTS)

    fun permis(ctx: Context): Boolean = PERMISSIONS.all { ctx.checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED }

    /** The Google accounts that have contacts on this phone, and how many. */
    private fun comptesGoogle(ctx: Context): Map<String, Int> {
        val r = HashMap<String, Int>()
        ctx.contentResolver.query(
            ContactsContract.RawContacts.CONTENT_URI, arrayOf(ContactsContract.RawContacts.ACCOUNT_NAME),
            "${ContactsContract.RawContacts.ACCOUNT_TYPE} = ? AND ${ContactsContract.RawContacts.DELETED} = 0", arrayOf(TYPE_GOOGLE), null,
        )?.use { c -> while (c.moveToNext()) c.getString(0)?.let { r[it] = (r[it] ?: 0) + 1 } }
        if (r.isEmpty()) {
            // A Google account with no contact yet: AccountManager (visible with READ_CONTACTS).
            runCatching {
                android.accounts.AccountManager.get(ctx).getAccountsByType(TYPE_GOOGLE).forEach { r[it.name] = 0 }
            }
        }
        return r
    }

    /** The target contact for [ids]'s person, whose wanted name is [nom]. Off the main thread. */
    fun cibleDe(ctx: Context, ids: List<String>, nom: String): CibleContact {
        val n = numeros(ids) { Depot.conv(it) }
        if (n.isEmpty()) return CibleContact.SansNumero
        val contacts = Contacts.lireMaintenant(ctx) ?: emptyList()
        return cible(n, contacts, nom, comptePrincipal(comptesGoogle(ctx)))
    }

    /**
     * Writes [nom] (empty: the name doesn't change; a new contact then takes
     * [nomService]) and the photo [photo] (a JPEG file, or null) to
     * the address book. False (and nothing written) if not possible. Off the main thread.
     */
    fun ecrire(ctx: Context, cible: CibleContact, nom: String, nomService: String, photo: String?): Boolean {
        if (!permis(ctx)) return false
        val octets = photo?.let { runCatching { File(it).readBytes() }.getOrNull() }?.takeIf { it.isNotEmpty() }
        val ops = ArrayList<ContentProviderOperation>()
        val donnees = ContactsContract.Data.CONTENT_URI
        when (cible) {
            CibleContact.SansNumero -> return false
            is CibleContact.Nouveau -> {
                val compte = cible.compte ?: return false
                ops += ContentProviderOperation.newInsert(ContactsContract.RawContacts.CONTENT_URI)
                    .withValue(ContactsContract.RawContacts.ACCOUNT_TYPE, TYPE_GOOGLE)
                    .withValue(ContactsContract.RawContacts.ACCOUNT_NAME, compte).build()
                ops += ContentProviderOperation.newInsert(donnees).withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                    .withValue(ContactsContract.Data.MIMETYPE, StructuredName.CONTENT_ITEM_TYPE)
                    .withValue(StructuredName.DISPLAY_NAME, nom.ifEmpty { nomService }).build()
                ops += ContentProviderOperation.newInsert(donnees).withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                    .withValue(ContactsContract.Data.MIMETYPE, Phone.CONTENT_ITEM_TYPE)
                    .withValue(Phone.NUMBER, cible.numero).withValue(Phone.TYPE, Phone.TYPE_MOBILE).build()
                if (octets != null) {
                    ops += ContentProviderOperation.newInsert(donnees).withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                        .withValue(ContactsContract.Data.MIMETYPE, Photo.CONTENT_ITEM_TYPE)
                        .withValue(ContactsContract.Data.IS_PRIMARY, 1).withValue(ContactsContract.Data.IS_SUPER_PRIMARY, 1)
                        .withValue(Photo.PHOTO, octets).build()
                }
            }
            is CibleContact.Existant -> {
                val brut = contactBrut(ctx, cible.contactId) ?: return false
                if (nom.isNotEmpty()) {
                    val ligne = ligneDe(ctx, brut, StructuredName.CONTENT_ITEM_TYPE)
                    ops += if (ligne != null) {
                        // The name parts emptied: the address book rebuilds them from the display name.
                        ContentProviderOperation.newUpdate(donnees).withSelection("${ContactsContract.Data._ID} = ?", arrayOf("$ligne"))
                            .withValue(StructuredName.DISPLAY_NAME, nom)
                            .withValue(StructuredName.GIVEN_NAME, null).withValue(StructuredName.FAMILY_NAME, null)
                            .withValue(StructuredName.MIDDLE_NAME, null).withValue(StructuredName.PREFIX, null)
                            .withValue(StructuredName.SUFFIX, null).build()
                    } else {
                        ContentProviderOperation.newInsert(donnees).withValue(ContactsContract.Data.RAW_CONTACT_ID, brut)
                            .withValue(ContactsContract.Data.MIMETYPE, StructuredName.CONTENT_ITEM_TYPE)
                            .withValue(StructuredName.DISPLAY_NAME, nom).build()
                    }
                }
                if (octets != null) {
                    val ligne = ligneDe(ctx, brut, Photo.CONTENT_ITEM_TYPE)
                    ops += if (ligne != null) {
                        ContentProviderOperation.newUpdate(donnees).withSelection("${ContactsContract.Data._ID} = ?", arrayOf("$ligne"))
                            .withValue(Photo.PHOTO, octets).withValue(ContactsContract.Data.IS_SUPER_PRIMARY, 1).build()
                    } else {
                        ContentProviderOperation.newInsert(donnees).withValue(ContactsContract.Data.RAW_CONTACT_ID, brut)
                            .withValue(ContactsContract.Data.MIMETYPE, Photo.CONTENT_ITEM_TYPE)
                            .withValue(ContactsContract.Data.IS_PRIMARY, 1).withValue(ContactsContract.Data.IS_SUPER_PRIMARY, 1)
                            .withValue(Photo.PHOTO, octets).build()
                    }
                }
            }
        }
        if (ops.isEmpty()) return true
        return try {
            ctx.contentResolver.applyBatch(ContactsContract.AUTHORITY, ops)
            Contacts.relire()
            true
        } catch (e: Exception) {
            Log.w("jasette", "Contacts Google : écriture impossible (${e.javaClass.simpleName})")
            false
        }
    }

    /** The raw contact to change: the Google account's, otherwise the first. */
    private fun contactBrut(ctx: Context, contactId: Long): Long? {
        var google: Long? = null
        var premier: Long? = null
        ctx.contentResolver.query(
            ContactsContract.RawContacts.CONTENT_URI, arrayOf(ContactsContract.RawContacts._ID, ContactsContract.RawContacts.ACCOUNT_TYPE),
            "${ContactsContract.RawContacts.CONTACT_ID} = ? AND ${ContactsContract.RawContacts.DELETED} = 0", arrayOf("$contactId"),
            ContactsContract.RawContacts._ID,
        )?.use { c ->
            while (c.moveToNext()) {
                if (premier == null) premier = c.getLong(0)
                if (google == null && c.getString(1) == TYPE_GOOGLE) google = c.getLong(0)
            }
        }
        return google ?: premier
    }

    /** The [type] data row of a raw contact, if it has one. */
    private fun ligneDe(ctx: Context, brut: Long, type: String): Long? =
        ctx.contentResolver.query(
            ContactsContract.Data.CONTENT_URI, arrayOf(ContactsContract.Data._ID),
            "${ContactsContract.Data.RAW_CONTACT_ID} = ? AND ${ContactsContract.Data.MIMETYPE} = ?", arrayOf("$brut", type), null,
        )?.use { c -> if (c.moveToFirst()) c.getLong(0) else null }

    // ---- Entries from another device (desktop) ----

    private fun prefs(ctx: Context) = ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    /** This entry was just written here: don't reapply it. */
    fun noterAppliquee(ctx: Context, cle: String, c: ContactPerso) {
        val p = prefs(ctx)
        val s = (p.getStringSet(CLE_APPLIQUEES, emptySet()) ?: emptySet()) + signature(cle, c)
        p.edit().putStringSet(CLE_APPLIQUEES, s).putBoolean(CLE_INIT, true).apply()
    }

    /**
     * The marks just arrived: a "google" entry from another
     * device, not yet applied here, is written to the address book, once,
     * if the permission is **already** granted (never requested for it). On the
     * very first time, existing entries are noted without writing anything.
     */
    fun appliquerRecues(ctx: Context, perso: Map<String, ContactPerso>) {
        val a = ctx.applicationContext
        if (!permis(a)) return
        val personnes = Marques.personnes
        fil.execute {
            val p = prefs(a)
            val faites = (p.getStringSet(CLE_APPLIQUEES, emptySet()) ?: emptySet()).toMutableSet()
            val restes = aAppliquer(perso, faites)
            if (!p.getBoolean(CLE_INIT, false)) {
                restes.forEach { (k, c) -> faites += signature(k, c) }
                p.edit().putStringSet(CLE_APPLIQUEES, faites).putBoolean(CLE_INIT, true).apply()
                return@execute
            }
            for ((k, c) in restes) {
                val ids = groupeDe(k, personnes)
                val nomService = ids.firstNotNullOfOrNull { Depot.conv(it)?.name?.takeIf { n -> n.isNotEmpty() } } ?: continue
                val cible = cibleDe(a, ids, c.nom.ifEmpty { nomService })
                // No number (or conversations not loaded yet): retry at the next receipt.
                if (cible is CibleContact.SansNumero) continue
                val photo = c.photo.takeIf { it.isNotEmpty() }?.let { ContactsPerso.photoLocale(it) }
                if (c.photo.isNotEmpty() && photo == null) continue
                if (ecrire(a, cible, c.nom, nomService, photo)) faites += signature(k, c)
            }
            p.edit().putStringSet(CLE_APPLIQUEES, faites).apply()
        }
    }
}
