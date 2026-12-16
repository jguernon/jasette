// Jasette iOS — the marked conversations' cards (Android's CacheMarques.kt
// and ui/Absentes.kt): the Head, the favorites and the pinned ones are
// always shown, loaded or not. A conversation whose service is not loaded
// yet (connecting) or disconnected comes from the card kept here (name,
// color, photo path; the photo itself stays in the server's file cache),
// grayed with « déconnecté » when its service is really gone. Kept in the
// app's Application Support, for the main server only; forgotten with it.

import Foundation

/// Why a marked conversation is not loaded (Android's `Absence`).
enum Absence {
    /// The service is ready: the conversation is simply outside the loaded list.
    case prete
    /// The service (or the server) is connecting.
    case chargement
    /// The service is disconnected, stopped, or no longer offered.
    case deconnecte

    /// Grayed: only when the service is really disconnected.
    var grise: Bool { self == .deconnecte }
    /// The small hint in place of the time, or nil.
    var indication: String? { self == .deconnecte ? t("déconnecté") : nil }
}

enum CacheMarques {
    private static var fichier: URL {
        let d = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        try? FileManager.default.createDirectory(at: d, withIntermediateDirectories: true)
        return d.appendingPathComponent("cartes-marquees.json")
    }

    /// The kept cards: id → (conversation, photo path).
    static func lire() -> (convs: [String: Conv], avatars: [String: String]) {
        guard let d = try? Data(contentsOf: fichier),
              let o = try? JSONSerialization.jsonObject(with: d) as? [String: Any] else { return ([:], [:]) }
        var convs: [String: Conv] = [:]
        var avatars: [String: String] = [:]
        for (id, v) in o {
            guard let e = v as? [String: Any], let c = e["conv"] as? [String: Any] else { continue }
            var x = Conv(c)
            guard x.id == id else { continue }
            x.unread = false
            convs[id] = x
            if let a = e["avatar"] as? String, !a.isEmpty { avatars[id] = a }
        }
        return (convs, avatars)
    }

    static func ecrire(_ convs: [String: Conv], _ avatars: [String: String]) {
        var o: [String: Any] = [:]
        for (id, c) in convs {
            var e: [String: Any] = ["conv": c.dict]
            if let a = avatars[id] { e["avatar"] = a }
            o[id] = e
        }
        guard let d = try? JSONSerialization.data(withJSONObject: o) else { return }
        try? d.write(to: fichier, options: .atomic)
    }

    static func effacer() { try? FileManager.default.removeItem(at: fichier) }
}

extension Conv {
    /// The fields kept for a card (the bridges' names).
    var dict: [String: Any] {
        ["id": id, "name": name, "preview": preview, "from_me": fromMe, "time": NSNumber(value: time), "group": group,
         "color": color, "read_only": readOnly, "archived": archived, "large": large, "kind": kind, "parent": parent,
         "parent_name": parentName, "section": section, "topic": topic, "account": account, "number": number, "members": members]
    }
}

extension Depot {
    /// The marked ids (Head, favorites, pinned).
    private var idsMarques: Set<String> { Set(marques.head + marques.favoris + marques.epingles) }

    /**
     * The loaded marked conversations' cards are kept (a few seconds after a
     * change, once): what is not loaded keeps its earlier card.
     */
    /// The last assistant that wrote (the bridge's tile, `IaEnUsage`).
    func noterIa() {
        IaEnUsage.partagee.derniere = convs[.claude]?.max { $0.time < $1.time }.flatMap { Ia.deConv($0.id) }
    }

    func noterCartes() {
        guard !cartesPrevues else { return }
        cartesPrevues = true
        Task {
            try? await Task.sleep(nanoseconds: 3_000_000_000)
            cartesPrevues = false
            let ids = idsMarques
            var c = cartesMarquees.filter { ids.contains($0.key) }
            var a = avatarsMarques.filter { ids.contains($0.key) }
            for id in ids {
                guard let x = conv(id) else { continue }
                c[id] = x
                if let p = avatars[id], Routage.detacher(p).0 == .principal { a[id] = p }
            }
            guard c != cartesMarquees || a != avatarsMarques else { return }
            cartesMarquees = c
            avatarsMarques = a
            let cc = c, aa = a
            Task.detached { CacheMarques.ecrire(cc, aa) }
        }
    }

    /// Why [id] is not loaded, or nil if it is.
    func absence(_ id: String) -> Absence? {
        if conv(id) != nil { return nil }
        let s = Service.de(id)
        if etatLien != .branche && source(s) == .principal { return .chargement }
        if case .supp(let sid) = source(s), etatsSupp[sid] != .branche { return .chargement }
        guard services.contains(s.cle) else { return .deconnecte }
        switch etats[s.cle] {
        case "ready": return .prete
        case nil, "", "connecting", "starting", "reconnecting", "pairing": return .chargement
        default: return .deconnecte
        }
    }

    /// The conversation to show for a marked id: the loaded one, otherwise its card, otherwise a nameless one.
    func convMarquee(_ id: String) -> Conv {
        conv(id) ?? cartesMarquees[id] ?? Conv(["id": id])
    }
}
