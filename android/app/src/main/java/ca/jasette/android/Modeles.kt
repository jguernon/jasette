package ca.jasette.android

import org.json.JSONArray
import org.json.JSONObject

/**
 * The services. Ids of services other than Google carry a prefix in
 * the UI, as on desktop: "m:" for Messenger, "i:" for
 * Instagram, "h:" for Threads, "w:" for WhatsApp, "s:" for Signal, "x:" for X, "t:"
 * for Telegram, "b:" for Bluesky, "d:" for Discord, "r:" for Reddit,
 * "o:" for TikTok, "l:" for LinkedIn, "p:" for Snapchat, "a:" for iMessage, "k:" for Slack, "g:" for GroupMe,
 * "c:" for IRC, "e:" for Matrix, "f:" for Mastodon, "j:" for XMPP, "z:" for
 * Zulip. The prefix also tells which bridge to send a command to. The part
 * after the prefix is opaque (IRC `libera/#go`, Slack `T01:C02`, Matrix
 * `!abc:matrix.org`, Zulip `t12:topic`): never split it on `:`.
 *
 * Threads, WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok and LinkedIn: their bridges run on the Jasette server, or
 * on the phone (« Sur cet appareil » mode) when the APK embeds them
 * (see [serveurSeulement] and Depot.services).
 */
enum class Service(private val titreService: String, private val nomCourt: String, val prefixe: String, val cle: String) {
    GOOGLE("Google Messages", "Google Messages", "", "google"),
    MESSENGER("Facebook Messenger", "Messenger", "m:", "messenger"),
    INSTAGRAM("Instagram", "Instagram", "i:", "instagram"),
    /** Meta's Threads: direct messages only (pont-threads), apart from Instagram. */
    THREADS("Threads", "Threads", "h:", "threads"),
    WHATSAPP("WhatsApp", "WhatsApp", "w:", "whatsapp"),
    SIGNAL("Signal", "Signal", "s:", "signal"),
    X("X", "X", "x:", "x"),
    TELEGRAM("Telegram", "Telegram", "t:", "telegram"),
    BLUESKY("Bluesky", "Bluesky", "b:", "bluesky"),
    DISCORD("Discord", "Discord", "d:", "discord"),
    REDDIT("Reddit", "Reddit", "r:", "reddit"),
    /** TikTok: EXPERIMENTAL, its website's own messaging (pont-tiktok). */
    TIKTOK("TikTok", "TikTok", "o:", "tiktok"),
    LINKEDIN("LinkedIn", "LinkedIn", "l:", "linkedin"),

    /**
     * iMessage: only ever served by a Jasette server (no bridge on the phone),
     * often a second server (a Mac), see ServeursAutres.kt.
     */
    IMESSAGE("iMessage", "iMessage", "a:", "imessage"),

    // The bridges added after iMessage (pont-slack/INTEGRATION.md,
    // pont-irc/INTEGRATION.md): server-only, or embedded in the APK.
    SLACK("Slack", "Slack", "k:", "slack"),
    GROUPME("GroupMe", "GroupMe", "g:", "groupme"),
    IRC("IRC", "IRC", "c:", "irc"),
    MATRIX("Matrix", "Matrix", "e:", "matrix"),
    MASTODON("Mastodon", "Mastodon", "f:", "mastodon"),
    XMPP("XMPP", "XMPP", "j:", "xmpp"),
    ZULIP("Zulip", "Zulip", "z:", "zulip"),

    /**
     * Snapchat: EXPERIMENTAL (pont-snapchat/INTEGRATION.md), server-only
     * (no Node.js on the phone); its login happens on the computer. See Snapchat.kt.
     */
    SNAPCHAT("Snapchat", "Snapchat", "p:", "snapchat"),

    /**
     * Claude: what Claude (or another MCP client) writes to the user through
     * a Jasette server (serveur/claude.go, `ecrire_dans_jasette`). Server-only,
     * no login; one reads and replies. Last, as in the server's ordreServices.
     */
    CLAUDE("Claude", "Claude", "y:", "claude");

    // The local provider occupies the Google route, but has its own visual identity.
    val smsLocal get() = this == GOOGLE && Depot.smsActif
    val titre get() = if (smsLocal) t("SMS du téléphone") else titreService
    val court get() = if (smsLocal) "SMS" else nomCourt

    /** Marked « Expérimental » (Snapchat, TikTok). */
    val experimental get() = this == SNAPCHAT || this == TIKTOK

    /** The service takes photos only, JPEG or PNG: no videos, voice notes or other files. */
    val photosSeulement get() = this == SNAPCHAT || this == TIKTOK

    /** A prefixed service (all but Google): its news goes through `nouvelleMeta`. */
    val meta get() = this != GOOGLE

    /**
     * The service archives by itself (its bridge's `archive` command): Google
     * Messages, WhatsApp and Telegram. The others go through Jasette's archives
     * (`Marques.archives`, shared by the server), like the phone's
     * SMS (the SMS provider has no archives).
     */
    val archiveNatif get() = (this == GOOGLE && !Depot.smsActif) || this == WHATSAPP || this == TELEGRAM

    /**
     * Threads, WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok or LinkedIn: served by the Jasette server, or on this device
     * only if its bridge was compiled into the APK (otherwise, service absent).
     */
    val serveurSeulement get() = this !in LOCAUX

    /** The brand colour (ARGB), as on desktop and iOS; 0 when the icon alone says it. */
    val couleur: Long get() = when (this) {
        SNAPCHAT -> 0xFFFFFC00
        CLAUDE -> 0xFFD97757
        SLACK -> 0xFF4A154B
        GROUPME -> 0xFF00AFF0
        IRC -> 0xFF4E6E58
        MATRIX -> 0xFF0DBD8B
        MASTODON -> 0xFF6364FF
        XMPP -> 0xFF1D63ED
        ZULIP -> 0xFF6492FE
        else -> 0
    }

    /**
     * Does the service's bridge take this command? iMessage: the protocol
     * doesn't specify its capabilities yet, so Jasette only sends text and
     * files, loads messages, downloads and searches. No `typing`, `read`,
     * `react`, `edit`, `unsend`, `delete`, `create_group`, `archive` (Jasette's
     * own archives instead) nor `new`.
     */
    fun accepte(cmd: String): Boolean = cmd !in (REFUS[this] ?: emptySet())

    /** Can one edit one's own message here (`edit`, pont-irc/SALONS.md §7)? */
    val modifieMessages get() = this in MODIFIENT && accepte("edit")

    /** Can one remove one's own message here (`retirer`, SALONS.md §7)? */
    val retireMessages get() = this in RETIRENT && accepte("retirer")

    /**
     * Can the bridge send a real reply to a message (`reply_to` on `send`)?
     * The one list to update when a bridge learns it (the desktop's `repondable`,
     * src/options.rs). Google: quoted in RCS only (an SMS goes out without it).
     */
    val repondable get() = this in REPONDABLES && accepte("send")

    /**
     * The only reactions the service takes, or null (any emoji). GroupMe:
     * a « like », shown as ❤️; Mastodon: a favourite, shown as ❤️.
     */
    val emojisReaction: List<String>? get() = if (this == GROUPME || this == MASTODON) listOf("❤️") else null

    /**
     * Does the service have a channel directory (`chercher_salons`,
     * `rejoindre_salon`, pont-irc/SALONS.md)? Slack, GroupMe and Mastodon don't.
     * WhatsApp: only joining by invite link (no search). Discord: never
     * (an account joining by invite meets captchas).
     */
    val annuaire get() = this == IRC || this == MATRIX || this == XMPP || this == ZULIP || this == TELEGRAM || this == WHATSAPP

    /** The directory can be searched (`chercher_salons`, `serveurs_salons`). */
    val rechercheSalons get() = annuaire && this != WHATSAPP

    /** A joined channel can be left from Jasette (`quitter_salon`). */
    val salonsQuittables get() = annuaire && this != WHATSAPP

    /** Can one react to a message here? (otherwise reactions are shown read-only) */
    val reactions get() = accepte("react")

    /** Can a group be created, a new conversation started? */
    val creeGroupes get() = accepte("create_group")
    val nouvelles get() = accepte("new")

    /** Does « Nouveau message » query this bridge (`search` command)? */
    val cherchePersonnes get() = this == MESSENGER || this == INSTAGRAM || this == WHATSAPP || this == SIGNAL || this == TELEGRAM || this == BLUESKY || this == DISCORD || this == REDDIT || this == TIKTOK || this == LINKEDIN || this == THREADS ||
        this == IRC || this == MATRIX || this == MASTODON || this == XMPP || this == ZULIP || this == SNAPCHAT

    /** Is a typed number also searched in this bridge? (not at Meta) */
    val chercheNumeros get() = this == GOOGLE || this == WHATSAPP || this == SIGNAL

    /**
     * The maximum send size of a file (bytes): about 100 MB for
     * Google Messages (RCS), WhatsApp, Signal and Telegram, 10 MB for Discord
     * (account without Nitro), 25 MB for the others.
     */
    val limiteEnvoi: Long get() = when {
        this == GOOGLE || this == WHATSAPP || this == SIGNAL || this == TELEGRAM -> 100L shl 20
        this == DISCORD -> 10L shl 20
        // Reddit: images only, 20 MB (100 MB for a GIF, checked by the bridge).
        this == REDDIT -> 100L shl 20
        // TikTok: photos only, 10 MB (checked by the bridge).
        this == TIKTOK -> 10L shl 20
        // LinkedIn: 20 MB (checked by the bridge).
        this == LINKEDIN -> 20L shl 20
        // GroupMe: images only, 20 MB (its image service).
        this == GROUPME -> 20L shl 20
        else -> 25L shl 20
    }

    /**
     * Does the service take files? Bluesky refuses attachments in
     * direct messages; the phone's SMS doesn't send MMS yet; the Threads
     * bridge doesn't send files.
     */
    val fichiers get() = this != BLUESKY && this != THREADS && this != IRC && this != CLAUDE && !(this == GOOGLE && Depot.smsActif)

    /** Can the text go with a file (`text` field of `send_media`)? */
    val texteAvecFichier get() = meta

    companion object {
        /**
         * The commands each bridge refuses (its main.go): iMessage's protocol
         * doesn't specify its capabilities yet; the newer bridges have no
         * archives (Jasette's own instead), and most no group creation nor
         * conversation deletion. Slack and GroupMe can't start a
         * conversation (`new` only reopens a known one): absent from « Nouveau
         * message ». IRC has no edits nor files.
         */
        private val REFUS: Map<Service, Set<String>> by lazy {
            mapOf(
                IMESSAGE to setOf("typing", "read", "react", "edit", "unsend", "delete", "create_group", "archive"),
                // Snapchat (experimental): text and JPEG/PNG photos, `read` on a gesture only;
                // `new` among friends; a friend request's « Ignorer » = Jasette's archives.
                SNAPCHAT to setOf(
                    "react", "edit", "retirer", "unsend", "delete", "archive", "create_group", "typing",
                    "note_set", "note_clear", "stories", "ignore",
                ),
                // TikTok (experimental): text, replies, JPEG/PNG photos and reactions;
                // message requests and groups are managed in TikTok.
                TIKTOK to setOf(
                    "edit", "retirer", "unsend", "delete", "archive", "create_group", "typing",
                    "accept", "ignore", "note_set", "note_clear", "stories",
                ),
                // Claude (serveur/claude.go): reading and text replies only.
                CLAUDE to setOf(
                    "react", "edit", "retirer", "unsend", "delete", "archive", "create_group", "typing", "new",
                    "send_media", "note_set", "note_clear", "stories", "search",
                ),
                SLACK to setOf("new", "create_group", "archive", "delete", "typing"),
                GROUPME to setOf("new", "create_group", "archive", "delete", "edit", "typing"),
                IRC to setOf("create_group", "archive", "edit", "send_media", "typing"),
                THREADS to setOf("create_group", "archive", "delete", "typing"),
                MATRIX to setOf("create_group", "archive", "delete", "typing"),
                MASTODON to setOf("archive", "typing"),
                XMPP to setOf("create_group", "archive", "delete"),
                ZULIP to setOf("archive", "delete", "typing"),
            )
        }

        /** Services whose bridge implements `edit` / `retirer` (SALONS.md §7). */
        private val MODIFIENT by lazy { setOf(SLACK, MATRIX, MASTODON, XMPP, ZULIP, THREADS) }
        private val RETIRENT by lazy { setOf(SLACK, GROUPME, IRC, MATRIX, MASTODON, XMPP, ZULIP, THREADS) }

        /** The bridges that take `reply_to` on `send` ([repondable]). */
        private val REPONDABLES by lazy {
            setOf(
                GOOGLE, MESSENGER, INSTAGRAM, THREADS, WHATSAPP, SIGNAL, X, TELEGRAM, DISCORD, MATRIX, REDDIT,
                TIKTOK, LINKEDIN, SLACK, GROUPME, MASTODON, XMPP, ZULIP,
            )
        }

        /** The services served by the Meta bridge (one copy of the bridge per service). */
        val META = listOf(MESSENGER, INSTAGRAM)

        /** The services whose bridge also runs on the phone (« Sur cet appareil » mode). */
        val LOCAUX = listOf(GOOGLE, MESSENGER, INSTAGRAM)

        /** The prefixed services, to recognize an id. */
        private val PREFIXES = entries.filter { it.prefixe.isNotEmpty() }

        fun de(id: String): Service = PREFIXES.firstOrNull { id.startsWith(it.prefixe) } ?: GOOGLE

        /** The service for a key ("google", "whatsapp"…), or null. */
        fun deCle(cle: String): Service? = entries.firstOrNull { it.cle == cle }

        /** The prefixed service of an id, or null (Google or id with no known prefix). */
        fun prefixeDe(id: String): Service? = PREFIXES.firstOrNull { id.startsWith(it.prefixe) }

        /**
         * The services of [parmi] in the order chosen by the user ([ordre],
         * their keys; Settings → Accounts → « Dans la boîte de réception »):
         * those in the list first, then those not in it (a service
         * added later) in [parmi]'s order. An unknown or repeated key
         * is ignored. Like the desktop's `ordonner_services`.
         */
        fun ordonnes(ordre: List<String>, parmi: List<Service> = entries): List<Service> {
            val l = ArrayList<Service>(parmi.size)
            for (cle in ordre) {
                val s = deCle(cle) ?: continue
                if (s in parmi && s !in l) l.add(s)
            }
            for (s in parmi) if (s !in l) l.add(s)
            return l
        }
    }
}

/** A conversation (same fields as the bridges' `Conversation`). */
data class Conv(
    val id: String,
    val name: String,
    val preview: String,
    val fromMe: Boolean,
    val time: Long,
    val unread: Boolean,
    val group: Boolean,
    val rcs: Boolean,
    val color: String,
    val members: List<String>,
    val readOnly: Boolean,
    val archived: Boolean,
    val e2ee: Boolean,
    /** The other person's number (Google, one-to-one conversation): to call. */
    val number: String,
    /**
     * A large space (PROTOCOLE.md §5.13): a Discord server room, Telegram channel
     * or supergroup, WhatsApp community or channel, broadcast
     * channel… It goes in the Groups tab; in the inbox,
     * only according to [dansBoiteDeReception]. Only this field decides the classification.
     */
    val large: Boolean = false,
    /** The kind of large space (`kind`: server, channel, supergroup, community…), or "". */
    val kind: String = "",
    /** Only admins write there (announcement group, announcement room). */
    val announce: Boolean = false,
    /** The id, unprefixed, of the space containing it (Discord server `g<guild>`, WhatsApp community), or "". */
    val parent: String = "",
    /** The name of that parent space. */
    val parentName: String = "",
    /** The room's category (Discord), its position, and the room's position within its category. */
    val section: String = "",
    val sectionOrder: Int = 0,
    val order: Int = 0,
    /** Unread messages mentioning me, when the service counts them itself. */
    val mentions: Int = 0,
    /** A message request not yet accepted (Reddit, LinkedIn): « Accepter » or « Ignorer ». */
    val request: Boolean = false,
    /** The channel's topic (IRC), shown under its name. */
    val topic: String = "",
    /** Whose it is (its server or its user), where a service has several accounts; otherwise "". */
    val account: String = "",
    val sourceIa: String = "",
) {
    val service get() = Service.de(id)

    /** The same fields as the bridge's (for the disk cache, read back by [de]). */
    fun json(): JSONObject {
        val o = JSONObject().put("id", id).put("name", name).put("preview", preview)
            .put("from_me", fromMe).put("time", time).put("unread", unread).put("group", group).put("rcs", rcs)
            .put("color", color).put("members", JSONArray(members)).put("read_only", readOnly)
            .put("archived", archived).put("e2ee", e2ee).put("number", number)
        // The large-space fields (§5.13), only if present.
        if (large) o.put("large", true)
        if (kind.isNotEmpty()) o.put("kind", kind)
        if (announce) o.put("announce", true)
        if (parent.isNotEmpty()) o.put("parent", parent)
        if (parentName.isNotEmpty()) o.put("parent_name", parentName)
        if (section.isNotEmpty()) o.put("section", section)
        if (sectionOrder != 0) o.put("section_order", sectionOrder)
        if (order != 0) o.put("order", order)
        if (mentions != 0) o.put("mentions", mentions)
        if (request) o.put("request", true)
        if (topic.isNotEmpty()) o.put("topic", topic)
        if (account.isNotEmpty()) o.put("account", account)
        if (sourceIa.isNotEmpty()) o.put("source_ia", sourceIa)
        return o
    }

    companion object {
        fun de(o: JSONObject) = Conv(
            id = o.chaine("id"),
            name = o.chaine("name"),
            preview = o.chaine("preview"),
            fromMe = o.optBoolean("from_me"),
            time = o.optLong("time"),
            unread = o.optBoolean("unread"),
            group = o.optBoolean("group"),
            rcs = o.optBoolean("rcs"),
            color = o.chaine("color"),
            members = o.optJSONArray("members").chaines(),
            readOnly = o.optBoolean("read_only"),
            archived = o.optBoolean("archived"),
            e2ee = o.optBoolean("e2ee"),
            number = o.chaine("number"),
            large = o.optBoolean("large"),
            kind = o.chaine("kind"),
            announce = o.optBoolean("announce"),
            parent = o.chaine("parent"),
            parentName = o.chaine("parent_name"),
            section = o.chaine("section"),
            sectionOrder = o.optInt("section_order"),
            order = o.optInt("order"),
            mentions = o.optInt("mentions").coerceAtLeast(0),
            request = o.optBoolean("request"),
            topic = o.chaine("topic"),
            account = o.chaine("account"),
            sourceIa = o.chaine("source_ia"),
        )
    }
}

/** Sound files recognised by their name when the type is missing (as in Resume.kt). */
private val EXTENSIONS_AUDIO = setOf("mp3", "m4a", "ogg", "oga", "opus", "aac", "wav", "amr")

/** An attachment. The key (base64) is sent back to the bridge as is. */
data class Piece(
    val mediaId: String,
    val key: String,
    val mime: String,
    val name: String,
    val size: Long,
    val w: Long,
    val h: Long,
    /** A sound's length in seconds when the bridge gives it (`duration`), otherwise 0: shown before the file is fetched. */
    val duree: Float = 0f,
) {
    val estImage get() = mime.startsWith("image/")
    /** A video: shown in the thread as its first frame with ▶ (ui/Fil.kt, PieceVideo). */
    val estVideo get() = mime.startsWith("video/")
    /**
     * A voice message or a sound file, played in the thread (ui/Vocal.kt): an
     * `audio/…` type, or an Ogg file (`application/ogg`), or, when the type
     * says nothing, a sound file's extension (`.ogg`, `.opus`, `.m4a`…).
     */
    val estAudio: Boolean
        get() {
            val m = mime.trim().lowercase()
            if (m.startsWith("audio/") || m == "application/ogg" || m == "application/x-ogg") return true
            if (m.startsWith("image/") || m.startsWith("video/")) return false
            return name.substringAfterLast('.', "").lowercase() in EXTENSIONS_AUDIO
        }

    fun json(): JSONObject = JSONObject().put("media_id", mediaId).put("key", key).put("mime", mime)
        .put("name", name).put("size", size).put("w", w).put("h", h)
        .also { if (duree > 0f) it.put("duration", duree.toDouble()) }

    companion object {
        private val MIME_PAR_EXTENSION = mapOf(
            "jpg" to "image/jpeg", "jpeg" to "image/jpeg", "png" to "image/png", "gif" to "image/gif",
            "webp" to "image/webp", "heic" to "image/heic", "heif" to "image/heif", "bmp" to "image/bmp",
            "mp4" to "video/mp4", "m4v" to "video/mp4", "mov" to "video/quicktime", "3gp" to "video/3gpp",
        )

        /**
         * The type as the app expects it: an iPhone's MMS can say « image/JPG »
         * or nothing useful (application/octet-stream) for an « IMG_0001.JPG »;
         * as is, the photo would show as a file no app opens (Android matches
         * types case-sensitively). Same as the bridge's (pont/mime.go).
         */
        fun normaliserMime(mime: String, nom: String): String {
            val m = mime.substringBefore(';').trim().lowercase()
            return when (m) {
                "image/jpg", "image/pjpeg" -> "image/jpeg"
                "", "application/octet-stream", "binary/octet-stream", "application/binary" ->
                    MIME_PAR_EXTENSION[nom.substringAfterLast('.', "").lowercase()] ?: m
                else -> m
            }
        }

        fun de(o: JSONObject) = Piece(
            mediaId = o.chaine("media_id"),
            key = o.chaine("key"),
            mime = normaliserMime(o.chaine("mime"), o.chaine("name")),
            name = o.chaine("name"),
            size = o.optLong("size"),
            w = o.optLong("w"),
            h = o.optLong("h"),
            duree = o.optDouble("duration", 0.0).toFloat().takeIf { it.isFinite() && it > 0f } ?: 0f,
        )
    }
}

data class Reaction(val emoji: String, val sender: String, val fromMe: Boolean)

data class Msg(
    val id: String,
    val conv: String,
    val text: String,
    val media: String,
    val fromMe: Boolean,
    val sender: String,
    val time: Long,
    val status: String,
    val kind: String,
    val tmpId: String,
    val attachments: List<Piece>,
    val reactions: List<Reaction>,
    /** The link preview provided by the service (`link_preview`, PROTOCOLE.md §5.9). */
    val apercu: LienApercu? = null,
    /** The message mentions me (`mentions_me`, §5.13). */
    val mentionsMe: Boolean = false,
    /** It replies to one of my messages (`reply_to_me`, §5.13). */
    val replyToMe: Boolean = false,
    /** The author's id at the service, unprefixed (`sender_id`, §5.13); their photo: Depot.avatarsAuteurs. */
    val senderId: String = "",
    /** Edited after sending (`edited`, pont-irc/SALONS.md §7): « (modifié) ». */
    val edited: Boolean = false,
) {
    /** A local send not yet confirmed by the bridge. */
    val local get() = tmpId.isNotEmpty() && id == tmpId

    /**
     * Is this local send the same as [m], the confirmed message? By tmp_id,
     * otherwise (the service doesn't always send our tmp_id back, e.g. RCS): from me,
     * same text, same number of attachments, less than 10 minutes apart.
     */
    fun localPour(m: Msg): Boolean {
        if (!local || m.local) return false
        if (m.tmpId.isNotEmpty()) return tmpId == m.tmpId
        return m.fromMe && attachments.size == m.attachments.size &&
            (maxOf(m.time, time) - minOf(m.time, time)) in 0L until 600_000L &&
            (text == m.text || text == sansCitation(m.text))
    }

    /** The same fields as the bridge's (for the disk cache, read back by [de]). */
    fun json(): JSONObject {
        val o = JSONObject().put("id", id).put("conv", conv).put("text", text).put("media", media)
            .put("from_me", fromMe).put("sender", sender).put("time", time).put("status", status).put("kind", kind)
        if (tmpId.isNotEmpty()) o.put("tmp_id", tmpId)
        if (attachments.isNotEmpty()) o.put("attachments", JSONArray(attachments.map { it.json() }))
        if (reactions.isNotEmpty()) {
            o.put(
                "reactions",
                JSONArray(reactions.map { JSONObject().put("emoji", it.emoji).put("sender", it.sender).put("from_me", it.fromMe) }),
            )
        }
        apercu?.let { o.put("link_preview", it.json()) }
        if (mentionsMe) o.put("mentions_me", true)
        if (replyToMe) o.put("reply_to_me", true)
        if (senderId.isNotEmpty()) o.put("sender_id", senderId)
        if (edited) o.put("edited", true)
        return o
    }

    /** The preview stored in the list, French like the bridges' (« 📷 Photo »): shown through Resume.kt. */
    fun apercu(): String = apercuCanonique()

    companion object {
        fun de(o: JSONObject): Msg {
            val pieces = o.optJSONArray("attachments")
            val reactions = o.optJSONArray("reactions")
            return Msg(
                id = o.chaine("id"),
                conv = o.chaine("conv"),
                // A known service message (`system`, PROTOCOLE.md §5.14): its
                // French reference text, translated at display time (traduirePont).
                text = texteSysteme(o.chaine("system")) ?: o.chaine("text"),
                media = o.chaine("media"),
                fromMe = o.optBoolean("from_me"),
                sender = o.chaine("sender"),
                time = o.optLong("time"),
                status = o.chaine("status"),
                kind = o.chaine("kind"),
                tmpId = o.chaine("tmp_id"),
                attachments = (0 until (pieces?.length() ?: 0)).map { Piece.de(pieces!!.getJSONObject(it)) },
                reactions = (0 until (reactions?.length() ?: 0)).map {
                    val r = reactions!!.getJSONObject(it)
                    Reaction(r.chaine("emoji"), r.chaine("sender"), r.optBoolean("from_me"))
                }.filter { it.emoji.isNotEmpty() },
                apercu = LienApercu.de(o.optJSONObject("link_preview")),
                mentionsMe = o.optBoolean("mentions_me"),
                replyToMe = o.optBoolean("reply_to_me"),
                senderId = o.chaine("sender_id"),
                edited = o.optBoolean("edited"),
            )
        }
    }
}

/** A message's status, in words (like the desktop's `statut()`). */
fun statut(s: String): String = when {
    s == "ENVOI" -> t("Envoi…")
    s == "ÉCHEC" -> t("Échec")
    s.contains("FAILED") -> t("Échec")
    s.contains("READ") -> t("Lu")
    s.contains("DELIVERED") -> t("Distribué")
    s.contains("COMPLETE") -> t("Envoyé")
    s.contains("SENDING") || s.contains("YET_TO_SEND") -> t("Envoi…")
    else -> ""
}

/** The check mark of one of my messages (like WhatsApp). */
enum class Coche { AUCUNE, ENVOI, ENVOYE, DISTRIBUE, LU, ECHEC }

/**
 * A message's `status`, as the bridges write it, reduced to a check mark.
 * Google Messages: `MessageStatusType` names (OUTGOING_COMPLETE, _DELIVERED,
 * _DISPLAYED for read, _FAILED_*, _SENDING, _YET_TO_SEND, _RESENDING…).
 * The other bridges: OUTGOING_SENDING, _COMPLETE, _DELIVERED, _READ, and
 * INCOMING_* for received messages. A service that doesn't report
 * delivery goes from ✓ to accent ✓✓: never a false gray ✓✓.
 * In a group, the bridge switches to "read" as soon as one person has read.
 */
fun coche(m: Msg): Coche {
    if (!m.fromMe) return Coche.AUCUNE
    val s = m.status
    return when {
        s == "ÉCHEC" -> Coche.ECHEC
        s == "ENVOI" -> Coche.ENVOI
        s.startsWith("INCOMING") -> Coche.AUCUNE
        s.contains("FAILED") || s.contains("CANCELED") || s.contains("CANCELLED") -> Coche.ECHEC
        s.contains("READ") || s.contains("DISPLAYED") -> Coche.LU
        s.contains("DELIVERED") -> Coche.DISTRIBUE
        s.contains("SENDING") || s.contains("YET_TO_SEND") || s.contains("RESENDING") || s.contains("AWAITING_RETRY") -> Coche.ENVOI
        s.contains("COMPLETE") || s.contains("SENT") -> Coche.ENVOYE
        else -> Coche.AUCUNE
    }
}

/** A bridge's state, as announced by its "state" news. */
enum class Etat(private val fr: String) {
    DEMARRAGE("Démarrage"),
    NON_ASSOCIE("Non connecté"),
    ASSOCIATION("Association"),
    CONNEXION("Connexion…"),
    PRET("Connecté"),
    TELEPHONE_HORS_LIGNE("Téléphone hors ligne"),
    RECONNEXION("Reconnexion…"),
    ARRETE("Pont arrêté");

    /** In words, in the UI language. */
    val texte get() = t(fr)

    val associe get() = this == CONNEXION || this == PRET || this == TELEPHONE_HORS_LIGNE || this == RECONNEXION

    companion object {
        fun de(s: String, avant: Etat): Etat = when (s) {
            "unpaired" -> NON_ASSOCIE
            "pairing" -> ASSOCIATION
            "connecting" -> CONNEXION
            "ready" -> PRET
            "phone_offline" -> TELEPHONE_HORS_LIGNE
            "reconnecting" -> RECONNEXION
            else -> avant
        }
    }
}

/** A string from a JSON object: "" if absent or null (optString would return "null"). */
fun JSONObject.chaine(k: String): String {
    val v = opt(k)
    return if (v == null || v == JSONObject.NULL) "" else v.toString()
}

fun JSONArray?.chaines(): List<String> = if (this == null) emptyList() else (0 until length()).mapNotNull { i -> opt(i).takeIf { it != null && it != JSONObject.NULL }?.toString() }

/** Adds the service prefix to the ids of a news item from its Meta bridge (like `prefixer_meta`). */
fun prefixerMeta(v: JSONObject, service: Service) {
    val prefixe = service.prefixe
    fun ids(x: Any?, dansItem: Boolean) {
        when (x) {
            is JSONObject -> for (k in x.keys().asSequence().toList()) {
                val valeur = x.get(k)
                val cle = k == "conv" || k == "media_id" || (dansItem && k == "id")
                if (cle && valeur is String && valeur.isNotEmpty() && !valeur.startsWith(prefixe)) {
                    x.put(k, prefixe + valeur)
                } else {
                    ids(valeur, k == "item" || k == "items")
                }
            }
            is JSONArray -> for (i in 0 until x.length()) ids(x.get(i), dansItem)
        }
    }
    ids(v, false)
}

/** The prefixed service of a command (and the prefixes are then removed), or null for Google. */
fun deprefixerMeta(v: JSONObject): Service? {
    var service: Service? = null
    for (k in listOf("conv", "media_id", "msg", "id", "reply_to")) {
        val s = v.opt(k) as? String ?: continue
        val sv = Service.prefixeDe(s) ?: continue
        v.put(k, s.removePrefix(sv.prefixe))
        service = sv
    }
    return service
}

/** A typed phone number (like the desktop's `est_numero`). */
fun estNumero(s: String): Boolean {
    val chiffres = s.count { it.isDigit() }
    return chiffres >= 3 && s.all { it.isDigit() || it in " +-()." }
}

/** For searching: lowercase and without accents (like the desktop's `plier`). */
fun plier(s: String): String =
    java.text.Normalizer.normalize(s.lowercase(), java.text.Normalizer.Form.NFD).replace(Regex("\\p{Mn}+"), "")

/**
 * The `messages` reply (not `older`) merged with what is already shown
 * (the cache, or an earlier reply), by message id, without duplicates,
 * in order. Local sends not yet confirmed stay at the end.
 * A real reply from the service ([autorite], not `cache:true`) is authoritative over
 * its period: a kept message that falls between its oldest and its most
 * recent message, but that it lacks, was deleted in the meantime.
 */
internal fun fusionner(
    liste: List<Msg>,
    items: List<Msg>,
    autorite: Boolean,
    reporterPieces: (Msg, Msg) -> Unit = { _, _ -> },
): List<Msg> {
    val recus = items.filter { !it.local }.distinctBy { it.id }
    val ids = recus.mapTo(HashSet()) { it.id }
    val tmps = recus.mapNotNullTo(HashSet()) { it.tmpId.ifEmpty { null } }
    // Reserve exact matches. A previously seen echo cannot confirm another send.
    val connus = liste.mapTo(HashSet()) { it.id }
    val echos = recus.filterTo(ArrayList()) { it.fromMe && it.tmpId.isEmpty() && it.id !in connus }
    val debut = recus.minOfOrNull { it.time } ?: Long.MAX_VALUE
    val fin = recus.maxOfOrNull { it.time } ?: Long.MIN_VALUE
    val locaux = ArrayList<Msg>()
    val autres = ArrayList<Msg>()
    for (m in liste) {
        when {
            m.id in ids -> {}
            m.tmpId.isNotEmpty() && m.tmpId in tmps -> recus.firstOrNull { it.tmpId == m.tmpId }?.let { reporterPieces(m, it) }
            m.local -> {
                val i = echos.indexOfFirst { m.localPour(it) }
                if (i < 0) locaux.add(m) else reporterPieces(m, echos.removeAt(i))
            }
            autorite && m.time in debut..fin -> {}
            else -> autres.add(m)
        }
    }
    return (recus + autres).sortedBy { it.time } + locaux
}
