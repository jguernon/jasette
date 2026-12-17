// Jasette iOS — the services, conversations and messages (same fields
// as the bridges, like Android's Modeles.kt).

import Foundation
#if canImport(Darwin)
import Observation
#endif

/**
 * The services. The ids of services other than Google carry a prefix in
 * the UI, as on desktop and Android: « m: » Messenger, « i: »
 * Instagram, « p: » Snapchat, « w: » WhatsApp, « a: » iMessage… The prefix also says which
 * bridge (and which server, see Routage) to send a command to.
 */
enum Service: String, CaseIterable, Identifiable {
    case google, messenger, instagram, threads, whatsapp, signal, x, telegram, bluesky, discord, reddit, tiktok, linkedin,
         imessage, slack, groupme, irc, matrix, mastodon, xmpp, zulip,
         snapchat,  // after Zulip, as in the server's ordreServices
         claude  // serveur/claude.go: what Claude (an MCP client) writes to the user; server-only, last

    var id: String { rawValue }
    var cle: String { rawValue }

    var titre: String {
        switch self {
        case .google: return "Google Messages"
        case .messenger: return "Messenger"
        case .instagram: return "Instagram"
        case .threads: return "Threads"
        case .snapchat: return "Snapchat"
        case .whatsapp: return "WhatsApp"
        case .signal: return "Signal"
        case .x: return "X"
        case .telegram: return "Telegram"
        case .bluesky: return "Bluesky"
        case .discord: return "Discord"
        case .reddit: return "Reddit"
        case .tiktok: return "TikTok"
        case .linkedin: return "LinkedIn"
        case .slack: return "Slack"
        case .groupme: return "GroupMe"
        case .imessage: return "iMessage"
        case .irc: return "IRC"
        case .matrix: return "Matrix"
        case .mastodon: return "Mastodon"
        case .xmpp: return "XMPP"
        case .zulip: return "Zulip"
        case .claude: return "Claude"
        }
    }

    var prefixe: String {
        switch self {
        case .google: return ""
        case .messenger: return "m:"
        case .instagram: return "i:"
        case .threads: return "h:"
        case .snapchat: return "p:"
        case .whatsapp: return "w:"
        case .signal: return "s:"
        case .x: return "x:"
        case .telegram: return "t:"
        case .bluesky: return "b:"
        case .discord: return "d:"
        case .reddit: return "r:"
        case .tiktok: return "o:"
        case .linkedin: return "l:"
        case .slack: return "k:"
        case .groupme: return "g:"
        case .imessage: return "a:"
        case .irc: return "c:"
        case .matrix: return "e:"
        case .mastodon: return "f:"
        case .xmpp: return "j:"
        case .zulip: return "z:"
        case .claude: return "y:"
        }
    }

    /// The brand colour (as on desktop and Android).
    var couleur: UInt32 {
        switch self {
        case .google: return 0x1A73E8
        case .messenger: return 0x0084FF
        case .instagram: return 0xE1306C
        case .threads: return 0x000000
        case .snapchat: return 0xFFFC00
        case .whatsapp: return 0x25D366
        case .signal: return 0x3A76F0
        case .x: return 0x000000
        case .telegram: return 0x229ED9
        case .bluesky: return 0x1185FE
        case .discord: return 0x5865F2
        case .reddit: return 0xFF4500
        case .tiktok: return 0x010101
        case .linkedin: return 0x0A66C2
        case .slack: return 0x4A154B
        case .groupme: return 0x00AFF0
        case .imessage: return 0x34C759
        case .irc: return 0x4E6E58
        case .matrix: return 0x0DBD8B
        case .mastodon: return 0x6364FF
        case .xmpp: return 0x1D63ED
        case .zulip: return 0x6492FE
        case .claude: return 0xD97757
        }
    }

    /**
     * Commands the service's bridge does not take (the protocol does not
     * describe them yet for iMessage): they are never sent, and the matching
     * actions are hidden (reactions are shown read-only).
     */
    var commandesRefusees: Set<String> {
        switch self {
        case .imessage: return ["typing", "read", "react", "edit", "unsend", "delete", "create_group"]
        // Snapchat (experimental): text, `read` on a gesture only (Snapchat.swift);
        // `new` among friends, `accept` of a friend request (« Ignorer » = Jasette's archives).
        case .snapchat:
            return ["react", "edit", "retirer", "unsend", "delete", "archive", "create_group", "typing",
                    "note_set", "note_clear", "stories", "ignore"]
        // TikTok (experimental): text, replies, JPEG/PNG photos and reactions;
        // message requests and groups are managed in TikTok.
        case .tiktok:
            return ["edit", "retirer", "unsend", "delete", "archive", "create_group", "typing",
                    "accept", "ignore", "note_set", "note_clear", "stories"]
        case .threads: return ["create_group", "archive", "delete", "typing"]
        // Claude (serveur/claude.go): reading and text replies only.
        case .claude:
            return ["react", "edit", "retirer", "unsend", "delete", "archive", "create_group", "typing", "new",
                    "send_media", "note_set", "note_clear", "stories", "search"]
        case .slack: return ["create_group"]
        case .groupme: return ["create_group"]
        case .irc: return ["send_media", "download"]
        case .xmpp: return ["create_group", "delete"]
        default: return []
        }
    }

    /**
     * Editing (`edit`) and removing (`retirer`) my own messages
     * (pont-irc/SALONS.md §7): only the bridges that do it. IRC and GroupMe:
     * removing only (IRC: REDACT, when the network offers it); the older
     * bridges answer `edit` with an error.
     */
    var peutModifier: Bool { [.slack, .matrix, .xmpp, .zulip, .mastodon, .threads].contains(self) }
    var peutRetirer: Bool { [.slack, .groupme, .irc, .matrix, .xmpp, .zulip, .mastodon, .threads].contains(self) }

    /**
     * Can the bridge send a real reply to a message (`reply_to` on `send`,
     * PROTOCOLE.md §5.1 bis)? Same list as Android's `Service.repondable`.
     * Google: quoted in RCS only (no « Répondre » on an SMS or MMS, FilView).
     */
    var repondable: Bool {
        [.google, .messenger, .instagram, .threads, .whatsapp, .signal, .x, .telegram, .discord, .matrix, .reddit,
         .tiktok, .linkedin, .slack, .groupme, .mastodon, .xmpp, .zulip].contains(self) && accepte("send")
    }

    /// The reactions offered in the message menu (iOS has no emoji picker
    /// yet): GroupMe's « like » and Mastodon's favourite, both ❤️.
    var reactions: [String] {
        switch self {
        case .groupme, .mastodon: return ["❤️"]
        default: return []
        }
    }

    /// A channel directory (« Découvrir », pont-irc/SALONS.md). WhatsApp:
    /// only joining by invite link; Discord: never (captchas on invite joins).
    var aUnAnnuaire: Bool { [.irc, .matrix, .xmpp, .zulip, .telegram, .whatsapp].contains(self) }

    /// The directory can be searched (`chercher_salons`, `serveurs_salons`).
    var chercheSalons: Bool { aUnAnnuaire && self != .whatsapp }

    /// A joined channel can be left from Jasette (`quitter_salon`).
    var quitteSalons: Bool { aUnAnnuaire && self != .whatsapp }

    /// Commands of the channel directory, refused by the services without one.
    private static let commandesAnnuaire: Set<String> = ["serveurs_salons", "chercher_salons", "rejoindre_salon", "quitter_salon"]

    /// Does this service's bridge take the command [cmd]?
    func accepte(_ cmd: String) -> Bool {
        if commandesRefusees.contains(cmd) { return false }
        switch cmd {
        case "edit": return peutModifier
        case "retirer": return peutRetirer
        case "serveurs_salons", "chercher_salons": return chercheSalons
        case "quitter_salon": return quitteSalons
        default: return !Service.commandesAnnuaire.contains(cmd) || aUnAnnuaire
        }
    }

    /// Removes this service's prefix from an id given by its events (never splits further:
    /// ids contain « : », « / », « ! », « @ »).
    func sansPrefixe(_ id: String) -> String {
        !prefixe.isEmpty && id.hasPrefix(prefixe) ? String(id.dropFirst(prefixe.count)) : id
    }

    /**
     * Archives for real through its bridge (`archive` command): Google Messages,
     * WhatsApp and Telegram. The others go through Jasette's archives (`archives`
     * mark, §5.5), like Android's `archiveNatif`.
     */
    var archiveNatif: Bool { [.google, .whatsapp, .telegram].contains(self) }

    /// Marked « Expérimental » (Snapchat, TikTok).
    var experimental: Bool { self == .snapchat || self == .tiktok }

    /// Photos only, JPEG or PNG: no videos, voice notes or other files.
    var photosSeulement: Bool { self == .snapchat || self == .tiktok }

    /// The logo (asset catalog).
    var logo: String { "service-\(rawValue)" }

    /// The service bar's tile. The assistants' bridge shows the one in use.
    @MainActor var logoTuile: String { self == .claude ? IaEnUsage.partagee.ia.logo : logo }
    /// The name of that tile.
    @MainActor var titreTuile: String { self == .claude ? IaEnUsage.partagee.ia.nom : titre }

    private static let prefixes = allCases.filter { !$0.prefixe.isEmpty }

    /// The service of a UI id (Google if it has no known prefix).
    static func de(_ id: String) -> Service { prefixes.first { id.hasPrefix($0.prefixe) } ?? .google }

    /// The services in [parmi], in the chosen order (`ordre_services` mark, §5.5).
    static func ordonnes(_ ordre: [String], parmi: [Service]) -> [Service] {
        var l: [Service] = []
        for c in ordre { if let s = Service(rawValue: c), parmi.contains(s), !l.contains(s) { l.append(s) } }
        for s in parmi where !l.contains(s) { l.append(s) }
        return l
    }

    /**
     * Adds the service prefix to the ids of an event from its bridge (like
     * Android's `prefixerMeta`): `conv`, `media_id`, and `id` in `item(s)`.
     */
    func prefixer(_ ev: [String: Any]) -> [String: Any] {
        if prefixe.isEmpty { return ev }
        func ids(_ x: Any, dansItem: Bool) -> Any {
            if let o = x as? [String: Any] {
                var r = o
                for (k, v) in o {
                    let cle = k == "conv" || k == "media_id" || (dansItem && k == "id")
                    if cle, let s = v as? String, !s.isEmpty, !s.hasPrefix(prefixe) {
                        r[k] = prefixe + s
                    } else if v is [String: Any] || v is [Any] {
                        r[k] = ids(v, dansItem: k == "item" || k == "items")
                    }
                }
                return r
            }
            if let a = x as? [Any] { return a.map { ids($0, dansItem: dansItem) } }
            return x
        }
        return ids(ev, dansItem: false) as? [String: Any] ?? ev
    }

    /// Strips the prefix from a command's ids (`conv`, `media_id`, `msg`, `id`).
    func deprefixer(_ cmd: [String: Any]) -> [String: Any] {
        if prefixe.isEmpty { return cmd }
        var r = cmd
        for k in ["conv", "media_id", "msg", "id"] {
            if let s = r[k] as? String, s.hasPrefix(prefixe) { r[k] = String(s.dropFirst(prefixe.count)) }
        }
        return r
    }
}

/// A conversation (same fields as the bridges' `Conversation`).
/// The assistants. They all write through the Claude bridge (`y:`), each in
/// its own conversation (`y:claude`, `y:grok`, `y:chatgpt`, `y:gemini`), which
/// wears its mark.
enum Ia: String, CaseIterable {
    case claude, grok, chatgpt, gemini

    var nom: String {
        switch self {
        case .claude: return "Claude"
        case .grok: return "Grok"
        case .chatgpt: return "ChatGPT"
        case .gemini: return "Gemini"
        }
    }

    /// Its mark (Claude: its service logo).
    var logo: String { self == .claude ? Service.claude.logo : "service-\(rawValue)" }

    static func deConv(_ id: String) -> Ia? {
        guard id.hasPrefix("y:") else { return nil }
        return Ia(rawValue: String(id.dropFirst(2))) ?? .claude
    }

    static func dePrefixe(_ k: String) -> Ia? {
        if k.hasPrefix("sk-ant-") { return .claude }
        if k.hasPrefix("xai-") { return .grok }
        if k.hasPrefix("AIza") { return .gemini }
        if k.hasPrefix("sk-") { return .chatgpt }
        return nil
    }
}

/// Another assistant than Claude, on its own conversation.
func iaAutre(_ id: String) -> Ia? {
    guard let i = Ia.deConv(id), i != .claude else { return nil }
    return i
}

/// The assistant whose mark the bridge's tile wears: the last one that wrote,
/// otherwise the one chosen for continuity, otherwise Claude.
#if canImport(Darwin)
@Observable
#endif
@MainActor
final class IaEnUsage {
    static let partagee = IaEnUsage()
    var continuite: Ia?
    var derniere: Ia?
    var ia: Ia { derniere ?? continuite ?? .claude }
}

struct Conv: Identifiable, Equatable {
    let id: String
    var name: String
    var preview: String
    var fromMe: Bool
    var time: Int64
    var unread: Bool
    var group: Bool
    var color: String
    var readOnly: Bool
    var archived: Bool
    /// A large space (§5.13): room, channel, community… (not in the inbox).
    var large: Bool
    var mentions: Int
    /// The kind of space (§5.13): channel, server, room, irc_channel, muc, topic…
    var kind: String
    /// The parent (server, network, workspace, space, stream) and its name, for grouping.
    var parent: String
    var parentName: String
    var section: String
    /// IRC: the channel's topic.
    var topic: String
    /// Whose it is (its server or its user), where a service has several accounts; otherwise "".
    var account: String
    /// A one-to-one conversation's number, when the bridge gives it (Google, Signal, Telegram).
    var number: String
    /// A group's members' names (the group card); Google: a one-to-one's number.
    var members: [String]

    var service: Service { Service.de(id) }

    init(_ o: [String: Any]) {
        id = o.chaine("id")
        name = o.chaine("name")
        preview = o.chaine("preview")
        fromMe = o.booleen("from_me")
        time = o.entier("time")
        unread = o.booleen("unread")
        group = o.booleen("group")
        color = o.chaine("color")
        readOnly = o.booleen("read_only")
        archived = o.booleen("archived")
        large = o.booleen("large")
        mentions = max(0, Int(o.entier("mentions")))
        kind = o.chaine("kind")
        parent = o.chaine("parent")
        parentName = o.chaine("parent_name")
        section = o.chaine("section")
        topic = o.chaine("topic")
        account = o.chaine("account")
        number = o.chaine("number")
        members = o.chaines("members")
    }

    /**
     * Can it be archived or unarchived from Jasette? Everywhere, except a
     * conversation its service itself put in its archives when that service
     * does not archive through its bridge (unarchive it in the service's app).
     */
    var peutArchiver: Bool { service.archiveNatif || !archived }
}

/// A near or past deadline (§10 bis): a continuity point with a due date.
struct Echeance: Equatable {
    let texte: String
    let genre: String
    /// « 2026-12-15 » or « 2026-12-15T17:00 ».
    let echeance: String
    /// When it is due, in ms (a date alone: 23:59 that day).
    let quand: Int64
    /// Already past.
    let retard: Bool
}

/// An attachment. The key (base64) is sent back to the bridge as is.
struct Piece: Equatable {
    let mediaId: String
    let key: String
    let mime: String
    let name: String
    let w: Int64
    let h: Int64

    var estImage: Bool { mime.hasPrefix("image/") }

    /**
     * A voice message or a sound file, played in the thread (Vocal.swift), like
     * Android's: an `audio/…` type, an Ogg file, or, when the type says nothing,
     * a sound file's extension.
     */
    var estAudio: Bool {
        let m = mime.trimmingCharacters(in: .whitespaces).lowercased()
        if m.hasPrefix("audio/") || m == "application/ogg" || m == "application/x-ogg" { return true }
        if m.hasPrefix("image/") || m.hasPrefix("video/") { return false }
        let ext = (name as NSString).pathExtension.lowercased()
        return ["mp3", "m4a", "ogg", "oga", "opus", "aac", "wav", "amr"].contains(ext)
    }

    var estVideo: Bool { mime.lowercased().hasPrefix("video/") }

    /// A file being sent from here (Envoi.swift).
    init(mediaId: String, mime: String, name: String, w: Int64, h: Int64) {
        self.mediaId = mediaId
        key = ""
        self.mime = mime
        self.name = name
        self.w = w
        self.h = h
    }

    /**
     * The type as the app expects it: an iPhone's MMS can say « image/JPG » or
     * nothing useful (application/octet-stream) for an « IMG_0001.JPG »; as is,
     * the photo would show as a file. Same as the bridge's (pont/mime.go).
     */
    static func mimeRegulier(_ mime: String, nom: String) -> String {
        let m = (mime.split(separator: ";", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? "")
            .trimmingCharacters(in: .whitespaces).lowercased()
        switch m {
        case "image/jpg", "image/pjpeg": return "image/jpeg"
        case "", "application/octet-stream", "binary/octet-stream", "application/binary":
            let parExtension = [
                "jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif",
                "webp": "image/webp", "heic": "image/heic", "heif": "image/heif", "bmp": "image/bmp",
                "mp4": "video/mp4", "m4v": "video/mp4", "mov": "video/quicktime", "3gp": "video/3gpp",
            ]
            return parExtension[(nom as NSString).pathExtension.lowercased()] ?? m
        default: return m
        }
    }

    init(_ o: [String: Any]) {
        mediaId = o.chaine("media_id")
        key = o.chaine("key")
        mime = Piece.mimeRegulier(o.chaine("mime"), nom: o.chaine("name"))
        name = o.chaine("name")
        w = o.entier("w")
        h = o.entier("h")
    }
}

struct Reaction: Equatable {
    let emoji: String
    let fromMe: Bool
}

/// A link preview (§5.9): given by the service with the message (`link_preview`), or read by the server (`apercu`).
struct ApercuLien: Equatable {
    let url: String
    let titre: String
    let site: String
    var description = ""
    /// A server path (the media folder), or an https address to fetch.
    var image = ""
    var imageUrl = ""

    init(url: String, titre: String, site: String, description: String = "", image: String = "", imageUrl: String = "") {
        self.url = url
        self.titre = titre
        self.site = site
        self.description = description
        self.image = image
        self.imageUrl = imageUrl
    }

    /// From a `link_preview` or `apercu` object; nil without an address, or without a title and a description.
    init?(_ a: [String: Any]) {
        let url = a.chaine("url")
        guard !url.isEmpty, !a.chaine("title").isEmpty || !a.chaine("description").isEmpty else { return nil }
        self.init(url: url, titre: a.chaine("title"), site: a.chaine("site"), description: a.chaine("description"),
                  image: a.chaine("image"), imageUrl: a.chaine("image_url"))
    }

    /// The domain shown under the card.
    var domaine: String {
        guard let h = URL(string: url)?.host ?? URL(string: "https://" + url)?.host else { return "" }
        return h.hasPrefix("www.") ? String(h.dropFirst(4)) : h
    }
}

#if canImport(Darwin) // NSDataDetector is provided by Apple Foundation.
/// The text's first address (http(s) or www.), to open (`www.…` becomes `https://www.…`).
func premierLien(_ texte: String) -> String? {
    guard texte.contains("://") || texte.lowercased().contains("www.") else { return nil }
    guard let d = try? NSDataDetector(types: NSTextCheckingResult.CheckingType.link.rawValue) else { return nil }
    for r in d.matches(in: texte, range: NSRange(texte.startIndex..., in: texte)) {
        guard let plage = Range(r.range, in: texte) else { continue }
        let brut = String(texte[plage])
        let bas = brut.lowercased()
        if bas.hasPrefix("http://") || bas.hasPrefix("https://") { return brut }
        if bas.hasPrefix("www.") { return "https://" + brut }
    }
    return nil
}
#endif

struct Msg: Identifiable, Equatable {
    let id: String
    let conv: String
    var text: String
    var fromMe: Bool
    var sender: String
    var time: Int64
    var status: String
    var tmpId: String
    var attachments: [Piece]
    var reactions: [Reaction]
    /// Edited (`edited: true`): « (modifié) ».
    var edited: Bool
    /// The service message code (§5.14), e.g. « deleted ».
    var systeme: String
    /// Google Messages: « sms », « mms » or « rcs » (no reply to an SMS or MMS).
    var kind: String
    var apercu: ApercuLien?

    /// A local send not yet confirmed by the bridge.
    var local: Bool { !tmpId.isEmpty && id == tmpId }

    init(id: String, conv: String, text: String, fromMe: Bool, time: Int64, status: String, tmpId: String) {
        self.id = id
        self.conv = conv
        self.text = text
        self.fromMe = fromMe
        sender = ""
        self.time = time
        self.status = status
        self.tmpId = tmpId
        attachments = []
        reactions = []
        edited = false
        systeme = ""
        kind = ""
        apercu = nil
    }

    init(_ o: [String: Any]) {
        id = o.chaine("id")
        conv = o.chaine("conv")
        // A known service message (§5.14): its text in the UI language.
        text = texteSysteme(o.chaine("system")) ?? o.chaine("text")
        fromMe = o.booleen("from_me")
        sender = o.chaine("sender")
        time = o.entier("time")
        status = o.chaine("status")
        tmpId = o.chaine("tmp_id")
        attachments = o.objets("attachments").map(Piece.init)
        reactions = o.objets("reactions").map { Reaction(emoji: $0.chaine("emoji"), fromMe: $0.booleen("from_me")) }
            .filter { !$0.emoji.isEmpty }
        edited = o.booleen("edited")
        systeme = o.chaine("system")
        kind = o.chaine("kind")
        if let a = o.objet("link_preview"), !a.chaine("url").isEmpty {
            apercu = ApercuLien(a) ?? ApercuLien(url: a.chaine("url"), titre: a.chaine("title"), site: a.chaine("site"))
        } else {
            apercu = nil
        }
    }

    /**
     * Is this local send the same as [m], the confirmed message? By tmp_id,
     * otherwise: from me, same text, less than 10 minutes apart (like Android).
     */
    func localPour(_ m: Msg) -> Bool {
        if !local || m.local { return false }
        if !m.tmpId.isEmpty { return tmpId == m.tmpId }
        // The echo of a reply starts with its quote line (§5.1 bis).
        let delta = max(m.time, time).subtractingReportingOverflow(min(m.time, time))
        return m.fromMe && attachments.count == m.attachments.count && !delta.overflow &&
            delta.partialValue < 600_000 && (text == m.text || text == sansCitation(m.text))
    }
}

/// The text of a `system` code (§5.14), or nil.
func texteSysteme(_ code: String) -> String? {
    switch code {
    case "deleted": return t("🚫 Message retiré")
    case "call": return t("📞 Appel")
    case "history_cleared": return t("Historique effacé")
    case "safety_number_changed": return t("🔐 Le numéro de sécurité de cette personne a changé")
    case "decrypt_failed": return t("⚠ Un message n'a pas pu être déchiffré : vérifie dans Signal sur le téléphone")
    case "undecryptable": return t("🔒 Message chiffré illisible (clé manquante)")
    case "omemo_unsupported": return t("🔒 message chiffré (OMEMO non pris en charge)")
    default: return nil
    }
}

extension Conv {
    /// The corner mark: its assistant's own on `y:…`.
    var logoMarque: String { iaAutre(id)?.logo ?? service.logo }
    /// The service name shown for this conversation.
    var titreService: String { iaAutre(id)?.nom ?? service.titre }
}

/// Merging a page (like Android's `fusionner` and the desktop's `fusionner_page`).
func fusionner(_ liste: [Msg], _ items: [Msg], autorite: Bool) -> [Msg] {
    var vus = Set<String>()
    let recus = items.filter { !$0.local && vus.insert($0.id).inserted }
    let ids = Set(recus.map(\.id))
    let tmps = Set(recus.compactMap { $0.tmpId.isEmpty ? nil : $0.tmpId })
    // Reserve exact matches. A previously seen echo cannot confirm another send.
    let connus = Set(liste.map(\.id))
    var echos = recus.filter { $0.fromMe && $0.tmpId.isEmpty && !connus.contains($0.id) }
    let debut = recus.map(\.time).min() ?? Int64.max
    let fin = recus.map(\.time).max() ?? Int64.min
    var locaux: [Msg] = []
    var autres: [Msg] = []
    for m in liste {
        if ids.contains(m.id) { continue }
        if !m.tmpId.isEmpty && tmps.contains(m.tmpId) { continue }
        if m.local {
            if let i = echos.firstIndex(where: { m.localPour($0) }) {
                echos.remove(at: i)
            } else {
                locaux.append(m)
            }
        } else if autorite && m.time >= debut && m.time <= fin {
            continue
        } else {
            autres.append(m)
        }
    }
    return (recus + autres).sorted { $0.time < $1.time } + locaux
}
