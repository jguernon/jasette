package ca.jasette.android

import android.app.Activity
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Telephony
import androidx.core.content.FileProvider
import com.google.android.mms.pdu_alt.NotificationInd
import com.google.android.mms.pdu_alt.PduParser
import com.google.android.mms.pdu_alt.PduPersister
import com.google.android.mms.pdu_alt.RetrieveConf
import java.io.File
import java.net.URI
import java.util.UUID

// The carrier URL is never opened in a web browser. Only the system MMS
// service gets write access to a single private temporary file.
internal object MmsTelephone {
    private fun fichier(ctx: Context, id: String) = File(ctx.filesDir, "mms-reception/$id.pdu")

    fun adresse(pdu: ByteArray): String? {
        val n = PduParser(pdu, false).parse() as? NotificationInd ?: return null
        val texte = n.contentLocation?.toString(Charsets.ISO_8859_1) ?: return null
        val url = URI(texte)
        if (url.scheme !in setOf("http", "https") || url.host == null || url.userInfo != null) return null
        return texte
    }

    fun proposer(ctx: Context, id: String, echec: Boolean) {
        val ouvrir = Intent(ctx, ResultatMms::class.java).setData(Uri.parse("jasette-mms://charger/$id"))
        val reprise = PendingIntent.getBroadcast(ctx, 0, ouvrir, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        avisSms(ctx, if (echec) t("MMS non reçu. Touche pour réessayer.") else t("Nouveau MMS. Touche pour télécharger."), reprise = reprise)
    }

    fun traiter(ctx: Context, intent: Intent, succes: Boolean) {
        val id = UUID.fromString(intent.data?.lastPathSegment).toString()
        val prefs = ctx.getSharedPreferences("mms_attente", Context.MODE_PRIVATE)
        val url = prefs.getString(id, null) ?: return
        val sub = prefs.getInt("sub_$id", -1)
        val f = fichier(ctx, id)
        try {
            if (intent.data?.host == "charger") {
                f.parentFile?.mkdirs()
                f.writeBytes(byteArrayOf())
                val uri = FileProvider.getUriForFile(ctx, ctx.packageName + ".fichiers", f)
                val reponse = Intent(ctx, ResultatMms::class.java).setData(Uri.parse("jasette-mms://recu/$id"))
                val retour = PendingIntent.getBroadcast(ctx, 0, reponse, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_ONE_SHOT)
                gestionnaireSms(ctx, sub).downloadMultimediaMessage(ctx, url, uri, null, retour)
                return
            }
            check(succes && f.length() in 1..(16L * 1024 * 1024))
            val pdu = f.readBytes()
            val uri = enregistrer(ctx, pdu, sub)
            prefs.edit().remove(id).remove("sub_$id").commit()
            f.delete()
            signalerReception(ctx, uri)
        } catch (_: Exception) {
            if (prefs.contains(id)) proposer(ctx, id, true)
        }
    }

    fun enregistrer(ctx: Context, bytes: ByteArray, sub: Int): Uri {
        val message = PduParser(bytes, false).parse() as? RetrieveConf ?: error("MMS")
        // The carrier's Date can be much older than local delivery.
        message.date = System.currentTimeMillis() / 1000
        return checkNotNull(PduPersister.getPduPersister(ctx.applicationContext)
            .persist(message, Telephony.Mms.Inbox.CONTENT_URI, true, false, null, sub))
    }
}

class ReceptionMms : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        if (intent.action != Telephony.Sms.Intents.WAP_PUSH_DELIVER_ACTION || !RoleSms.actif(ctx)) return
        val data = intent.getByteArrayExtra("data") ?: return
        traiterSms(ctx) {
            val url = MmsTelephone.adresse(data) ?: return@traiterSms
            val id = UUID.randomUUID().toString()
            ctx.getSharedPreferences("mms_attente", Context.MODE_PRIVATE).edit()
                .putString(id, url).putInt("sub_$id", intent.abonnement()).commit()
            MmsTelephone.proposer(ctx, id, false)
        }
    }
}

class ResultatMms : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        if (!RoleSms.actif(ctx)) return
        val ok = resultCode == Activity.RESULT_OK
        traiterSms(ctx) { MmsTelephone.traiter(ctx, intent, ok) }
    }
}
