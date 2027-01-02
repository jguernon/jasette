package ca.jasette.android

/**
 * The last-message line of a conversation (list preview, notification,
 * Android Auto): a photo without text, a shared Reel, a bare address or a
 * bridge placeholder become a short friendly line, « 📷 Vous avez reçu une
 * photo », « 🎬 Vous avez envoyé un Reel Facebook », « 🔗 Vous avez reçu un
 * lien · exemple.com ». Never a message's bubble.
 *
 * The same rule as the desktop (src/resume.rs) and iOS (Resume.swift);
 * the tables (RESUME_VERBES, RESUME_NOMS in Langue.kt, [EXACTS] here) are
 * checked by a desktop test.
 */
object Resume {
    /** A recognized preview: its emoji, what it is (French, from RESUME_NOMS), a count, a detail shown after « · ». */
    data class Sorte(val emoji: String, val nom: String, val n: Int = 1, val detail: String = "")

    /** A whole preview (trimmed) that is only a placeholder: its emoji and what it is. */
    private val EXACTS: List<Triple<String, String, String>> = listOf(
        Triple("📷 Photo", "📷", "une photo"),
        Triple("🎬 Vidéo", "🎥", "une vidéo"),
        Triple("🎥 Vidéo", "🎥", "une vidéo"),
        Triple("🎬 Video", "🎥", "une vidéo"),
        Triple("GIF", "🎞️", "un GIF"),
        Triple("🎞️ GIF", "🎞️", "un GIF"),
        Triple("Autocollant", "🩷", "un autocollant"),
        Triple("(autocollant)", "🩷", "un autocollant"),
        Triple("autocollant", "🩷", "un autocollant"),
        Triple("Sticker", "🩷", "un autocollant"),
        Triple("(sticker)", "🩷", "un autocollant"),
        Triple("🎤 Message vocal", "🎤", "un message vocal"),
        Triple("🎤 Voice message", "🎤", "un message vocal"),
        Triple("🎤 Audio", "🎤", "un message vocal"),
        Triple("message vocal", "🎤", "un message vocal"),
        Triple("📎 Pièce jointe", "📎", "un fichier"),
        Triple("📎 Attachment", "📎", "un fichier"),
        Triple("pièce jointe", "📎", "un fichier"),
        Triple("(pièce jointe non prise en charge)", "📎", "un fichier"),
        Triple("📎 Fichier", "📎", "un fichier"),
        Triple("📎 File", "📎", "un fichier"),
        Triple("📍 Position", "📍", "une position"),
        Triple("📍 Location", "📍", "une position"),
        Triple("📍 Position en direct", "📍", "une position en direct"),
        Triple("📍 Partage de position en direct (visible dans Messenger)", "📍", "une position en direct"),
        Triple("👤 Fiche de contact (visible dans Messenger)", "👤", "un contact"),
        Triple("📞 Appel", "📞", "un appel"),
        Triple("📞 Call", "📞", "un appel"),
        Triple("📞 Appel Signal : réponds sur le téléphone", "📞", "un appel"),
        Triple("📞 Appel de groupe Signal", "📞", "un appel de groupe"),
        Triple("(photo éphémère : ouvre Messenger)", "📷", "une photo éphémère"),
        Triple("📷 Photo éphémère : ouvre Instagram pour la voir", "📷", "une photo éphémère"),
        Triple("🎬 Vidéo éphémère : ouvre Instagram pour la voir", "🎥", "une vidéo éphémère"),
        Triple("👁 Média à vue unique : ouvre Signal sur le téléphone pour le voir", "👁", "un média à vue unique"),
        Triple("👁 Message à vue unique : ouvre WhatsApp sur le téléphone", "👁", "un message à vue unique"),
        Triple("(contenu partagé : ouvre Messenger)", "🔗", "un contenu partagé"),
        Triple("💸 Paiement Signal : ouvre Signal sur le téléphone", "💸", "un paiement"),
        Triple("🎁 Badge cadeau : ouvre Signal sur le téléphone", "🎁", "un badge cadeau"),
    )

    /** Counts written by the clients (« 📷 3 photos »): prefix, suffix, emoji, what. */
    private val COMPTES = listOf(
        listOf("📷 ", " photos", "📷", "{n} photos"),
        listOf("🎬 ", " vidéos", "🎥", "{n} vidéos"),
        listOf("📎 ", " pièces jointes", "📎", "{n} fichiers"),
        listOf("📎 ", " fichiers", "📎", "{n} fichiers"),
    )

    private fun avec(emoji: String, nom: String, detail: String) = Sorte(emoji, nom, 1, detail.trim())

    /** The friendly form of a placeholder or of a bare address; null for an ordinary text. */
    fun reconnaitre(texte: String): Sorte? {
        val t = texte.trim()
        if (t.isEmpty()) return null
        // The Snapchat bridge's bilingual placeholders.
        if ("ouvrez Snapchat pour le voir" in t || "open Snapchat to see it" in t) {
            return if (t.startsWith("👻")) Sorte("👻", "un snap") else Sorte("📷", "une photo ou une vidéo")
        }
        EXACTS.firstOrNull { it.first == t }?.let { return Sorte(it.second, it.third) }
        for (c in COMPTES) {
            if (t.startsWith(c[0]) && t.endsWith(c[1]) && t.length > c[0].length + c[1].length) {
                val n = t.substring(c[0].length, t.length - c[1].length).toIntOrNull()
                if (n != null && n >= 0) return Sorte(c[2], c[3], n)
            }
        }
        val lignes = t.lines()
        val premiere = lignes.first().trim()
        if (premiere.startsWith("📊 Sondage : ")) return avec("📊", "un sondage", premiere.removePrefix("📊 Sondage : "))
        if (premiere.startsWith("👤 Contact : ")) return avec("👤", "un contact", premiere.removePrefix("👤 Contact : "))
        if (premiere.startsWith("👥 Contacts : ")) return avec("👤", "un contact", premiere.removePrefix("👥 Contacts : "))
        // A location: « 📍 Nom » then its map address on the next line.
        if (premiere.startsWith("📍") && lignes.drop(1).any { estAdresse(it.trim()) }) {
            val nom = premiere.removePrefix("📍").trim()
            if (nom == "Position en direct") return Sorte("📍", "une position en direct")
            return avec("📍", "une position", if (nom == "Position") "" else nom)
        }
        // « 📎 rapport.pdf »: a file and its name (short).
        if (t.startsWith("📎 ") && '\n' !in t && t.removePrefix("📎 ").isNotBlank()) {
            val nom = t.removePrefix("📎 ").trim()
            return avec("📎", "un fichier", if (nom.codePointCount(0, nom.length) <= 40) nom else "")
        }
        if (estAdresse(t)) return lien(t)
        return null
    }

    /** A text that is only an address (no space). */
    private fun estAdresse(t: String): Boolean =
        t.isNotEmpty() && t.none { it.isWhitespace() } &&
            listOf("https://", "http://", "www.").any { t.length > it.length && t.startsWith(it, ignoreCase = true) }

    /** An address's host (lower case, without « www. ») and path (lower case). */
    private fun hoteChemin(url: String): Pair<String, String> {
        val bas = url.lowercase()
        val i = bas.indexOf("://")
        val reste = if (i >= 0) bas.substring(i + 3) else bas
        val fin = reste.indexOfFirst { it == '/' || it == '?' || it == '#' }.let { if (it < 0) reste.length else it }
        val hote = reste.substring(0, fin).substringAfterLast('@').substringBefore(':').removePrefix("www.")
        return hote to reste.substring(fin)
    }

    /** The domain shown for an address: its host without « www. ». */
    fun domaine(url: String): String = hoteChemin(url).first

    private fun sur(hote: String, d: String) = hote == d || hote.endsWith(".$d")

    /** A bare address: what it shows (Reel, YouTube video…) or « un lien · domaine ». */
    fun lien(url: String): Sorte {
        val (h, p) = hoteChemin(url)
        if (sur(h, "fb.watch")) return Sorte("🎬", "un Reel Facebook")
        if (sur(h, "facebook.com") || sur(h, "fb.com")) {
            if (p.startsWith("/reel") || p.startsWith("/share/r/")) return Sorte("🎬", "un Reel Facebook")
            if (p.startsWith("/watch") || "/videos/" in p || p.startsWith("/share/v/")) return Sorte("🎥", "une vidéo Facebook")
            return Sorte("🔗", "une publication Facebook")
        }
        if (sur(h, "instagram.com")) {
            if (p.startsWith("/reel")) return Sorte("🎬", "un Reel Instagram")
            if (p.startsWith("/p/")) return Sorte("🖼️", "une publication Instagram")
            if (p.startsWith("/stories/")) return Sorte("📖", "une story Instagram")
        }
        if (sur(h, "youtu.be")) return Sorte("▶️", "une vidéo YouTube")
        if (sur(h, "youtube.com")) {
            if (p.startsWith("/shorts/")) return Sorte("▶️", "un Short YouTube")
            if (p.startsWith("/watch") || p.startsWith("/live/")) return Sorte("▶️", "une vidéo YouTube")
        }
        if (sur(h, "tiktok.com")) return Sorte("🎵", "un TikTok")
        if ((sur(h, "x.com") || sur(h, "twitter.com")) && "/status/" in p) return Sorte("🐦", "une publication X")
        if (sur(h, "reddit.com") || sur(h, "redd.it")) return Sorte("🔗", "une publication Reddit")
        if (sur(h, "spotify.com") || sur(h, "spotify.link")) return Sorte("🎧", "un lien Spotify")
        val google = h.split('.').any { it == "google" }
        if ((google && (h.startsWith("maps.") || p.startsWith("/maps"))) || sur(h, "maps.app.goo.gl") ||
            (h == "goo.gl" && p.startsWith("/maps")) || sur(h, "maps.apple.com") || sur(h, "openstreetmap.org")
        ) return Sorte("📍", "un lieu")
        return avec("🔗", "un lien", h)
    }

    /** The sentence for a recognized preview. */
    fun phrase(s: Sorte, fromMe: Boolean, anglais: Boolean): String {
        val verbe = RESUME_VERBES[if (!fromMe) 0 else if (s.nom.startsWith("un appel")) 2 else 1]
        val nom = (if (anglais) RESUME_NOMS.firstOrNull { it.first == s.nom }?.second ?: s.nom else s.nom)
            .replace("{n}", s.n.toString())
        val corps = (if (anglais) verbe.second else verbe.first).replace("{x}", nom)
        return if (s.detail.isEmpty()) "${s.emoji} $corps" else "${s.emoji} $corps · ${s.detail}"
    }

    /** A message or friend request's line (src/resume.rs DEMANDE): « 👋 Voudrait discuter avec vous ». */
    val DEMANDE = "👋 Voudrait discuter avec vous" to "👋 Would like to chat with you"

    /** The request line in the chosen language (what followed « · » kept), or null. */
    fun demande(texte: String, anglais: Boolean): String? {
        val t = texte.trim()
        val reste = when {
            t.startsWith(DEMANDE.first) -> t.removePrefix(DEMANDE.first)
            t.startsWith("Demande de message") -> t.removePrefix("Demande de message")
            else -> return null
        }
        if (reste.isNotEmpty() && !reste.startsWith(" · ")) return null
        return (if (anglais) DEMANDE.second else DEMANDE.first) + raccourcirLiens(reste)
    }

    /** The addresses inside a text replaced by their domain (a preview only). */
    fun raccourcirLiens(texte: String): String {
        val sortie = StringBuilder(texte.length)
        val mot = StringBuilder()
        fun vider() {
            val m = mot.toString()
            sortie.append(if (estAdresse(m)) domaine(m) else m)
            mot.setLength(0)
        }
        for (c in texte) {
            if (c.isWhitespace()) { vider(); sortie.append(c) } else mot.append(c)
        }
        vider()
        return sortie.toString()
    }

    /**
     * A message's (or preview's) French text as shown in a preview or a notification:
     * the friendly line if it is a placeholder or a bare address, otherwise the text
     * translated (traduirePont), its addresses shortened.
     */
    fun texte(texteFr: String, fromMe: Boolean, service: Boolean = false, anglais: Boolean = Langue.anglais): String {
        // A reply: « ↪ » and what it answers as one emoji (🔗 a link, 🎤 a voice
        // message, 📷 a photo…), then the reply itself; a quoted text: « ↪ » alone.
        citation(texteFr)?.let { (c, reste) ->
            val corps = texte(reste, fromMe, service, anglais)
            return emojiCite(c.texte)?.let { "↪ $it $corps" } ?: "↪ $corps"
        }
        return demande(texteFr, anglais) ?: reconnaitre(texteFr)?.let { phrase(it, fromMe, anglais) }
            ?: raccourcirLiens(if (anglais) traduirePontEn(texteFr, service) else texteFr)
    }

    /**
     * What a quote is, as one emoji: a placeholder's (📷, 🎤, 🎥, 📎, 📍…) or 🔗 for an
     * address, also a bare domain (« facebook.com ») or one cut short (« … »). Null for a text.
     */
    fun emojiCite(cite: String): String? {
        val q = cite.trim()
        reconnaitre(q)?.let { return it.emoji }
        for (e in listOf("📷", "🎤", "📎", "📍", "📊", "👤")) if (q.startsWith(e)) return e
        if (q.startsWith("🎬") || q.startsWith("🎥")) return "🎥"
        val r = q.removeSuffix("…").removeSuffix("...")
        val domaine = r.split('/', '?', '#').first()
        val fin = domaine.substringAfterLast('.')
        val nu = '.' in domaine && fin.length in 2..12 && fin.all { it in 'a'..'z' || it in 'A'..'Z' } &&
            domaine.all { it.isLetterOrDigit() && it.code < 128 || it == '.' || it == '-' }
        if (r.isNotEmpty() && r.none { it.isWhitespace() } && (estAdresse(r) || nu)) return "🔗"
        return null
    }

    /** What an attachment is: its mime type, otherwise its name's extension; Snapchat: a photo until known. */
    private fun genre(mime: String, nom: String, snapchat: Boolean): String {
        val m = mime.trim().lowercase()
        if (nom == "autocollant") return "autocollant"
        if (m == "image/gif") return "gif"
        if (m.startsWith("image/")) return "image"
        if (m.startsWith("video/")) return "video"
        if (m.startsWith("audio/")) return "audio"
        val ext = if ('.' in nom) nom.substringAfterLast('.').lowercase() else ""
        when (ext) {
            "gif" -> return "gif"
            "jpg", "jpeg", "png", "webp", "heic", "heif", "bmp" -> return "image"
            "mp4", "mov", "m4v", "webm", "mkv", "3gp" -> return "video"
            "mp3", "m4a", "ogg", "oga", "opus", "aac", "wav", "amr" -> return "audio"
        }
        if (snapchat && (m.isEmpty() || m == "application/octet-stream")) return "image"
        return "autre"
    }

    /**
     * The preview text stored for a message (French, like the bridges'): its text,
     * otherwise what its attachments are (« 📷 3 photos »). [pieces]: (mime, name).
     */
    fun canonique(texteFr: String, pieces: List<Pair<String, String>>, media: String, snapchat: Boolean): String {
        if (texteFr.isNotBlank()) return texteFr
        val n = pieces.size
        if (n == 0) return when {
            media.isBlank() -> ""
            reconnaitre(media) != null -> media
            else -> "📎 Fichier"
        }
        val genres = pieces.map { genre(it.first, it.second, snapchat) }
        if (n == 1 && genres[0] == "autocollant") return "Autocollant"
        if (n == 1 && genres[0] == "gif") return "GIF"
        if (genres.all { it == "image" || it == "gif" }) return if (n == 1) "📷 Photo" else "📷 $n photos"
        if (genres.all { it == "video" }) return if (n == 1) "🎬 Vidéo" else "🎬 $n vidéos"
        if (genres.all { it == "audio" }) return "🎤 Message vocal"
        if (n == 1) {
            val nom = pieces[0].second.trim()
            return if (nom.isEmpty()) "📎 Fichier" else "📎 $nom"
        }
        return "📎 $n fichiers"
    }

    /** A conversation's preview line (list). Empty: Snapchat leaves it so for a photo; elsewhere, a file. */
    fun conversation(preview: String, fromMe: Boolean, snapchat: Boolean, anglais: Boolean = Langue.anglais): String {
        if (preview.isBlank()) return phrase(if (snapchat) Sorte("📷", "une photo") else Sorte("📎", "un fichier"), fromMe, anglais)
        return texte(preview, fromMe, false, anglais)
    }
}

/** This message's preview, French like the bridges' (see [Resume.canonique]). */
fun Msg.apercuCanonique(): String =
    Resume.canonique(text, attachments.map { it.mime to it.name }, media, Service.de(conv) == Service.SNAPCHAT)

/** This message as a notification or Android Auto shows it (never its bubble). */
fun Msg.resume(): String {
    if (SmsJson.threadDe(conv) != null && id.startsWith("sms.")) ReactionsSms.apercu(text)?.let { return it }
    return Resume.texte(apercuCanonique(), fromMe, kind == "admin")
}

/**
 * A conversation's preview line, in the UI language, on one line: the friendly
 * line, or the text (« Vous : » before my own text). An empty preview: the
 * last message in memory says what it was, if any. [vide]: an empty preview stays empty.
 */
fun Conv.ligneApercu(vousAvant: Boolean = true, vide: Boolean = false): String {
    if (readOnly) ca.jasette.android.ui.Assistant.externe(id)?.let { return it.bouton }
    if (preview.isBlank()) {
        val m = Depot.messages[id]?.lastOrNull()?.takeIf { it.time >= time && it.apercuCanonique().isNotEmpty() }
        if (m != null) {
            val vous = vousAvant && m.fromMe && Resume.reconnaitre(m.apercuCanonique()) == null
            return ((if (vous) t("Vous : ") else "") + m.resume()).replace('\n', ' ')
        }
        if (vide) return ""
    }
    val vous = vousAvant && fromMe && preview.isNotBlank() && Resume.reconnaitre(preview) == null
    val reaction = if (!group && SmsJson.threadDe(id) != null) ReactionsSms.apercu(preview) else null
    val ligne = reaction ?: Resume.conversation(preview, fromMe, Service.de(id) == Service.SNAPCHAT)
    return ((if (vous) t("Vous : ") else "") + ligne).replace('\n', ' ')
}
