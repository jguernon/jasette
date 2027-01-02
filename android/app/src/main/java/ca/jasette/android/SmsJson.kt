package ca.jasette.android

import org.json.JSONArray
import org.json.JSONObject

/** A `Telephony.Sms` row, as read by [PontSms]. */
data class LigneSms(
    val id: Long,
    val thread: Long,
    val adresse: String,
    val corps: String,
    /** In milliseconds. */
    val date: Long,
    /** `Telephony.Sms.TYPE`: 1 received, 2 sent, 3 draft, 4 outbox, 5 failed, 6 queued. */
    val type: Int,
    /** `Telephony.Sms.STATUS`: -1 none, 0 delivered, 32 pending, 64 failed. */
    val statut: Int,
)

/** An MMS part (`content://mms/<id>/part`), excluding text and SMIL. */
data class PieceMms(val id: Long, val mime: String, val nom: String)

/** A `Telephony.Mms` row, with its text and parts. */
data class LigneMms(
    val id: Long,
    val thread: Long,
    /** In seconds (that's how MMS are dated). */
    val dateSec: Long,
    /** `Telephony.Mms.MESSAGE_BOX`: 1 received, 2 sent, 3 draft, 4 outbox, 5 failed. */
    val boite: Int,
    /** The sender's address (received only). */
    val de: String,
    val texte: String,
    val pieces: List<PieceMms>,
)

/**
 * Conversion of the phone's SMS and MMS to the bridges' protocol
 * (serveur/PROTOCOLE.md, same fields as `Conv` and `Msg`). Nothing Android
 * here: tested on the JVM (SmsJsonTest).
 *
 * The ids: "sms-<thread_id>" for a conversation, "sms.<_id>" and
 * "mms.<_id>" for a message, "mmspart-<_id>" for a part, and
 * "smsloc-<tmp_id>" for a send that Android didn't write to the
 * SMS provider (see [PontSms]). None carries a service prefix
 * ("m:", "s:"…): `Service.de` therefore files them with Google Messages.
 */
object SmsJson {
    const val PREFIXE_CONV = "sms-"
    const val PREFIXE_PIECE = "mmspart-"
    const val PREFIXE_LOCAL = "smsloc-"

    // A fresh phone query covers both ends of the thread unless there is another
    // page. The generic bridge merge only removes messages between two timestamps.
    internal fun fusionnerPage(avant: List<Msg>, page: List<Msg>, fiable: Boolean, suite: Boolean): List<Msg> {
        if (!fiable) return fusionner(avant, page, autorite = false)
        val debut = page.minOfOrNull { it.time } ?: Long.MAX_VALUE
        val conserver = avant.filter { it.local || (suite && it.time <= debut) }
        return fusionner(conserver, page, autorite = false)
    }

    fun idConv(thread: Long) = "$PREFIXE_CONV$thread"

    /** The thread_id of an SMS conversation, or null. */
    fun threadDe(conv: String): Long? = if (conv.startsWith(PREFIXE_CONV)) conv.removePrefix(PREFIXE_CONV).toLongOrNull() else null

    fun idSms(id: Long) = "sms.$id"
    fun idMms(id: Long) = "mms.$id"
    fun idPiece(id: Long) = "$PREFIXE_PIECE$id"

    /** The _id of an MMS part, or null. */
    fun pieceDe(mediaId: String): Long? =
        if (mediaId.startsWith(PREFIXE_PIECE)) mediaId.removePrefix(PREFIXE_PIECE).toLongOrNull() else null

    /** An SMS sent (or being sent) by me? */
    fun smsDeMoi(type: Int) = type != 1

    /** The protocol status of an SMS, or null for a draft (never shown). */
    fun statutSms(type: Int, statut: Int): String? = when (type) {
        1 -> "INCOMING_COMPLETE"
        2 -> if (statut == 0) "OUTGOING_DELIVERED" else if (statut >= 64) "OUTGOING_FAILED" else "OUTGOING_COMPLETE"
        4, 6 -> "OUTGOING_SENDING"
        5 -> "OUTGOING_FAILED"
        else -> null
    }

    fun mmsDeMoi(boite: Int) = boite != 1

    fun statutMms(boite: Int): String? = when (boite) {
        1 -> "INCOMING_COMPLETE"
        2 -> "OUTGOING_COMPLETE"
        4 -> "OUTGOING_SENDING"
        5 -> "OUTGOING_FAILED"
        else -> null
    }

    /** What changes the display of an already seen message (for the observer). */
    fun signatureSms(l: LigneSms) = "${l.type}/${l.statut}"
    fun signatureMms(l: LigneMms) = "${l.boite}"

    /** An SMS as a protocol `Msg`; [nom]: the sender's name (received), otherwise their number. */
    fun msgSms(l: LigneSms, nom: String?): JSONObject? {
        val statut = statutSms(l.type, l.statut) ?: return null
        val moi = smsDeMoi(l.type)
        return JSONObject().put("id", idSms(l.id)).put("conv", idConv(l.thread)).put("text", l.corps)
            .put("media", "").put("from_me", moi).put("sender", if (moi) "" else (nom ?: l.adresse))
            .put("time", l.date).put("status", statut).put("kind", "")
    }

    /** An MMS as a `Msg`: its text, and its parts (images, videos, sounds…) in `attachments`. */
    fun msgMms(l: LigneMms, nom: String?): JSONObject? {
        val statut = statutMms(l.boite) ?: return null
        val moi = mmsDeMoi(l.boite)
        val o = JSONObject().put("id", idMms(l.id)).put("conv", idConv(l.thread)).put("text", l.texte)
            .put("media", "").put("from_me", moi).put("sender", if (moi) "" else (nom ?: l.de))
            .put("time", l.dateSec * 1000).put("status", statut).put("kind", "")
        if (l.pieces.isNotEmpty()) {
            o.put(
                "attachments",
                JSONArray(
                    l.pieces.map {
                        JSONObject().put("media_id", idPiece(it.id)).put("key", "").put("mime", it.mime)
                            .put("name", it.nom).put("size", 0).put("w", 0).put("h", 0)
                    },
                ),
            )
        }
        return o
    }

    /** An MMS preview for the list (the text, otherwise the nature of its first part). */
    fun apercuMms(l: LigneMms): String = when {
        l.texte.isNotEmpty() -> l.texte
        l.pieces.any { it.mime.startsWith("image/") } -> "📷 Photo"
        l.pieces.any { it.mime.startsWith("audio/") } -> "🎤 Message vocal"
        l.pieces.isNotEmpty() -> "📎 Pièce jointe"
        else -> ""
    }

    /**
     * A conversation (an SMS/MMS thread) as a protocol `Conv`. [adresses] and
     * [noms] go together (a contact's name, otherwise the number). A group
     * is read-only: group sending (MMS) is not done.
     */
    fun conv(
        thread: Long,
        adresses: List<String>,
        noms: List<String>,
        apercu: String,
        deMoi: Boolean,
        temps: Long,
        nonLu: Boolean,
    ): JSONObject {
        val groupe = adresses.size > 1
        val nom = noms.filter { it.isNotEmpty() }.joinToString(", ").ifEmpty { adresses.joinToString(", ") }
        return JSONObject().put("id", idConv(thread)).put("name", nom).put("preview", apercu)
            .put("from_me", deMoi).put("time", temps).put("unread", nonLu).put("group", groupe).put("rcs", false)
            .put("color", "").put("members", JSONArray(noms)).put("read_only", groupe || adresses.isEmpty())
            .put("archived", false).put("e2ee", false).put("number", if (groupe) "" else adresses.firstOrNull().orEmpty())
    }

    /**
     * A send kept by Jasette (Android didn't write it to the SMS
     * provider): a `Msg` from me, sent, with its tmp_id.
     */
    fun msgLocal(tmp: String, thread: Long, texte: String, temps: Long): JSONObject =
        JSONObject().put("id", "$PREFIXE_LOCAL$tmp").put("conv", idConv(thread)).put("text", texte).put("media", "")
            .put("from_me", true).put("sender", "").put("time", temps).put("status", "OUTGOING_COMPLETE")
            .put("kind", "").put("tmp_id", tmp)

    /**
     * The same send, already in the SMS provider? (from me, same text, within
     * 2 minutes): then Jasette's copy is no longer needed.
     */
    fun memeEnvoi(local: JSONObject, sms: LigneSms): Boolean =
        smsDeMoi(sms.type) && sms.corps == local.optString("text") &&
            kotlin.math.abs(sms.date - local.optLong("time")) < 2 * 60 * 1000L
}
