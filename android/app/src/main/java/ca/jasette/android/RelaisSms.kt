package ca.jasette.android

import android.content.Context
import android.content.SharedPreferences
import java.security.MessageDigest
import java.util.UUID

/** The server preference file is cleared together with the pairing. */
internal object RelaisSms {
    fun prefs(ctx: Context): SharedPreferences = ctx.getSharedPreferences("serveur", Context.MODE_PRIVATE)

    fun cle(ctx: Context): String? = prefs(ctx).getString("relais_sms", null)

    fun activer(ctx: Context, oui: Boolean) {
        val e = prefs(ctx).edit()
        if (oui) e.putString("relais_sms", cle(ctx) ?: UUID.randomUUID().toString()) else e.remove("relais_sms")
        e.apply()
    }

    // A phone change or recycled thread number must never redirect an old reply.
    fun id(cle: String, thread: Long, adresse: String): String {
        val octets = MessageDigest.getInstance("SHA-256").digest("$cle|$thread|$adresse".toByteArray())
        val marque = octets.take(12).joinToString("") { "%02x".format(it) }
        return "${SmsJson.idConv(thread)}.$marque"
    }

    fun numero(adresse: String): String? = numeroSms(adresse)?.takeIf { it.count(Char::isDigit) in 7..15 }

    private val identifiant = Regex("jasette_[0-9]{1,19}_[0-9]{1,19}")
    // Record before handing the SMS to Android. Never replay an ambiguous send.
    @Synchronized fun reserver(p: SharedPreferences, tmp: String): Boolean {
        if (!identifiant.matches(tmp)) return false
        val ids = p.getString("sms_envoyes", "").orEmpty().split(',').filter { it.isNotEmpty() }
        if (tmp in ids) return false
        return p.edit().putString("sms_envoyes", (ids.takeLast(255) + tmp).joinToString(",")).commit()
    }
}
