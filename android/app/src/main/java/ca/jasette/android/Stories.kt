package ca.jasette.android

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.setValue
import org.json.JSONObject

/**
 * Contacts' stories (serveur/PROTOCOLE.md §5.15): who has an active Instagram
 * or Facebook story, for a ring around their avatar. Jasette
 * doesn't display the story: tapping the ring opens the link (the official app
 * takes it if installed), and remembers "opened" in the shared
 * `stories_ouvertes` mark. Nothing is ever marked seen at Meta.
 * Everything happens on the main thread.
 */
object Stories {
    /** A contact's active story (`stories` event). */
    data class Story(
        val conv: String,
        val latest: Long,
        val until: Long,
        val seen: Boolean,
        val link: String,
        /** "instagram" or "facebook". */
        val service: String,
    )

    /** Received stories, by service then by conversation (prefixed id). */
    private val parService = HashMap<Service, Map<String, Story>>()
    /** All of them, by conversation (prefixed id); the state observed by the UI. */
    val parConv = mutableStateMapOf<String, Story>()
    /** Why a service gives nothing (`indispo`), to show under the setting's box. */
    val indispo = mutableStateMapOf<Service, String>()

    /** The ring's clock: ticks every minute (an expired story disappears on its own). */
    var horloge by mutableLongStateOf(System.currentTimeMillis())
        private set
    private val principal = Handler(Looper.getMainLooper())
    private var enMarche = false
    private val tic = object : Runnable {
        override fun run() {
            horloge = System.currentTimeMillis()
            principal.postDelayed(this, 60_000L)
        }
    }

    fun demarrer() {
        if (enMarche) return
        enMarche = true
        principal.postDelayed(tic, 60_000L)
    }

    /** A `stories` event from a bridge (ids already prefixed). */
    fun recevoir(v: JSONObject, service: Service) {
        if (!Marques.stories || (service != Service.INSTAGRAM && service != Service.MESSENGER)) return
        val items = v.optJSONArray("items")
        val n = HashMap<String, Story>()
        if (items != null) for (i in 0 until items.length()) {
            val o = items.optJSONObject(i) ?: continue
            val conv = o.chaine("conv")
            val lien = o.chaine("link")
            if (conv.isEmpty() || !(lien.startsWith("https://www.instagram.com/") || lien.startsWith("https://www.facebook.com/"))) continue
            n[conv] = Story(
                conv, o.optLong("latest", 0), o.optLong("until", 0), o.optBoolean("seen"), lien,
                o.chaine("service").ifEmpty { if (service == Service.INSTAGRAM) "instagram" else "facebook" },
            )
        }
        val raison = v.chaine("indispo")
        if (raison.isNotEmpty()) indispo[service] = raison else indispo.remove(service)
        // The list replaces this service's previous one.
        parService[service] = n
        reconstruire()
    }

    private fun reconstruire() {
        val tout = HashMap<String, Story>()
        for (m in parService.values) tout.putAll(m)
        parConv.keys.filter { it !in tout }.forEach { parConv.remove(it) }
        for ((k, s) in tout) if (parConv[k] != s) parConv[k] = s
    }

    /** The service is unpaired: its stories are worthless. */
    fun oublier(service: Service) {
        parService.remove(service)
        indispo.remove(service)
        reconstruire()
    }

    /** Everything starts over (another server, local bridges). */
    fun vider() = regle(false)

    /** The setting changes: when off, everything is forgotten. */
    fun regle(oui: Boolean) {
        if (oui) return
        parService.clear()
        parConv.clear()
        indispo.clear()
    }

    /** The story of [id] to ring, or null (setting, expiry, already seen, already opened). */
    fun active(id: String): Story? {
        if (!Marques.stories) return null
        val s = parConv[id] ?: return null
        return s.takeIf { cercleVisible(it.latest, it.until, it.seen, Marques.storiesOuvertes[id], horloge) }
    }

    /**
     * The story to ring for [conv]'s avatar: its own, otherwise that of another
     * conversation of its person (Instagram before Facebook); [propre]:
     * its own only. Never for a group.
     */
    fun pour(conv: Conv, propre: Boolean = false): Story? {
        if (conv.group || conv.large || !Marques.stories || parConv.isEmpty()) return null
        if (propre) return active(conv.id)
        val ids = Marques.personnesAffichees.firstOrNull { conv.id in it.convs }?.convs ?: listOf(conv.id)
        return premiere(ids)
    }

    /** The first active story among [ids], Instagram before Facebook. */
    fun premiere(ids: List<String>): Story? {
        val a = ids.mapNotNull { active(it) }
        return a.firstOrNull { it.service == "instagram" } ?: a.firstOrNull()
    }

    /** Opens the story outside Jasette, then remembers it was opened (everywhere). */
    fun ouvrir(ctx: Context, s: Story) {
        runCatching {
            ctx.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(s.link)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        }
        Marques.storyOuverte(s.conv, s.latest)
    }
}

/**
 * The ring shows if the story isn't expired, not already seen, and more
 * recent than the one opened from Jasette ([ouverte], null: never). An
 * unknown time (0, Facebook): visible as long as it hasn't been opened.
 */
fun cercleVisible(latest: Long, until: Long, seen: Boolean, ouverte: Long?, maintenant: Long): Boolean =
    until > maintenant && !seen && (ouverte == null || latest > ouverte)
