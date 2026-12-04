package ca.jasette.android

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.util.Log
import android.view.View
import android.widget.RemoteViews
import android.widget.RemoteViewsService
import ca.jasette.android.ui.Continuite
import ca.jasette.android.ui.convMarquee
import ca.jasette.android.ui.libelleEcheance
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.util.concurrent.Executors

/**
 * The AI's important reminders widget: the near or past deadlines (§10 bis,
 * [Continuite.echeances], the ✨ on the avatars), one per row, the most urgent
 * first, on the dark theme's colors (#1c1c1e background, #2c2c2e cards, #2f6bff
 * blue, red when late). Resizable; the list scrolls; a tap opens the conversation.
 *
 * Like the Head widget (WidgetHead.kt), the app writes what it shows into
 * `<files>/widget-rappels.json` ([noter], batched) and the widget only reads it.
 * Never a private conversation.
 */
class WidgetRappels : AppWidgetProvider() {
    override fun onUpdate(ctx: Context, gestionnaire: AppWidgetManager, ids: IntArray) {
        dessiner(ctx.applicationContext, ids)
    }

    /** Resized (or turned): the texts are drawn again at the new width. */
    override fun onAppWidgetOptionsChanged(ctx: Context, gestionnaire: AppWidgetManager, id: Int, options: android.os.Bundle) {
        dessiner(ctx.applicationContext, intArrayOf(id))
    }

    companion object {
        private const val ETIQUETTE = "jasette-widget"
        private const val DELAI_MS = 1500L
        internal const val COTE_AVATAR = 120

        private val principal = Handler(Looper.getMainLooper())
        private val fil = Executors.newSingleThreadExecutor { r -> Thread(r, "widget-rappels").apply { isDaemon = true } }
        @Volatile private var appli: Context? = null
        private var prevu = false
        private var dernier = ""
        private val maj = Runnable {
            prevu = false
            ecrire()
        }

        fun initialiser(ctx: Context) {
            if (appli == null) appli = ctx.applicationContext
        }

        /** The deadlines, names or photos changed: rewritten (batched). */
        fun noter() {
            if (appli == null || prevu) return
            prevu = true
            principal.postDelayed(maj, DELAI_MS)
        }

        internal fun fichier(ctx: Context) = File(ctx.filesDir, "widget-rappels.json")

        /** On the main thread: the reminders now, then written and redrawn on [fil]. */
        private fun ecrire() {
            val a = appli ?: return
            val tous = Continuite.echeances.values.flatten()
                .filter { !Marques.estPrivee(it.conv) && !Marques.estEcartee(it.conv) }
                .sortedWith(compareByDescending<Continuite.Echeance> { it.retard }.thenBy { it.quand })
            val liste = JSONArray()
            for (e in tous) {
                val c = convMarquee(e.conv)
                val f = Raccourcis.fiche(c)
                liste.put(
                    JSONObject().put("conv", e.conv).put("nom", f.nom).put("photo", f.photo ?: "")
                        .put("couleur", f.couleur).put("groupe", c.group)
                        .put("texte", e.texte).put("date", libelleEcheance(e.echeance)?.removePrefix("📅 ").orEmpty())
                        .put("retard", e.retard),
                )
            }
            val texte = liste.toString()
            if (texte == dernier) return
            dernier = texte
            fil.execute {
                try {
                    fichier(a).writeText(texte)
                } catch (e: Exception) {
                    Log.w(ETIQUETTE, "rappels, écriture : ${e.message}")
                }
                val g = AppWidgetManager.getInstance(a)
                val ids = g.getAppWidgetIds(ComponentName(a, WidgetRappels::class.java))
                if (ids.isNotEmpty()) dessiner(a, ids)
            }
        }

        private fun nombre(ctx: Context): Int = try {
            JSONArray(fichier(ctx).readText()).length()
        } catch (_: Exception) {
            0
        }

        private fun dessiner(ctx: Context, ids: IntArray) {
            val g = AppWidgetManager.getInstance(ctx)
            val n = nombre(ctx)
            for (id in ids) {
                val vue = RemoteViews(ctx.packageName, R.layout.widget_rappels)
                vue.setTextViewText(R.id.titre, t("Rappels importants"))
                vue.setTextViewText(R.id.compte, if (n > 0) n.toString() else "")
                vue.setTextViewText(R.id.vide, t("Aucun rappel pour l'instant. Les échéances que l'IA trouve dans tes conversations s'affichent ici."))
                // The list comes from WidgetRappelsService (one per widget: its id in the address).
                val service = Intent(ctx, WidgetRappelsService::class.java)
                    .putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, id)
                service.data = Uri.parse(service.toUri(Intent.URI_INTENT_SCHEME))
                @Suppress("DEPRECATION")
                vue.setRemoteAdapter(R.id.liste, service)
                vue.setEmptyView(R.id.liste, R.id.vide)
                // A tap on a reminder: the template, completed by each row's conversation.
                val modele = Intent(ctx, MainActivity::class.java).setAction(Intent.ACTION_VIEW)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                val drapeaux = PendingIntent.FLAG_UPDATE_CURRENT or
                    if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0
                vue.setPendingIntentTemplate(R.id.liste, PendingIntent.getActivity(ctx, 7301, modele, drapeaux))
                // The header opens Jasette.
                vue.setOnClickPendingIntent(
                    R.id.entete,
                    PendingIntent.getActivity(
                        ctx, 7302, Intent(ctx, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
                    ),
                )
                try {
                    g.updateAppWidget(id, vue)
                    @Suppress("DEPRECATION")
                    g.notifyAppWidgetViewDataChanged(id, R.id.liste)
                } catch (e: Exception) {
                    Log.w(ETIQUETTE, "rappels, dessin : ${e.message}")
                }
            }
        }
    }
}

/** The rows of the reminders widget, read from `widget-rappels.json`. */
class WidgetRappelsService : RemoteViewsService() {
    override fun onGetViewFactory(intent: Intent): RemoteViewsFactory =
        Fabrique(applicationContext, intent.getIntExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, AppWidgetManager.INVALID_APPWIDGET_ID))

    private class Rappel(
        val conv: String, val nom: String, val photo: String, val couleur: String, val groupe: Boolean,
        val texte: String, val date: String, val retard: Boolean,
    )

    private class Fabrique(val ctx: Context, val id: Int) : RemoteViewsFactory {
        private var rappels: List<Rappel> = emptyList()
        private val images = HashMap<String, Bitmap>()
        private var largeurTexte = 0

        /**
         * The text's width in px: the widget's (portrait: its min width,
         * landscape: its max), less the margins of widget_rappels.xml and
         * widget_rappels_item.xml (10 + 10, card 10 + 10, avatar 40, gap 10).
         */
        private fun largeur(): Int {
            val o = AppWidgetManager.getInstance(ctx).getAppWidgetOptions(id)
            val paysage = ctx.resources.configuration.orientation == android.content.res.Configuration.ORIENTATION_LANDSCAPE
            val w = o.getInt(if (paysage) AppWidgetManager.OPTION_APPWIDGET_MAX_WIDTH else AppWidgetManager.OPTION_APPWIDGET_MIN_WIDTH)
                .takeIf { it > 0 } ?: 300
            return ((w - 90) * ctx.resources.displayMetrics.density).toInt().coerceAtLeast(80)
        }

        override fun onCreate() {}

        override fun onDataSetChanged() {
            rappels = try {
                val l = JSONArray(WidgetRappels.fichier(ctx).readText())
                (0 until l.length()).map { i ->
                    val o = l.getJSONObject(i)
                    Rappel(
                        o.optString("conv"), o.optString("nom"), o.optString("photo"), o.optString("couleur"),
                        o.optBoolean("groupe"), o.optString("texte"), o.optString("date"), o.optBoolean("retard"),
                    )
                }
            } catch (_: Exception) {
                emptyList()
            }
            images.clear()
            largeurTexte = if (id == AppWidgetManager.INVALID_APPWIDGET_ID) 0 else largeur()
        }

        override fun onDestroy() {
            images.clear()
        }

        override fun getCount() = rappels.size

        override fun getViewAt(position: Int): RemoteViews {
            val v = RemoteViews(ctx.packageName, R.layout.widget_rappels_item)
            val r = rappels.getOrNull(position) ?: return v
            val image = images.getOrPut(r.conv) {
                val cote = WidgetRappels.COTE_AVATAR
                (avatarRond(ctx, r.photo.ifEmpty { null }) ?: Raccourcis.initiales(r.nom, r.couleur, r.groupe))
                    .let { Bitmap.createScaledBitmap(it, cote, cote, true) }
            }
            v.setImageViewBitmap(R.id.avatar, image)
            v.setTextViewText(R.id.nom, r.nom)
            val dessin = WidgetTexte.image(ctx, r.texte, largeurTexte.takeIf { it > 0 } ?: (210 * ctx.resources.displayMetrics.density).toInt())
            if (dessin != null) {
                v.setViewVisibility(R.id.texte, View.VISIBLE)
                v.setImageViewBitmap(R.id.texte, dessin)
                v.setContentDescription(R.id.texte, WidgetTexte.simple(r.texte))
            } else {
                v.setViewVisibility(R.id.texte, View.GONE)
            }
            if (r.date.isEmpty()) {
                v.setViewVisibility(R.id.date, View.GONE)
            } else {
                v.setViewVisibility(R.id.date, View.VISIBLE)
                v.setTextViewText(R.id.date, r.date)
                v.setInt(R.id.date, "setBackgroundResource", if (r.retard) R.drawable.widget_pastille_rouge else R.drawable.widget_pastille_bleue)
            }
            // Completes the list's template: this reminder's conversation.
            val complement = Intent()
                .setData(Uri.parse("jasette-rappel:" + Uri.encode(r.conv)))
                .putExtra(MainActivity.EXTRA_CONV, r.conv)
            v.setOnClickFillInIntent(R.id.item, complement)
            return v
        }

        override fun getLoadingView(): RemoteViews? = null
        override fun getViewTypeCount() = 1
        override fun getItemId(position: Int) = position.toLong()
        override fun hasStableIds() = false
    }
}
