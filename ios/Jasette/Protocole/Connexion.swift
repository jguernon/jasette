// Jasette iOS — the shared connection to a paired server (PROTOCOLE.md §4 to §6).
//
// A single connection per server, for all services (one per paired server:
// the main one and each extra one, see Routage.swift). It connects and
// reconnects by itself (1, 2, 4… 30 s; 60 s after a token or fingerprint
// refusal), answers keepalives, cuts off after 90 s of silence, and
// downloads the server's files (`get`) into a local cache.
//
// The app only connects in the foreground (and a short grace period after
// leaving it): iOS does not let it live in the background; the server then
// sends push notifications (Push.swift, PROTOCOLE.md §11).

import CryptoKit
import Foundation

final class ConnexionServeur: @unchecked Sendable {
    enum Nouvelle {
        /// Connecting (the first time) or reconnecting.
        case cherche(premiere: Bool)
        /// Connected: the services offered by the server.
        case branche([String])
        /// An error to show (token refused, certificate changed, server unreachable).
        case erreur(String)
        case evenement(svc: String, ev: [String: Any])
        case marques([String: Any])
        /// A `contexte` frame (§10): a reply, or the deadlines broadcast (id 0).
        case contexte([String: Any])
        /// The answer to the `apns` registration (§11.1).
        case apns([String: Any])
        case coupe
    }

    let config: ConfigServeur
    /// The local cache of this server's files.
    let cache: URL
    private let surNouvelle: @MainActor (Nouvelle) -> Void

    private let verrou = NSLock()
    private var lien: Lien?
    private var enAttente: [String] = []
    private var attentes: [Int: AsyncStream<[String: Any]>.Continuation] = [:]
    /// `contexte` requests streamed (`flux`): their `partiel` frames, by id.
    private var partiels: [Int: (String) -> Void] = [:]
    private var prochain = 1
    private var tache: Task<Void, Never>?
    private var dernierRecu = Date()
    private var vus: [String: Date] = [:]
    private var enCours: [String: Task<URL?, Never>] = [:]
    private let limiteur = Limiteur(3)

    init(config: ConfigServeur, surNouvelle: @escaping @MainActor (Nouvelle) -> Void) {
        self.config = config
        self.surNouvelle = surNouvelle
        let hote = config.adresse.map { $0.isLetter || $0.isNumber || $0 == "." || $0 == "-" ? $0 : "_" }
        let base = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0]
        cache = base.appendingPathComponent("distant/\(String(hote))", isDirectory: true)
        try? FileManager.default.createDirectory(at: cache, withIntermediateDirectories: true)
    }

    private func avecVerrou<T>(_ f: () -> T) -> T {
        verrou.lock()
        defer { verrou.unlock() }
        return f()
    }

    var branche: Bool { avecVerrou { lien != nil } }

    private func remettre(_ n: Nouvelle) {
        DispatchQueue.main.async { MainActor.assumeIsolated { self.surNouvelle(n) } }
    }

    // MARK: - Start and stop

    func demarrer() {
        avecVerrou {
            guard tache == nil else { return }
            tache = Task.detached { [weak self] in await self?.boucle() }
        }
    }

    func arreter() {
        let (t, l) = avecVerrou { () -> (Task<Void, Never>?, Lien?) in
            let r = (tache, lien)
            tache = nil
            return r
        }
        t?.cancel()
        l?.fermer()
    }

    // MARK: - Sending

    /// A command for the server's [svc] bridge (kept during a disconnection).
    func envoyer(svc: String, cmd: [String: Any]) {
        if cmd.chaine("cmd") == "call" {
            if !envoyerDirect(["svc": svc, "cmd": cmd]) {
                remettre(.evenement(svc: svc, ev: ["ev": "call", "action": "failed", "reason": "network",
                                                   "conv": cmd.chaine("conv"), "call_id": cmd.chaine("call_id")]))
            }
            return
        }
        if (cmd["cmd"] as? String) == "quit" { return }
        envoyerLigne(ecrireJSON(["svc": svc, "cmd": cmd]))
    }

    /// Asks the server to replay [svc]'s last known state and lists (§5.2).
    func rejouer(_ svc: String) {
        envoyerLigne(ecrireJSON(["rejouer": svc]))
    }

    /// A `contexte` request (§10), e.g. {"action": "echeances"}; a fresh id is added.
    func contexte(_ requete: [String: Any]) {
        var r = requete
        r["id"] = avecVerrou { () -> Int in
            let id = prochain
            prochain += 1
            return id
        }
        envoyerLigne(ecrireJSON(["contexte": r]))
    }

    /**
     * « Continuité de conversation » (serveur/contexte.go, §10): a `contexte`
     * request and its reply as is ([secondes] at most). With [partiel], the
     * request is streamed (`flux`) and the text so far is given as it comes
     * (on the connection's thread). Fails if not connected or no reply.
     */
    /**
     * A link's preview read by the server (`apercu`, §5.9): its fields, or nil (an
     * error, no answer within 12 s from an older server, or not connected).
     */
    func demanderApercu(_ url: String) async -> [String: Any]? {
        let (flux, c) = AsyncStream<[String: Any]>.makeStream()
        let (id, l) = avecVerrou { () -> (Int, Lien?) in
            let id = prochain
            prochain += 1
            attentes[id] = c
            return (id, lien)
        }
        defer { _ = avecVerrou { attentes.removeValue(forKey: id) } }
        guard let l else { return nil }
        l.ecrire(["apercu": ["id": id, "url": url]])
        let chien = Task {
            try? await Task.sleep(nanoseconds: 12_000_000_000)
            if !Task.isCancelled { c.finish() }
        }
        defer { chien.cancel() }
        for await m in flux {
            return m.chaine("erreur").isEmpty && m["fin"] == nil ? m : nil
        }
        return nil
    }

    func commandeContexte(_ requete: [String: Any], secondes: Double, partiel: ((String) -> Void)? = nil) async throws -> [String: Any] {
        try await demander("contexte", requete, secondes: secondes, partiel: partiel)
    }

    func assistantsMcp() async throws -> [String]? {
        let reponse = try await demander("mcp", ["action": "assistants"], secondes: 10)
        return reponse["assistants"] as? [String]
    }

    private func demander(_ type: String, _ requete: [String: Any], secondes: Double, partiel: ((String) -> Void)? = nil) async throws -> [String: Any] {
        let (flux, c) = AsyncStream<[String: Any]>.makeStream()
        let (id, l) = avecVerrou { () -> (Int, Lien?) in
            let id = prochain
            prochain += 1
            attentes[id] = c
            if let partiel { partiels[id] = partiel }
            return (id, lien)
        }
        defer {
            avecVerrou {
                attentes.removeValue(forKey: id)
                partiels.removeValue(forKey: id)
            }
        }
        guard let l else { throw ErreurLien(texte: t("Pas de connexion au serveur Jasette.")) }
        var r = requete
        r["id"] = id
        if partiel != nil { r["flux"] = true }
        l.ecrire([type: r])
        let chien = Task {
            try? await Task.sleep(nanoseconds: UInt64(secondes * 1_000_000_000))
            if !Task.isCancelled { c.finish() }
        }
        defer { chien.cancel() }
        for await m in flux {
            // The connection lost while waiting (see the loop): an error, like the server's.
            if m["fin"] != nil, m.chaine("erreur") == t("connexion perdue") { throw ErreurLien(texte: m.chaine("erreur")) }
            return m
        }
        throw ErreurLien(texte: t("Le serveur Jasette ne répond pas. S'il est d'une version sans continuité de conversation, mettez-le à jour."))
    }

    /// A frame sent only if connected right now (the marks, §5.5: nothing is queued
    /// during a disconnection, the replay decides); false otherwise.
    func envoyerDirect(_ o: [String: Any]) -> Bool {
        guard let l = avecVerrou({ lien }) else { return false }
        l.ecrire(ecrireJSON(o))
        return true
    }

    private func envoyerLigne(_ ligne: String) {
        let l: Lien? = avecVerrou {
            if let l = lien { return l }
            if enAttente.count >= 500 { enAttente.removeFirst() }
            enAttente.append(ligne)
            return nil
        }
        l?.ecrire(ligne)
    }

    // MARK: - The loop

    private func connecter() async throws -> (Lien, [String]) {
        let l = try await Lien.ouvrir(adresse: config.adresse, attendue: config.empreinte)
        do {
            l.ecrire(["auth": ["jeton": config.jeton]])
            let annuler = l.minuterie(20)
            defer { annuler() }
            let r = try await l.lire()
            if let e = erreurDe(r) { throw ErreurLien(texte: t(e), refus: true) }
            guard r.chaine("auth") == "ok" else { throw ErreurLien(texte: t("réponse inattendue du serveur")) }
            return (l, r.chaines("services"))
        } catch let e as ErreurLien {
            l.fermer()
            throw e
        } catch {
            l.fermer()
            throw ErreurLien(texte: "\(t("serveur injoignable")) : \(error.localizedDescription)")
        }
    }

    private func boucle() async {
        var attente: Double = 1
        var dejaConnecte = false
        var erreurDite = ""
        while !Task.isCancelled {
            remettre(.cherche(premiere: !dejaConnecte))
            let l: Lien
            let services: [String]
            do {
                (l, services) = try await connecter()
            } catch {
                let e = error as? ErreurLien ?? ErreurLien(texte: error.localizedDescription)
                if e.texte != erreurDite {
                    remettre(.erreur(e.texte))
                    erreurDite = e.texte
                }
                if e.empreinte || e.refus { attente = 60 }
                if !(await dormir(attente)) { break }
                if attente < 30 { attente = min(attente * 2, 30) }
                continue
            }
            if Task.isCancelled {
                l.fermer()
                break
            }
            attente = 1
            erreurDite = ""
            dejaConnecte = true
            let gardees = avecVerrou { () -> [String] in
                lien = l
                dernierRecu = Date()
                let g = enAttente
                enAttente.removeAll()
                return g
            }
            remettre(.branche(services))
            gardees.forEach { l.ecrire($0) }
            // No line for 90 s: connection lost (§5.3).
            let chien = Task.detached { [weak self] in
                while !Task.isCancelled {
                    try? await Task.sleep(nanoseconds: 5_000_000_000)
                    guard let self else { return }
                    if Date().timeIntervalSince(self.avecVerrou({ self.dernierRecu })) > 90 {
                        l.fermer()
                        return
                    }
                }
            }
            do {
                while let ligne = try await l.ligne() {
                    avecVerrou { dernierRecu = Date() }
                    if !ligne.isEmpty { trame(ligne, l) }
                }
            } catch {}
            chien.cancel()
            l.fermer()
            let perdues = avecVerrou { () -> [AsyncStream<[String: Any]>.Continuation] in
                lien = nil
                let a = Array(attentes.values)
                attentes.removeAll()
                partiels.removeAll()
                return a
            }
            // File requests in progress fail right away.
            for c in perdues {
                c.yield(["erreur": t("connexion perdue"), "fin": true])
                c.finish()
            }
            remettre(.coupe)
            if Task.isCancelled { break }
            if !(await dormir(attente)) { break }
            attente = min(attente * 2, 30)
        }
    }

    /// False if the task was cancelled during the wait.
    private func dormir(_ s: Double) async -> Bool {
        do {
            try await Task.sleep(nanoseconds: UInt64(s * 1_000_000_000))
            return true
        } catch {
            return false
        }
    }

    private func trame(_ ligne: String, _ l: Lien) {
        guard let v = lireJSON(ligne) else { return }
        if let svc = v["svc"] as? String {
            if let ev = v.objet("ev") { remettre(.evenement(svc: svc, ev: ev)) }
        } else if let m = v.objet("marques") {
            remettre(.marques(m))
        } else if let c = v.objet("contexte") {
            // A reply to `commandeContexte` (its id), a streamed part, or a broadcast (id 0).
            let id = Int(c.entier("id"))
            let (attente, partiel) = avecVerrou { (attentes[id], partiels[id]) }
            if id != 0, let attente {
                if c["partiel"] != nil {
                    partiel?(c.chaine("partiel"))
                } else {
                    attente.yield(c)
                }
            } else {
                remettre(.contexte(c))
            }
        } else if let a = v.objet("apns") {
            remettre(.apns(a))
        } else if let p = v["ping"] {
            l.ecrire(["pong": p])
        } else if let r = v.objet("fichier") ?? v.objet("depose") ?? v.objet("apercu") ?? v.objet("mcp") {
            let id = Int(r.entier("id"))
            let c = avecVerrou { attentes[id] }
            c?.yield(r)
        }
    }

    // MARK: - Uploading (§6.2)

    /**
     * Uploads [donnees] (`put`, 256 KiB chunks) and returns the server's
     * path (`depose.chemin`). [garder] « contact »: the server keeps it as a
     * custom contact photo. Fails if the connection is down or drops.
     */
    func televerser(_ donnees: Data, nom: String, garder: String? = nil) async throws -> String {
        try await televerser(.donnees(donnees), nom: nom, garder: garder)
    }

    /**
     * The same from [source]: a file is read chunk by chunk, each chunk written
     * once the previous one has left, so a 200 MiB video never sits in memory.
     */
    func televerser(_ source: SourceDepot, nom: String, garder: String? = nil) async throws -> String {
        let (flux, c) = AsyncStream<[String: Any]>.makeStream()
        let (id, l) = avecVerrou { () -> (Int, Lien?) in
            let id = prochain
            prochain += 1
            attentes[id] = c
            return (id, lien)
        }
        defer { _ = avecVerrou { attentes.removeValue(forKey: id) } }
        guard let l else { throw ErreurLien(texte: t("serveur injoignable")) }
        let morceau = 192 * 1024
        var lecteur: FileHandle?
        defer { try? lecteur?.close() }
        var reste: Data
        switch source {
        case .donnees(let d): reste = d
        case .fichier(let u):
            do { lecteur = try FileHandle(forReadingFrom: u) } catch { throw ErreurLien(texte: t("lecture impossible")) }
            reste = Data()
        }
        var premier = true
        var fin = false
        repeat {
            let bout: Data
            if let f = lecteur {
                bout = (try? f.read(upToCount: morceau)) ?? Data()
                fin = bout.count < morceau
            } else {
                bout = reste.prefix(morceau)
                reste = reste.dropFirst(bout.count)
                fin = reste.isEmpty
            }
            var put: [String: Any] = ["id": id, "donnees": bout.base64EncodedString(), "fin": fin]
            if premier {
                put["nom"] = nom
                if let garder { put["garder"] = garder }
                premier = false
            }
            do {
                try await l.ecrireAttendu(["put": put])
            } catch {
                throw ErreurLien(texte: t("connexion fermée"))
            }
        } while !fin
        // The server answers at the end (or as soon as there is an error); 120 s at most.
        let chien = Task {
            try? await Task.sleep(nanoseconds: 120_000_000_000)
            if !Task.isCancelled { c.finish() }
        }
        defer { chien.cancel() }
        for await m in flux {
            let e = m.chaine("erreur")
            if !e.isEmpty { throw ErreurLien(texte: e) }
            let chemin = m.chaine("chemin")
            if !chemin.isEmpty { return chemin }
        }
        throw ErreurLien(texte: t("le serveur n'a pas confirmé le dépôt"))
    }

    // MARK: - Files (§6.1)

    /// The local name of a server file: SHA-256 of the path (16 bytes) and its extension.
    func urlLocale(_ distant: String) -> URL {
        let h = hex(SHA256.hash(data: Data(distant.utf8)).prefix(16))
        let dernier = distant.split(separator: "/").last.map(String.init) ?? ""
        var ext = ""
        if let i = dernier.lastIndex(of: ".") {
            ext = String(dernier[dernier.index(after: i)...].filter { $0.isASCII && ($0.isLetter || $0.isNumber) }.prefix(8))
        }
        return cache.appendingPathComponent(ext.isEmpty ? h : "\(h).\(ext)")
    }

    /**
     * The local copy of a server file ([distant] starts with « / »).
     * A copy already there is used right away; it is rechecked (not resent
     * if it has not changed) at most every 10 minutes.
     */
    func fichierLocal(_ distant: String) async -> URL? {
        guard distant.hasPrefix("/") else { return nil }
        let local = urlLocale(distant)
        let existe = FileManager.default.fileExists(atPath: local.path)
        let t: Task<URL?, Never> = avecVerrou {
            if let vu = vus[distant], Date().timeIntervalSince(vu) < 600, existe {
                return Task { local }
            }
            if let t = enCours[distant] { return t }
            let t = Task { [weak self] () -> URL? in
                guard let self else { return nil }
                let r = await self.telecharger(distant, vers: local)
                _ = self.avecVerrou { self.enCours.removeValue(forKey: distant) }
                return r
            }
            enCours[distant] = t
            return t
        }
        if existe && !branche {
            return local
        }
        return await t.value
    }

    private func telecharger(_ distant: String, vers local: URL) async -> URL? {
        let fm = FileManager.default
        // Not connected yet: we wait a little (30 s at most).
        var essais = 0
        while !branche && essais < 60 {
            try? await Task.sleep(nanoseconds: 500_000_000)
            essais += 1
        }
        guard branche else { return fm.fileExists(atPath: local.path) ? local : nil }
        await limiteur.prendre()
        defer { Task { await limiteur.rendre() } }

        let (flux, c) = AsyncStream<[String: Any]>.makeStream()
        let (id, l) = avecVerrou { () -> (Int, Lien?) in
            let id = prochain
            prochain += 1
            attentes[id] = c
            return (id, lien)
        }
        defer { _ = avecVerrou { attentes.removeValue(forKey: id) } }
        guard let l else { return fm.fileExists(atPath: local.path) ? local : nil }

        var connu = ""
        if let d = try? Data(contentsOf: local) { connu = hex(SHA256.hash(data: d)) }
        l.ecrire(["get": ["id": id, "chemin": distant, "sha256": connu]])

        let partiel = cache.appendingPathComponent(".\(local.lastPathComponent).part")
        var sortie: FileHandle?
        defer { try? sortie?.close() }
        // Timeout: 120 s without a chunk → give up.
        let chien = Task {
            try? await Task.sleep(nanoseconds: 120_000_000_000)
            if !Task.isCancelled { c.finish() }
        }
        defer { chien.cancel() }
        var ok = false
        for await m in flux {
            if !m.chaine("erreur").isEmpty { break }
            if m.booleen("inchange") {
                ok = true
                break
            }
            if sortie == nil {
                fm.createFile(atPath: partiel.path, contents: nil)
                sortie = try? FileHandle(forWritingTo: partiel)
                if sortie == nil { break }
            }
            let b64 = m.chaine("donnees")
            if !b64.isEmpty, let d = Data(base64Encoded: b64) { sortie?.write(d) }
            if m.booleen("fin") {
                try? sortie?.close()
                sortie = nil
                try? fm.removeItem(at: local)
                ok = (try? fm.moveItem(at: partiel, to: local)) != nil
                break
            }
        }
        if !ok {
            try? fm.removeItem(at: partiel)
            return nil
        }
        avecVerrou { vus[distant] = Date() }
        return local
    }
}

/// At most n downloads at a time (the server serves 2 per client, §6.1).
actor Limiteur {
    private var libres: Int
    private var file: [CheckedContinuation<Void, Never>] = []

    init(_ n: Int) { libres = n }

    func prendre() async {
        if libres > 0 {
            libres -= 1
            return
        }
        await withCheckedContinuation { file.append($0) }
    }

    func rendre() {
        if file.isEmpty { libres += 1 } else { file.removeFirst().resume() }
    }
}

/// What an upload (`put`, §6.2) reads: bytes in memory, or a file read chunk by chunk.
enum SourceDepot {
    case donnees(Data)
    case fichier(URL)
}
