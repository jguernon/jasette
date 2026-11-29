// Jasette iOS — pairing with a Jasette server (PROTOCOLE.md §3), and the
// credentials kept in the iOS Keychain.

import CryptoKit
import Foundation
import Security

/// What we keep of a paired server (the token like a password: Keychain).
struct ConfigServeur: Codable, Equatable {
    var adresse: String
    var empreinte: String
    var jeton: String
    var nom: String
}

enum Jumelage {
    /// Step 1 done: the verification code to have confirmed.
    struct Verification: Equatable {
        let adresse: String
        let code: String
        let empreinte: String
        let codeVerification: String
    }

    /**
     * Step 1: connect without pinning, remember the fingerprint, read the greeting
     * and close. Nothing secret is sent.
     */
    static func verifier(adresse: String, code: String) async throws -> Verification {
        let c = try normaliserCode(code)
        let l = try await Lien.ouvrir(adresse: adresse, attendue: nil)
        l.fermer()
        return Verification(
            adresse: adresse.trimmingCharacters(in: .whitespacesAndNewlines), code: c, empreinte: l.empreinte,
            codeVerification: codeVerification(code: c, empreinte: l.empreinte))
    }

    /// Step 2: pair while requiring the fingerprint seen in step 1.
    static func jumeler(_ v: Verification, nom: String) async throws -> ConfigServeur {
        let l = try await Lien.ouvrir(adresse: v.adresse, attendue: v.empreinte)
        defer { l.fermer() }
        var octets = [UInt8](repeating: 0, count: 32)
        guard SecRandomCopyBytes(kSecRandomDefault, 32, &octets) == errSecSuccess else {
            throw ErreurLien(texte: "aléa indisponible")
        }
        let nc = Data(octets).base64EncodedString()
        let nomPris = String(nom.trimmingCharacters(in: .whitespacesAndNewlines).prefix(60))
        let preuve = hmac(code: v.code, message: "\(VERSION_PROTOCOLE)/client|\(l.empreinte)|\(l.nonce)|\(nc)")
        l.ecrire(["jumeler": ["nom": nomPris, "nonce": nc, "preuve": hex(preuve)]])
        let annuler = l.minuterie(20)
        defer { annuler() }
        let r = try await l.lire()
        if let e = erreurDe(r) { throw ErreurLien(texte: t(e), refus: true) }
        guard let j = r.objet("jumele"), !j.chaine("jeton").isEmpty else {
            throw ErreurLien(texte: t("réponse inattendue du serveur"))
        }
        // The server in turn proves it knew the code.
        let attendue = hmac(code: v.code, message: "\(VERSION_PROTOCOLE)/serveur|\(l.empreinte)|\(l.nonce)|\(nc)")
        guard hex(attendue) == j.chaine("preuve").lowercased() else {
            throw ErreurLien(texte: t("le serveur n'a pas prouvé qu'il connaissait le code"))
        }
        let retenu = j.chaine("nom")
        return ConfigServeur(adresse: v.adresse, empreinte: l.empreinte, jeton: j.chaine("jeton"),
                             nom: retenu.isEmpty ? nomPris : retenu)
    }

    static func normaliserCode(_ code: String) throws -> String {
        let c = code.filter { $0.isASCII && $0.isNumber }
        if c.count != 6 { throw ErreurLien(texte: t("le code de jumelage a 6 chiffres")) }
        return c
    }

    /// SHA-256("jasette/1/verification|code|empreinte") → 4 big-endian bytes mod 1,000,000.
    static func codeVerification(code: String, empreinte: String) -> String {
        let s = Array(SHA256.hash(data: Data("\(VERSION_PROTOCOLE)/verification|\(code)|\(empreinte)".utf8)))
        let n = (UInt32(s[0]) << 24) | (UInt32(s[1]) << 16) | (UInt32(s[2]) << 8) | UInt32(s[3])
        return String(format: "%06u", n % 1_000_000)
    }

    static func hmac(code: String, message: String) -> [UInt8] {
        let cle = SymmetricKey(data: Data(code.utf8))
        return Array(HMAC<SHA256>.authenticationCode(for: Data(message.utf8), using: cle))
    }
}

/// The text of an error frame from the server (§2), or nil.
func erreurDe(_ v: [String: Any]) -> String? {
    guard v["erreur"] != nil else { return nil }
    let texte = v.chaine("texte")
    return texte.isEmpty ? v.chaine("erreur") : texte
}

// MARK: - The Keychain

/**
 * The server configurations, in the Keychain (kSecAttrAccessibleAfterFirstUnlock):
 * the main server under the « serveur » account, each extra server under
 * « serveur.<id> » (MetaServeur.compte).
 */
enum Trousseau {
    private static let service = "ca.jasette.ios.serveur"
    static let principal = "serveur"

    private static func requete(_ compte: String) -> [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: service,
         kSecAttrAccount as String: compte]
    }

    static func lire(compte: String = principal) -> ConfigServeur? {
        var q = requete(compte)
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var res: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &res) == errSecSuccess, let d = res as? Data else { return nil }
        return try? JSONDecoder().decode(ConfigServeur.self, from: d)
    }

    @discardableResult
    static func garder(_ c: ConfigServeur?, compte: String = principal) -> Bool {
        SecItemDelete(requete(compte) as CFDictionary)
        guard let c, let d = try? JSONEncoder().encode(c) else { return true }
        var q = requete(compte)
        q[kSecValueData as String] = d
        q[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlock
        return SecItemAdd(q as CFDictionary, nil) == errSecSuccess
    }
}
