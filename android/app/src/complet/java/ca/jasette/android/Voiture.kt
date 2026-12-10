package ca.jasette.android

import android.content.Context
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.graphics.Bitmap
import android.os.Handler
import android.os.Looper
import androidx.car.app.CarAppService
import androidx.car.app.CarContext
import androidx.car.app.Screen
import androidx.car.app.Session
import androidx.car.app.constraints.ConstraintManager
import androidx.car.app.messaging.model.CarMessage
import androidx.car.app.messaging.model.ConversationCallback
import androidx.car.app.messaging.model.ConversationItem
import androidx.car.app.model.Action
import androidx.car.app.model.CarIcon
import androidx.car.app.model.CarText
import androidx.car.app.model.GridItem
import androidx.car.app.model.GridTemplate
import androidx.car.app.model.Header
import androidx.car.app.model.ItemList
import androidx.car.app.model.ListTemplate
import androidx.car.app.model.SectionedItemList
import androidx.car.app.model.Template
import androidx.car.app.validation.HostValidator
import androidx.compose.runtime.snapshots.Snapshot
import androidx.core.app.Person
import androidx.core.graphics.drawable.IconCompat
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner

/*
 * The Jasette screen in Android Auto (Car App Library, MESSAGING category,
 * Car API 7 for ConversationItem). The car itself provides, for each
 * ConversationItem, reading aloud, voice "Reply" and
 * marking as read; no keyboard input. Sends take the normal
 * path (Depot.envoyer), like the notification replies (NotifAuto.kt).
 *
 * One screen = one template: ConversationItem only goes in a list
 * (ListTemplate), and a grid (GridTemplate) only contains GridItems.
 * The home screen is therefore the Head faces grid (or the favorites when the
 * Head is empty), with « Récentes » at the top for the list (the last received
 * message, then the recent ones); without any face, the home screen is the list.
 */

/**
 * A small diary of the car sessions, kept in the app's external files
 * (Android/data/ca.jasette/files/voiture.log, read with adb): whether Android
 * Auto binds the service, with which host and Car API level. The system log
 * is gone an hour later; this stays (the last 200 lines).
 */
object JournalVoiture {
    fun note(ctx: android.content.Context, texte: String) {
        android.util.Log.i("JasetteVoiture", texte)
        try {
            val f = java.io.File(ctx.getExternalFilesDir(null) ?: return, "voiture.log")
            val l = (if (f.exists()) f.readLines() else emptyList()).takeLast(199) +
                (java.text.SimpleDateFormat("yyyy-MM-dd HH:mm:ss", java.util.Locale.ROOT).format(java.util.Date()) + " " + texte)
            f.writeText(l.joinToString("\n") + "\n")
        } catch (_: Exception) {
        }
    }
}

/** The service that Android Auto launches. */
class JasetteVoitureService : CarAppService() {
    override fun onCreate() {
        super.onCreate()
        JournalVoiture.note(this, "service créé")
    }

    override fun onDestroy() {
        JournalVoiture.note(this, "service détruit")
        super.onDestroy()
    }

    override fun createHostValidator(): HostValidator =
        // Development build: any host (the Desktop Head Unit); otherwise Google's hosts.
        if (applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE != 0) HostValidator.ALLOW_ALL_HOSTS_VALIDATOR
        else HostValidator.Builder(applicationContext)
            .addAllowedHosts(androidx.car.app.R.array.hosts_allowlist_sample)
            .build()

    override fun onCreateSession(): Session {
        JournalVoiture.note(this, "session : hôte ${hostInfo?.packageName ?: "?"} (uid ${hostInfo?.uid ?: "?"})")
        return SessionVoiture()
    }
}

class SessionVoiture : Session() {
    override fun onCreateScreen(intent: Intent): Screen {
        JournalVoiture.note(
            carContext,
            "écran : Car API ${carContext.carAppApiLevel}, ${carContext.resources.displayMetrics.widthPixels}×${carContext.resources.displayMetrics.heightPixels}",
        )
        // The bridges must be running: the foreground service starts the store.
        if (!Depot.demarre) try {
            PontService.lancer(carContext)
        } catch (_: Exception) {
        }
        return EcranAccueil(carContext)
    }
}

/** What the car screens show of a conversation. */
object ConvVoiture {
    /** At most 5 messages per conversation (Google's recommendation). */
    const val MAX_MESSAGES = 5

    val moi: Person get() = Person.Builder().setName(t("Moi")).setKey("moi").build()

    private val images = object : LinkedHashMap<String, Bitmap?>(32, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, Bitmap?>?) = size > 60
    }

    /**
     * The round avatar, as in the notifications: the group icon of an
     * automatic sender, otherwise the contact's photo, the service's, or the group mosaic.
     */
    fun image(ctx: Context, c: Conv): Bitmap? {
        RegroupementAuto.groupe(c)?.let { return imageGroupe(it, ca.jasette.android.ui.P.ega) }
        val photo = photoPerso(c) ?: Contacts.photoPour(c, grande = true) ?: Depot.avatarDe(c)
        val cle = "${c.id}|$photo"
        synchronized(images) { if (images.containsKey(cle)) return images[cle] }
        val b = avatarRond(ctx, photo) ?: if (c.group) mosaiqueRonde(ctx, Depot.mosaiques[c.id]) else null
        synchronized(images) { images[cle] = b }
        return b
    }

    fun icone(ctx: Context, c: Conv): CarIcon? = image(ctx, c)?.let { CarIcon.Builder(IconCompat.createWithBitmap(it)).build() }

    /** The conversations shown in the car: the inbox, without large spaces, private ones or grouped promotions. */
    fun recentes(): List<Conv> =
        Depot.boite.filter { dansBoiteDeReception(it) && !RegroupementAuto.promo(it) }.sortedByDescending { it.time }

    /** The conversation of the last received message (unread preferably), highlighted; never a muted conversation (Sourdine.kt). */
    fun dernierRecu(): Conv? = recentes().filter { notificationPermise(it.id) }
        .let { l -> l.firstOrNull { it.unread && !it.fromMe } ?: l.firstOrNull { !it.fromMe } }

    /** The Head (`head` mark), or favorites if the Head is empty. */
    fun visages(): List<Conv> {
        val ids = Marques.head.toList().ifEmpty { Marques.favoris.toList() }
        return ids.filter { !Marques.estPrivee(it) && !Marques.estEcartee(it) }.mapNotNull { Depot.conv(it) }.filter { !it.large }
    }

    /** Messages for the car, oldest to newest; the list preview if they aren't loaded. */
    fun messages(c: Conv, moi: Person): List<CarMessage> {
        val nom = nomAffiche(c).ifEmpty { Service.de(c.id).court }
        val personne = { m: Msg ->
            if (m.fromMe) moi
            else {
                val n = if (c.group && m.sender.isNotEmpty()) m.sender else nom
                Person.Builder().setName(n).setKey(m.senderId.ifEmpty { n }).build()
            }
        }
        val liste = Depot.messages[c.id].orEmpty().filter { !it.local && it.apercu().isNotEmpty() }.takeLast(MAX_MESSAGES)
        if (liste.isEmpty()) {
            val texte = if (c.preview.isBlank() && c.time == 0L) "…" else c.ligneApercu(vousAvant = false)
            return listOf(
                CarMessage.Builder()
                    .setSender(if (c.fromMe) moi else Person.Builder().setName(nom).setKey(nom).build())
                    .setBody(CarText.create(texte))
                    .setReceivedTimeEpochMillis(c.time)
                    .setRead(!c.unread || c.fromMe)
                    .build(),
            )
        }
        // Unread: messages received after my last one, if the conversation is unread.
        val dernierAMoi = liste.indexOfLast { it.fromMe }
        return liste.mapIndexed { i, m ->
            CarMessage.Builder()
                .setSender(personne(m))
                .setBody(CarText.create(m.resume()))
                .setReceivedTimeEpochMillis(m.time)
                .setRead(m.fromMe || !c.unread || i < dernierAMoi)
                .build()
        }
    }

    /** A ConversationItem: the car adds Read, Reply (voice) and Mark as read. */
    fun item(ctx: Context, c: Conv): ConversationItem {
        val moi = moi
        val b = ConversationItem.Builder(
            c.id, CarText.create(nomAffiche(c).ifEmpty { Service.de(c.id).court }), moi,
            messages(c, moi), rappels(ctx, c.id),
        ).setGroupConversation(c.group)
        icone(ctx, c)?.let { b.setIcon(it) }
        return b.build()
    }

    fun rappels(ctx: Context, id: String) = object : ConversationCallback {
        override fun onMarkAsRead() {
            // Like opening the conversation in the app: the "read" goes to the service.
            AutoRecepteur.quandPret(ctx, id) { Depot.marquerLu(id) }
            NotifAuto.retirer(ctx, id)
        }

        override fun onTextReply(replyText: String) {
            val texte = replyText.trim()
            if (texte.isEmpty()) return
            AutoRecepteur.quandPret(ctx, id) {
                Depot.envoyer(id, texte)
                Depot.marquerLu(id)
            }
            NotifAuto.retirer(ctx, id)
        }
    }

    /**
     * A grid face: the round avatar (or the faces icon), the name, « Nouveau »
     * if unread, otherwise « ✨ Échéance » / « ✨ En retard » for a near or
     * past deadline (§10 bis).
     */
    fun visage(ctx: Context, c: Conv, ouvrir: () -> Unit): GridItem {
        val icone = icone(ctx, c) ?: CarIcon.Builder(IconCompat.createWithResource(ctx, R.drawable.ic_visages)).build()
        val g = GridItem.Builder().setTitle(nomAffiche(c).ifEmpty { Service.de(c.id).court })
            .setImage(icone, GridItem.IMAGE_TYPE_LARGE)
            .setOnClickListener { ouvrir() }
        if (c.unread) {
            g.setText(t("Nouveau"))
        } else if (ca.jasette.android.ui.Continuite.echeanceDe(c.id) != null) {
            g.setText(if (ca.jasette.android.ui.Continuite.enRetard(c.id)) t("✨ En retard") else t("✨ Échéance"))
        }
        return g.build()
    }

    /** The number of items allowed by the host (ConstraintManager), [defaut] if unknown. */
    fun limite(ctx: CarContext, type: Int, defaut: Int): Int = try {
        ctx.getCarService(ConstraintManager::class.java).getContentLimit(type)
    } catch (_: Exception) {
        defaut
    }
}

/**
 * A screen that redraws when the app state changes (new messages,
 * sends), while it is on screen, at most once per second.
 */
abstract class EcranVivant(ctx: CarContext) : Screen(ctx) {
    private val principal = Handler(Looper.getMainLooper())
    private var prevu = false
    private var observateur: androidx.compose.runtime.snapshots.ObserverHandle? = null

    init {
        lifecycle.addObserver(object : DefaultLifecycleObserver {
            override fun onStart(owner: LifecycleOwner) {
                observateur = Snapshot.registerApplyObserver { _, _ ->
                    if (!prevu) {
                        prevu = true
                        principal.postDelayed({ prevu = false; invalidate() }, 1000)
                    }
                }
            }

            override fun onStop(owner: LifecycleOwner) {
                observateur?.dispose()
                observateur = null
            }
        })
    }
}

/** Home: the Head faces grid; the list of recent conversations without any face. */
class EcranAccueil(ctx: CarContext) : EcranVivant(ctx) {
    override fun onGetTemplate(): Template {
        if (ConvVoiture.visages().isEmpty()) return listeRecentes(this, racine = true)
        val recentes = Action.Builder()
            .setTitle(t("Récentes"))
            .setOnClickListener { screenManager.push(EcranRecentes(carContext)) }
            .build()
        return grilleVisages(this, Header.Builder().setStartHeaderAction(Action.APP_ICON).setTitle("Jasette").addEndHeaderAction(recentes).build())
    }
}

/** The recent conversations, from the home grid (« Récentes »). */
class EcranRecentes(ctx: CarContext) : EcranVivant(ctx) {
    override fun onGetTemplate(): Template = listeRecentes(this, racine = false)
}

/** The faces grid (Head, or favorites), round avatars; a face opens its conversation. */
private fun grilleVisages(ecran: Screen, header: Header): Template {
    val ctx = ecran.carContext
    val limite = ConvVoiture.limite(ctx, ConstraintManager.CONTENT_LIMIT_TYPE_GRID, 6)
    val l = ItemList.Builder().setNoItemsMessage(t("Aucune conversation"))
    for (c in ConvVoiture.visages().take(limite)) {
        l.addItem(ConvVoiture.visage(ctx, c) { ecran.screenManager.push(EcranConversation(ctx, c.id)) })
    }
    return GridTemplate.Builder()
        .setHeader(header)
        .setItemImageShape(GridTemplate.ITEM_IMAGE_SHAPE_CIRCLE)
        .setSingleList(l.build())
        .build()
}

/** The last received message, then the recent conversations ([racine]: the home screen, no Back). */
private fun listeRecentes(ecran: Screen, racine: Boolean): Template {
    val ctx = ecran.carContext
    val limite = ConvVoiture.limite(ctx, ConstraintManager.CONTENT_LIMIT_TYPE_LIST, 6)
    val dernier = ConvVoiture.dernierRecu()
    val recentes = ConvVoiture.recentes().filter { it.id != dernier?.id }
        .take((limite - (if (dernier != null) 1 else 0)).coerceAtLeast(0))
    val header = Header.Builder()
        .setStartHeaderAction(if (racine) Action.APP_ICON else Action.BACK)
        .setTitle(if (racine) "Jasette" else t("Récentes"))
        .build()
    val b = ListTemplate.Builder().setHeader(header)
    if (!Depot.demarre || (dernier == null && recentes.isEmpty() && Depot.convs.isEmpty())) {
        return b.setLoading(true).build()
    }
    if (dernier != null) {
        b.addSectionedList(
            SectionedItemList.create(ItemList.Builder().addItem(ConvVoiture.item(ctx, dernier)).build(), t("Dernier message")),
        )
    }
    if (recentes.isNotEmpty()) {
        val l = ItemList.Builder()
        recentes.forEach { l.addItem(ConvVoiture.item(ctx, it)) }
        b.addSectionedList(SectionedItemList.create(l.build(), t("Récentes")))
    }
    if (dernier == null && recentes.isEmpty()) {
        b.setSingleList(ItemList.Builder().setNoItemsMessage(t("Aucune conversation")).build())
    }
    return b.build()
}

/** A conversation: its last messages; the car offers Read and voice Reply. */
class EcranConversation(ctx: CarContext, private val id: String) : EcranVivant(ctx) {
    init {
        // The last messages, if they aren't there yet (marks nothing as read).
        Depot.prechargerFil(id)
    }

    override fun onGetTemplate(): Template {
        val c = Depot.conv(id)
        val header = Header.Builder().setStartHeaderAction(Action.BACK)
            .setTitle(c?.let { nomAffiche(it) }?.ifEmpty { null } ?: "Jasette").build()
        val b = ListTemplate.Builder().setHeader(header)
        if (c == null) return b.setLoading(true).build()
        return b.setSingleList(ItemList.Builder().addItem(ConvVoiture.item(carContext, c)).build()).build()
    }
}
