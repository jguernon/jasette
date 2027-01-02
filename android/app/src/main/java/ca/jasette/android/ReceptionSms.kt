package ca.jasette.android

import android.app.Activity
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.ContentUris
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Telephony
import android.telephony.SmsManager
import android.telephony.SubscriptionManager
import androidx.core.app.NotificationCompat
import java.util.UUID
import java.util.concurrent.Executors

internal val travailSms = Executors.newSingleThreadExecutor()

internal fun BroadcastReceiver.traiterSms(ctx: Context, action: () -> Unit) {
    val pending = goAsync()
    travailSms.execute {
        try {
            action()
        } catch (_: Exception) {
            avisSms(ctx, t("Échec du traitement du message. Vérifie les autorisations SMS."))
        } finally {
            pending.finish()
        }
    }
}

internal fun avisSms(ctx: Context, texte: String, fil: Long? = null, reprise: PendingIntent? = null) {
    val conv = fil?.let { SmsJson.idConv(it) }
    val id = conv?.let { PontService.idNotification(it) } ?: reprise?.hashCode() ?: 302
    val ouvrir = Intent(ctx, MainActivity::class.java).apply {
        if (conv != null) putExtra(MainActivity.EXTRA_CONV, conv)
    }
    PontService.canaux(ctx)
    val avis = NotificationCompat.Builder(ctx, PontService.CANAL_MESSAGES)
        .setSmallIcon(R.drawable.ic_notif).setContentTitle("Jasette").setContentText(texte)
        .setAutoCancel(true).setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
        .setContentIntent(reprise ?: PendingIntent.getActivity(ctx, id, ouvrir,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)).build()
    runCatching { ctx.getSystemService(NotificationManager::class.java).notify(id, avis) }
}

// When the observer is already running it delivers the regular Jasette notification.
internal fun signalerReception(ctx: Context, uri: Uri) {
    if (Depot.demarre && Depot.smsActif && Depot.notifier != null && Depot.pret(Service.GOOGLE)) return
    // Restore the authenticated relay when Android has reclaimed the process.
    // Permission to start a foreground service can be denied in the background.
    if (!Depot.demarre && RelaisSms.cle(ctx) != null && RoleSms.actif(ctx)) {
        runCatching { PontService.lancer(ctx) }
    }
    val fil = ctx.contentResolver.query(uri, arrayOf("thread_id"), null, null, null)?.use {
        if (it.moveToFirst()) it.getLong(0) else null
    }
    if (fil != null && Marques.estPrivee(SmsJson.idConv(fil))) return
    avisSms(ctx, t("Nouveau message sur ce téléphone"), fil)
}

internal fun Intent.abonnement(): Int = getIntExtra("android.telephony.extra.SUBSCRIPTION_INDEX",
    getIntExtra("subscription", SubscriptionManager.INVALID_SUBSCRIPTION_ID))

@Suppress("DEPRECATION")
internal fun gestionnaireSms(ctx: Context, sub: Int): SmsManager {
    val valide = SubscriptionManager.isValidSubscriptionId(sub)
    if (Build.VERSION.SDK_INT >= 31) {
        val sm = ctx.getSystemService(SmsManager::class.java)
        return if (valide) sm.createForSubscriptionId(sub) else sm
    }
    return if (valide) SmsManager.getSmsManagerForSubscriptionId(sub) else SmsManager.getDefault()
}

class ChangementSms : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        Depot.actualiserRoleSms()
    }
}

class ReceptionSms : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        if (intent.action != Telephony.Sms.Intents.SMS_DELIVER_ACTION || !RoleSms.actif(ctx)) return
        traiterSms(ctx) {
            val parties = Telephony.Sms.Intents.getMessagesFromIntent(intent)
            val debut = parties.first()
            val valeurs = ContentValues().apply {
                put("address", debut.originatingAddress.orEmpty().ifBlank { "?" })
                put("body", parties.joinToString("") { it.messageBody.orEmpty() })
                put("date_sent", debut.timestampMillis)
                put("date", System.currentTimeMillis())
                put("sub_id", intent.abonnement())
                put("read", 0)
                put("seen", 0)
                put("service_center", debut.serviceCenterAddress)
            }
            val uri = checkNotNull(ctx.contentResolver.insert(Telephony.Sms.Inbox.CONTENT_URI, valeurs))
            signalerReception(ctx, uri)
        }
    }
}

/** Android does not store sends for the default SMS app. One row per multipart send.
 * Explicit one-shot callbacks survive process death. A failed part always wins. */
internal object EnvoiTelephone {
    fun envoyer(ctx: Context, numero: String, corps: String, sub: Int = SmsManager.getDefaultSmsSubscriptionId()): Long {
        check(RoleSms.actif(ctx))
        require(corps.isNotBlank() && numero.isNotBlank())
        val sm = gestionnaireSms(ctx, sub)
        val parties = sm.divideMessage(corps)
        require(parties.isNotEmpty())
        val cle = UUID.randomUUID().toString()
        val date = System.currentTimeMillis()
        val valeurs = ContentValues().apply {
            put("address", numero)
            put("body", corps)
            put("date", date)
            put("sub_id", sub)
            put("read", 1)
            put("seen", 1)
        }
        val row = checkNotNull(ctx.contentResolver.insert(Telephony.Sms.Outbox.CONTENT_URI, valeurs))
        val id = ContentUris.parseId(row)
        try {
            val rappels = ArrayList<PendingIntent>()
            for (i in parties.indices) {
                val intent = Intent(ctx, ResultatSms::class.java)
                    .setData(Uri.parse("jasette-sms://envoi/$cle/$i"))
                    .putExtra("id", id).putExtra("date", date).putExtra("count", parties.size)
                rappels.add(PendingIntent.getBroadcast(ctx, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_ONE_SHOT))
            }
            sm.sendMultipartTextMessage(numero, null, parties, rappels, null)
        } catch (e: Exception) {
            terminer(ctx, id, date, false)
            throw e
        }
        return id
    }

    fun terminer(ctx: Context, id: Long, date: Long, ok: Boolean) {
        if (!RoleSms.actif(ctx)) return
        val valeurs = ContentValues().apply {
            put("type", if (ok) Telephony.Sms.MESSAGE_TYPE_SENT else Telephony.Sms.MESSAGE_TYPE_FAILED)
            put("status", Telephony.Sms.STATUS_NONE)
        }
        val n = ctx.contentResolver.update(Telephony.Sms.CONTENT_URI, valeurs,
            "_id=? AND date=? AND type=4", arrayOf(id.toString(), date.toString()))
        if (n > 0 && !ok) avisSms(ctx, t("SMS non envoyé"))
    }
}

class ResultatSms : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        val ok = resultCode == Activity.RESULT_OK
        val cle = intent.data?.pathSegments?.firstOrNull() ?: return
        traiterSms(ctx) {
            val prefs = ctx.getSharedPreferences("sms_parts", Context.MODE_PRIVATE)
            val avant = prefs.getInt(cle, intent.getIntExtra("count", 1))
            val restant = if (avant < 0 || !ok) -(kotlin.math.abs(avant) - 1) else avant - 1
            if (restant == 0) {
                EnvoiTelephone.terminer(ctx, intent.getLongExtra("id", -1), intent.getLongExtra("date", -1), ok && avant > 0)
                prefs.edit().remove(cle).commit()
            } else prefs.edit().putInt(cle, restant).commit()
        }
    }
}
