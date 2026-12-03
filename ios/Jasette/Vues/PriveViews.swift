// Jasette iOS — the Private list's screens (Android's ui/Prive.kt): the
// 6-digit keypad, the « Privées » view (over the list, relocked in the
// background or after 1 minute without a touch) and Réglages > Liste privée.

import SwiftUI
import UIKit

/**
 * The 6-digit code keypad: six dots, keys 0 to 9 and backspace.
 * [verifie]: the code is compared to the set code (the wait after 5 errors applies).
 * [code] receives the 6 digits and returns an error message, or nil.
 */
struct PaveCode: View {
    let titre: String
    let sousTitre: String
    let verifie: Bool
    let annuler: (() -> Void)?
    var messageInitial: String? = nil
    let code: (String) -> String?

    @State private var saisie = ""
    @State private var message: String?
    @State private var attente = 0

    var body: some View {
        VStack(spacing: 0) {
            Spacer()
            Image(systemName: "lock.fill").font(.system(size: 34)).foregroundStyle(Theme.accent)
            Spacer().frame(height: 12)
            Text(titre).font(.system(size: 20, weight: .bold)).foregroundStyle(Theme.texteFort)
            Spacer().frame(height: 6)
            Text(sousTitre).font(.system(size: 14)).foregroundStyle(Theme.textePale).multilineTextAlignment(.center)
            Spacer().frame(height: 20)
            HStack(spacing: 14) {
                ForEach(0..<Prive.chiffres, id: \.self) { i in
                    Circle()
                        .fill(i < saisie.count ? Theme.accent : .clear)
                        .overlay(Circle().stroke(Theme.accent, lineWidth: 2))
                        .frame(width: 14, height: 14)
                }
            }
            Spacer().frame(height: 12)
            Text(verifie && attente > 0 ? "\(t("Trop d'essais : attends")) \(attente) s" : (message ?? ""))
                .font(.system(size: 13)).foregroundStyle(Theme.danger)
                .frame(height: 20)
            Spacer().frame(height: 12)
            ForEach(["123", "456", "789", " 0<"], id: \.self) { r in
                HStack(spacing: 16) {
                    ForEach(Array(r), id: \.self) { ch in touche(ch) }
                }
                .padding(.vertical, 6)
            }
            if let annuler {
                Button(t("Annuler"), action: annuler)
                    .foregroundStyle(Theme.texte)
                    .padding(.top, 10)
            }
            Spacer()
        }
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(FondTheme().ignoresSafeArea())
        .onAppear { message = messageInitial }
        .task(id: verifie) {
            while verifie && !Task.isCancelled {
                attente = Prive.partage.attente()
                try? await Task.sleep(nanoseconds: 1_000_000_000)
            }
        }
    }

    @ViewBuilder private func touche(_ ch: Character) -> some View {
        if ch == " " {
            Color.clear.frame(width: 72, height: 56)
        } else {
            Button {
                if ch == "<" { saisie = String(saisie.dropLast()) } else { chiffre(ch) }
            } label: {
                Text(ch == "<" ? "⌫" : String(ch))
                    .font(.system(size: 22, weight: .semibold))
                    .foregroundStyle(Theme.texteFort)
                    .frame(width: 72, height: 56)
                    .background(Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16))
            }
            .buttonStyle(.plain)
            .accessibilityLabel(ch == "<" ? t("Effacer") : String(ch))
        }
    }

    private func chiffre(_ d: Character) {
        if verifie && attente > 0 { return }
        if saisie.count < Prive.chiffres { saisie.append(d) }
        if saisie.count == Prive.chiffres {
            let s = saisie
            saisie = ""
            message = code(s)
            if verifie { attente = Prive.partage.attente() }
        }
    }
}

/// The « Privées » view, over the list: the keypad, then the private conversations.
struct VuePrivee: View {
    @Environment(Depot.self) private var depot
    @Environment(\.scenePhase) private var phase
    @State private var chemin: [String] = []
    @State private var spam: Conv?
    @State private var sourdine: DemandeSourdine?
    @State private var mood: DemandeMood?

    var body: some View {
        let p = Prive.partage
        Group {
            if !p.actif {
                VStack(spacing: 16) {
                    Text(t("La Liste privée n'est pas activée.")).foregroundStyle(Theme.texteFort)
                    Button(t("Fermer")) { p.vueOuverte = false }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(FondTheme().ignoresSafeArea())
            } else if !p.deverrouille {
                PaveCode(titre: t("Conversations privées"), sousTitre: t("Entre ton code"), verifie: true,
                         annuler: { p.vueOuverte = false }) { c in
                    if p.verifier(c) {
                        p.deverrouiller()
                        return nil
                    }
                    return t("Code incorrect")
                }
            } else {
                liste
            }
        }
        .preferredColorScheme(Theme.schema)
        // Relocks in the background (also hides it from the app switcher) and after a minute without a touch.
        .onChange(of: phase) { _, ph in if ph != .active { p.verrouiller() } }
        .task {
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 1_000_000_000)
                if p.expiree { p.verrouiller() }
            }
        }
        .background(DetecteurTouches { p.toucher() })
    }

    private var liste: some View {
        NavigationStack(path: $chemin) {
            let l = depot.listePrivees
            Group {
                if l.isEmpty {
                    Text(t("Aucune conversation privée : ajoutez-en par le menu d'une conversation."))
                        .font(Theme.police(16)).foregroundStyle(Theme.textePale).multilineTextAlignment(.center)
                        .padding(30)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    List(l) { c in
                        NavigationLink(value: c.id) {
                            LigneConv(conv: c, epinglee: false, sourdine: depot.estEnSourdine(c.id))
                        }
                        .listRowBackground(Theme.liste)
                        .listRowInsets(EdgeInsets(top: 8, leading: 14, bottom: 8, trailing: 14))
                        .listRowSeparatorTint(Theme.traitFin)
                        .contextMenu {
                            MenuConversation(conv: c, demanderSpam: { spam = $0 },
                                             demanderSourdine: { sourdine = DemandeSourdine(ids: [$0.id], nom: depot.nomAffiche($0)) },
                                             demanderMood: { mood = DemandeMood(id: $0.id, nom: depot.nomAffiche($0)) },
                                             actionFil: { a in
                                                 depot.actionFil = (c.id, a)
                                                 chemin = [c.id]
                                             })
                        }
                    }
                    .listStyle(.plain)
                    .scrollContentBackground(.hidden)
                }
            }
            .background(FondTheme(couche: Theme.liste).ignoresSafeArea())
            .navigationTitle(t("Privées"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(Theme.fond, for: .navigationBar)
            .toolbarBackground(.visible, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button(t("Fermer")) {
                        Prive.partage.verrouiller()
                        Prive.partage.vueOuverte = false
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button { Prive.partage.verrouiller() } label: { Image(systemName: "lock.fill") }
                        .accessibilityLabel(t("Verrouiller"))
                }
            }
            .navigationDestination(for: String.self) { id in FilView(convId: id) }
        }
        // One that is no longer private leaves the view.
        .onChange(of: depot.marques.privees) { _, l in chemin.removeAll { !l.contains($0) } }
        .confirmationSpam($spam)
        .fenetreSourdine($sourdine)
        .feuilleMood($mood)
    }
}

/**
 * Every touch on the window, without taking it (a recognizer that never
 * succeeds): the Private view's inactivity timeout starts again.
 */
struct DetecteurTouches: UIViewRepresentable {
    let toucher: () -> Void

    final class Vue: UIView {
        var reconnaisseur: Reconnaisseur?
        override func didMoveToWindow() {
            super.didMoveToWindow()
            if let r = reconnaisseur {
                r.view?.removeGestureRecognizer(r)
                window?.addGestureRecognizer(r)
            }
        }
    }

    final class Reconnaisseur: UIGestureRecognizer, UIGestureRecognizerDelegate {
        var toucher: () -> Void = {}
        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
            toucher()
            state = .failed
        }
        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith o: UIGestureRecognizer) -> Bool { true }
    }

    func makeUIView(context: Context) -> Vue {
        let v = Vue()
        v.isUserInteractionEnabled = false
        let r = Reconnaisseur()
        r.toucher = toucher
        r.cancelsTouchesInView = false
        r.delaysTouchesBegan = false
        r.delaysTouchesEnded = false
        r.delegate = r
        v.reconnaisseur = r
        return v
    }

    func updateUIView(_ v: Vue, context: Context) { v.reconnaisseur?.toucher = toucher }

    static func dismantleUIView(_ v: Vue, coordinator: ()) {
        if let r = v.reconnaisseur { r.view?.removeGestureRecognizer(r) }
    }
}

/// Where the Private list setting stands.
private enum EtapePrive: Identifiable {
    case nouveau, confirmer, ancien, changer, changerConfirmer, desactiver, queFaire, confirmerRemettre
    var id: Self { self }
}

/**
 * Réglages > Liste privée: off by default; enabling it asks for a code
 * (twice); changing the code asks for the old one; disabling it, the code,
 * then (if private ones remain) what to do with them.
 */
struct SectionPrive: View {
    @Environment(Depot.self) private var depot
    /// « Ouvrir les conversations privées »: Réglages closes, then the view opens.
    let ouvrir: () -> Void
    @State private var etape: EtapePrive?
    @State private var premier = ""
    @State private var erreur: String?

    var body: some View {
        let p = Prive.partage
        let n = depot.marques.privees.count
        Section {
            Toggle(isOn: Binding(get: { p.actif }, set: { _ in etape = p.actif ? .desactiver : .nouveau })) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(t("Liste privée"))
                    Text(t("Des conversations cachées partout dans Jasette, qu'on rouvre ici ou par l'appui long sur l'icône de Jasette (« Jasette privé »), avec un code à 6 chiffres. Le code reste sur cet appareil."))
                        .font(Theme.police(13)).foregroundStyle(Theme.textePale)
                }
            }
            if p.actif {
                Button {
                    ouvrir()
                } label: {
                    HStack {
                        Label(t("Conversations privées"), systemImage: "lock.fill")
                        Spacer()
                        Text("\(n)").foregroundStyle(Theme.textePale)
                    }
                }
                Button {
                    etape = .ancien
                } label: {
                    Label(t("Changer le code"), systemImage: "arrow.clockwise")
                }
            }
        } header: {
            Text(t("Liste privée"))
        } footer: {
            Text(!p.actif && n > 0
                 ? "\(n) " + t("conversation(s) rendue(s) privée(s) sur un autre appareil reste(nt) cachée(s) ici. Active la Liste privée pour les voir.")
                 : t("« Rendre privée » apparaît dans le menu d'une conversation. Une conversation privée ne donne aucune notification. La vue se reverrouille en arrière-plan, ou après 1 minute sans toucher l'écran. La liste des privées est partagée par le serveur Jasette ; le code, jamais."))
        }
        .fullScreenCover(isPresented: Binding(get: { etape != nil }, set: { if !$0 { etape = nil } })) {
            if let e = etape {
                ecran(e)
                    .preferredColorScheme(Theme.schema)
                    .environment(depot)
            }
        }
    }

    @ViewBuilder private func ecran(_ e: EtapePrive) -> some View {
        let p = Prive.partage
        switch e {
        case .nouveau, .changer:
            PaveCode(titre: e == .nouveau ? t("Liste privée") : t("Changer le code"), sousTitre: t("Choisis un code à 6 chiffres"),
                     verifie: false, annuler: { etape = nil }, messageInitial: erreur) { c in
                erreur = nil
                premier = c
                etape = e == .nouveau ? .confirmer : .changerConfirmer
                return nil
            }
            .id(e)
        case .confirmer, .changerConfirmer:
            PaveCode(titre: t("Liste privée"), sousTitre: t("Entre le code une 2e fois"), verifie: false, annuler: { etape = nil }) { c in
                if c != premier {
                    erreur = t("Les deux codes diffèrent : recommence.")
                    etape = e == .confirmer ? .nouveau : .changer
                } else {
                    p.poserCode(c)
                    premier = ""
                    etape = nil
                }
                return nil
            }
            .id(e)
        case .ancien:
            PaveCode(titre: t("Changer le code"), sousTitre: t("Entre le code actuel"), verifie: true, annuler: { etape = nil }) { c in
                if p.verifier(c) {
                    etape = .changer
                    return nil
                }
                return t("Code incorrect")
            }
            .id(e)
        case .desactiver:
            PaveCode(titre: t("Désactiver la liste"), sousTitre: t("Entre ton code"), verifie: true, annuler: { etape = nil }) { c in
                guard p.verifier(c) else { return t("Code incorrect") }
                if depot.marques.privees.isEmpty {
                    p.desactiver()
                    etape = nil
                } else {
                    etape = .queFaire
                }
                return nil
            }
            .id(e)
        case .queFaire, .confirmerRemettre:
            VStack(spacing: 14) {
                Image(systemName: "lock.fill").font(.system(size: 34)).foregroundStyle(Theme.accent)
                Text(t("Désactiver la liste")).font(.system(size: 20, weight: .bold)).foregroundStyle(Theme.texteFort)
                Text("\(t("Il reste des conversations privées :")) \(depot.marques.privees.count). \(t("Qu'en fait-on ?"))")
                    .foregroundStyle(Theme.texte).multilineTextAlignment(.center)
                if e == .queFaire {
                    Button(t("Les remettre dans l'app (conseillé)")) { etape = .confirmerRemettre }
                        .buttonStyle(.borderedProminent)
                    Button(t("Les garder cachées")) {
                        p.desactiver()
                        etape = nil
                    }
                    .foregroundStyle(Theme.danger)
                    Text(t("Cachées, elles ne se verront plus avant de réactiver la Liste privée."))
                        .font(Theme.police(13)).foregroundStyle(Theme.textePale).multilineTextAlignment(.center)
                } else {
                    Button(t("Confirmer : elles redeviennent normales")) {
                        depot.remettrePrivees()
                        p.desactiver()
                        etape = nil
                    }
                    .buttonStyle(.borderedProminent)
                }
                Button(t("Annuler")) { etape = nil }.foregroundStyle(Theme.texte)
            }
            .padding(28)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(FondTheme().ignoresSafeArea())
        }
    }
}
