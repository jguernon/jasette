package ca.jasette.android

import android.content.ContentValues
import android.content.Context
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import java.io.File

/*
 * « Enregistrer » (a message's actions): its images into the phone's
 * gallery, Pictures/Jasette. Android 10+: through MediaStore, no permission;
 * older: straight into the public Pictures folder.
 */
object Enregistrer {
    /** The message's images already downloaded (local files). */
    fun images(m: Msg): List<Pair<File, Piece>> =
        m.attachments.filter { it.estImage }.mapNotNull { p -> Depot.medias[p.mediaId]?.let { File(it) }?.takeIf { it.isFile }?.let { it to p } }

    /** Saves them; the number saved. Blocking: call off the main thread. */
    fun images(ctx: Context, m: Msg): Int = images(m).count { (f, p) -> runCatching { une(ctx, f, p) }.isSuccess }

    private fun une(ctx: Context, f: File, p: Piece) {
        val ext = p.mime.substringAfter('/', "jpg").substringBefore(';').let { if (it == "jpeg") "jpg" else it }
        val nom = p.name.takeIf { it.isNotBlank() && it.contains('.') } ?: "jasette_${System.currentTimeMillis()}.$ext"
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            val v = ContentValues().apply {
                put(MediaStore.Images.Media.DISPLAY_NAME, nom)
                put(MediaStore.Images.Media.MIME_TYPE, p.mime.ifEmpty { "image/jpeg" })
                put(MediaStore.Images.Media.RELATIVE_PATH, Environment.DIRECTORY_PICTURES + "/Jasette")
                put(MediaStore.Images.Media.IS_PENDING, 1)
            }
            val r = ctx.contentResolver
            val uri = r.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, v) ?: error("MediaStore")
            r.openOutputStream(uri)!!.use { out -> f.inputStream().use { it.copyTo(out) } }
            v.clear()
            v.put(MediaStore.Images.Media.IS_PENDING, 0)
            r.update(uri, v, null, null)
        } else {
            @Suppress("DEPRECATION")
            val dossier = File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_PICTURES), "Jasette").apply { mkdirs() }
            f.copyTo(File(dossier, nom), overwrite = false)
        }
    }
}
