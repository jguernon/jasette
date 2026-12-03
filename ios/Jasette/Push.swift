// Jasette iOS — push notifications (APNs), sent by the Jasette server itself
// (PROTOCOLE.md §11). With Réglages > Notifications on, the app asks iOS for
// its APNs device token (registerForRemoteNotifications) and gives it to the
// server after each `{"auth":"ok"}`:
//   {"apns":{"jeton":"<hex>","env":"sandbox"|"production","langue":"fr"|"en"}}
// The server pushes only while this device has no connection open: the app
// announces locally while connected (Notifs.swift), then closes its connection
// at the end of its background grace period (Depot.passerPremierPlan).
// Turned off: `"jeton":""` (once acknowledged) and unregisterForRemoteNotifications.
//
// No token, no frame: the simulator without APNs, or a copy re-signed by
// AltStore / SideStore with a free Apple ID (no `aps-environment`
// entitlement: iOS refuses the registration) keep the local notifications only.

import Foundation
import Observation
import UIKit
import UserNotifications

@MainActor
@Observable
final class Push {
    static let partage = Push()

    enum Etat: Equatable {
        /// Notifications off (or nothing asked yet).
        case inactif
        /// Waiting for iOS's device token.
        case attenteJeton
        /// The token sent, waiting for the server's answer (an old server never answers).
        case attenteServeur
        /// Registered on a server that has an APNs key.
        case actif
        /// Registered, but the server has no APNs key: nothing is sent.
        case serveurSansCle
        /// The server refused the token.
        case refuse(String)
        /// iOS gives no token (no push entitlement in this copy of the app).
        case indisponible(String)
    }

    private(set) var etat: Etat = .inactif

    /// The device token in hexadecimal (iOS gives it again at each launch; it can change).
    private(set) var jeton: String? {
        get { UserDefaults.standard.string(forKey: "apns_jeton") }
        set { UserDefaults.standard.set(newValue, forKey: "apns_jeton") }
    }
    /// Turned off while the server was unreachable: `"jeton":""` still to send.
    private var aRetirer: Bool {
        get { UserDefaults.standard.bool(forKey: "apns_a_retirer") }
        set { UserDefaults.standard.set(newValue, forKey: "apns_a_retirer") }
    }
    /// The token in the last frame sent ("" for a removal).
    @ObservationIgnored private var dernierEnvoye: String?
    /// Depot: send the frame now to the connected servers (a new token, or turned off).
    @ObservationIgnored var surChangement: (() -> Void)?

    private init() {}

    /**
     * APNs' environment for this copy of the app, from the
     * `aps-environment` entitlement of its embedded provisioning profile:
     * `development` (a build signed for development: Xcode,
     * empaqueter-ios.sh appareil) → `sandbox`; `production` (ad hoc) →
     * `production`. No embedded profile: App Store or TestFlight (Apple
     * strips it), so `production`. The simulator: `sandbox`.
     */
    static let environnement: String = {
        #if targetEnvironment(simulator)
        return "sandbox"
        #else
        guard let url = Bundle.main.url(forResource: "embedded", withExtension: "mobileprovision"),
              let d = try? Data(contentsOf: url) else { return "production" }
        // A CMS envelope around an XML plist: the plist is read as is.
        guard let debut = d.range(of: Data("<?xml".utf8)),
              let fin = d.range(of: Data("</plist>".utf8), in: debut.lowerBound..<d.endIndex),
              let p = try? PropertyListSerialization.propertyList(from: d.subdata(in: debut.lowerBound..<fin.upperBound), format: nil) as? [String: Any],
              let droits = p["Entitlements"] as? [String: Any],
              let aps = droits["aps-environment"] as? String else { return "production" }
        return aps == "development" ? "sandbox" : "production"
        #endif
    }()

    /// Notifications turned on (iOS allowed them), or at launch while on: asks iOS for the token.
    func inscrire() {
        aRetirer = false
        if etat == .inactif || jeton == nil { etat = .attenteJeton }
        UIApplication.shared.registerForRemoteNotifications()
    }

    /// Notifications turned off: the server forgets this device, iOS too.
    func desinscrire() {
        let avait = jeton != nil || etat != .inactif
        etat = .inactif
        jeton = nil
        if avait { aRetirer = true }
        surChangement?()
        UIApplication.shared.unregisterForRemoteNotifications()
    }

    /// didRegisterForRemoteNotificationsWithDeviceToken.
    func recu(_ d: Data) {
        guard Notifs.partage.actives else { return }
        let hex = d.map { String(format: "%02x", $0) }.joined()
        let change = hex != jeton
        jeton = hex
        if etat == .attenteJeton || etat.estIndisponible { etat = .attenteServeur }
        // Sent at each connection anyway; now only if it changed or was never sent.
        if change || dernierEnvoye != hex { surChangement?() }
    }

    /// didFailToRegisterForRemoteNotificationsWithError.
    func echec(_ e: Error) {
        guard Notifs.partage.actives else { return }
        jeton = nil
        etat = .indisponible(e.localizedDescription)
    }

    /// The frame to send after `{"auth":"ok"}` (and when the token changes), or nil: nothing to say.
    func trame() -> [String: Any]? {
        let langue = Langue.partagee.anglais ? "en" : "fr"
        if Notifs.partage.actives, let j = jeton {
            dernierEnvoye = j
            if etat != .actif && etat != .serveurSansCle { etat = .attenteServeur }
            return ["jeton": j, "env": Push.environnement, "langue": langue]
        }
        if aRetirer {
            dernierEnvoye = ""
            return ["jeton": "", "env": Push.environnement, "langue": langue]
        }
        return nil
    }

    /// The main server's answer: `{"ok":true,"actif":…}` or `{"ok":false,"erreur":"…"}`.
    func reponse(_ a: [String: Any]) {
        if dernierEnvoye == "" {
            if a.booleen("ok") { aRetirer = false }
            return
        }
        guard Notifs.partage.actives, jeton != nil else { return }
        if a.booleen("ok") {
            etat = a.booleen("actif") ? .actif : .serveurSansCle
        } else {
            let e = a.chaine("erreur")
            etat = .refuse(e.isEmpty ? t("erreur inconnue") : e)
        }
    }

    /// Réglages > Notifications: one line under the switch (nil: nothing to say).
    var texteEtat: String? {
        switch etat {
        case .inactif: return nil
        case .attenteJeton: return t("Notifications même app fermée : en attente d'iOS…")
        case .attenteServeur: return t("Notifications même app fermée : en attente du serveur Jasette (s'il ne répond pas, mettez-le à jour).")
        case .actif: return t("Notifications même app fermée : actives")
        case .serveurSansCle:
            return t("Notifications même app fermée : indisponibles, le serveur Jasette n'a pas de clé APNs (jasette-serveur -apns-cle).")
        case .refuse(let e): return "\(t("Notifications même app fermée : refusées par le serveur Jasette")) (\(e))"
        case .indisponible(let e):
            return "\(t("Notifications même app fermée : indisponibles, cette copie de Jasette n'a pas le droit aux notifications push (AltStore ou SideStore avec un identifiant Apple gratuit, ou simulateur).")) (\(e))"
        }
    }

    /// Green when push works, red when it can't.
    var etatBon: Bool { etat == .actif }
}

private extension Push.Etat {
    var estIndisponible: Bool {
        if case .indisponible = self { return true }
        return false
    }
}

extension DelegueApp {
    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        Task { @MainActor in Push.partage.recu(deviceToken) }
    }

    func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: Error) {
        Task { @MainActor in Push.partage.echec(error) }
    }
}
