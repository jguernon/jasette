// Jasette iOS — the pinned TLS connection to the Jasette server (PROTOCOLE.md §1).
//
// TCP + TLS 1.3 (Network.framework). No certificate authority: only the
// SHA-256 fingerprint of the leaf certificate (DER) counts, in lowercase
// hexadecimal. Frames are JSON lines terminated by « \n ».

import CryptoKit
import Foundation
import Network

let VERSION_PROTOCOLE = "jasette/1"
let PORT_PAR_DEFAUT: UInt16 = 47800

/// A failed connection. [empreinte] or [refus]: we wait 60 s before retrying.
struct ErreurLien: LocalizedError {
    let texte: String
    var empreinte = false
    var refus = false
    var errorDescription: String? { texte }
}

func hex<S: Sequence>(_ d: S) -> String where S.Element == UInt8 {
    d.map { String(format: "%02x", $0) }.joined()
}

/// Splits « hôte », « hôte:port », « [ipv6]:port » or a bare IPv6 (host, host:port).
func hotePort(_ adresse: String) throws -> (String, UInt16) {
    let a = adresse.trimmingCharacters(in: .whitespacesAndNewlines)
    if a.isEmpty { throw ErreurLien(texte: t("adresse vide")) }
    func port(_ p: Substring) throws -> UInt16 {
        guard let n = UInt16(p), n > 0 else { throw ErreurLien(texte: "\(t("port invalide")) : \(p)") }
        return n
    }
    if a.hasPrefix("[") {
        guard let f = a.firstIndex(of: "]") else { throw ErreurLien(texte: "\(t("adresse invalide")) : \(a)") }
        let hote = String(a[a.index(after: a.startIndex)..<f])
        let reste = a[a.index(after: f)...]
        return (hote, reste.hasPrefix(":") ? try port(reste.dropFirst()) : PORT_PAR_DEFAUT)
    }
    if a.filter({ $0 == ":" }).count == 1, let i = a.firstIndex(of: ":") {
        return (String(a[..<i]), try port(a[a.index(after: i)...]))
    }
    return (a, PORT_PAR_DEFAUT)
}

/// The ports Tailscale Funnel can serve: where a server opened « sans Tailscale » may be, after 47800.
let PORTS_FUNNEL: [UInt16] = [443, 8443, 10000]

/// The port that answered last, per `….ts.net` name (this run only).
private final class DernierPort: @unchecked Sendable {
    static let commun = DernierPort()
    private let verrou = NSLock()
    private var ports: [String: UInt16] = [:]
    subscript(nom: String) -> UInt16? {
        get { verrou.lock(); defer { verrou.unlock() }; return ports[nom] }
        set { verrou.lock(); defer { verrou.unlock() }; ports[nom] = newValue }
    }
}

/// The ports to try, in order. An address with a port, an IP or a name outside
/// Tailscale: its own port only. A `….ts.net` name without a port: 47800
/// (through Tailscale), then Funnel's ports (without Tailscale on this phone,
/// « moins sécuritaire »), so that the same address works both ways; the port
/// that answered last time goes first. Only a Jasette server is accepted
/// there, and once paired only the one with the pinned fingerprint.
func portsAEssayer(_ adresse: String) throws -> [UInt16] {
    let (hote, port) = try hotePort(adresse)
    let a = adresse.trimmingCharacters(in: .whitespacesAndNewlines)
    let nom = nomSni(hote)
    if a.contains(":") || estIp(hote) || !nom.hasSuffix(".ts.net") { return [port] }
    var ports = [PORT_PAR_DEFAUT] + PORTS_FUNNEL
    if let p = DernierPort.commun[nom], let i = ports.firstIndex(of: p) {
        ports.remove(at: i)
        ports.insert(p, at: 0)
    }
    return ports
}

private func nomPropre(_ hote: String) -> String {
    var h = hote.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    while h.hasSuffix(".") { h.removeLast() }
    return h
}

/// Is the host a literal IP address (v4 or v6), not a name?
func estIp(_ hote: String) -> Bool {
    let h = hote.trimmingCharacters(in: .whitespacesAndNewlines)
    if h.contains(":") { return true }
    let p = h.split(separator: ".", omittingEmptySubsequences: false)
    return p.count == 4 && p.allSatisfy { !$0.isEmpty && $0.count <= 3 && $0.allSatisfy(\.isNumber) }
}

/// The TLS server name (SNI) sent to `hote`. A DNS name is sent as is: a
/// server opened « sans Tailscale » is reached through Tailscale Funnel, which
/// routes by SNI. An IP has none to give: the fixed label. The certificate is
/// pinned by fingerprint either way, its name is never checked.
func nomSni(_ hote: String) -> String {
    estIp(hote) ? "jasette-serveur" : nomPropre(hote)
}

// MARK: - JSON

func lireJSON(_ ligne: String) -> [String: Any]? {
    guard let d = ligne.data(using: .utf8) else { return nil }
    return (try? JSONSerialization.jsonObject(with: d)) as? [String: Any]
}

func ecrireJSON(_ o: [String: Any]) -> String {
    guard let d = try? JSONSerialization.data(withJSONObject: o, options: [.withoutEscapingSlashes]) else { return "{}" }
    return String(decoding: d, as: UTF8.self)
}

extension Dictionary where Key == String, Value == Any {
    func chaine(_ k: String) -> String {
        switch self[k] {
        case let s as String: return s
        case let n as NSNumber: return n.stringValue
        default: return ""
        }
    }
    func entier(_ k: String) -> Int64 { (self[k] as? NSNumber)?.int64Value ?? Int64(chaine(k)) ?? 0 }
    func booleen(_ k: String) -> Bool { (self[k] as? NSNumber)?.boolValue ?? false }
    func objet(_ k: String) -> [String: Any]? { self[k] as? [String: Any] }
    func objets(_ k: String) -> [[String: Any]] { self[k] as? [[String: Any]] ?? [] }
    func chaines(_ k: String) -> [String] { (self[k] as? [Any])?.compactMap { $0 as? String } ?? [] }
}

// MARK: - The link

/// A box shared with the TLS verification block (it runs on another queue).
private final class Vue: @unchecked Sendable {
    private let verrou = NSLock()
    private var _empreinte: String?
    var empreinte: String? {
        get { verrou.lock(); defer { verrou.unlock() }; return _empreinte }
        set { verrou.lock(); _empreinte = newValue; verrou.unlock() }
    }
}

/// A TLS connection: JSON lines both ways. Only one reader at a time.
final class Lien: @unchecked Sendable {
    private let cx: NWConnection
    private var tampon = Data()
    private var cherche = 0
    let empreinte: String
    /// The nonce from the server's greeting (base64, as is).
    private(set) var nonce = ""

    private init(cx: NWConnection, empreinte: String) {
        self.cx = cx
        self.empreinte = empreinte
    }

    /// Writes a line (the send order is guaranteed by NWConnection).
    func ecrire(_ ligne: String) {
        cx.send(content: Data((ligne + "\n").utf8), completion: .contentProcessed { [weak self] err in
            if err != nil { self?.fermer() }
        })
    }

    func ecrire(_ o: [String: Any]) { ecrire(ecrireJSON(o)) }

    /// Writes a line and waits until the system has taken it (an upload's chunks: memory stays bounded).
    func ecrireAttendu(_ o: [String: Any]) async throws {
        let d = Data((ecrireJSON(o) + "\n").utf8)
        try await withCheckedThrowingContinuation { (c: CheckedContinuation<Void, Error>) in
            cx.send(content: d, completion: .contentProcessed { [weak self] err in
                if let err {
                    self?.fermer()
                    c.resume(throwing: err)
                } else {
                    c.resume()
                }
            })
        }
    }

    func fermer() { cx.cancel() }

    /// The next line, or nil if the connection is closed.
    func ligne() async throws -> String? {
        while true {
            if let i = tampon[cherche...].firstIndex(of: 0x0A) {
                let l = String(decoding: tampon[tampon.startIndex..<i], as: UTF8.self)
                tampon = Data(tampon[tampon.index(after: i)...])
                cherche = tampon.startIndex
                return l
            }
            cherche = tampon.endIndex
            if tampon.count > 32 << 20 { throw ErreurLien(texte: "trame trop longue") }
            guard let d = try await recevoir() else { return nil }
            tampon.append(d)
        }
    }

    /// A JSON frame (error if the connection is closed or the line unreadable).
    func lire() async throws -> [String: Any] {
        guard let l = try await ligne() else { throw ErreurLien(texte: t("connexion fermée")) }
        guard let o = lireJSON(l) else { throw ErreurLien(texte: t("réponse inattendue du serveur")) }
        return o
    }

    private func recevoir() async throws -> Data? {
        try await withCheckedThrowingContinuation { (c: CheckedContinuation<Data?, Error>) in
            cx.receive(minimumIncompleteLength: 1, maximumLength: 1 << 18) { data, _, complet, err in
                if let data, !data.isEmpty { c.resume(returning: data); return }
                if let err { c.resume(throwing: err); return }
                if complet { c.resume(returning: nil); return }
                c.resume(returning: Data())
            }
        }
    }

    /// Cuts the connection if [secondes] pass before the callback is called.
    func minuterie(_ secondes: Double) -> () -> Void {
        let w = DispatchWorkItem { [weak self] in self?.fermer() }
        DispatchQueue.global().asyncAfter(deadline: .now() + secondes, execute: w)
        return { w.cancel() }
    }

    /**
     * TCP + TLS 1.3, with the [attendue] fingerprint required (or only remembered
     * if nil), then reads the server's greeting (§2).
     */
    static func ouvrir(adresse: String, attendue: String?) async throws -> Lien {
        let hote = try hotePort(adresse).0
        let ports = try portsAEssayer(adresse)
        var premiere: Error?
        for port in ports {
            do {
                let lien = try await ouvrirA(hote: hote, port: port, attendue: attendue, court: ports.count > 1)
                if ports.count > 1 { DernierPort.commun[nomSni(hote)] = port }
                return lien
            } catch {
                // The first error is the one shown: the usual port's. Another program on a
                // Funnel port (wrong certificate, no greeting) is not this server having changed.
                if premiere == nil { premiere = error }
            }
        }
        throw premiere ?? ErreurLien(texte: t("adresse vide"))
    }

    /// One port. `court`: one of several candidates, so shorter waits (a closed
    /// port must not hold the others back).
    private static func ouvrirA(hote: String, port: UInt16, attendue: String?, court: Bool) async throws -> Lien {
        let vue = Vue()
        let file = DispatchQueue(label: "ca.jasette.lien")
        let tls = NWProtocolTLS.Options()
        let sp = tls.securityProtocolOptions
        sec_protocol_options_set_min_tls_protocol_version(sp, .TLSv13)
        // The SNI name: the host itself when it is a name (Funnel routes by it).
        sec_protocol_options_set_tls_server_name(sp, nomSni(hote))
        // No certificate authority: only the fingerprint counts.
        sec_protocol_options_set_verify_block(sp, { _, confiance, fini in
            let t = sec_trust_copy_ref(confiance).takeRetainedValue()
            guard let chaine = SecTrustCopyCertificateChain(t) as? [SecCertificate], let feuille = chaine.first else {
                fini(false)
                return
            }
            let e = hex(SHA256.hash(data: SecCertificateCopyData(feuille) as Data))
            vue.empreinte = e
            fini(attendue == nil || e == attendue)
        }, file)
        let tcp = NWProtocolTCP.Options()
        tcp.noDelay = true
        tcp.connectionTimeout = court ? 4 : 10
        let params = NWParameters(tls: tls, tcp: tcp)
        guard let p = NWEndpoint.Port(rawValue: port) else { throw ErreurLien(texte: t("port invalide")) }
        let cx = NWConnection(host: NWEndpoint.Host(hote), port: p, using: params)

        do {
            try await attendrePret(cx, file: file)
        } catch {
            cx.cancel()
            if let a = attendue, let v = vue.empreinte, v != a {
                throw ErreurLien(
                    texte: t("le certificat du serveur a changé : connexion refusée. S'il a été réinstallé, jumelle de nouveau."),
                    empreinte: true)
            }
            throw ErreurLien(texte: "\(t("serveur injoignable")) : \(error.localizedDescription)")
        }
        guard let e = vue.empreinte else {
            cx.cancel()
            throw ErreurLien(texte: t("pas de certificat"))
        }
        let lien = Lien(cx: cx, empreinte: e)
        // The server speaks first; 20 s at most (6 s when other ports remain to try).
        let annuler = lien.minuterie(court ? 6 : 20)
        defer { annuler() }
        let bonjour: [String: Any]
        do {
            bonjour = try await lien.lire()
        } catch {
            lien.fermer()
            throw ErreurLien(texte: "\(t("serveur injoignable")) : \(error.localizedDescription)")
        }
        if bonjour.chaine("jasette") != "serveur" {
            lien.fermer()
            throw ErreurLien(texte: t("ce n'est pas un serveur Jasette"))
        }
        lien.nonce = bonjour.chaine("nonce")
        return lien
    }

    private static func attendrePret(_ cx: NWConnection, file: DispatchQueue) async throws {
        final class Une: @unchecked Sendable { var faite = false }
        let une = Une()
        try await withCheckedThrowingContinuation { (c: CheckedContinuation<Void, Error>) in
            @Sendable func finir(_ r: Result<Void, Error>) {
                if une.faite { return }
                une.faite = true
                cx.stateUpdateHandler = nil
                c.resume(with: r)
            }
            cx.stateUpdateHandler = { etat in
                switch etat {
                case .ready: finir(.success(()))
                case .failed(let e), .waiting(let e): finir(.failure(e))
                case .cancelled: finir(.failure(ErreurLien(texte: t("connexion fermée"))))
                default: break
                }
            }
            cx.start(queue: file)
            file.asyncAfter(deadline: .now() + 12) {
                finir(.failure(ErreurLien(texte: t("délai dépassé"))))
            }
        }
    }
}
