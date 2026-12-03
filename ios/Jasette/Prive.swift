// Jasette iOS — the Private list (Android's Prive.kt, like the desktop's
// src/prive.rs): conversations hidden everywhere in Jasette, reopened in
// the « Privées » view with a 6-digit code.
//
// - The list itself is a mark (`privees`, PROTOCOLE.md §5.5, « Règle des
//   privées »), shared by the Jasette server. The code never leaves the
//   device: only its hash is kept (PBKDF2-HMAC-SHA256, random 16-byte salt,
//   120 000 iterations like Android), in the Keychain (this device only),
//   never the code in clear.
// - After 5 wrong codes: increasing wait (30 s, then doubled at each error,
//   1 h at most). The count is kept: restarting the app doesn't erase it.
// - The view relocks when the app leaves the foreground, or after 1 minute
//   without touching the screen.
// - Entry points: Réglages > Liste privée, and the « Jasette privé » quick
//   action of the app icon (long press), only while the list is enabled —
//   iOS's stand-in for Android's padlock launcher.

import CommonCrypto
import Foundation
import Observation
import Security
import UIKit

@Observable
final class Prive {
    static let partage = Prive()

    static let chiffres = 6
    static let delai: TimeInterval = 60
    private static let iterations = 120_000
    private static let essaisLibres = 5
    private static let serviceTrousseau = "ca.jasette.ios.prive"
    static let actionRapide = "ca.jasette.ios.prive"

    /// Enabled on this device (a code is set).
    private(set) var actif = false
    /// The Private view is open (right code given, not relocked yet).
    private(set) var deverrouille = false
    /// The Private view is shown (over the list).
    var vueOuverte = false
    /// Last touch in the Private view.
    @ObservationIgnored private var activite = Date()

    /// What the Keychain keeps.
    private struct Fiche: Codable {
        var sel: String
        var hache: String
        var iterations: Int
        var echecs: Int
        var attenteJusqu: Double
    }

    private init() {
        actif = lire() != nil
        publierAction()
    }

    // MARK: - The Keychain

    private func requete() -> [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: Prive.serviceTrousseau,
         kSecAttrAccount as String: "code"]
    }

    private func lire() -> Fiche? {
        var q = requete()
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var r: AnyObject?
        guard SecItemCopyMatching(q as CFDictionary, &r) == errSecSuccess, let d = r as? Data,
              let f = try? JSONDecoder().decode(Fiche.self, from: d), !f.sel.isEmpty, !f.hache.isEmpty else { return nil }
        return f
    }

    private func ecrire(_ f: Fiche) {
        guard let d = try? JSONEncoder().encode(f) else { return }
        let q = requete()
        let maj: [String: Any] = [kSecValueData as String: d]
        if SecItemUpdate(q as CFDictionary, maj as CFDictionary) == errSecItemNotFound {
            var n = q
            n[kSecValueData as String] = d
            n[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
            SecItemAdd(n as CFDictionary, nil)
        }
    }

    private static func deriver(_ code: String, _ sel: Data, _ iterations: Int) -> Data {
        var sortie = Data(count: 32)
        let mdp = Array(code.utf8).map { CChar(bitPattern: $0) }
        _ = sortie.withUnsafeMutableBytes { s in
            sel.withUnsafeBytes { se in
                CCKeyDerivationPBKDF(CCPBKDFAlgorithm(kCCPBKDF2), mdp, mdp.count,
                                     se.bindMemory(to: UInt8.self).baseAddress, sel.count,
                                     CCPseudoRandomAlgorithm(kCCPRFHmacAlgSHA256), UInt32(iterations),
                                     s.bindMemory(to: UInt8.self).baseAddress, 32)
            }
        }
        return sortie
    }

    /// Constant-time comparison.
    private static func egales(_ a: Data, _ b: Data) -> Bool {
        guard a.count == b.count else { return false }
        var d: UInt8 = 0
        for (x, y) in zip(a, b) { d |= x ^ y }
        return d == 0
    }

    // MARK: - The code

    /// Sets (or replaces) the code; enables the list and its quick action.
    func poserCode(_ code: String) {
        var sel = Data(count: 16)
        _ = sel.withUnsafeMutableBytes { SecRandomCopyBytes(kSecRandomDefault, 16, $0.baseAddress!) }
        let h = Prive.deriver(code, sel, Prive.iterations)
        ecrire(Fiche(sel: sel.base64EncodedString(), hache: h.base64EncodedString(),
                     iterations: Prive.iterations, echecs: 0, attenteJusqu: 0))
        actif = true
        publierAction()
    }

    /// Checks a code; counts the failures.
    func verifier(_ code: String) -> Bool {
        guard var f = lire(), attente() == 0 else { return false }
        let ok: Bool = {
            guard let sel = Data(base64Encoded: f.sel), let attendu = Data(base64Encoded: f.hache) else { return false }
            return Prive.egales(Prive.deriver(code, sel, f.iterations > 0 ? f.iterations : Prive.iterations), attendu)
        }()
        if ok {
            if f.echecs != 0 {
                f.echecs = 0
                f.attenteJusqu = 0
                ecrire(f)
            }
        } else {
            f.echecs += 1
            if f.echecs >= Prive.essaisLibres {
                let secondes = min(30 << min(f.echecs - Prive.essaisLibres, 7), 3600)
                f.attenteJusqu = Date().timeIntervalSince1970 + Double(secondes)
            }
            ecrire(f)
        }
        return ok
    }

    /// The seconds to wait before the next try (0: allowed).
    func attente() -> Int {
        guard let f = lire() else { return 0 }
        let reste = f.attenteJusqu - Date().timeIntervalSince1970
        return reste > 0 ? Int(reste.rounded(.up)) : 0
    }

    /// Disables the list here: the hash goes, the quick action too, the view closes.
    func desactiver() {
        SecItemDelete(requete() as CFDictionary)
        actif = false
        verrouiller()
        vueOuverte = false
        publierAction()
    }

    func deverrouiller() {
        deverrouille = true
        activite = Date()
    }

    func verrouiller() { deverrouille = false }

    /// A touch in the Private view: the timeout starts again.
    func toucher() { activite = Date() }

    /// More than a minute without a touch.
    var expiree: Bool { deverrouille && Date().timeIntervalSince(activite) >= Prive.delai }

    /// The icon's « Jasette privé » quick action, only while the list is enabled.
    private func publierAction() {
        let actif = actif
        DispatchQueue.main.async {
            UIApplication.shared.shortcutItems = actif
                ? [UIApplicationShortcutItem(type: Prive.actionRapide, localizedTitle: t("Jasette privé"), localizedSubtitle: nil,
                                             icon: UIApplicationShortcutIcon(systemImageName: "lock.fill"), userInfo: nil)]
                : []
        }
    }
}

extension Depot {
    /// The Private view's conversations: inbox and archives, most recent first.
    var listePrivees: [Conv] {
        var vus = Set<String>()
        let tout = convs.values.flatMap { $0 } + archivesServices.values.flatMap { $0 }
        return tout.filter { estPrivee($0.id) && vus.insert($0.id).inserted }.sorted { $0.time > $1.time }
    }
}

/// The icon's quick action (the app launched by it, or already running).
final class DelegueApp: NSObject, UIApplicationDelegate {
    func application(_ application: UIApplication, didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        // The notifications' delegate, before a tap on one can be delivered (Notifs.swift).
        _ = Notifs.partage
        // The APNs token is asked at each launch (it can change; Push.swift).
        if Notifs.partage.actives { Push.partage.inscrire() }
        return true
    }

    func application(_ application: UIApplication, configurationForConnecting session: UISceneSession,
                     options: UIScene.ConnectionOptions) -> UISceneConfiguration {
        if options.shortcutItem?.type == Prive.actionRapide { Prive.partage.vueOuverte = true }
        let c = UISceneConfiguration(name: nil, sessionRole: session.role)
        c.delegateClass = DelegueScene.self
        return c
    }
}

final class DelegueScene: NSObject, UIWindowSceneDelegate {
    func windowScene(_ windowScene: UIWindowScene, performActionFor shortcutItem: UIApplicationShortcutItem,
                     completionHandler: @escaping (Bool) -> Void) {
        let ok = shortcutItem.type == Prive.actionRapide
        if ok { Prive.partage.vueOuverte = true }
        completionHandler(ok)
    }
}
