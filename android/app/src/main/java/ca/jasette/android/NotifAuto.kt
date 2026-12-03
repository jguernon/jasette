package ca.jasette.android

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.RemoteInput

/**
 * Message notifications the way Android Auto wants them ("Build messaging
 * apps for Android Auto"): a Reply action (RemoteInput, REPLY
 * semantics, no UI) and an invisible Mark as read action (MARK_AS_READ
 * semantics, no UI), both received by [AutoRecepteur],
 * never by an activity. Android Auto then reads the message aloud and
 * has the reply dictated; the phone also shows Reply in the
 * notification.
 */
object NotifAuto {
    const val ACTION_REPONDRE = "ca.jasette.REPONDRE"
    const val ACTION_LU = "ca.jasette.LU"
    const val EXTRA_CONV = "conv"
    const val CLE_REPONSE = "reponse"

    /** Can one reply from the notification? Not when read-only, nor in a large space (§5.13). */
    fun peutRepondre(c: Conv?): Boolean = c == null || (!c.readOnly && !c.announce && !c.large)

    /** Do the car actions belong? Never for a large space (Channels, §5.13) nor a grouped promotion. */
    fun pourVoiture(c: Conv?): Boolean = c?.large != true && !RegroupementAuto.promo(c) && (c == null || !Marques.estEcartee(c.id))

    private fun intention(ctx: Context, action: String, conv: String): Intent =
        Intent(ctx, AutoRecepteur::class.java)
            .setAction(action)
            // One data URI per conversation: a distinct PendingIntent for each.
            .setData(Uri.fromParts("jasette", conv, action))
            .putExtra(EXTRA_CONV, conv)

    /** "Reply": RemoteInput, SEMANTIC_ACTION_REPLY, no UI (the car dictates). */
    fun actionRepondre(ctx: Context, conv: String): NotificationCompat.Action {
        // RemoteInput fills in the intent: it must stay mutable (Android 12+).
        val drapeaux = PendingIntent.FLAG_UPDATE_CURRENT or
            (if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0)
        val pi = PendingIntent.getBroadcast(ctx, 0, intention(ctx, ACTION_REPONDRE, conv), drapeaux)
        val saisie = RemoteInput.Builder(CLE_REPONSE).setLabel(t("Répondre")).build()
        return NotificationCompat.Action.Builder(R.drawable.ic_notif, t("Répondre"), pi)
            .addRemoteInput(saisie)
            .setAllowGeneratedReplies(true)
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_REPLY)
            .setShowsUserInterface(false)
            .build()
    }

    /** "Mark as read": SEMANTIC_ACTION_MARK_AS_READ, no UI, added as an invisible action. */
    fun actionLu(ctx: Context, conv: String): NotificationCompat.Action {
        val pi = PendingIntent.getBroadcast(
            ctx, 0, intention(ctx, ACTION_LU, conv),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        return NotificationCompat.Action.Builder(R.drawable.ic_notif, t("Marquer comme lu"), pi)
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_MARK_AS_READ)
            .setShowsUserInterface(false)
            .build()
    }

    /** Adds Reply (visible) and Mark as read (invisible) to a message notification. */
    fun equiper(ctx: Context, b: NotificationCompat.Builder, conv: Conv?, id: String): NotificationCompat.Builder =
        equiper(ctx, b, pourVoiture(conv), peutRepondre(conv), id)

    /** The same, with [pourVoiture] and [peutRepondre] read beforehand on the main thread (worker thread). */
    fun equiper(ctx: Context, b: NotificationCompat.Builder, voiture: Boolean, repondre: Boolean, id: String): NotificationCompat.Builder {
        if (!voiture) return b
        if (repondre) b.addAction(actionRepondre(ctx, id))
        return b.addInvisibleAction(actionLu(ctx, id))
    }

    // ---- Each conversation's notification, kept to extend it ----

    /** The last notification built per conversation: its Builder and its MessagingStyle. */
    private class Courante(val builder: NotificationCompat.Builder, val style: NotificationCompat.MessagingStyle)

    private val courantes = object : LinkedHashMap<String, Courante>(16, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, Courante>?) = size > 40
    }

    /** Messages kept in a notification (Android Auto reads the unread ones, oldest to newest). */
    private const val MAX_MESSAGES = 10

    /**
     * The style of a new notification of [conv]: that of the notification
     * still displayed, extended (unread messages accumulate), or [neuf].
     */
    fun style(ctx: Context, conv: String, neuf: () -> NotificationCompat.MessagingStyle): NotificationCompat.MessagingStyle {
        val c = synchronized(courantes) { courantes[conv] }
        if (c != null && affichee(ctx, conv)) {
            val m = c.style.messages
            while (m.size >= MAX_MESSAGES) m.removeAt(0)
            return c.style
        }
        return neuf()
    }

    fun noter(conv: String, builder: NotificationCompat.Builder, style: NotificationCompat.MessagingStyle) {
        synchronized(courantes) { courantes[conv] = Courante(builder, style) }
    }

    fun oublier(conv: String) {
        synchronized(courantes) { courantes.remove(conv) }
    }

    private fun affichee(ctx: Context, conv: String): Boolean = try {
        val id = PontService.idNotification(conv)
        ctx.getSystemService(android.app.NotificationManager::class.java).activeNotifications.any { it.id == id }
    } catch (_: Exception) {
        false
    }

    /**
     * After a reply: the notification shows my message (MessagingStyle,
     * person = me), without sound or vibration. Re-posting also stops
     * Android's "reply in progress" indicator. With no kept notification
     * (process restarted), it is simply removed.
     */
    fun ajouterReponse(ctx: Context, conv: String, texte: String?) {
        val nm = NotificationManagerCompat.from(ctx)
        val id = PontService.idNotification(conv)
        val c = synchronized(courantes) { courantes[conv] }
        if (c == null) {
            nm.cancel(id)
            return
        }
        if (!texte.isNullOrBlank()) {
            val m = c.style.messages
            while (m.size >= MAX_MESSAGES) m.removeAt(0)
            // Null person: the message is from the user (the style's "me" Person).
            c.style.addMessage(texte, System.currentTimeMillis(), null as androidx.core.app.Person?)
        }
        c.builder.setStyle(c.style).setOnlyAlertOnce(true).setSilent(true).setWhen(System.currentTimeMillis())
        try {
            nm.notify(id, c.builder.build())
        } catch (_: SecurityException) {
        }
    }

    /**
     * Notifications left by an earlier process (unknown here) whose
     * conversation is now read are removed: they were read while the app
     * was not running, and kept the launcher's badge. Returns whether such
     * notifications remain (their conversation not loaded yet, or unread).
     */
    fun balayer(ctx: Context, lues: List<String>): Boolean {
        val actives = try {
            ctx.getSystemService(android.app.NotificationManager::class.java).activeNotifications.map { it.id }.toSet()
        } catch (_: Exception) {
            return false
        }
        val connues = synchronized(courantes) { courantes.keys.map { PontService.idNotification(it) }.toSet() }
        // Message notifications: id 1000 and up (PontService.idNotification).
        val orphelines = actives.filter { it >= 1000 && it !in connues }.toMutableSet()
        if (orphelines.isEmpty()) return false
        val nm = NotificationManagerCompat.from(ctx)
        for (conv in lues) {
            val id = PontService.idNotification(conv)
            if (orphelines.remove(id)) nm.cancel(id)
        }
        return orphelines.isNotEmpty()
    }

    /** Marked as read (car or phone): the notification disappears. */
    fun retirer(ctx: Context, conv: String) {
        oublier(conv)
        NotificationManagerCompat.from(ctx).cancel(PontService.idNotification(conv))
    }
}

/**
 * Receives Reply and Mark as read from notifications (Android Auto or the
 * phone). The reply takes the normal send path ([Depot.envoyer]:
 * the "sending…" bubble, server or local mode, the phone's SMS).
 */
class AutoRecepteur : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        val conv = intent.getStringExtra(NotifAuto.EXTRA_CONV) ?: return
        when (intent.action) {
            NotifAuto.ACTION_REPONDRE -> {
                val texte = RemoteInput.getResultsFromIntent(intent)
                    ?.getCharSequence(NotifAuto.CLE_REPONSE)?.toString()?.trim()
                if (texte.isNullOrEmpty()) {
                    NotifAuto.ajouterReponse(ctx, conv, null)
                    return
                }
                quandPret(ctx, conv) {
                    Depot.envoyer(conv, texte)
                    // Replying means having read (as in the app, where you reply with the conversation open).
                    Depot.marquerLu(conv)
                }
                NotifAuto.ajouterReponse(ctx, conv, texte)
            }
            NotifAuto.ACTION_LU -> {
                // Like opening the conversation in the app: the "read" goes to the service.
                quandPret(ctx, conv) { Depot.marquerLu(conv) }
                NotifAuto.retirer(ctx, conv)
            }
        }
    }

    companion object {
        /**
         * Runs [action] on the main thread as soon as [conv]'s service is
         * ready. Process restarted: the foreground service (and the store)
         * restarts first; we wait 30 s at most.
         */
        fun quandPret(ctx: Context, conv: String, action: () -> Unit) {
            val principal = Handler(Looper.getMainLooper())
            if (!Depot.demarre) PontService.lancer(ctx)
            val service = Service.de(conv)
            val debut = System.currentTimeMillis()
            fun essayer() {
                if (Depot.demarre && Depot.pret(service)) action()
                else if (System.currentTimeMillis() - debut < 30_000) principal.postDelayed({ essayer() }, 500)
            }
            principal.post { essayer() }
        }
    }
}
