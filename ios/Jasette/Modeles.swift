// Jasette iOS — the services, conversations and messages (same fields
// as the bridges, like Android's Modeles.kt).

import Foundation

/**
 * The services. The ids of services other than Google carry a prefix in
 * the UI, as on desktop and Android: « m: » Messenger, « i: »
 * Instagram, « w: » WhatsApp, « a: » iMessage… The prefix also says which
 * bridge (and which server, see Routage) to send a command to.
 */
enum Service: String, CaseIterable, Identifiable {
    case google, messenger, instagram, whatsapp, signal, x, telegram, bluesky, discord, reddit, linkedin, imessage

    var id: String { rawValue }
    var cle: String { rawValue }

    var titre: String {
        switch self {
        case .google: return "Google Messages"
        case .messenger: return "Messenger"
        case .instagram: return "Instagram"
        case .whatsapp: return "WhatsApp"
        case .signal: return "Signal"
        case .x: return "X"
        case .telegram: return "Telegram"
        case .bluesky: return "Bluesky"
        case .discord: return "Discord"
        case .reddit: return "Reddit"
        case .linkedin: return "LinkedIn"
        case .imessage: return "iMessage"
        }
    }

    var prefixe: String {
        switch self {
        case .google: return ""
        case .messenger: return "m:"
        case .instagram: return "i:"
        case .whatsapp: return "w:"
        case .signal: return "s:"
        case .x: return "x:"
        case .telegram: return "t:"
        case .bluesky: return "b:"
        case .discord: return "d:"
        case .reddit: return "r:"
        case .linkedin: return "l:"
        case .imessage: return "a:"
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
        default: return []
        }
    }

    /// Does this service's bridge take the command [cmd]?
    func accepte(_ cmd: String) -> Bool { !commandesRefusees.contains(cmd) }

    /// The logo (asset catalog).
    var logo: String { "service-\(rawValue)" }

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
    }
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

    init(_ o: [String: Any]) {
        mediaId = o.chaine("media_id")
        key = o.chaine("key")
        mime = o.chaine("mime")
        name = o.chaine("name")
        w = o.entier("w")
        h = o.entier("h")
    }
}

struct Reaction: Equatable {
    let emoji: String
    let fromMe: Bool
}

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

    /// A local send not yet confirmed by the bridge.
    var local: Bool { id == tmpId }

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
    }

    /**
     * Is this local send the same as [m], the confirmed message? By tmp_id,
     * otherwise: from me, same text, less than 10 minutes apart (like Android).
     */
    func localPour(_ m: Msg) -> Bool {
        if !local || m.local { return false }
        if !m.tmpId.isEmpty && tmpId == m.tmpId { return true }
        return m.fromMe && text == m.text && attachments.count == m.attachments.count && abs(m.time - time) < 600_000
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
    default: return nil
    }
}
