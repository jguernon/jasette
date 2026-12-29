package ca.jasette.android

import android.content.Context
import android.content.SharedPreferences
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.Log
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.Inet4Address
import java.net.Inet6Address
import java.net.InetAddress
import java.net.URI
import java.net.URL
import java.security.MessageDigest
import java.util.concurrent.Executors

/**
 * A link preview (PROTOCOLE.md, §5.9): a message's `link_preview`
 * (provided by the service), or made by Jasette. The thumbnail: [image] (a
 * local file), [imageUrl] (to fetch) or [imageMedia] (an attachment to
 * request from the bridge).
 */
data class LienApercu(
    val url: String,
    val title: String,
    val description: String,
    val site: String,
    val image: String = "",
    val imageUrl: String = "",
    val imageMedia: Piece? = null,
) {
    fun json(): JSONObject {
        val o = JSONObject().put("url", url).put("title", title).put("description", description).put("site", site)
        if (image.isNotEmpty()) o.put("image", image)
        if (imageUrl.isNotEmpty()) o.put("image_url", imageUrl)
        imageMedia?.let { o.put("image_media", it.json()) }
        return o
    }

    /** The domain shown under the card. */
    val domaine get() = Liens.hote(url)?.removePrefix("www.") ?: ""

    /**
     * No image source (no file, address or attachment): Messenger
     * sends them this way for a shared Facebook reel. Jasette then fetches the
     * preview of [url] itself to take its image ([completePar]).
     */
    val sansImage get() = image.isEmpty() && imageUrl.isEmpty() && imageMedia == null

    /**
     * This preview (from the service) completed by the one Jasette fetched: the image
     * of [c], and its title, description and site where the service put none.
     * Without [c] (not found yet): this one as is.
     */
    fun completePar(c: LienApercu?): LienApercu {
        if (c == null) return this
        return LienApercu(
            url = url.ifBlank { c.url },
            title = title.ifBlank { c.title },
            description = description.ifBlank { c.description },
            site = site.ifBlank { c.site },
            image = c.image,
        )
    }

    companion object {
        fun de(o: JSONObject?): LienApercu? {
            if (o == null) return null
            val a = LienApercu(
                url = o.chaine("url"),
                title = o.chaine("title"),
                description = o.chaine("description"),
                site = o.chaine("site"),
                image = o.chaine("image"),
                imageUrl = o.chaine("image_url"),
                imageMedia = o.optJSONObject("image_media")?.let { Piece.de(it) }?.takeIf { it.mediaId.isNotEmpty() },
            )
            return a.takeIf { it.url.isNotEmpty() && (it.title.isNotEmpty() || it.description.isNotEmpty()) }
        }
    }
}

/** Links in the text, and previews we make ourselves (without a Jasette server). */
object Liens {
    private const val ETIQUETTE = "jasette-liens"
    private const val DELAI_MS = 5000
    private const val HTML_MAX = 2 shl 20
    private const val IMAGE_MAX = 8 shl 20
    private const val LARGEUR = 640
    /**
     * Facebook and Instagram refuse their pages to a logged-out browser,
     * but give their tags to Facebook's preview crawler: for their
     * pages only, we present ourselves as it. TikTok gives a browser an
     * empty page (« TikTok - Make Your Day », no image): the same for it.
     */
    private const val UA_ROBOT_FB = "facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)"

    internal fun uaPour(hote: String): String {
        val h = hote.lowercase().trimEnd('.')
        val meta = listOf("facebook.com", "fb.com", "fb.watch", "instagram.com", "tiktok.com").any { h == it || h.endsWith(".$it") }
        return if (meta) UA_ROBOT_FB else UA
    }

    private const val UA = "Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36"

    private fun horsLien(c: Char): Boolean =
        c.isWhitespace() || c.isISOControl() || c in "<>\"`«»“”‘’，。、「」" ||
            Character.isSurrogate(c) || c.code in 0x2600..0x27BF || c.code in 0x2B00..0x2BFF ||
            c.code == 0xFE0F || c.code == 0x200D || c.code == 0x200B || c.code == 0x2060

    /**
     * The text's addresses (http(s) and www.): their range and the address to open
     * (`www.…` becomes `https://www.…`), without the trailing punctuation.
     */
    /**
     * [texte] without the link leading to [url] (otherwise without the first link), and
     * without the spaces left around it.
     */
    fun sansLien(texte: String, url: String): String {
        val liens = trouver(texte)
        val (plage, _) = liens.firstOrNull { it.second == url || it.second.trimEnd('/') == url.trimEnd('/') }
            ?: liens.firstOrNull() ?: return texte
        // The punctuation that followed the lone address (« Lis ça : https://… . »)
        // no longer means anything; nor does a ":" that announced it.
        var avant = texte.substring(0, plage.first).trimEnd()
        var apres = texte.substring(plage.last + 1).trimStart()
        if (apres.all { it in ".,;:!?…" }) apres = ""
        if (apres.isEmpty()) avant = avant.trimEnd(':', ' ')
        return "$avant $apres".trim()
    }

    fun trouver(texte: String): List<Pair<IntRange, String>> {
        val r = ArrayList<Pair<IntRange, String>>()
        val bas = texte.lowercase(java.util.Locale.ROOT)
        if (bas.length != texte.length) return r
        var i = 0
        while (i < texte.length) {
            val www = when {
                bas.startsWith("https://", i) || bas.startsWith("http://", i) -> false
                bas.startsWith("www.", i) -> true
                else -> null
            }
            val p = if (i > 0) texte[i - 1] else ' '
            val frontiere = !(p.isLetterOrDigit() || p in ".@/-_")
            if (www == null || !frontiere) {
                i++
                continue
            }
            var fin = i
            while (fin < texte.length && !horsLien(texte[fin])) fin++
            while (fin > i) {
                val c = texte[fin - 1]
                val morceau = texte.substring(i, fin)
                val enlever = when (c) {
                    '.', ',', ';', ':', '!', '?', '\'', '…', '*', '_' -> true
                    ')' -> morceau.count { it == '(' } < morceau.count { it == ')' }
                    ']' -> morceau.count { it == '[' } < morceau.count { it == ']' }
                    '}' -> morceau.count { it == '{' } < morceau.count { it == '}' }
                    else -> false
                }
                if (!enlever) break
                fin--
            }
            val brut = texte.substring(i, fin)
            val sansSchema = if (www) brut else brut.substringAfter("://", "")
            val hote = sansSchema.split('/', '?', '#').first()
            val valide = if (www) {
                hote.length > 4 && hote.substring(4).contains('.') && !hote.endsWith('.')
            } else {
                hote.any { it.isLetterOrDigit() }
            }
            if (valide) {
                r.add(i until fin to (if (www) "https://$brut" else brut))
                i = maxOf(fin, i + 1)
            } else {
                i += 4
            }
        }
        return r
    }

    fun premier(texte: String): String? {
        if (!texte.contains("://") && !texte.contains("www.", ignoreCase = true)) return null
        return trouver(texte).firstOrNull()?.second
    }

    fun hote(url: String): String? = try {
        URI(url).host?.lowercase()?.takeIf { it.isNotEmpty() }
    } catch (_: Exception) {
        url.substringAfter("://").split('/', '?', '#', ':').firstOrNull()?.lowercase()?.takeIf { it.isNotEmpty() }
    }

    // ---- Network safeguards ----

    /** Addresses a preview never reaches (local network, loopback, reserved ranges). */
    fun ipInterdite(a: InetAddress): Boolean {
        if (a.isLoopbackAddress || a.isSiteLocalAddress || a.isLinkLocalAddress || a.isAnyLocalAddress || a.isMulticastAddress) return true
        val o = a.address.map { it.toInt() and 0xff }
        return when (a) {
            is Inet4Address -> o[0] == 0 || (o[0] == 100 && o[1] in 64..127) || (o[0] == 192 && o[1] == 0 && o[2] == 0) ||
                (o[0] == 198 && o[1] in 18..19) || o[0] >= 240 || (o[0] == 169 && o[1] == 254)
            is Inet6Address -> (o[0] and 0xfe) == 0xfc || (o[0] == 0xfe && (o[1] and 0xc0) == 0x80) ||
                (o[0] == 0xfe && (o[1] and 0xc0) == 0xc0) || (o[0] == 0 && o[1] == 0x64 && o[2] == 0xff && o[3] == 0x9b) ||
                (o.subList(0, 10).all { it == 0 } && o[10] == 0xff && o[11] == 0xff &&
                    ipInterdite(InetAddress.getByAddress(a.address.copyOfRange(12, 16))))
            else -> true
        }
    }

    /** http(s), a real host name, no credentials, and a name that leads to no forbidden address. */
    private fun acceptable(u: URL): Boolean {
        if (u.protocol != "http" && u.protocol != "https") return false
        if (u.userInfo != null) return false
        val h = (u.host ?: return false).lowercase().trimEnd('.').removePrefix("[").removeSuffix("]")
        if (h.isEmpty() || h == "localhost" || h.endsWith(".localhost") || h.endsWith(".local") || h.endsWith(".internal")) return false
        if (!h.contains('.') && !h.contains(':')) return false
        return try {
            val adresses = InetAddress.getAllByName(h)
            adresses.isNotEmpty() && adresses.none { ipInterdite(it) }
        } catch (_: Exception) {
            false
        }
    }

    /** GET with the safeguards: 5 s, 5 redirects at most, each address checked. */
    private fun ouvrir(url: String, accepte: String): HttpURLConnection? {
        var u = URL(url)
        repeat(6) {
            if (!acceptable(u)) return null
            val c = (u.openConnection(java.net.Proxy.NO_PROXY) as HttpURLConnection).apply {
                instanceFollowRedirects = false
                connectTimeout = DELAI_MS
                readTimeout = DELAI_MS
                setRequestProperty("User-Agent", uaPour(u.host ?: ""))
                setRequestProperty("Accept", accepte)
                setRequestProperty("Accept-Language", "fr-CA,fr;q=0.9,en;q=0.8")
            }
            val code = c.responseCode
            if (code in 300..399) {
                val loc = c.getHeaderField("Location")
                c.disconnect()
                if (loc.isNullOrEmpty()) return null
                u = URL(u, loc)
                return@repeat
            }
            if (code !in 200..299) {
                c.disconnect()
                return null
            }
            return c
        }
        return null
    }

    private fun lire(e: InputStream, max: Int): ByteArray? {
        val sortie = ByteArrayOutputStream()
        val buf = ByteArray(16 shl 10)
        val debut = System.currentTimeMillis()
        while (sortie.size() <= max) {
            if (System.currentTimeMillis() - debut > DELAI_MS * 2) break
            val n = e.read(buf)
            if (n < 0) break
            sortie.write(buf, 0, n)
        }
        return if (sortie.size() > max && max == IMAGE_MAX) null else sortie.toByteArray().let { if (it.size > max) it.copyOf(max) else it }
    }

    fun cle(url: String): String =
        MessageDigest.getInstance("SHA-256").digest(url.toByteArray()).take(16).joinToString("") { "%02x".format(it.toInt() and 0xff) }

    /**
     * A page's preview, from the cache (7 days; 6 h for a failure) or the network.
     * null: no preview. Blocking: off the main thread.
     */
    fun chercher(url: String, dossier: File): LienApercu? {
        val k = cle(url)
        val fichier = File(dossier, "$k.json")
        try {
            if (fichier.isFile) {
                val o = JSONObject(fichier.readText())
                val a = LienApercu.de(o.optJSONObject("apercu"))
                val duree = if (a != null) 7 * 24 * 3600_000L else 6 * 3600_000L
                if (System.currentTimeMillis() - o.optLong("quand") < duree && (a == null || a.image.isEmpty() || File(a.image).isFile)) return a
            }
        } catch (_: Exception) {
        }
        val a = try {
            lirePage(url, dossier, k)
        } catch (e: Exception) {
            Log.i(ETIQUETTE, "pas d'aperçu : ${e.javaClass.simpleName}")
            null
        }
        try {
            dossier.mkdirs()
            val o = JSONObject().put("quand", System.currentTimeMillis())
            if (a != null) o.put("apercu", a.json())
            val tmp = File(dossier, "$k.tmp")
            tmp.writeText(o.toString())
            tmp.renameTo(fichier)
        } catch (_: Exception) {
        }
        return a
    }

    private fun lirePage(url: String, dossier: File, k: String): LienApercu? {
        val c = ouvrir(url, "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5") ?: return null
        try {
            val ct = (c.contentType ?: "").substringBefore(';').trim().lowercase()
            if (ct.isNotEmpty() && ct != "text/html" && ct != "application/xhtml+xml") return null
            val html = String(c.inputStream.use { lire(it, HTML_MAX) } ?: return null, Charsets.UTF_8)
            val a = balises(html, c.url.toString())
            if (a.title.isEmpty() && a.description.isEmpty()) return null
            val img = if (a.imageUrl.isNotEmpty()) image(a.imageUrl, File(dossier, "$k.jpg")) else null
            return a.copy(url = url, image = img ?: "", imageUrl = "")
        } finally {
            c.disconnect()
        }
    }

    /** An image (8 MiB at most), scaled to 640 px wide, as JPEG into [sortie]. */
    fun image(url: String, sortie: File): String? {
        if (sortie.isFile) return sortie.path
        val c = try {
            ouvrir(url, "image/webp,image/png,image/jpeg,image/*;q=0.8")
        } catch (_: Exception) {
            null
        } ?: return null
        try {
            val brut = c.inputStream.use { lire(it, IMAGE_MAX) } ?: return null
            val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeByteArray(brut, 0, brut.size, o)
            if (o.outWidth <= 0 || o.outHeight <= 0) return null
            var echantillon = 1
            while (o.outWidth / (echantillon * 2) >= LARGEUR) echantillon *= 2
            val bmp = BitmapFactory.decodeByteArray(brut, 0, brut.size, BitmapFactory.Options().apply { inSampleSize = echantillon })
                ?: return null
            val reduite = if (bmp.width > LARGEUR) {
                Bitmap.createScaledBitmap(bmp, LARGEUR, maxOf(1, bmp.height * LARGEUR / bmp.width), true)
            } else {
                bmp
            }
            sortie.parentFile?.mkdirs()
            val tmp = File(sortie.path + ".tmp")
            tmp.outputStream().use { reduite.compress(Bitmap.CompressFormat.JPEG, 82, it) }
            if (!tmp.renameTo(sortie)) return null
            return sortie.path
        } catch (_: Exception) {
            return null
        } finally {
            c.disconnect()
        }
    }

    // ---- OpenGraph and Twitter card tags ----

    private val reMeta = Regex("<meta\\b([^>]*)>", RegexOption.IGNORE_CASE)
    private val reAttr = Regex("([a-zA-Z:_-]+)\\s*=\\s*(\"([^\"]*)\"|'([^']*)'|([^\\s\"'>]+))")
    private val reTitre = Regex("<title[^>]*>(.*?)</title", setOf(RegexOption.IGNORE_CASE, RegexOption.DOT_MATCHES_ALL))

    private fun entites(s: String): String =
        if (!s.contains('&')) s else android.text.Html.fromHtml(s, android.text.Html.FROM_HTML_MODE_LEGACY).toString()

    private fun couper(s: String, n: Int): String {
        val t = s.trim().split(Regex("\\s+")).joinToString(" ")
        return if (t.length <= n) t else t.take(n - 1).trimEnd() + "…"
    }

    fun balises(html: String, base: String): LienApercu {
        val metas = LinkedHashMap<String, String>()
        for (m in reMeta.findAll(html)) {
            val attrs = HashMap<String, String>()
            for (a in reAttr.findAll(m.groupValues[1])) {
                attrs[a.groupValues[1].lowercase()] = a.groupValues[3].ifEmpty { a.groupValues[4].ifEmpty { a.groupValues[5] } }
            }
            val prop = (attrs["property"] ?: attrs["name"] ?: attrs["itemprop"])?.trim()?.lowercase() ?: continue
            val contenu = attrs["content"]?.trim()?.takeIf { it.isNotEmpty() } ?: continue
            metas.putIfAbsent(prop, entites(contenu))
        }
        fun premier(vararg cles: String) = cles.firstNotNullOfOrNull { metas[it] } ?: ""
        var titre = premier("og:title", "twitter:title")
        if (titre.isEmpty()) titre = reTitre.find(html)?.groupValues?.get(1)?.let { entites(it) } ?: ""
        var image = premier("og:image:secure_url", "og:image", "og:image:url", "twitter:image", "twitter:image:src", "image")
        if (image.isNotEmpty()) {
            image = try {
                val u = URL(URL(base), image)
                if (u.protocol == "http" || u.protocol == "https") u.toString() else ""
            } catch (_: Exception) {
                ""
            }
        }
        val site = premier("og:site_name", "application-name").ifEmpty { hote(base)?.removePrefix("www.") ?: "" }
        return LienApercu(
            url = base, title = couper(titre, 300), description = couper(premier("og:description", "twitter:description", "description"), 500),
            site = couper(site, 100), imageUrl = image,
        )
    }
}

/**
 * A preview that failed [echecs] times, the last one [depuisMs] ago: may it be
 * fetched again (its message is on screen once more)? 30 s, 2 min then 8 min
 * after a failure, and no more after the fourth (PROTOCOLE.md §5.9).
 */
fun reessaiPermis(echecs: Int, depuisMs: Long): Boolean = when (echecs) {
    0 -> true
    1 -> depuisMs >= 30_000
    2 -> depuisMs >= 120_000
    3 -> depuisMs >= 480_000
    else -> false
}

/**
 * The UI's link previews: those Jasette made (address →
 * preview; null: in progress or none), the services' `image_url` images, and
 * the « Aperçus des liens » setting.
 */
object Apercus {
    val pages = mutableStateMapOf<String, LienApercu?>()
    val images = mutableStateMapOf<String, String?>()
    private val fils = Executors.newFixedThreadPool(3) { Thread(it, "apercus").apply { isDaemon = true } }
    private val principal = android.os.Handler(android.os.Looper.getMainLooper())
    private var prefs: SharedPreferences? = null
    private var dossier: File? = null

    /** Settings > Appearance > « Aperçus des liens » (on by default). */
    var actifs by mutableStateOf(true)
        private set

    fun charger(ctx: Context) {
        prefs = ctx.applicationContext.getSharedPreferences("jasette_apercus", Context.MODE_PRIVATE)
        actifs = prefs?.getBoolean("actifs", true) ?: true
        dossier = File(ctx.applicationContext.cacheDir, "apercus")
    }

    fun choisir(oui: Boolean) {
        actifs = oui
        prefs?.edit()?.putBoolean("actifs", oui)?.apply()
    }

    /** Being fetched (`p` + address for a page, `i` + address for an image). */
    private val enCours = HashSet<String>()

    /** Those that failed: how many times, and when last (elapsedRealtime). */
    private val echecs = HashMap<String, Pair<Int, Long>>()

    /** May this one be fetched now? Not while it is being fetched, nor too soon (or too often) after a failure. */
    private fun aEssayer(cle: String): Boolean {
        if (cle in enCours) return false
        val e = echecs[cle]
        if (e != null && !reessaiPermis(e.first, android.os.SystemClock.elapsedRealtime() - e.second)) return false
        enCours.add(cle)
        return true
    }

    private fun recu(cle: String, reussi: Boolean) {
        enCours.remove(cle)
        if (reussi) echecs.remove(cle)
        else echecs[cle] = ((echecs[cle]?.first ?: 0) + 1) to android.os.SystemClock.elapsedRealtime()
    }

    /**
     * This message is on screen (its row of the thread was just composed):
     * what to fetch for it, if anything. The thumbnail of the service's
     * preview, or the preview of its first address (if the setting allows).
     * Never a whole history at once: previews come as the thread scrolls. One
     * that failed is tried again when its message is seen again
     * ([reessaiPermis]). To be called on the main thread.
     */
    fun voir(m: Msg, serveur: ConnexionServeur?) {
        if (m.kind == "dots_photo" || m.kind == "dots_activity") return
        val d = dossier ?: return
        val lp = m.apercu
        if (lp != null) {
            if (lp.image.isNotEmpty()) return
            val piece = lp.imageMedia
            when {
                // A service preview without any image (a Facebook reel shared in
                // Messenger): fetch the one for its address, for the image.
                lp.sansImage -> if (actifs) adresse(lp, m.text)?.let { chercherPage(it, serveur, d) }
                piece != null -> Depot.telecharger(piece)
                lp.imageUrl.isNotEmpty() -> {
                    val u = lp.imageUrl
                    if (images[u] != null || !aEssayer("i$u")) return
                    fils.execute {
                        val p = Liens.image(u, File(d, "i-${Liens.cle(u)}.jpg"))
                        principal.post {
                            recu("i$u", p != null)
                            images[u] = p
                        }
                    }
                }
            }
            return
        }
        if (!actifs) return
        Liens.premier(m.text)?.let { chercherPage(it, serveur, d) }
    }

    private fun chercherPage(u: String, serveur: ConnexionServeur?, d: File) {
        if (pages[u] != null || !aEssayer("p$u")) return
        fils.execute {
            val a = page(u, serveur, d)
            principal.post {
                recu("p$u", a != null)
                pages[u] = a
            }
        }
    }

    /** Through the Jasette server if it answers, otherwise ourselves. */
    private fun page(u: String, serveur: ConnexionServeur?, d: File): LienApercu? {
        if (serveur != null && !serveur.ferme) {
            try {
                val r = serveur.apercu(u)
                return if (r == null) null else LienApercu.de(r.put("url", u))
            } catch (_: Exception) {
                // No answer (server older than previews, outage): do it here.
            }
        }
        return Liens.chercher(u, d)
    }

    /** The address whose preview to fetch when the service's has no image: its own, otherwise the first in the text. */
    private fun adresse(lp: LienApercu, texte: String): String? = lp.url.trim().ifEmpty { null } ?: Liens.premier(texte)

    /** The preview to show under this message, and its thumbnail's file. */
    fun de(m: Msg): Pair<LienApercu, String?>? {
        if (m.kind == "dots_photo" || m.kind == "dots_activity") return null
        val lp = m.apercu
        if (lp != null && lp.sansImage && actifs) {
            // No image from the service: the one from the preview fetched by Jasette, if any.
            val a = lp.completePar(adresse(lp, m.text)?.let { pages[it] })
            return a to a.image.ifEmpty { null }
        }
        if (lp != null) {
            val img = when {
                lp.image.isNotEmpty() -> lp.image
                lp.imageMedia != null -> Depot.medias[lp.imageMedia.mediaId]
                lp.imageUrl.isNotEmpty() -> images[lp.imageUrl]
                else -> null
            }
            return lp to img
        }
        if (!actifs) return null
        val a = pages[Liens.premier(m.text) ?: return null] ?: return null
        return a to a.image.ifEmpty { null }
    }
}
