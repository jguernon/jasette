// Jasette iOS — a server per service: the main server and the extra
// servers (« Autres serveurs »). Each service is served by exactly one
// connection: the extra server that has it in its `routes` (and advertises
// it), otherwise the main server. Marks (§5.5) live only on the main server.
//
// Only pure functions here (the Depot applies them).

import Foundation

/// The connection a service's events and commands go through.
enum Source: Hashable {
    case principal
    /// An extra server (its id).
    case supp(String)
}

/// An extra server's non-secret metadata (UserDefaults); its address,
/// fingerprint, token and device name are in the Keychain (`Trousseau`).
struct MetaServeur: Codable, Equatable, Identifiable {
    let id: String
    /// Display name (the host by default).
    var nom: String
    /// The services it advertised at its last `auth ok` (nil: never connected yet).
    var offerts: [String]?
    /// The services routed to it (one extra server per service at most).
    var routes: [String]
    /// Just paired: its routes are chosen at the first connection
    /// (once the main server's services are known too).
    var nouveau: Bool

    /// The Keychain account of its credentials.
    var compte: String { "serveur.\(id)" }
}

enum Routage {
    /// The connection serving [svc].
    static func source(_ svc: String, supps: [MetaServeur]) -> Source {
        if let m = supps.first(where: { $0.routes.contains(svc) && ($0.offerts ?? []).contains(svc) }) {
            return .supp(m.id)
        }
        return .principal
    }

    /// Every known service's connection (to see what a change moves).
    static func carte(_ supps: [MetaServeur]) -> [String: Source] {
        Dictionary(uniqueKeysWithValues: Service.allCases.map { ($0.cle, source($0.cle, supps: supps)) })
    }

    /// The services that moved from one connection to another between two states.
    static func deplaces(avant: [MetaServeur], apres: [MetaServeur]) -> [String] {
        let a = carte(avant)
        let b = carte(apres)
        return Service.allCases.map(\.cle).filter { a[$0] != b[$0] }
    }

    /**
     * The services offered to the UI: the main server's (those not taken
     * by an extra server) plus those served by an extra server, in the
     * protocol order.
     */
    static func services(principal: [String], supps: [MetaServeur]) -> [String] {
        Service.allCases.map(\.cle).filter { s in
            switch source(s, supps: supps) {
            case .principal: return principal.contains(s)
            case .supp: return true
            }
        }
    }

    /// « Utiliser ce serveur pour : » [svc] on/off for [id]: a service is routed to one extra server at most.
    static func basculer(_ svc: String, serveur id: String, actif: Bool, supps: [MetaServeur]) -> [MetaServeur] {
        supps.map { m in
            var m = m
            if actif || m.id == id { m.routes.removeAll { $0 == svc } }
            if actif && m.id == id { m.routes.append(svc) }
            return m
        }
    }

    /// A new server's routes: the advertised services the main server does not offer and no other extra server serves.
    static func routesInitiales(offerts: [String], principal: [String], autres: [MetaServeur]) -> [String] {
        let pris = Set(autres.flatMap(\.routes))
        return offerts.filter { Service(rawValue: $0) != nil && !principal.contains($0) && !pris.contains($0) }
    }

    /// Applies [routesInitiales] to the new servers that have connected once.
    static func initialiser(_ supps: [MetaServeur], principal: [String]) -> [MetaServeur] {
        var l = supps
        for i in l.indices where l[i].nouveau {
            guard let o = l[i].offerts else { continue }
            let id = l[i].id
            l[i].routes = routesInitiales(offerts: o, principal: principal, autres: l.filter { $0.id != id })
            l[i].nouveau = false
        }
        return l
    }

    /**
     * A server file path (avatar, media) tagged with its connection: the main
     * server's stay as is (« /… »), an extra server's become « <id>/… »
     * (ids have no « / »).
     */
    static func etiqueter(_ chemin: String, _ src: Source) -> String {
        switch src {
        case .principal: return chemin
        case .supp(let id): return chemin.hasPrefix("/") ? id + chemin : chemin
        }
    }

    /// The reverse of [etiqueter]: the connection and the server path.
    static func detacher(_ chemin: String) -> (Source, String) {
        if chemin.hasPrefix("/") { return (.principal, chemin) }
        guard let i = chemin.firstIndex(of: "/") else { return (.principal, chemin) }
        return (.supp(String(chemin[..<i])), String(chemin[i...]))
    }
}

/// The extra servers' metadata (not secret: UserDefaults).
enum CarnetServeurs {
    private static let cle = "serveursSupp"

    static func lire() -> [MetaServeur] {
        guard let d = UserDefaults.standard.data(forKey: cle) else { return [] }
        return (try? JSONDecoder().decode([MetaServeur].self, from: d)) ?? []
    }

    static func garder(_ l: [MetaServeur]) {
        if l.isEmpty {
            UserDefaults.standard.removeObject(forKey: cle)
        } else if let d = try? JSONEncoder().encode(l) {
            UserDefaults.standard.set(d, forKey: cle)
        }
    }
}
