// Jasette iOS — the app: a client of the Jasette Server (PROTOCOLE.md).
//
// iOS cannot run the bridges (background, long sessions):
// everything goes through the user's server, like Android or the desktop app in
// client mode. The app connects in the foreground and disconnects when leaving it.

import SwiftUI
import UIKit

@main
struct JasetteApp: App {
    @State private var depot = Depot()
    /// The icon's « Jasette privé » quick action (Prive.swift).
    @UIApplicationDelegateAdaptor(DelegueApp.self) private var delegue
    @Environment(\.scenePhase) private var phase

    var body: some Scene {
        WindowGroup {
            Racine()
                .environment(depot)
                .fullScreenCover(item: $depot.appel) { appel in
                    FenetreAppel(appel: appel).interactiveDismissDisabled()
                }
        }
        .onChange(of: phase, initial: true) { _, p in
            depot.passerPremierPlan(p == .active)
            // The contacts access may have changed in iOS's Settings, the contacts too (nothing is asked).
            if p == .active { ContactsTel.partage.verifier() }
        }
    }
}

struct Racine: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        // Read here: changing the language redraws everything.
        let _ = Langue.partagee.choix
        Group {
            if depot.config == nil {
                JumelageView()
            } else {
                ListeView()
            }
        }
        .alert(t("Supprimer la conversation ?"), isPresented: Binding(
            get: { depot.suppressionService != nil },
            set: { if !$0 { depot.suppressionService = nil } }
        ), presenting: depot.suppressionService) { c in
            Button(t("Supprimer"), role: .destructive) { depot.supprimerSurService(c) }
            Button(t("Annuler"), role: .cancel) {}
        } message: { c in
            Text(Langue.partagee.anglais
                ? "Delete “\(depot.nomAffiche(c))” from your \(c.service.titre) account? This also affects linked devices."
                : "Supprimer « \(depot.nomAffiche(c)) » de ton compte \(c.service.titre) ? Cette action touche aussi tes appareils liés.")
        }
        .background(FondTheme().ignoresSafeArea())
        // Réglages > Apparence (Apparence.swift): light or dark controls, the accent, and EGA's IBM font.
        .preferredColorScheme(Theme.schema)
        .tint(Theme.accent)
        .font(Theme.ega ? .custom(POLICE_IBM, size: 17, relativeTo: .body) : .body)
        .fontDesign(Theme.ega ? .monospaced : .default)
        // The navigation bars' titles (UIKit): IBM in EGA too, for the bars created from now on.
        .onAppear { policeBarres(Theme.ega) }
        .onChange(of: Theme.ega) { _, e in policeBarres(e) }
        // The copies of files sent (videos, voice messages) are erased two days later.
        .task { await Task.detached(priority: .background) { Envoi.menage() }.value }
    }
}

/// The version number shown: « 1.0.1 (306) », as on Android.
var versionAffichee: String {
    let i = Bundle.main.infoDictionary ?? [:]
    let v = i["CFBundleShortVersionString"] as? String ?? "?"
    let b = i["CFBundleVersion"] as? String ?? "?"
    return "\(v) (\(b))"
}

#if DEBUG
/// Tests in the simulator only (never in the .ipa, built in Release):
/// launch arguments `-essaiAdresse 127.0.0.1:47900 -essaiCode 123456`
/// (pairing without user input), `-essaiArret verification` (stop at the
/// confirmation), `-essaiOuvrir <id>` (open a conversation),
/// `-essaiEcran reglages`, `-essaiTexte "…"` (send this text in the open conversation).
enum Essai {
    static func valeur(_ cle: String) -> String? {
        let v = UserDefaults.standard.string(forKey: cle)
        return (v?.isEmpty ?? true) ? nil : v
    }
}
#endif

/// The navigation bars' and segmented controls' font: IBM VGA in EGA, the system's otherwise.
@MainActor func policeBarres(_ ega: Bool) {
    let b = UINavigationBar.appearance()
    let s = UISegmentedControl.appearance()
    if ega, let titre = UIFont(name: POLICE_IBM, size: 18), let grand = UIFont(name: POLICE_IBM, size: 34),
       let petit = UIFont(name: POLICE_IBM, size: 14) {
        b.titleTextAttributes = [.font: titre]
        b.largeTitleTextAttributes = [.font: grand]
        UIBarButtonItem.appearance().setTitleTextAttributes([.font: titre], for: .normal)
        s.setTitleTextAttributes([.font: petit], for: .normal)
    } else {
        b.titleTextAttributes = nil
        b.largeTitleTextAttributes = nil
        UIBarButtonItem.appearance().setTitleTextAttributes(nil, for: .normal)
        s.setTitleTextAttributes(nil, for: .normal)
    }
}
