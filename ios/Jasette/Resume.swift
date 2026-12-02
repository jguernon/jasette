// Jasette iOS — the last-message line of a conversation (list preview):
// a photo without text, a shared Reel, a bare address or a bridge
// placeholder become a short friendly line, « 📷 Vous avez reçu une
// photo », « 🎬 Vous avez envoyé un Reel Facebook », « 🔗 Vous avez reçu un
// lien · exemple.com ». Never a message's bubble.
//
// The same rule as the desktop (src/resume.rs) and Android (Resume.kt); the
// tables (resumeVerbes, resumeNoms in Langue.swift, `exacts` here) are
// checked by a desktop test.

import Foundation

enum Resume {
    /// A recognized preview: its emoji, what it is (French, from resumeNoms), a count, a detail shown after « · ».
    struct Sorte: Equatable {
        let emoji: String
        let nom: String
        var n: Int = 1
        var detail: String = ""
    }

    /// A whole preview (trimmed) that is only a placeholder: its emoji and what it is.
    static let exacts: [(String, String, String)] = [
    ("📷 Photo", "📷", "une photo"),
    ("🎬 Vidéo", "🎥", "une vidéo"),
    ("🎥 Vidéo", "🎥", "une vidéo"),
    ("🎬 Video", "🎥", "une vidéo"),
    ("GIF", "🎞️", "un GIF"),
    ("🎞️ GIF", "🎞️", "un GIF"),
    ("Autocollant", "🩷", "un autocollant"),
    ("(autocollant)", "🩷", "un autocollant"),
    ("autocollant", "🩷", "un autocollant"),
    ("Sticker", "🩷", "un autocollant"),
    ("(sticker)", "🩷", "un autocollant"),
    ("🎤 Message vocal", "🎤", "un message vocal"),
    ("🎤 Voice message", "🎤", "un message vocal"),
    ("🎤 Audio", "🎤", "un message vocal"),
    ("message vocal", "🎤", "un message vocal"),
    ("📎 Pièce jointe", "📎", "un fichier"),
    ("📎 Attachment", "📎", "un fichier"),
    ("pièce jointe", "📎", "un fichier"),
    ("(pièce jointe non prise en charge)", "📎", "un fichier"),
    ("📎 Fichier", "📎", "un fichier"),
    ("📎 File", "📎", "un fichier"),
    ("📍 Position", "📍", "une position"),
    ("📍 Location", "📍", "une position"),
    ("📍 Position en direct", "📍", "une position en direct"),
    ("📍 Partage de position en direct (visible dans Messenger)", "📍", "une position en direct"),
    ("👤 Fiche de contact (visible dans Messenger)", "👤", "un contact"),
    ("📞 Appel", "📞", "un appel"),
    ("📞 Call", "📞", "un appel"),
    ("📞 Appel Signal : réponds sur le téléphone", "📞", "un appel"),
    ("📞 Appel de groupe Signal", "📞", "un appel de groupe"),
    ("(photo éphémère : ouvre Messenger)", "📷", "une photo éphémère"),
    ("📷 Photo éphémère : ouvre Instagram pour la voir", "📷", "une photo éphémère"),
    ("🎬 Vidéo éphémère : ouvre Instagram pour la voir", "🎥", "une vidéo éphémère"),
    ("👁 Média à vue unique : ouvre Signal sur le téléphone pour le voir", "👁", "un média à vue unique"),
    ("👁 Message à vue unique : ouvre WhatsApp sur le téléphone", "👁", "un message à vue unique"),
    ("(contenu partagé : ouvre Messenger)", "🔗", "un contenu partagé"),
    ("💸 Paiement Signal : ouvre Signal sur le téléphone", "💸", "un paiement"),
    ("🎁 Badge cadeau : ouvre Signal sur le téléphone", "🎁", "un badge cadeau"),
    ]

    /// Counts written by the clients (« 📷 3 photos »): prefix, suffix, emoji, what.
    static let comptes: [(String, String, String, String)] = [
        ("📷 ", " photos", "📷", "{n} photos"),
        ("🎬 ", " vidéos", "🎥", "{n} vidéos"),
        ("📎 ", " pièces jointes", "📎", "{n} fichiers"),
        ("📎 ", " fichiers", "📎", "{n} fichiers"),
    ]

    private static func avec(_ emoji: String, _ nom: String, _ detail: String) -> Sorte {
        Sorte(emoji: emoji, nom: nom, detail: detail.trimmingCharacters(in: .whitespaces))
    }

    private static func sansPrefixe(_ s: String, _ p: String) -> String? {
        s.hasPrefix(p) ? String(s.dropFirst(p.count)) : nil
    }

    /// The friendly form of a placeholder or of a bare address; nil for an ordinary text.
    static func reconnaitre(_ texte: String) -> Sorte? {
        let t = texte.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.isEmpty { return nil }
        // The Snapchat bridge's bilingual placeholders.
        if t.contains("ouvrez Snapchat pour le voir") || t.contains("open Snapchat to see it") {
            return t.hasPrefix("👻") ? Sorte(emoji: "👻", nom: "un snap") : Sorte(emoji: "📷", nom: "une photo ou une vidéo")
        }
        if let e = exacts.first(where: { $0.0 == t }) { return Sorte(emoji: e.1, nom: e.2) }
        for c in comptes where t.hasPrefix(c.0) && t.hasSuffix(c.1) && t.count > c.0.count + c.1.count {
            if let n = Int(t.dropFirst(c.0.count).dropLast(c.1.count)), n >= 0 {
                return Sorte(emoji: c.2, nom: c.3, n: n)
            }
        }
        let lignes = t.components(separatedBy: "\n")
        let premiere = lignes[0].trimmingCharacters(in: .whitespaces)
        if let q = sansPrefixe(premiere, "📊 Sondage : ") { return avec("📊", "un sondage", q) }
        if let q = sansPrefixe(premiere, "👤 Contact : ") ?? sansPrefixe(premiere, "👥 Contacts : ") { return avec("👤", "un contact", q) }
        // A location: « 📍 Nom » then its map address on the next line.
        if let nom = sansPrefixe(premiere, "📍"), lignes.dropFirst().contains(where: { estAdresse($0.trimmingCharacters(in: .whitespaces)) }) {
            let nom = nom.trimmingCharacters(in: .whitespaces)
            if nom == "Position en direct" { return Sorte(emoji: "📍", nom: "une position en direct") }
            return avec("📍", "une position", nom == "Position" ? "" : nom)
        }
        // « 📎 rapport.pdf »: a file and its name (short).
        if let nom = sansPrefixe(t, "📎 "), !nom.contains("\n"), !nom.trimmingCharacters(in: .whitespaces).isEmpty {
            let nom = nom.trimmingCharacters(in: .whitespaces)
            return avec("📎", "un fichier", nom.unicodeScalars.count <= 40 ? nom : "")
        }
        if estAdresse(t) { return lien(t) }
        return nil
    }

    /// A text that is only an address (no space).
    private static func estAdresse(_ t: String) -> Bool {
        !t.isEmpty && !t.contains(where: { $0.isWhitespace }) &&
            ["https://", "http://", "www."].contains { t.count > $0.count && t.lowercased().hasPrefix($0) }
    }

    /// An address's host (lower case, without « www. ») and path (lower case).
    private static func hoteChemin(_ url: String) -> (String, String) {
        let bas = url.lowercased()
        let reste = bas.range(of: "://").map { String(bas[$0.upperBound...]) } ?? bas
        let fin = reste.firstIndex(where: { $0 == "/" || $0 == "?" || $0 == "#" }) ?? reste.endIndex
        var hote = String(reste[..<fin])
        if let a = hote.lastIndex(of: "@") { hote = String(hote[hote.index(after: a)...]) }
        if let d = hote.firstIndex(of: ":") { hote = String(hote[..<d]) }
        if hote.hasPrefix("www.") { hote = String(hote.dropFirst(4)) }
        return (hote, String(reste[fin...]))
    }

    /// The domain shown for an address: its host without « www. ».
    static func domaine(_ url: String) -> String { hoteChemin(url).0 }

    private static func sur(_ h: String, _ d: String) -> Bool { h == d || h.hasSuffix("." + d) }

    /// A bare address: what it shows (Reel, YouTube video…) or « un lien · domaine ».
    static func lien(_ url: String) -> Sorte {
        let (h, p) = hoteChemin(url)
        func s(_ e: String, _ n: String) -> Sorte { Sorte(emoji: e, nom: n) }
        if sur(h, "fb.watch") { return s("🎬", "un Reel Facebook") }
        if sur(h, "facebook.com") || sur(h, "fb.com") {
            if p.hasPrefix("/reel") || p.hasPrefix("/share/r/") { return s("🎬", "un Reel Facebook") }
            if p.hasPrefix("/watch") || p.contains("/videos/") || p.hasPrefix("/share/v/") { return s("🎥", "une vidéo Facebook") }
            return s("🔗", "une publication Facebook")
        }
        if sur(h, "instagram.com") {
            if p.hasPrefix("/reel") { return s("🎬", "un Reel Instagram") }
            if p.hasPrefix("/p/") { return s("🖼️", "une publication Instagram") }
            if p.hasPrefix("/stories/") { return s("📖", "une story Instagram") }
        }
        if sur(h, "youtu.be") { return s("▶️", "une vidéo YouTube") }
        if sur(h, "youtube.com") {
            if p.hasPrefix("/shorts/") { return s("▶️", "un Short YouTube") }
            if p.hasPrefix("/watch") || p.hasPrefix("/live/") { return s("▶️", "une vidéo YouTube") }
        }
        if sur(h, "tiktok.com") { return s("🎵", "un TikTok") }
        if (sur(h, "x.com") || sur(h, "twitter.com")) && p.contains("/status/") { return s("🐦", "une publication X") }
        if sur(h, "reddit.com") || sur(h, "redd.it") { return s("🔗", "une publication Reddit") }
        if sur(h, "spotify.com") || sur(h, "spotify.link") { return s("🎧", "un lien Spotify") }
        let google = h.split(separator: ".").contains("google")
        if (google && (h.hasPrefix("maps.") || p.hasPrefix("/maps"))) || sur(h, "maps.app.goo.gl")
            || (h == "goo.gl" && p.hasPrefix("/maps")) || sur(h, "maps.apple.com") || sur(h, "openstreetmap.org") {
            return s("📍", "un lieu")
        }
        return avec("🔗", "un lien", h)
    }

    /// The sentence for a recognized preview.
    static func phrase(_ s: Sorte, fromMe: Bool, anglais: Bool) -> String {
        let verbe = resumeVerbes[!fromMe ? 0 : (s.nom.hasPrefix("un appel") ? 2 : 1)]
        let nom = (anglais ? (resumeNoms.first { $0.0 == s.nom }?.1 ?? s.nom) : s.nom)
            .replacingOccurrences(of: "{n}", with: String(s.n))
        let corps = (anglais ? verbe.1 : verbe.0).replacingOccurrences(of: "{x}", with: nom)
        return s.detail.isEmpty ? "\(s.emoji) \(corps)" : "\(s.emoji) \(corps) · \(s.detail)"
    }

    /// The addresses inside a text replaced by their domain (a preview only).
    /// A message or friend request's line (src/resume.rs DEMANDE): « 👋 Voudrait discuter avec vous ».
    static let DEMANDE = ("👋 Voudrait discuter avec vous", "👋 Would like to chat with you")

    /// The request line in the chosen language (what followed « · » kept), or nil.
    static func demande(_ texte: String, anglais: Bool) -> String? {
        let t = texte.trimmingCharacters(in: .whitespacesAndNewlines)
        let reste: Substring
        if t.hasPrefix(DEMANDE.0) { reste = t.dropFirst(DEMANDE.0.count) }
        else if t.hasPrefix("Demande de message") { reste = t.dropFirst("Demande de message".count) }
        else { return nil }
        if !reste.isEmpty && !reste.hasPrefix(" · ") { return nil }
        return (anglais ? DEMANDE.1 : DEMANDE.0) + raccourcirLiens(String(reste))
    }

    static func raccourcirLiens(_ texte: String) -> String {
        var sortie = ""
        var mot = ""
        func vider() {
            sortie += estAdresse(mot) ? domaine(mot) : mot
            mot = ""
        }
        for c in texte {
            if c.isWhitespace { vider(); sortie.append(c) } else { mot.append(c) }
        }
        vider()
        return sortie
    }

    /// A message's (or preview's) text as shown in a preview: the friendly line
    /// if it is a placeholder or a bare address, otherwise the text, its addresses shortened.
    static func texte(_ texteFr: String, fromMe: Bool, anglais: Bool = Langue.partagee.anglais) -> String {
        // A reply: « ↪ » and what it answers as one emoji (🔗 a link, 🎤 a voice
        // message, 📷 a photo…), then the reply itself; a quoted text: « ↪ » alone.
        if let (c, reste) = citation(texteFr) {
            let corps = texte(reste, fromMe: fromMe, anglais: anglais)
            if let e = emojiCite(c.texte) { return "↪ \(e) \(corps)" }
            return "↪ \(corps)"
        }
        if let d = demande(texteFr, anglais: anglais) { return d }
        if let s = reconnaitre(texteFr) { return phrase(s, fromMe: fromMe, anglais: anglais) }
        return raccourcirLiens(texteFr)
    }

    /// What a quote is, as one emoji: a placeholder's (📷, 🎤, 🎥, 📎, 📍…) or 🔗 for an
    /// address, also a bare domain (« facebook.com ») or one cut short (« … »). Nil for a text.
    static func emojiCite(_ cite: String) -> String? {
        let q = cite.trimmingCharacters(in: .whitespaces)
        if let s = reconnaitre(q) { return s.emoji }
        for e in ["📷", "🎤", "📎", "📍", "📊", "👤"] where q.hasPrefix(e) { return e }
        if q.hasPrefix("🎬") || q.hasPrefix("🎥") { return "🎥" }
        var r = q
        if r.hasSuffix("…") { r.removeLast() } else if r.hasSuffix("...") { r.removeLast(3) }
        let domaine = r.split(whereSeparator: { "/?#".contains($0) }).first.map(String.init) ?? ""
        let fin = domaine.split(separator: ".").last.map(String.init) ?? ""
        let nu = domaine.contains(".") && (2...12).contains(fin.count)
            && fin.allSatisfy { $0.isASCII && $0.isLetter }
            && domaine.allSatisfy { ($0.isASCII && ($0.isLetter || $0.isNumber)) || $0 == "." || $0 == "-" }
        if !r.isEmpty && !r.contains(where: { $0.isWhitespace }) && (estAdresse(r) || nu) { return "🔗" }
        return nil
    }

    /// What an attachment is: its mime type, otherwise its name's extension; Snapchat: a photo until known.
    private static func genre(_ mime: String, _ nom: String, snapchat: Bool) -> String {
        let m = mime.trimmingCharacters(in: .whitespaces).lowercased()
        if nom == "autocollant" { return "autocollant" }
        if m == "image/gif" { return "gif" }
        if m.hasPrefix("image/") { return "image" }
        if m.hasPrefix("video/") { return "video" }
        if m.hasPrefix("audio/") { return "audio" }
        let ext = nom.contains(".") ? (nom.split(separator: ".").last.map { $0.lowercased() } ?? "") : ""
        switch ext {
        case "gif": return "gif"
        case "jpg", "jpeg", "png", "webp", "heic", "heif", "bmp": return "image"
        case "mp4", "mov", "m4v", "webm", "mkv", "3gp": return "video"
        case "mp3", "m4a", "ogg", "oga", "opus", "aac", "wav", "amr": return "audio"
        default: break
        }
        if snapchat && (m.isEmpty || m == "application/octet-stream") { return "image" }
        return "autre"
    }

    /// The preview text stored for a message (French, like the bridges'): its text,
    /// otherwise what its attachments are (« 📷 3 photos »). `pieces`: (mime, name).
    static func canonique(_ texteFr: String, pieces: [(String, String)], snapchat: Bool) -> String {
        if !texteFr.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return texteFr }
        let n = pieces.count
        if n == 0 { return "" }
        let genres = pieces.map { genre($0.0, $0.1, snapchat: snapchat) }
        if n == 1 && genres[0] == "autocollant" { return "Autocollant" }
        if n == 1 && genres[0] == "gif" { return "GIF" }
        if genres.allSatisfy({ $0 == "image" || $0 == "gif" }) { return n == 1 ? "📷 Photo" : "📷 \(n) photos" }
        if genres.allSatisfy({ $0 == "video" }) { return n == 1 ? "🎬 Vidéo" : "🎬 \(n) vidéos" }
        if genres.allSatisfy({ $0 == "audio" }) { return "🎤 Message vocal" }
        if n == 1 {
            let nom = pieces[0].1.trimmingCharacters(in: .whitespaces)
            return nom.isEmpty ? "📎 Fichier" : "📎 \(nom)"
        }
        return "📎 \(n) fichiers"
    }

    /// A conversation's preview line (list). Empty: Snapchat leaves it so for a photo; elsewhere, a file.
    static func conversation(_ preview: String, fromMe: Bool, snapchat: Bool, anglais: Bool = Langue.partagee.anglais) -> String {
        if preview.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            let s = snapchat ? Sorte(emoji: "📷", nom: "une photo") : Sorte(emoji: "📎", nom: "un fichier")
            return phrase(s, fromMe: fromMe, anglais: anglais)
        }
        return texte(preview, fromMe: fromMe, anglais: anglais)
    }
}

/// A conversation's preview line in the list: the friendly line, or the text
/// (« Moi : » before my own text). A large space's empty preview stays empty.
func ligneApercu(_ c: Conv) -> String {
    if c.large && c.preview.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return "" }
    let moi = c.fromMe && !c.preview.isEmpty && Resume.reconnaitre(c.preview) == nil
    return (moi ? "\(t("Moi")) : " : "") + Resume.conversation(c.preview, fromMe: c.fromMe, snapchat: c.service == .snapchat)
}
