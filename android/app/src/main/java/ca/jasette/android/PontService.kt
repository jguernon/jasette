package ca.jasette.android

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service as ServiceAndroid
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import java.util.concurrent.Executors

/**
 * The foreground service: it keeps the bridges alive when the UI
 * is closed, and shows a notification for each new message.
 */
class PontService : ServiceAndroid() {

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        // In the foreground first, before any work (channels, store, connection).
        auPremierPlan()
        canaux(this)
        Depot.notifier = { m, conv -> notifier(m, conv) }
        Depot.surChangementMode = { rafraichir() }
        Depot.demarrer(this)
        // The mode (local or server) is only known once the store has started.
        rafraichir()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        // Every start through startForegroundService must be answered by
        // startForeground in time, even when the service already runs or is quitting.
        auPremierPlan()
        if (intent?.action == ACTION_ARRETER) {
            Depot.arreter()
            ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
            stopSelf()
            return START_NOT_STICKY
        }
        return START_STICKY
    }

    /**
     * startForeground right away. The notification only reads light state
     * (the server's address, the language): nothing is loaded here. Refused
     * (Android 12+, started from the background): the service still runs.
     */
    private fun auPremierPlan() {
        val type = if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_REMOTE_MESSAGING else 0
        try {
            // The channel must exist before startForeground; creating it again is cheap.
            getSystemService(NotificationManager::class.java).createNotificationChannel(canalService())
            ServiceCompat.startForeground(this, ID_SERVICE, notificationService(), type)
        } catch (e: Exception) {
            android.util.Log.w("jasette-service", "startForeground : ${e.message}")
        }
    }

    override fun onDestroy() {
        Depot.notifier = null
        Depot.surChangementMode = null
        super.onDestroy()
    }

    /** The service's notification, depending on the mode and the language. */
    private fun rafraichir() {
        try {
            NotificationManagerCompat.from(this).notify(ID_SERVICE, notificationService())
        } catch (_: SecurityException) {
        }
    }

    private fun ouvrir(conv: String?): PendingIntent {
        val intent = Intent(this, MainActivity::class.java)
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        if (conv != null) intent.putExtra(MainActivity.EXTRA_CONV, conv)
        return PendingIntent.getActivity(
            this, conv?.hashCode() ?: 0, intent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
    }

    private fun notificationService(): Notification {
        val arreter = PendingIntent.getService(
            this, 1, Intent(this, PontService::class.java).setAction(ACTION_ARRETER),
            PendingIntent.FLAG_IMMUTABLE,
        )
        return NotificationCompat.Builder(this, CANAL_SERVICE)
            .setSmallIcon(R.drawable.ic_notif)
            .setContentTitle("Jasette")
            .setContentText(
                Depot.serveur?.let { "${t("Connecté à ton serveur Jasette")} (${it.adresse})" }
                    ?: t("Connecté à tes messageries"),
            )
            .setOngoing(true)
            .setSilent(true)
            .setContentIntent(ouvrir(null))
            .addAction(0, t("Quitter"), arreter)
            .build()
    }

    /**
     * Notifications are built on this thread (photos decoded, shortcut
     * published, posted): never on the main thread, where a message received
     * in the background could otherwise cause an ANR. One thread: they keep their order.
     */
    private val travail = Executors.newSingleThreadExecutor { r -> Thread(r, "notifications").apply { isDaemon = true } }

    /** On the main thread: reads what the notification needs, then builds it on [travail]. */
    private fun notifier(m: Msg, conv: Conv?) {
        if (Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) return
        val titre = conv?.let { nomAffiche(it) }?.ifEmpty { null } ?: m.sender.ifEmpty { Service.de(m.conv).court }
        val texte = if (conv?.group == true && m.sender.isNotEmpty()) "${m.sender}${t(" : ")}${m.resume()}" else m.resume()
        val resume = m.resume()
        // The person's avatar: the contact's photo if used, otherwise the service's.
        val photo = conv?.let { photoPerso(it) ?: Contacts.photoPour(it, grande = true) ?: Depot.avatarDe(it) } ?: Depot.avatars[m.conv]
        // An automatic sender (Codes, Promotions, Notices; grouping enabled or
        // not): its group's icon, as in the list (RegroupementAuto.groupe).
        val groupeAuto = conv?.let { RegroupementAuto.groupe(it) }
        val ega = ca.jasette.android.ui.P.ega
        // A group without an image: the mosaic of its members (avatars_groupe), as in the app.
        val mosaique = if (conv?.group == true) Depot.mosaiques[conv.id] else null
        // The conversation's shortcut (direct share): Android then treats
        // the notification as a conversation (priority, bubbles). Never for a private one.
        val fiche = conv?.let { Raccourcis.ficheNotification(it) }
        val nomMoi = t("Moi")
        val service = Service.de(m.conv).court
        val auto = NotifAuto.pourVoiture(conv)
        val repondre = auto && NotifAuto.peutRepondre(conv)
        val ctx = applicationContext
        travail.execute {
            try {
                construire(ctx, m, conv, titre, texte, resume, photo, groupeAuto, ega, mosaique, fiche, nomMoi, service, auto, repondre)
            } catch (e: Exception) {
                android.util.Log.w("jasette-notif", "notification : ${e.message}")
            }
        }
    }

    private fun construire(
        ctx: Context, m: Msg, conv: Conv?, titre: String, texte: String, resume: String, photo: String?,
        groupeAuto: GroupeAuto?, ega: Boolean, mosaique: List<MembreMosaique>?, fiche: Raccourcis.Fiche?,
        nomMoi: String, service: String, auto: Boolean, repondre: Boolean,
    ) {
        val image = groupeAuto?.let { imageGroupe(it, ega) }
            ?: avatarRond(ctx, photo)
            ?: if (conv?.group == true) mosaiqueRonde(ctx, mosaique) else null
        val raccourci = fiche?.let { Raccourcis.pourNotification(ctx, it, image) }
        // MessagingStyle: Android shows the sender's round photo next to the message.
        val personne = androidx.core.app.Person.Builder()
            .setName(if (conv?.group == true && m.sender.isNotEmpty()) m.sender else titre)
            .apply { if (image != null && conv?.group != true) setIcon(androidx.core.graphics.drawable.IconCompat.createWithBitmap(image)) }
            .build()
        val moi = androidx.core.app.Person.Builder().setName(nomMoi).build()
        // The notification still displayed keeps its unread messages (Android Auto reads them all).
        val style = NotifAuto.style(ctx, m.conv) { NotificationCompat.MessagingStyle(moi) }
            .addMessage(resume, m.time, personne)
            .also { if (conv?.group == true) { it.setConversationTitle(titre); it.setGroupConversation(true) } }
        val b = NotificationCompat.Builder(ctx, CANAL_MESSAGES)
            .setSmallIcon(R.drawable.ic_notif)
            .setColor(0xFF2F6BFF.toInt())
            .setContentTitle(titre)
            .setContentText(texte)
            .setStyle(style)
            .apply { if (image != null) setLargeIcon(image) }
            .setSubText(service)
            .setWhen(m.time)
            .setShowWhen(true)
            .setAutoCancel(true)
            .setCategory(NotificationCompat.CATEGORY_MESSAGE)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setContentIntent(ouvrir(m.conv))
            .apply {
                if (raccourci != null) {
                    setShortcutId(raccourci)
                    setLocusId(androidx.core.content.LocusIdCompat(raccourci))
                }
            }
        // Android Auto: Reply (dictation) and Mark as read (NotifAuto.kt).
        NotifAuto.equiper(ctx, b, auto, repondre, m.conv)
        NotifAuto.noter(m.conv, b, style)
        val n = b.build()
        try {
            NotificationManagerCompat.from(ctx).notify(idNotification(m.conv), n)
        } catch (_: SecurityException) {
        }
    }

    companion object {
        const val CANAL_SERVICE = "service"
        const val CANAL_MESSAGES = "messages"
        const val ID_SERVICE = 1
        const val ACTION_ARRETER = "ca.jasette.ARRETER"

        /** One notification per conversation. */
        fun idNotification(conv: String) = 1000 + (conv.hashCode() and 0x7fffffff) % 1_000_000

        private fun canalService() =
            NotificationChannel(CANAL_SERVICE, t("Jasette en marche"), NotificationManager.IMPORTANCE_MIN).apply {
                description = if (BuildConfig.PONTS) t("Garde la connexion à Google Messages, Messenger et Instagram (ou à ton serveur Jasette).")
                else t("Garde la connexion à ton serveur Jasette.")
                setShowBadge(false)
            }

        fun canaux(ctx: Context) {
            val nm = ctx.getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(canalService())
            nm.createNotificationChannel(
                NotificationChannel(CANAL_MESSAGES, t("Nouveaux messages"), NotificationManager.IMPORTANCE_HIGH),
            )
        }

        /**
         * Starts the service. From a visible activity, a plain startService:
         * no 5-second deadline (ForegroundServiceDidNotStartInTimeException
         * when the main thread is busy at launch); the service still goes to
         * the foreground at once. Otherwise (background, car), startForegroundService.
         */
        fun lancer(ctx: Context) {
            val i = Intent(ctx, PontService::class.java)
            if (ctx is android.app.Activity) {
                try {
                    ctx.startService(i)
                    return
                } catch (_: IllegalStateException) {
                    // Not allowed in the background: below.
                }
            }
            ContextCompat.startForegroundService(ctx, i)
        }
    }
}
