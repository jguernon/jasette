package ca.jasette.android

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.ColorMatrix
import android.graphics.ColorMatrixColorFilter
import android.graphics.LinearGradient
import android.graphics.Paint
import android.graphics.PorterDuff
import android.graphics.PorterDuffXfermode
import android.graphics.RectF
import android.graphics.Shader
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.util.Log
import android.view.View
import android.widget.RemoteViews
import ca.jasette.android.ui.ServicesCaches
import ca.jasette.android.ui.convMarquee
import ca.jasette.android.ui.grise
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.util.concurrent.Executors

/**
 * The Head widget: the Head grid on the home screen, with no background (the
 * wallpaper shows through), a round avatar and the first name per person, the
 * dot of the unread ones; a tap opens the conversation in Jasette.
 *
 * The app writes what the widget shows into `<files>/widget-head.json`
 * ([noter], batched, on each change of the conversations or of the marks);
 * the widget only reads that file: it is drawn even when the app is not
 * running. Like the inbox's Head: never a private conversation, spam,
 * the trash or a hidden service.
 */
class WidgetHead : AppWidgetProvider() {
    override fun onUpdate(ctx: Context, gestionnaire: AppWidgetManager, ids: IntArray) {
        dessinerTout(ctx, ids)
    }

    /** Drawn off the main thread; the broadcast stays alive until done. */
    private fun dessinerTout(ctx: Context, ids: IntArray) {
        val a = ctx.applicationContext
        val r = goAsync()
        fil.execute {
            try {
                dessiner(a, ids)
            } finally {
                r.finish()
            }
        }
    }

    override fun onAppWidgetOptionsChanged(ctx: Context, gestionnaire: AppWidgetManager, id: Int, options: Bundle) {
        dessinerTout(ctx, intArrayOf(id))
    }

    companion object {
        private const val ETIQUETTE = "jasette-widget"
        private const val DELAI_MS = 1500L
        /** The most cells drawn (RemoteViews has a size limit: the bitmaps). */
        private const val MAX_CASES = 24
        private const val COTE_AVATAR = 216

        private val principal = Handler(Looper.getMainLooper())
        private val fil = Executors.newSingleThreadExecutor { r -> Thread(r, "widget-head").apply { isDaemon = true } }
        @Volatile private var appli: Context? = null
        private var prevu = false
        private var dernier = ""
        private val maj = Runnable {
            prevu = false
            ecrire()
        }

        fun initialiser(ctx: Context) {
            if (appli != null) return
            appli = ctx.applicationContext
            principal.postDelayed(tour, TOUR_MS)
        }

        /**
         * Presence, stories, the AI's deadlines and notes change without a list change:
         * looked at again every [TOUR_MS] while the app runs (nothing is redrawn if unchanged).
         */
        private const val TOUR_MS = 30_000L
        private val tour: Runnable = object : Runnable {
            override fun run() {
                noter()
                // The reminders widget too: a deadline becomes late with time.
                WidgetRappels.noter()
                principal.postDelayed(this, TOUR_MS)
            }
        }

        /** A drawing setting changed: rewritten and redrawn right away. */
        fun redessiner() {
            if (appli == null) return
            principal.removeCallbacks(maj)
            prevu = false
            dernier = ""
            ecrire()
        }

        /** The Head, the conversations or their unread changed: rewritten (batched). */
        fun noter() {
            if (appli == null || prevu) return
            prevu = true
            principal.postDelayed(maj, DELAI_MS)
        }

        private fun fichier(ctx: Context) = File(ctx.filesDir, "widget-head.json")

        /** On the main thread: what the Head shows now, then written and drawn on [fil]. */
        private fun ecrire() {
            val a = appli ?: return
            val liste = JSONArray()
            for (id in Marques.headAffiche) {
                if (Marques.estPrivee(id) || Marques.estEcartee(id) || ServicesCaches.cache(Service.de(id))) continue
                val c = convMarquee(id)
                val f = Raccourcis.fiche(c)
                val nom = if (c.name.isEmpty() && Depot.conv(id) == null) "" else f.nom
                val prenom = if (c.group) nom else nom.split(Regex("\\s+")).firstOrNull() ?: nom
                // As in the app's Head cell (ui/Vues.kt, CaseHead): online, story,
                // the AI's deadline, the Instagram note, a disconnected service.
                val story = Stories.pour(c)
                val echeance = when {
                    ca.jasette.android.ui.Continuite.echeanceDe(id) == null -> 0
                    ca.jasette.android.ui.Continuite.enRetard(id) -> 2
                    else -> 1
                }
                val absente = ca.jasette.android.ui.absence(id)
                liste.put(
                    JSONObject().put("id", id).put("nom", prenom).put("photo", f.photo ?: "")
                        .put("couleur", f.couleur).put("groupe", c.group).put("non_lu", c.unread)
                        .put("en_ligne", Depot.presenceDe(c)?.online == true)
                        .put("story", if (story == null) "" else if (story.service == "instagram") "instagram" else "facebook")
                        .put("echeance", echeance)
                        .put("note", Notes.deContact(id)?.text.orEmpty())
                        .put("grise", absente.grise())
                        .put("bordure", Marques.widgetBordure),
                )
            }
            val texte = liste.toString()
            if (texte == dernier) return
            dernier = texte
            fil.execute {
                try {
                    fichier(a).writeText(texte)
                } catch (e: Exception) {
                    Log.w(ETIQUETTE, "écriture : ${e.message}")
                }
                val ids = AppWidgetManager.getInstance(a).getAppWidgetIds(ComponentName(a, WidgetHead::class.java))
                if (ids.isNotEmpty()) dessiner(a, ids)
            }
        }

        private class Case(
            val id: String, val nom: String, val photo: String, val couleur: String, val groupe: Boolean, val nonLu: Boolean,
            val enLigne: Boolean, val story: String, val echeance: Int, val note: String, val grise: Boolean,
            val bordure: String,
        )

        private fun lire(ctx: Context): List<Case> = try {
            val l = JSONArray(fichier(ctx).readText())
            (0 until l.length()).map { i ->
                val o = l.getJSONObject(i)
                Case(
                    o.optString("id"), o.optString("nom"), o.optString("photo"), o.optString("couleur"), o.optBoolean("groupe"), o.optBoolean("non_lu"),
                    o.optBoolean("en_ligne"), o.optString("story"), o.optInt("echeance"), o.optString("note"), o.optBoolean("grise"),
                    o.optString("bordure", "transparent"),
                )
            }
        } catch (_: Exception) {
            emptyList()
        }

        /** Draws each widget [ids] from the file (on [fil]). */
        private fun dessiner(ctx: Context, ids: IntArray) {
            val gestionnaire = AppWidgetManager.getInstance(ctx)
            val cases = lire(ctx).filter { it.id.isNotEmpty() }
            val images = HashMap<String, Bitmap>()
            for (id in ids) {
                val o = gestionnaire.getAppWidgetOptions(id)
                // Portrait: the min width; the max height (the launcher's own reading).
                val largeur = o.getInt(AppWidgetManager.OPTION_APPWIDGET_MIN_WIDTH, 250).takeIf { it > 0 } ?: 250
                val hauteur = o.getInt(AppWidgetManager.OPTION_APPWIDGET_MAX_HEIGHT, 160).takeIf { it > 0 } ?: 160
                // A cell: about 74 dp wide (54 dp avatar) and 84 dp high (avatar and name).
                val colonnes = (largeur / 74).coerceIn(1, 8)
                val rangees = (hauteur / 84).coerceAtLeast(1)
                // A single short row (about one home-screen cell): no room for the notes' bubble.
                val serre = hauteur < 104
                val montrees = cases.take(minOf(MAX_CASES, colonnes * rangees))
                // The avatar grows with the room each cell gets (Android 12+): the cell's
                // width less a margin, its height less the first name (and the note's bubble).
                val lignes = ((montrees.size + colonnes - 1) / colonnes).coerceAtLeast(1)
                val hauteurCase = (hauteur - 4) / lignes
                val avatarDp = minOf(largeur / colonnes - 6, hauteurCase - 24 - if (serre) 0 else 17).coerceIn(40, 76)
                val vue = RemoteViews(ctx.packageName, R.layout.widget_head)
                vue.removeAllViews(R.id.grille)
                if (montrees.isEmpty()) {
                    vue.setViewVisibility(R.id.vide, View.VISIBLE)
                    vue.setTextViewText(
                        R.id.vide,
                        t("Ton Head est vide : appui long sur une conversation › Ajouter au Head."),
                    )
                    vue.setOnClickPendingIntent(R.id.vide, ouvrir(ctx, ""))
                } else {
                    vue.setViewVisibility(R.id.vide, View.GONE)
                    for (rangee in montrees.chunked(colonnes)) {
                        val r = RemoteViews(ctx.packageName, R.layout.widget_head_rangee)
                        // The first cell on the left edge, the last on the right edge, the space
                        // shared equally between them; a short last row keeps the columns (hidden cells).
                        for (j in 0 until colonnes) {
                            if (j > 0) r.addView(R.id.rangee, RemoteViews(ctx.packageName, R.layout.widget_head_vide))
                            val v = RemoteViews(ctx.packageName, R.layout.widget_head_case)
                            if (android.os.Build.VERSION.SDK_INT >= 31) {
                                v.setViewLayoutWidth(R.id.case_head, avatarDp.toFloat(), android.util.TypedValue.COMPLEX_UNIT_DIP)
                            }
                            val c = rangee.getOrNull(j)
                            if (c == null) {
                                v.setViewVisibility(R.id.case_head, View.INVISIBLE)
                                r.addView(R.id.rangee, v)
                                continue
                            }
                            val image = images.getOrPut(c.id) { image(ctx, c) }
                            v.setImageViewBitmap(R.id.avatar, image)
                            if (android.os.Build.VERSION.SDK_INT >= 31) {
                                v.setViewLayoutWidth(R.id.cadre_avatar, avatarDp.toFloat(), android.util.TypedValue.COMPLEX_UNIT_DIP)
                                v.setViewLayoutHeight(R.id.cadre_avatar, avatarDp.toFloat(), android.util.TypedValue.COMPLEX_UNIT_DIP)
                            }
                            v.setTextViewText(R.id.nom, c.nom)
                            v.setTextColor(R.id.nom, if (c.grise) 0xB3FFFFFF.toInt() else 0xFFFFFFFF.toInt())
                            v.setViewVisibility(R.id.deconnecte, if (c.grise) View.VISIBLE else View.GONE)
                            v.setTextViewText(R.id.deconnecte, t("déconnecté"))
                            // The Instagram note: a small bubble above the avatar, as in the app.
                            v.setViewVisibility(R.id.note, if (serre) View.GONE else if (c.note.isEmpty()) View.INVISIBLE else View.VISIBLE)
                            v.setTextViewText(R.id.note, c.note)
                            v.setContentDescription(R.id.case_head, c.nom)
                            v.setOnClickPendingIntent(R.id.case_head, ouvrir(ctx, c.id))
                            r.addView(R.id.rangee, v)
                        }
                        vue.addView(R.id.grille, r)
                    }
                }
                try {
                    gestionnaire.updateAppWidget(id, vue)
                } catch (e: Exception) {
                    Log.w(ETIQUETTE, "dessin : ${e.message}")
                }
            }
        }

        /**
         * The cell's image: the round avatar (gray if its service is disconnected), the
         * story ring, the online dot (bottom left), the deadline ✨ (top right, red if
         * late) and the unread dot (top right, top left when there is a ✨).
         */
        private fun image(ctx: Context, c: Case): Bitmap {
            val cote = COTE_AVATAR
            val bmp = Bitmap.createBitmap(cote, cote, Bitmap.Config.ARGB_8888)
            val toile = Canvas(bmp)
            val anneau = cote * 0.05f
            val ecart = cote * 0.035f
            val dedans = if (c.story.isNotEmpty()) (cote - 2 * (anneau + ecart)).toInt() else cote
            val photo = avatarRond(ctx, c.photo.ifEmpty { null }) ?: Raccourcis.initiales(c.nom, c.couleur, c.groupe)
            val p = Paint(Paint.ANTI_ALIAS_FLAG or Paint.FILTER_BITMAP_FLAG)
            if (c.grise) p.colorFilter = ColorMatrixColorFilter(ColorMatrix().apply { setSaturation(0f) }).also { p.alpha = 190 }
            val decal = (cote - dedans) / 2f
            toile.drawBitmap(photo, null, RectF(decal, decal, decal + dedans, decal + dedans), p)
            if (c.story.isNotEmpty()) {
                val couleurs = if (c.story == "instagram") {
                    intArrayOf(0xfffeda75.toInt(), 0xfffa7e1e.toInt(), 0xffd62976.toInt(), 0xff962fbf.toInt(), 0xff4f5bd5.toInt())
                } else {
                    intArrayOf(0xff1877f2.toInt(), 0xff00c6ff.toInt())
                }
                val trait = Paint(Paint.ANTI_ALIAS_FLAG).apply {
                    style = Paint.Style.STROKE
                    strokeWidth = anneau
                    shader = LinearGradient(0f, cote.toFloat(), cote.toFloat(), 0f, couleurs, null, Shader.TileMode.CLAMP)
                }
                toile.drawCircle(cote / 2f, cote / 2f, cote / 2f - anneau / 2f, trait)
            }
            val blanc = Paint(Paint.ANTI_ALIAS_FLAG).apply { color = 0xFFFFFFFF.toInt() }
            // Each indicator's rim is cut out (transparent): the wallpaper shows through
            // around it, and where two indicators overlap the later one cuts the earlier.
            // The rim's choice (Settings → Appearance): cut out, white or black.
            val decoupe = when (c.bordure) {
                "blanc" -> Paint(Paint.ANTI_ALIAS_FLAG).apply { color = 0xFFFFFFFF.toInt() }
                "noir" -> Paint(Paint.ANTI_ALIAS_FLAG).apply { color = 0xFF000000.toInt() }
                else -> Paint(Paint.ANTI_ALIAS_FLAG).apply { xfermode = PorterDuffXfermode(PorterDuff.Mode.CLEAR) }
            }
            fun pastille(cx: Float, cy: Float, r: Float, couleur: Int) {
                toile.drawCircle(cx, cy, r, decoupe)
                toile.drawCircle(cx, cy, r - cote * 0.025f, Paint(Paint.ANTI_ALIAS_FLAG).apply { color = couleur })
            }
            if (c.enLigne) {
                val r = cote * 0.13f
                pastille(r + cote * 0.02f, cote - r - cote * 0.02f, r, 0xff31c45a.toInt())
            }
            // The service's logo, bottom right, as on the app's avatars (ui/Commun.kt: 0.36 of
            // the avatar, a rounded square with a white rim), pulled in a little from the edge.
            try {
                val icone = ca.jasette.android.ui.iconeConv(c.id, Service.de(c.id))
                val sms = ca.jasette.android.ui.logoSms(icone)
                val logo = androidx.core.content.ContextCompat.getDrawable(ctx, icone)
                if (logo != null) {
                    val b = cote * 0.36f
                    val g = cote - b - cote * 0.035f
                    val h = cote - b
                    val rayon = b * 0.3f
                    toile.drawRoundRect(RectF(g, h, g + b, h + b), rayon, rayon, decoupe)
                    val bord = cote * 0.025f
                    val dedansLogo = RectF(g + bord, h + bord, g + b - bord, h + b - bord)
                    val couche = Bitmap.createBitmap(dedansLogo.width().toInt().coerceAtLeast(1), dedansLogo.height().toInt().coerceAtLeast(1), Bitmap.Config.ARGB_8888)
                    val tl = Canvas(couche)
                    if (sms) {
                        val zoom = ca.jasette.android.ui.ZOOM_SMS
                        tl.scale(zoom, zoom, couche.width / 2f, couche.height / 2f)
                    }
                    logo.setBounds(0, 0, couche.width, couche.height)
                    logo.draw(tl)
                    // Clipped to its rounded square.
                    val masque = Paint(Paint.ANTI_ALIAS_FLAG).apply { shader = android.graphics.BitmapShader(couche, Shader.TileMode.CLAMP, Shader.TileMode.CLAMP) }
                    toile.save()
                    toile.translate(dedansLogo.left, dedansLogo.top)
                    val rr = rayon - bord
                    toile.drawRoundRect(RectF(0f, 0f, couche.width.toFloat(), couche.height.toFloat()), rr, rr, masque)
                    toile.restore()
                }
            } catch (e: Exception) {
                Log.w(ETIQUETTE, "logo : ${e.message}")
            }
            if (c.echeance > 0) {
                val r = cote * 0.18f
                val cx = cote - r - cote * 0.035f
                val cy = r
                pastille(cx, cy, r, if (c.echeance == 2) 0xffe5484d.toInt() else 0xff2f6bff.toInt())
                // The app's sparkles (ui/Continuite.kt), white, in a 24-unit box.
                val trace = androidx.core.graphics.PathParser.createPathFromPathData(TRACE_ETINCELLES)
                val d = r * 2 * 0.62f
                toile.save()
                toile.translate(cx - d / 2f, cy - d / 2f - cote * 0.007f)
                toile.scale(d / 24f, d / 24f)
                toile.drawPath(trace, blanc)
                toile.restore()
            }
            if (c.nonLu) {
                val r = cote * 0.12f
                pastille(if (c.echeance > 0) r + cote * 0.035f else cote - r - cote * 0.035f, r, r, 0xff2f6bff.toInt())
            }
            // A margin all around: no dot, ✨ or logo ever touches the widget's edge,
            // whatever screen (the launcher clips what overflows).
            val marge = (cote * 0.06f).toInt()
            val final = Bitmap.createBitmap(cote + 2 * marge, cote + 2 * marge, Bitmap.Config.ARGB_8888)
            Canvas(final).drawBitmap(bmp, marge.toFloat(), marge.toFloat(), Paint(Paint.FILTER_BITMAP_FLAG))
            return final
        }

        private const val TRACE_ETINCELLES =
            "M11,2C11.6,7.6 13.4,9.4 19,10C13.4,10.6 11.6,12.4 11,18C10.4,12.4 8.6,10.6 3,10C8.6,9.4 10.4,7.6 11,2Z" +
                "M19,14C19.3,16 20,16.7 22,17C20,17.3 19.3,18 19,20C18.7,18 18,17.3 16,17C18,16.7 18.7,16 19,14Z" +
                "M5,17C5.2,18.3 5.7,18.8 7,19C5.7,19.2 5.2,19.7 5,21C4.8,19.7 4.3,19.2 3,19C4.3,18.8 4.8,18.3 5,17Z"

        /** Opens Jasette on the conversation [conv] (only the app if empty). */
        private fun ouvrir(ctx: Context, conv: String): PendingIntent {
            val i = Intent(ctx, MainActivity::class.java)
                .setAction(Intent.ACTION_VIEW)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            if (conv.isNotEmpty()) {
                // A distinct address per person: Android would otherwise merge the PendingIntents.
                i.data = Uri.parse("jasette-head:" + Uri.encode(conv))
                i.putExtra(MainActivity.EXTRA_CONV, conv)
            }
            return PendingIntent.getActivity(ctx, conv.hashCode(), i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        }
    }
}
