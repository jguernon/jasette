package ca.jasette.android

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Matrix
import android.media.ExifInterface
import java.io.File
import java.io.FileOutputStream

/**
 * A camera photo keeps its pixels as the sensor saw them and says « turn me »
 * in its EXIF orientation. Several services (and their bridges, which re-encode
 * or strip metadata) ignore that tag: the photo arrives on its side. Before a
 * send, Jasette turns the pixels themselves and writes a plain JPEG (no EXIF:
 * no orientation left to misread, no location sent either).
 */
object Redresser {
    /** The longest side kept (a 50 MP photo would not fit in memory). */
    const val COTE_MAX = 4096

    /** The transform for an EXIF orientation, or null when there is nothing to do. */
    fun transformation(orientation: Int): Matrix? = when (orientation) {
        ExifInterface.ORIENTATION_ROTATE_90 -> Matrix().apply { postRotate(90f) }
        ExifInterface.ORIENTATION_ROTATE_180 -> Matrix().apply { postRotate(180f) }
        ExifInterface.ORIENTATION_ROTATE_270 -> Matrix().apply { postRotate(270f) }
        ExifInterface.ORIENTATION_FLIP_HORIZONTAL -> Matrix().apply { postScale(-1f, 1f) }
        ExifInterface.ORIENTATION_FLIP_VERTICAL -> Matrix().apply { postScale(1f, -1f) }
        ExifInterface.ORIENTATION_TRANSPOSE -> Matrix().apply { postRotate(90f); postScale(-1f, 1f) }
        ExifInterface.ORIENTATION_TRANSVERSE -> Matrix().apply { postRotate(270f); postScale(-1f, 1f) }
        else -> null
    }

    /** The smallest power-of-two sample size that brings [cote] under [COTE_MAX]. */
    fun echantillon(cote: Int): Int {
        var e = 1
        while (cote / e > COTE_MAX) e *= 2
        return e
    }

    /**
     * Turns [f] (a JPEG) upright in place if its EXIF says so. True if it was
     * rewritten; on any failure the file stays as it was.
     */
    fun jpeg(f: File): Boolean {
        val orientation = runCatching {
            ExifInterface(f.path).getAttributeInt(ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_NORMAL)
        }.getOrDefault(ExifInterface.ORIENTATION_NORMAL)
        val m = transformation(orientation) ?: return false
        return runCatching {
            val bornes = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeFile(f.path, bornes)
            if (bornes.outWidth <= 0 || bornes.outHeight <= 0) return false
            val image = BitmapFactory.decodeFile(
                f.path,
                BitmapFactory.Options().apply { inSampleSize = echantillon(maxOf(bornes.outWidth, bornes.outHeight)) },
            ) ?: return false
            val droite = Bitmap.createBitmap(image, 0, 0, image.width, image.height, m, true)
            val tmp = File(f.path + ".droit")
            FileOutputStream(tmp).use { droite.compress(Bitmap.CompressFormat.JPEG, 92, it) }
            if (droite !== image) droite.recycle()
            image.recycle()
            tmp.renameTo(f)
        }.getOrDefault(false)
    }
}
