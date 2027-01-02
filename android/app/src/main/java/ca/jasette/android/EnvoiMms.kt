package ca.jasette.android

import android.app.Activity
import android.app.PendingIntent
import android.content.*
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.media.MediaMetadataRetriever
import android.net.Uri
import android.provider.Telephony
import android.telephony.CarrierConfigManager
import android.telephony.SmsManager
import androidx.core.content.FileProvider
import com.google.android.mms.pdu_alt.*
import java.io.ByteArrayOutputStream
import java.io.File
import java.util.UUID

internal object EnvoiMms {
    const val MAX = 32L * 1024 * 1024
    val types = setOf("image/jpeg", "image/png", "image/gif", "image/webp", "image/heic", "video/mp4", "video/3gpp")
    class Refus(val raison: String) : Exception(raison)

    private fun image(f: File, max: Int, cote: Int): ByteArray {
        val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(f.path, o)
        require(o.outWidth > 0 && o.outHeight > 0 && o.outMimeType in types)
        o.inJustDecodeBounds = false
        val bord = maxOf(o.outWidth, o.outHeight)
        while (bord / o.inSampleSize.coerceAtLeast(1) > 2 * cote) o.inSampleSize = o.inSampleSize.coerceAtLeast(1) * 2
        var b = requireNotNull(BitmapFactory.decodeFile(f.path, o))
        try {
            var taille = minOf(cote, maxOf(b.width, b.height))
            while (taille > 0) {
                val e = taille.toFloat() / maxOf(b.width, b.height)
                val reduit = Bitmap.createScaledBitmap(b, (b.width * e).toInt().coerceAtLeast(1),
                    (b.height * e).toInt().coerceAtLeast(1), true)
                if (b !== reduit) b.recycle()
                b = reduit
                for (q in listOf(88, 72, 55)) {
                    val flux = ByteArrayOutputStream()
                    check(b.compress(Bitmap.CompressFormat.JPEG, q, flux))
                    if (flux.size() <= max) return flux.toByteArray()
                }
                taille = taille * 2 / 3
            }
            throw Refus(t("Photo trop volumineuse pour un MMS."))
        } finally { b.recycle() }
    }

    fun composer(numero: String, contenu: ByteArray, type: String, texte: String): SendReq {
        require(type in types && contenu.isNotEmpty() && RelaisSms.numero(numero) != null)
        val video = type.startsWith("video/")
        val nom = when (type) {
            "video/mp4" -> "video.mp4"
            "video/3gpp" -> "video.3gp"
            else -> "photo.jpg"
        }
        val corps = PduBody()
        fun partie(n: String, mime: String, octets: ByteArray) {
            corps.addPart(PduPart().apply {
                contentType = mime.toByteArray()
                contentId = n.substringBefore('.').toByteArray()
                contentLocation = n.toByteArray()
                name = n.toByteArray()
                if (mime == "text/plain") charset = 106
                data = octets
            })
        }
        val legende = if (texte.isBlank()) "" else """<text src="texte.txt"/>"""
        val balise = if (video) "video" else "img"
        partie("presentation.smil", "application/smil",
            """<smil><body><par><$balise src="$nom"/>$legende</par></body></smil>""".toByteArray())
        partie(nom, type, contenu)
        if (texte.isNotBlank()) partie("texte.txt", "text/plain", texte.toByteArray())
        return SendReq().apply {
            setTo(arrayOf(EncodedStringValue(numero)))
            date = System.currentTimeMillis() / 1000
            body = corps
            messageSize = contenu.size.toLong() + texte.toByteArray().size
        }
    }

    @Suppress("DEPRECATION")
    fun envoyer(ctx: Context, numero: String, f: File, mime: String, texte: String, autorise: () -> Boolean): Long {
        check(RoleSms.actif(ctx))
        val sub = SmsManager.getDefaultSmsSubscriptionId()
        val sm = gestionnaireSms(ctx, sub)
        val config = sm.carrierConfigValues
        if (!config.getBoolean(CarrierConfigManager.KEY_MMS_MMS_ENABLED_BOOL, true))
            throw Refus(t("MMS indisponibles sur cette carte SIM."))
        val limite = config.getInt(CarrierConfigManager.KEY_MMS_MAX_MESSAGE_SIZE_INT, 300 * 1024).coerceAtMost(16 * 1024 * 1024)
        val budget = limite - 4096 - texte.toByteArray().size
        if (mime !in types || !f.isFile || f.length() !in 1..MAX || budget <= 0)
            throw Refus(t("Choisis une photo ou une courte vidéo MP4 ou 3GP pour ce MMS."))
        val video = mime.startsWith("video/")
        val donnees = if (video) {
            if (f.length() > budget) throw Refus(t("Vidéo trop longue pour un MMS. Limite de la carte SIM : %d Ko.").format(limite / 1024))
            val lecteur = MediaMetadataRetriever()
            try {
                lecteur.setDataSource(f.path)
                require(lecteur.extractMetadata(MediaMetadataRetriever.METADATA_KEY_HAS_VIDEO) == "yes")
                require(lecteur.extractMetadata(MediaMetadataRetriever.METADATA_KEY_MIMETYPE) in setOf("video/mp4", "video/3gpp"))
            } finally { lecteur.release() }
            f.readBytes()
        } else {
            val cote = minOf(config.getInt("maxImageWidth", 1280), config.getInt("maxImageHeight", 1280)).coerceIn(64, 1920)
            image(f, budget, cote)
        }
        val req = composer(numero, donnees, if (video) mime else "image/jpeg", texte)
        val bytes = checkNotNull(PduComposer(ctx, req).make())
        require(bytes.size in 1..limite)
        val token = UUID.randomUUID().toString()
        val pdu = fichier(ctx, token)
        pdu.parentFile?.mkdirs()
        pdu.writeBytes(bytes)
        var id = -1L
        try {
            val uri = FileProvider.getUriForFile(ctx, ctx.packageName + ".fichiers", pdu)
            check(RoleSms.actif(ctx) && autorise())
            val ligne = PduPersister.getPduPersister(ctx.applicationContext)
                .persist(req, Telephony.Mms.Outbox.CONTENT_URI, true, false, null, sub)
            id = ContentUris.parseId(ligne)
            val retour = Intent(ctx, ResultatEnvoiMms::class.java)
                .setData(Uri.parse("jasette-mms://envoi/$token")).putExtra("id", id).putExtra("date", req.date)
            val action = PendingIntent.getBroadcast(ctx, 0, retour, PendingIntent.FLAG_ONE_SHOT or PendingIntent.FLAG_IMMUTABLE)
            sm.sendMultimediaMessage(ctx, uri, null, null, action)
            return id
        } catch (e: Exception) {
            pdu.delete()
            if (id > 0) terminer(ctx, id, req.date, false)
            throw e
        }
    }

    fun fichier(ctx: Context, token: String) = File(ctx.filesDir, "mms-reception/$token.pdu")

    fun terminer(ctx: Context, id: Long, date: Long, ok: Boolean) {
        if (!RoleSms.actif(ctx)) return
        val valeurs = ContentValues().apply {
            put("msg_box", if (ok) 2 else 5)
            put("read", 1)
            put("seen", 1)
        }
        ctx.contentResolver.update(Telephony.Mms.CONTENT_URI, valeurs, "_id=? AND date=? AND msg_box=4",
            arrayOf(id.toString(), date.toString()))
        if (!ok) avisSms(ctx, t("Échec de l’envoi du MMS. Vérifie les données mobiles."))
    }
}

class ResultatEnvoiMms : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        val ok = resultCode == Activity.RESULT_OK
        traiterSms(ctx) {
            val token = UUID.fromString(intent.data?.lastPathSegment).toString()
            EnvoiMms.fichier(ctx, token).delete()
            EnvoiMms.terminer(ctx, intent.getLongExtra("id", -1), intent.getLongExtra("date", -1), ok)
        }
    }
}
