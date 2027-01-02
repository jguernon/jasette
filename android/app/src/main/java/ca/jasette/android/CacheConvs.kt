package ca.jasette.android

import android.content.Context
import android.os.Handler
import android.os.Looper
import android.util.Log
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.security.MessageDigest
import java.util.concurrent.Executors

/**
 * The local cache of conversations and messages: enough to show everything at
 * launch, before the services are connected, and to open a
 * conversation without waiting for its reply.
 *
 * Stored in the app's private files (`<files>/cache-convs/`):
 * - `listes/<service>.json`: the service's last conversation list
 *   (inbox and archives, [MAX_CONVS] each at most) and the
 *   already downloaded photos of these conversations;
 * - `fils/<service>-<hash>.json`: the [MAX_MSGS] last messages of a
 *   conversation, and the already downloaded files of their attachments;
 *   [MAX_CONVS] conversations per service at most (the most recent).
 *
 * [Depot] reports what changes ([noterListes], [noterFil]) on the main
 * thread; writing is batched ([DELAI_MS] after the first change)
 * and done on a separate thread: never one write per event. The
 * photos and attachments themselves are not copied: they are already
 * in durable folders (`<files>/media` of the local bridges,
 * `<files>/distant/<host>` for a server's copies), never emptied at startup.
 */
object CacheConvs {
    private const val MAX_CONVS = 200
    private const val MAX_MSGS = 60
    private const val DELAI_MS = 2500L
    private const val ETIQUETTE = "jasette"

    private val principal = Handler(Looper.getMainLooper())
    /** A single write thread: writes and erasures keep their order. */
    private val ecrivain = Executors.newSingleThreadExecutor { r -> Thread(r, "cache-convs").apply { isDaemon = true } }
    private val verrou = Any()
    private var dossier: File? = null

    /** Incremented at each full erasure: an earlier write or read is abandoned. */
    @Volatile private var epoque = 0
    /** Same, per service (erasure of a single service). */
    private val epoquesService = IntArray(Service.entries.size)

    // On the main thread only.
    private var listesSales = false
    private val filsSales = HashSet<String>()
    private var prevu = false
    private val ecriture = Runnable { ecrire() }
    /** Have the disk threads been reread (in this process)? Before that, nothing is pruned. */
    private var filsCharges = false
    private var lectureFils = false

    private fun racine(ctx: Context) = File(ctx.applicationContext.filesDir, "cache-convs")
    private fun listes() = dossier?.let { File(it, "listes") }
    private fun fils() = dossier?.let { File(it, "fils") }

    fun initialiser(ctx: Context) {
        if (dossier == null) dossier = racine(ctx)
    }

    // ---- Reading (at startup) ----

    /** What we kept of a service's list. */
    class Listes(
        val convs: List<Conv>,
        val archives: List<Conv>,
        val avatars: Map<String, String>,
        val mosaiques: Map<String, List<MembreMosaique>> = emptyMap(),
    )

    /** The services with a kept list (to show them before the server announces them). */
    fun servicesGardes(): List<Service> {
        val d = listes() ?: return emptyList()
        return Service.entries.filter { File(d, "${it.cle}.json").isFile }
    }

    /** A service's kept list, or null. Small: read on the main thread, before connecting. */
    fun lireListes(service: Service): Listes? {
        val f = File(listes() ?: return null, "${service.cle}.json")
        if (!f.isFile) return null
        return try {
            val o = JSONObject(f.readText())
            fun convs(cle: String): List<Conv> {
                val a = o.optJSONArray(cle) ?: return emptyList()
                return (0 until a.length()).mapNotNull { a.optJSONObject(it)?.let { c -> Conv.de(c) } }
                    .filter { it.id.isNotEmpty() && Service.de(it.id) == service }
                    .distinctBy { it.id }
            }
            val av = HashMap<String, String>()
            o.optJSONObject("avatars")?.let { a ->
                for (k in a.keys()) {
                    val p = a.chaine(k)
                    if (p.isNotEmpty() && File(p).isFile) av[k] = p
                }
            }
            // Mosaics of groups without an image; a vanished photo becomes initials again.
            val mo = HashMap<String, List<MembreMosaique>>()
            o.optJSONObject("mosaiques")?.let { m ->
                for (k in m.keys()) {
                    val l = MembreMosaique.liste(m.optJSONArray(k)).map { if (it.photo != null && !File(it.photo).isFile) it.copy(photo = null) else it }
                    if (l.isNotEmpty()) mo[k] = l
                }
            }
            Listes(convs("convs"), convs("archives"), av, mo)
        } catch (e: Exception) {
            Log.w(ETIQUETTE, "cache des conversations (${service.court}) illisible : ignoré", e)
            null
        }
    }

    /** What we kept of a conversation. */
    class Fil(val conv: String, val messages: List<Msg>, val plus: Boolean, val medias: Map<String, String>)

    /**
     * Rereads the kept threads of [services] on a separate thread, then passes them to
     * [recu] on the main thread (only once per process).
     */
    fun lireFils(services: Collection<Service>, recu: (List<Fil>) -> Unit) {
        if (filsCharges || lectureFils) return
        val d = fils() ?: return
        lectureFils = true
        val e = epoque
        val epoques = services.associateWith { epoquesService[it.ordinal] }
        val cles = services.map { it.cle + "-" }
        ecrivain.execute {
            val lus = ArrayList<Fil>()
            for (f in d.listFiles().orEmpty()) {
                if (!f.name.endsWith(".json") || cles.none { f.name.startsWith(it) }) continue
                try {
                    val o = JSONObject(f.readText())
                    val conv = o.chaine("conv")
                    val a = o.optJSONArray("items") ?: continue
                    val msgs = (0 until a.length()).mapNotNull { a.optJSONObject(it)?.let { m -> Msg.de(m) } }
                        .filter { it.id.isNotEmpty() && !it.local }
                    if (conv.isEmpty() || msgs.isEmpty()) continue
                    val med = HashMap<String, String>()
                    o.optJSONObject("medias")?.let { m ->
                        for (k in m.keys()) {
                            val p = m.chaine(k)
                            if (p.isNotEmpty() && File(p).isFile) med[k] = p
                        }
                    }
                    lus.add(Fil(conv, msgs, o.optBoolean("plus", true), med))
                } catch (ex: Exception) {
                    Log.w(ETIQUETTE, "un fil du cache est illisible : effacé", ex)
                    f.delete()
                }
            }
            principal.post {
                lectureFils = false
                filsCharges = true
                if (e != epoque) return@post
                // A service erased during reading: its threads don't come back.
                recu(lus.filter { epoques[Service.de(it.conv)] == epoquesService[Service.de(it.conv).ordinal] })
            }
        }
    }

    // ---- Writing (batched) ----

    /** The conversation lists changed. */
    fun noterListes() {
        if (dossier == null) return
        listesSales = true
        prevoir()
    }

    /** A conversation's messages changed. */
    fun noterFil(conv: String) {
        if (dossier == null || conv.isEmpty()) return
        filsSales.add(conv)
        prevoir()
    }

    private fun prevoir() {
        if (prevu) return
        prevu = true
        principal.postDelayed(ecriture, DELAI_MS)
    }

    /** Writes what is pending right away (the app goes to the background or stops). */
    fun ecrireMaintenant() {
        if (prevu) ecrire()
    }

    private fun empreinte(id: String): String =
        MessageDigest.getInstance("SHA-1").digest(id.toByteArray()).joinToString("") { "%02x".format(it) }

    private fun nomFil(conv: String) = "${Service.de(conv).cle}-${empreinte(conv)}.json"

    /**
     * Takes on the main thread a copy of what changed (lists and
     * messages are immutable: copying the references is enough), then writes on
     * the write thread.
     */
    private fun ecrire() {
        principal.removeCallbacks(ecriture)
        prevu = false
        val lst = listes() ?: return
        val fl = fils() ?: return
        val e = epoque

        // Lists: only the services shown, and never an empty list
        // (a service that is off or not ready yet keeps its own; we only erase
        // on disconnection, through effacer()).
        val listesAEcrire = ArrayList<Pair<Service, JSONObject?>>()
        if (listesSales) {
            listesSales = false
            val convs = Depot.convs.toList()
            val archives = Depot.archives.toList()
            for (s in Depot.services) {
                if (Depot.smsActif && s == Service.GOOGLE) continue
                val c = convs.filter { it.service == s }.take(MAX_CONVS)
                val a = archives.filter { it.service == s }.take(MAX_CONVS)
                if (c.isEmpty() && a.isEmpty()) continue
                // With the parent spaces' icon (§5.13), kept under the parent's prefixed id.
                val cles = (c + a).map { it.id } + c.filter { it.parent.isNotEmpty() }.map { s.prefixe + it.parent }
                val av = cles.distinct().mapNotNull { k -> Depot.avatars[k]?.let { k to it } }
                listesAEcrire.add(s to JSONObject().apply {
                    put("convs", JSONArray(c.map { it.json() }))
                    put("archives", JSONArray(a.map { it.json() }))
                    put("avatars", JSONObject().apply { av.forEach { (k, v) -> put(k, v) } })
                    put("mosaiques", JSONObject().apply {
                        for (k in (c + a).filter { it.group }.map { it.id }) {
                            Depot.mosaiques[k]?.let { l -> put(k, JSONArray(l.map { it.json() })) }
                        }
                    })
                })
            }
        }

        // Threads: the MAX_MSGS last confirmed messages of each changed conversation.
        val gardes = convsGardees()
        val filsAEcrire = ArrayList<Pair<String, JSONObject?>>()
        for (conv in filsSales) {
            if (SmsJson.threadDe(conv) != null) continue
            val msgs = Depot.messages[conv].orEmpty().filter { !it.local }.takeLast(MAX_MSGS)
            if (msgs.isEmpty() || (gardes != null && conv !in gardes)) {
                filsAEcrire.add(nomFil(conv) to null)
                continue
            }
            val med = JSONObject()
            for (m in msgs) for (p in m.attachments) {
                Depot.medias[p.mediaId]?.let { if (!p.mediaId.startsWith("local:")) med.put(p.mediaId, it) }
            }
            // "Older": also true if older messages were cut.
            val plus = Depot.plusAnciens[conv] != false || Depot.messages[conv].orEmpty().count { !it.local } > msgs.size
            filsAEcrire.add(nomFil(conv) to JSONObject().put("conv", conv).put("plus", plus).put("medias", med)
                .put("items", JSONArray(msgs.map { it.json() })))
        }
        filsSales.clear()
        // Threads that left the MAX_CONVS most recent of their service: erased.
        val aEffacer = if (gardes == null) emptyList() else {
            Depot.messages.keys.filter { it !in gardes }.map { nomFil(it) }
        }

        ecrivain.execute {
            synchronized(verrou) {
                if (e != epoque) return@execute
                try {
                    lst.mkdirs()
                    fl.mkdirs()
                    for ((s, o) in listesAEcrire) ecrireFichier(File(lst, "${s.cle}.json"), o!!.toString())
                    for ((nom, o) in filsAEcrire) {
                        if (o == null) File(fl, nom).delete() else ecrireFichier(File(fl, nom), o.toString())
                    }
                    for (nom in aEffacer) File(fl, nom).delete()
                } catch (ex: Exception) {
                    Log.w(ETIQUETTE, "cache des conversations : écriture impossible", ex)
                }
            }
        }
    }

    /**
     * The conversations whose messages we keep: the [MAX_CONVS] most
     * recent (last message) of each service. Null until the disk
     * threads have been reread (we don't know everything yet).
     */
    private fun convsGardees(): Set<String>? {
        if (!filsCharges) return null
        val parService = Depot.messages.entries
            .mapNotNull { (k, v) -> v.lastOrNull { !it.local }?.let { k to it.time } }
            .groupBy { Service.de(it.first) }
        return parService.values.flatMap { l -> l.sortedByDescending { it.second }.take(MAX_CONVS).map { it.first } }.toSet()
    }

    /** Temporary file then rename: never a half-written cache. */
    private fun ecrireFichier(f: File, texte: String) {
        val tmp = File(f.parentFile, f.name + ".tmp")
        tmp.writeText(texte)
        if (!tmp.renameTo(f)) {
            f.delete()
            if (!tmp.renameTo(f)) tmp.delete()
        }
    }

    // ---- Erasure ----

    /** A service is disconnected (« Déconnecter », unpair): its cache goes. */
    fun effacer(service: Service) {
        val d = dossier ?: return
        epoquesService[service.ordinal]++
        val prefixe = service.cle + "-"
        filsSales.removeAll { Service.de(it) == service }
        ecrivain.execute {
            synchronized(verrou) {
                File(d, "listes/${service.cle}.json").delete()
                File(d, "fils").listFiles()?.forEach { if (it.name.startsWith(prefixe)) it.delete() }
            }
        }
    }

    /** Mode change (another server, or no server anymore): the whole cache goes. */
    fun toutEffacer() {
        val d = dossier ?: return
        principal.removeCallbacks(ecriture)
        prevu = false
        listesSales = false
        filsSales.clear()
        filsCharges = false
        synchronized(verrou) {
            epoque++
            d.deleteRecursively()
        }
    }
}
