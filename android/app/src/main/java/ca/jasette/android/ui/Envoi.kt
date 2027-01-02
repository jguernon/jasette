package ca.jasette.android.ui

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.media.MediaMetadataRetriever
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.OpenableColumns
import android.util.Log
import android.util.Size
import android.webkit.MimeTypeMap
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.core.content.FileProvider
import ca.jasette.android.Depot
import ca.jasette.android.Service
import ca.jasette.android.t
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.io.FileOutputStream

/**
 * Sending photos, videos and files: the picker's (or the
 * camera's) URIs are copied into the app cache, then passed to the
 * bridges via `send_media` (see [Depot.envoyerFichier]). Videos are not
 * recompressed: beyond the service's limit, a clear error.
 */
object Envoi {
    private const val JOURNAL = "jasette-envoi"
    private val principal = Handler(Looper.getMainLooper())
    /** The Jasette server refuses uploads over 200 MiB (PROTOCOLE.md §6.2). */
    private const val LIMITE_SERVEUR = 200L shl 20

    /** A URI where the camera will write (cache/capture, shared by the FileProvider). */
    fun uriCapture(ctx: Context, extension: String): Uri {
        val dossier = File(ctx.cacheDir, "capture").apply { mkdirs() }
        val f = File(dossier, "capture_${System.currentTimeMillis()}.$extension")
        return FileProvider.getUriForFile(ctx, ctx.packageName + ".fichiers", f)
    }

    /** A URI's displayable name. */
    fun nom(ctx: Context, u: Uri): String {
        try {
            ctx.contentResolver.query(u, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
                if (c.moveToFirst() && !c.isNull(0)) return c.getString(0)
            }
        } catch (_: Exception) {
        }
        return u.lastPathSegment?.substringAfterLast('/') ?: "fichier"
    }

    private fun taille(ctx: Context, u: Uri): Long {
        try {
            ctx.contentResolver.query(u, arrayOf(OpenableColumns.SIZE), null, null, null)?.use { c ->
                if (c.moveToFirst() && !c.isNull(0)) return c.getLong(0)
            }
        } catch (_: Exception) {
        }
        return -1
    }

    private fun mime(ctx: Context, u: Uri, nom: String): String =
        (ctx.contentResolver.getType(u)?.takeIf { it.isNotEmpty() && it != "application/octet-stream" }
            ?: MimeTypeMap.getSingleton().getMimeTypeFromExtension(nom.substringAfterLast('.', "").lowercase())
            ?: "application/octet-stream")
            // A voice message (ui/Vocal.kt): the bridges send an `audio/…` type as a voice note.
            .let { if (it == "application/ogg") "audio/ogg" else it }

    /** The thumbnail of a chosen attachment (image or video), or null for another file. */
    suspend fun vignette(ctx: Context, u: Uri): ImageBitmap? = withContext(Dispatchers.IO) {
        try {
            val type = ctx.contentResolver.getType(u).orEmpty()
            val bmp: Bitmap? = when {
                Build.VERSION.SDK_INT >= 29 && (type.startsWith("image/") || type.startsWith("video/")) ->
                    ctx.contentResolver.loadThumbnail(u, Size(256, 256), null)
                type.startsWith("image/") -> {
                    val o = BitmapFactory.Options().apply { inSampleSize = 8 }
                    ctx.contentResolver.openInputStream(u)?.use { BitmapFactory.decodeStream(it, null, o) }
                }
                type.startsWith("video/") -> MediaMetadataRetriever().run {
                    try {
                        setDataSource(ctx, u)
                        getFrameAtTime(0)
                    } finally {
                        release()
                    }
                }
                else -> null
            }
            bmp?.asImageBitmap()
        } catch (e: Exception) {
            null
        }
    }

    /** Erases send copies and captures older than two days. */
    private fun menage(ctx: Context) {
        val limite = System.currentTimeMillis() - 2 * 24 * 3600 * 1000L
        for (d in listOf("envoi", "capture")) {
            File(ctx.cacheDir, d).listFiles()?.forEach { if (it.lastModified() < limite) it.delete() }
        }
    }

    /** A copied attachment, ready for `send_media`. */
    private class Prete(val fichier: File, val mime: String, val nom: String, val vignette: String?)

    /**
     * Copies the [uris] (off the main thread) then sends them into [conv].
     * [texte] goes with the first attachment if the service allows it (Meta),
     * otherwise as a separate message (Google). [erreur] receives the refusals (size, read).
     * [envoyes] receives the tmp_ids of the sends started (sharing follows their state).
     */
    fun envoyer(
        ctx: Context, conv: String, uris: List<Uri>, texte: String,
        envoyes: (List<String>) -> Unit = {}, reponseA: String? = null, erreur: (String) -> Unit,
    ) {
        val appli = ctx.applicationContext
        val service = Service.de(conv)
        val mms = Depot.estSms(conv)
        val limite = if (mms) ca.jasette.android.EnvoiMms.MAX else if (Depot.serveur != null) minOf(service.limiteEnvoi, LIMITE_SERVEUR) else service.limiteEnvoi
        Thread({
            menage(appli)
            val dossier = File(appli.cacheDir, "envoi").apply { mkdirs() }
            val pretes = ArrayList<Prete>()
            val erreurs = ArrayList<String>()
            for (u in uris) {
                val nom = nom(appli, u).replace('/', '_')
                val trop = "« $nom » ${t("est trop gros pour")} ${service.court} (${limite shr 20} ${t("Mo au plus")})."
                try {
                    if (taille(appli, u) > limite) {
                        erreurs.add(trop)
                        continue
                    }
                    val mime = mime(appli, u, nom)
                    if (service.photosSeulement && !ca.jasette.android.Snapchat.photoPermise(mime)) {
                        erreurs.add("« $nom » : ${t("${service.court} : photos JPEG ou PNG seulement.")}")
                        continue
                    }
                    val f = File(dossier, "${System.currentTimeMillis()}_$nom")
                    var total = 0L
                    var depasse = false
                    appli.contentResolver.openInputStream(u)?.use { entree ->
                        FileOutputStream(f).use { sortie ->
                            val tampon = ByteArray(64 shl 10)
                            while (true) {
                                val n = entree.read(tampon)
                                if (n < 0) break
                                total += n
                                if (total > limite) {
                                    depasse = true
                                    break
                                }
                                sortie.write(tampon, 0, n)
                            }
                        }
                    } ?: throw java.io.IOException(t("lecture impossible"))
                    if (depasse) {
                        f.delete()
                        erreurs.add(trop)
                        continue
                    }
                    // A camera photo turned by its EXIF only: its pixels upright (Redresser.kt).
                    if (mime == "image/jpeg" && ca.jasette.android.Redresser.jpeg(f)) {
                        Log.i(JOURNAL, "photo redressée avant l'envoi")
                    }
                    // A video: its first frame serves as the thumbnail in the send bubble.
                    var vignette: String? = null
                    if (mime.startsWith("video/")) {
                        try {
                            val r = MediaMetadataRetriever()
                            try {
                                r.setDataSource(f.path)
                                r.getFrameAtTime(0)?.let { bmp ->
                                    val v = File(dossier, f.name + ".vignette.jpg")
                                    FileOutputStream(v).use { bmp.compress(Bitmap.CompressFormat.JPEG, 80, it) }
                                    vignette = v.path
                                }
                            } finally {
                                r.release()
                            }
                        } catch (_: Exception) {
                        }
                    }
                    pretes.add(Prete(f, mime, nom, vignette))
                } catch (e: Exception) {
                    Log.w(JOURNAL, "copie de $u : ${e.message}")
                    erreurs.add("« $nom » : ${e.message ?: t("lecture impossible")}")
                }
            }
            principal.post {
                Log.i(JOURNAL, "envoi de ${pretes.size} pièce(s) dans $conv (${service.court})")
                val tmps = ArrayList<String>()
                pretes.forEachIndexed { i, p ->
                    val avec = if (i == 0 && (mms || service.texteAvecFichier)) texte else ""
                    // The reply (`reply_to`) rides on the first attachment.
                    tmps.add(Depot.envoyerFichier(conv, p.fichier, p.mime, p.nom, avec, p.vignette, if (i == 0) reponseA else null))
                }
                // Google (or no attachment left): the text goes as a separate message.
                if (!mms && (!service.texteAvecFichier || pretes.isEmpty())) {
                    Depot.envoyer(conv, texte, reponseA = if (pretes.isEmpty()) reponseA else null)?.let { tmps.add(it) }
                }
                envoyes(tmps)
                if (erreurs.isNotEmpty()) erreur(erreurs.joinToString("\n"))
            }
        }, "jasette-envoi").start()
    }
}
