package ca.jasette.android

import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.PorterDuff
import android.graphics.PorterDuffXfermode
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.util.Log
import androidx.compose.ui.graphics.toArgb
import androidx.core.app.Person
import androidx.core.content.LocusIdCompat
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors

/**
 * Android's Direct Share: recent conversations,
 * published as conversation shortcuts (`pushDynamicShortcut`, long-lived,
 * category [CATEGORIE] tied to the `<share-target>` of
 * res/xml/shortcuts.xml), appear in the first row of the share
 * menu. Choosing one opens [PartageActivity] with that conversation already
 * chosen. Message notifications attach to them ([pourNotification]):
 * Android then treats them as conversations (priority, bubbles).
 *
 * Private list: a private conversation is never published, and one that
 * becomes private is removed at once, including from the shortcuts kept by the
 * system for notifications ([privees]).
 */
object Raccourcis {
    /** The share category (the same as in res/xml/shortcuts.xml). */
    const val CATEGORIE = "ca.jasette.CATEGORIE_PARTAGE"
    private const val MAX = 10
    private const val DELAI_MS = 2000L
    private const val ETIQUETTE = "jasette-raccourcis"

    private val principal = Handler(Looper.getMainLooper())
    /** A single thread: publications and removals keep their order. */
    private val fil = Executors.newSingleThreadExecutor { r -> Thread(r, "raccourcis").apply { isDaemon = true } }
    @Volatile private var appli: Context? = null
    private var prevu = false
    private val maj = Runnable {
        prevu = false
        publier()
    }
    /** id → what was published (name, photo, time): only what changed is pushed again. */
    private val publies = ConcurrentHashMap<String, String>()

    /** What a conversation needs for its shortcut (read on the main thread). */
    class Fiche internal constructor(val id: String, val nom: String, val photo: String?, val couleur: String, val groupe: Boolean, val time: Long) {
        val signature get() = "$nom|$photo|$time"
    }

    fun initialiser(ctx: Context) {
        if (appli == null) appli = ctx.applicationContext
    }

    /** Conversations changed (message sent or received, list reloaded): batched publication. */
    fun noter() {
        if (appli == null || prevu) return
        prevu = true
        principal.postDelayed(maj, DELAI_MS)
    }

    /** The Private list changed: private ones are removed right away, the rest follows. */
    fun privees() {
        val a = appli ?: return
        val ids = Marques.privees.toList()
        if (ids.isNotEmpty()) fil.execute { retirerPrivees(a, ids.toSet()) }
        noter()
    }

    internal fun fiche(c: Conv) = Fiche(
        id = c.id,
        nom = nomAffiche(c).ifEmpty { c.members.joinToString(", ") }.ifEmpty { c.service.court },
        photo = photoPerso(c) ?: Contacts.photoPour(c, grande = true) ?: Depot.avatarDe(c) ?: CacheMarques.avatar(c.id),
        couleur = c.color,
        groupe = c.group,
        time = c.time,
    )

    /** On the main thread: the [MAX] most recent inbox conversations with people (no private ones, archives or large spaces). */
    private fun publier() {
        val a = appli ?: return
        val privees = Marques.privees.toSet()
        // People only, like Jasette's share sheet: no channels nor large spaces.
        val fiches = Depot.inbox.filter { !it.readOnly && !it.large }.take(MAX).map { fiche(it) }
        fil.execute { appliquer(a, fiches, privees) }
    }

    private fun appliquer(a: Context, fiches: List<Fiche>, privees: Set<String>) {
        try {
            retirerPrivees(a, privees)
            // Nothing loaded (startup, mode change): keep what is published.
            if (fiches.isEmpty()) return
            val max = minOf(MAX, ShortcutManagerCompat.getMaxShortcutCountPerActivity(a)).coerceAtLeast(1)
            val garder = fiches.take(max)
            val ids = garder.mapTo(HashSet()) { it.id }
            val dynamiques = ShortcutManagerCompat.getDynamicShortcuts(a).map { it.id }
            val vieux = dynamiques.filter { it !in ids }
            if (vieux.isNotEmpty()) {
                ShortcutManagerCompat.removeDynamicShortcuts(a, vieux)
                vieux.forEach { publies.remove(it) }
            }
            garder.forEachIndexed { rang, f ->
                if (Marques.estPrivee(f.id)) return@forEachIndexed
                if (publies[f.id] == f.signature && f.id in dynamiques) return@forEachIndexed
                ShortcutManagerCompat.pushDynamicShortcut(a, raccourci(a, f, rang, avatarRond(a, f.photo)))
                publies[f.id] = f.signature
            }
            // Became private during publication: removed at once.
            val tard = garder.map { it.id }.filter { Marques.estPrivee(it) }
            if (tard.isNotEmpty()) retirerPrivees(a, tard.toSet())
        } catch (e: Exception) {
            Log.w(ETIQUETTE, "publication : ${e.message}")
        }
    }

    /** Removes everywhere (dynamic and kept for notifications) the shortcuts of private conversations. */
    private fun retirerPrivees(a: Context, privees: Set<String>) {
        if (privees.isEmpty()) return
        try {
            val existants = ShortcutManagerCompat.getShortcuts(
                a, ShortcutManagerCompat.FLAG_MATCH_DYNAMIC or ShortcutManagerCompat.FLAG_MATCH_CACHED,
            ).map { it.id }
            val aRetirer = existants.filter { it in privees }
            if (aRetirer.isNotEmpty()) ShortcutManagerCompat.removeLongLivedShortcuts(a, aRetirer)
            privees.forEach { publies.remove(it) }
        } catch (e: Exception) {
            Log.w(ETIQUETTE, "retrait des privées : ${e.message}")
        }
    }

    /**
     * A conversation's shortcut, published right away for its
     * notification (Android only treats it as a conversation if the shortcut
     * already exists). Null for a private or read-only conversation.
     * [f]: from [ficheNotification] (main thread); this runs on a worker
     * thread. [image]: the round photo already loaded for the notification.
     */
    /** On the main thread: what a notification's shortcut needs, or null (private, read-only, archived). */
    fun ficheNotification(conv: Conv): Fiche? =
        if (Marques.estPrivee(conv.id) || conv.readOnly || Depot.estArchivee(conv)) null else fiche(conv)

    fun pourNotification(ctx: Context, f: Fiche, image: Bitmap?): String? {
        if (Marques.estPrivee(f.id)) return null
        val a = ctx.applicationContext
        return try {
            ShortcutManagerCompat.pushDynamicShortcut(a, raccourci(a, f, 0, image ?: avatarRond(a, f.photo)))
            publies[f.id] = f.signature
            f.id
        } catch (e: Exception) {
            Log.w(ETIQUETTE, "raccourci de notification : ${e.message}")
            null
        }
    }

    private fun raccourci(a: Context, f: Fiche, rang: Int, photo: Bitmap?): ShortcutInfoCompat {
        val icone = IconCompat.createWithBitmap(photo ?: initiales(f.nom, f.couleur, f.groupe))
        // Tapped from the launcher: the conversation opens in Jasette.
        val ouvrir = Intent(a, MainActivity::class.java)
            .setAction(Intent.ACTION_VIEW)
            .putExtra(MainActivity.EXTRA_CONV, f.id)
        return ShortcutInfoCompat.Builder(a, f.id)
            .setShortLabel(f.nom)
            .setLongLabel(f.nom)
            .setIcon(icone)
            .setIntent(ouvrir)
            .setLongLived(true)
            .setCategories(setOf(CATEGORIE))
            .setLocusId(LocusIdCompat(f.id))
            .setRank(rang)
            .apply {
                if (!f.groupe) setPerson(Person.Builder().setName(f.nom).setKey(f.id).setIcon(icone).build())
            }
            .build()
    }

    /** Without a photo: a circle in the conversation's color, with its initials (like the app's avatars). */
    internal fun initiales(nom: String, couleur: String, groupe: Boolean): Bitmap {
        val cote = 192
        val bmp = Bitmap.createBitmap(cote, cote, Bitmap.Config.ARGB_8888)
        val toile = Canvas(bmp)
        val fond = couleur.removePrefix("#").takeIf { it.length == 6 }?.toLongOrNull(16)?.let { (0xFF000000 or it).toInt() }
            ?: 0xFF3B82F6.toInt()
        val p = Paint(Paint.ANTI_ALIAS_FLAG).apply { color = fond }
        toile.drawCircle(cote / 2f, cote / 2f, cote / 2f, p)
        val lettres = if (groupe) "" else nom.split(Regex("\\s+"))
            .mapNotNull { m -> m.firstOrNull { it.isLetterOrDigit() } }.take(2).joinToString("").uppercase()
            .takeUnless { it.all { c -> c.isDigit() } }.orEmpty()
        val texte = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = 0xFFFFFFFF.toInt()
            textSize = cote * 0.38f
            textAlign = Paint.Align.CENTER
            isFakeBoldText = true
        }
        if (lettres.isNotEmpty()) {
            toile.drawText(lettres, cote / 2f, cote / 2f - (texte.descent() + texte.ascent()) / 2f, texte)
        } else {
            // A number (or a group without an image): the white figure, as in the list (Icons.Filled.Person / Group).
            val trace = androidx.core.graphics.PathParser.createPathFromPathData(if (groupe) TRACE_GROUPE else TRACE_PERSONNE)
            val echelle = cote * 0.5f / 24f
            toile.save()
            toile.translate(cote * 0.25f, cote * 0.25f)
            toile.scale(echelle, echelle)
            toile.drawPath(trace, Paint(Paint.ANTI_ALIAS_FLAG).apply { color = 0xFFFFFFFF.toInt() })
            toile.restore()
        }
        return bmp
    }
}

// The Material paths (24×24) of Icons.Filled.Person and Icons.Filled.Group.
private const val TRACE_PERSONNE = "M12,12c2.21,0 4,-1.79 4,-4s-1.79,-4 -4,-4 -4,1.79 -4,4 1.79,4 4,4zM12,14c-2.67,0 -8,1.34 -8,4v2h16v-2c0,-2.66 -5.33,-4 -8,-4z"
private const val TRACE_GROUPE = "M16,11c1.66,0 2.99,-1.34 2.99,-3S17.66,5 16,5c-1.66,0 -3,1.34 -3,3s1.34,3 3,3zM8,11c1.66,0 2.99,-1.34 2.99,-3S9.66,5 8,5C6.34,5 5,6.34 5,8s1.34,3 3,3zM8,13c-2.33,0 -7,1.17 -7,3.5L1,19h14v-2.5c0,-2.33 -4.67,-3.5 -7,-3.5zM16,13c-0.29,0 -0.62,0.02 -0.97,0.05 1.16,0.84 1.97,1.97 1.97,3.45L17,19h6v-2.5c0,-2.33 -4.67,-3.5 -7,-3.5z"

/** The automatic groups' avatars already drawn, by (group, EGA). */
private val imagesGroupes = HashMap<Pair<GroupeAuto, Boolean>, Bitmap>()

/**
 * An automatic group's avatar as an image ([cote] px), for
 * notifications and Android Auto: the circle in its color ([GroupeAuto.fondEga]
 * in EGA) and its white icon, like [ca.jasette.android.ui.AvatarGroupe].
 */
fun imageGroupe(g: GroupeAuto, ega: Boolean, cote: Int = 256): Bitmap = synchronized(imagesGroupes) {
    imagesGroupes.getOrPut(g to ega) {
        val bmp = Bitmap.createBitmap(cote, cote, Bitmap.Config.ARGB_8888)
        val toile = Canvas(bmp)
        val fond = Paint(Paint.ANTI_ALIAS_FLAG).apply { color = (0xFF000000L or if (ega) g.fondEga else g.fond).toInt() }
        toile.drawCircle(cote / 2f, cote / 2f, cote / 2f, fond)
        val chemin = when (g) {
            GroupeAuto.CODES -> ca.jasette.android.ui.Icones.CHEMIN_CLE
            GroupeAuto.PROMOS -> ca.jasette.android.ui.Icones.CHEMIN_ETIQUETTE
            GroupeAuto.RDV -> ca.jasette.android.ui.Icones.CHEMIN_CALENDRIER
            GroupeAuto.ARGENT -> ca.jasette.android.ui.Icones.CHEMIN_BILLETS
            GroupeAuto.AVIS -> ca.jasette.android.ui.Icones.CHEMIN_COLIS
        }
        // The icon (24 × 24) at 52% of the circle, centered.
        val icone = cote * 0.52f
        val trace = androidx.core.graphics.PathParser.createPathFromPathData(chemin)
        trace.transform(
            android.graphics.Matrix().apply {
                setScale(icone / 24f, icone / 24f)
                postTranslate((cote - icone) / 2f, (cote - icone) / 2f)
            },
        )
        toile.drawPath(trace, Paint(Paint.ANTI_ALIAS_FLAG).apply { color = 0xFFFFFFFF.toInt() })
        bmp
    }
}

/** Crops a square image into a circle, like the app's avatars (the rest transparent). */
private fun rond(src: Bitmap): Bitmap {
    val cote = src.width
    val sortie = Bitmap.createBitmap(cote, cote, Bitmap.Config.ARGB_8888)
    val toile = Canvas(sortie)
    val pinceau = Paint(Paint.ANTI_ALIAS_FLAG)
    toile.drawCircle(cote / 2f, cote / 2f, cote / 2f, pinceau)
    pinceau.xfermode = PorterDuffXfermode(PorterDuff.Mode.SRC_IN)
    toile.drawBitmap(src, 0f, 0f, pinceau)
    return sortie
}

/**
 * An avatar photo (file or content://), scaled to 256 px and cropped into a
 * circle, or null. Used for notifications and share shortcuts.
 */
fun avatarRond(ctx: Context, chemin: String?): Bitmap? {
    if (chemin.isNullOrEmpty()) return null
    return try {
        val bmp = if (chemin.startsWith("content:")) {
            ctx.contentResolver.openInputStream(Uri.parse(chemin))?.use { BitmapFactory.decodeStream(it) }
        } else {
            BitmapFactory.decodeFile(chemin.removePrefix("file://"))
        }
        bmp?.let {
            val cote = minOf(it.width, it.height)
            val carre = Bitmap.createBitmap(it, (it.width - cote) / 2, (it.height - cote) / 2, cote, cote)
            val reduit = if (cote > 256) Bitmap.createScaledBitmap(carre, 256, 256, true) else carre
            rond(reduit)
        }
    } catch (_: Exception) {
        null
    }
}

/**
 * The mosaic of a group without an image ([Depot.mosaiques]) as a round image of
 * [cote] px, for notifications: the same positions as the app
 * ([ca.jasette.android.ui.placesMosaique]), round photos or initials on
 * their color. Null without members.
 */
fun mosaiqueRonde(ctx: Context, membres: List<MembreMosaique>?, cote: Int = 256): Bitmap? {
    if (membres.isNullOrEmpty()) return null
    val p = ca.jasette.android.ui.placesMosaique(membres.size)
    val d = (cote * p.cote).toInt().coerceAtLeast(1)
    val sortie = Bitmap.createBitmap(cote, cote, Bitmap.Config.ARGB_8888)
    val toile = Canvas(sortie)
    val pinceau = Paint(Paint.ANTI_ALIAS_FLAG)
    for ((m, place) in membres.zip(p.places)) {
        val x = place.first * cote
        val y = place.second * cote
        // A white border separates overlapping members.
        pinceau.color = android.graphics.Color.WHITE
        toile.drawCircle(x + d / 2f, y + d / 2f, d / 2f + cote * 0.012f, pinceau)
        val photo = avatarRond(ctx, m.photo)?.let { Bitmap.createScaledBitmap(it, d, d, true) }
        if (photo != null) {
            toile.drawBitmap(photo, x, y, null)
            continue
        }
        val couleur = ca.jasette.android.ui.couleurHex(m.couleur)?.let { it.toArgb() }
            ?: 0xFF3B82F6.toInt() // the accent, like the app's colorless avatars
        pinceau.color = couleur
        toile.drawCircle(x + d / 2f, y + d / 2f, d / 2f, pinceau)
        val i = ca.jasette.android.ui.initialesMembre(m.nom) ?: continue
        pinceau.color = android.graphics.Color.WHITE
        pinceau.textSize = d * 0.38f
        pinceau.textAlign = Paint.Align.CENTER
        pinceau.isFakeBoldText = true
        val base = y + d / 2f - (pinceau.descent() + pinceau.ascent()) / 2f
        toile.drawText(i, x + d / 2f, base, pinceau)
        pinceau.isFakeBoldText = false
    }
    return sortie
}
