package ca.jasette.android

import android.content.Context
import android.provider.Telephony
import android.net.Uri
import java.io.File

/** Snapshot the exact rows before confirmation. Never delete by thread alone,
 * or include drafts, locked messages, pending sends or newly arrived messages. */
internal object EffacementSms {
    data class Ligne(val mms: Boolean, val id: Long, val date: Long) {
        val cle get() = if (mms) SmsJson.idMms(id) else SmsJson.idSms(id)
        val temps get() = if (mms) date * 1000 else date
    }

    private fun uri(mms: Boolean) = if (mms) Telephony.Mms.CONTENT_URI else Telephony.Sms.CONTENT_URI
    private fun filtre(mms: Boolean) = "thread_id=? AND locked=0 AND " +
        if (mms) "msg_box IN (1,2,5)" else "type IN (1,2,5)"

    fun selection(ctx: Context, fil: Long, message: Msg?): List<Ligne> {
        check(fil > 0 && RoleSms.actif(ctx))
        val lignes = mutableListOf<Ligne>()
        for (mms in listOf(false, true)) {
            val cr = ctx.contentResolver
            checkNotNull(cr.query(uri(mms), arrayOf("_id", "date"), filtre(mms), arrayOf(fil.toString()), null)).use {
                while (it.moveToNext()) {
                    val ligne = Ligne(mms, it.getLong(0), it.getLong(1))
                    if (message == null || (message.id == ligne.cle && message.time == ligne.temps &&
                            message.conv == SmsJson.idConv(fil))) lignes.add(ligne)
                }
            }
        }
        return lignes
    }

    fun supprimer(ctx: Context, fil: Long, lignes: List<Ligne>): Boolean {
        require(fil > 0 && lignes.isNotEmpty())
        val cr = ctx.contentResolver
        for ((mms, groupe) in lignes.groupBy { it.mms }) {
            for (lot in groupe.chunked(64)) {
                check(RoleSms.actif(ctx))
                val selection = filtre(mms) + " AND (" + lot.joinToString(" OR ") { "(_id=? AND date=?)" } + ")"
                val args = listOf(fil.toString()) + lot.flatMap { listOf(it.id.toString(), it.date.toString()) }
                val pieces = mutableSetOf<Long>()
                if (mms) {
                    val mids = lot.map { it.id.toString() }.toTypedArray()
                    cr.query(Uri.parse("content://mms/part"), arrayOf("_id"),
                        "mid IN (" + lot.joinToString(",") { "?" } + ")", mids, null)?.use {
                        while (it.moveToNext()) pieces.add(it.getLong(0))
                    }
                }
                check(cr.delete(uri(mms), selection, args.toTypedArray()) == lot.size)
                if (pieces.isNotEmpty()) {
                    File(ctx.filesDir, "media/sms").listFiles()?.forEach { f ->
                        if (f.isFile && f.name.substringBefore('.').toLongOrNull() in pieces) f.delete()
                    }
                }
            }
        }
        return listOf(false, true).all { mms ->
            checkNotNull(cr.query(uri(mms), arrayOf("_id"), "thread_id=?", arrayOf(fil.toString()), null))
                .use { !it.moveToFirst() }
        }
    }
}
