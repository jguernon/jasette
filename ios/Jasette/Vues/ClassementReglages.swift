// Jasette iOS — Réglages > Conversations, as on Android: keeping archives out
// of the inbox, hiding older conversations (`cacher_apres_jours`) and the
// presence; the Spam folder and the trash (`spam` and `poubelle` marks), each
// its own Réglages section. The marks are shared by the server.

import SwiftUI

/// The steps of `cacher_apres_jours` (Android's CACHER_APRES_JOURS).
let CRANS_CACHER = [0, 7, 15, 30, 60, 90, 182, 365]

/// « Tout afficher », « 7 jours », « 6 mois »…
func nomCacherApres(_ j: Int) -> String {
    switch j {
    case 0: return t("Tout afficher")
    case 182: return t("6 mois")
    case 365: return t("1 an")
    default: return "\(j) \(t("jours"))"
    }
}

/// The Réglages section.
struct SectionClassement: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        Section {
            // Shared marks (PROTOCOLE §5.5), in Android's order: garder_archives, cacher_apres_jours, presence_en_ligne.
            Toggle(isOn: Binding(get: { depot.marques.garderArchives }, set: { depot.choisirGarderArchives($0) })) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(t("Garder les conversations archivées hors de la boîte de réception"))
                    Text(t("Un nouveau message ne les ramène plus dans la boîte de réception."))
                        .font(Theme.police(13)).foregroundStyle(Theme.textePale)
                }
            }
            .disabled(!depot.marquesRecues)
            // A stepped slider, its value on the right (Android's ChoixCacherApres).
            let jours = depot.cacherApresJours
            let indice = CRANS_CACHER.indices.min { abs(CRANS_CACHER[$0] - jours) < abs(CRANS_CACHER[$1] - jours) } ?? 0
            VStack(alignment: .leading, spacing: 6) {
                HStack(alignment: .top) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(t("Cacher les conversations plus anciennes de la boîte de réception"))
                        Text(t("Selon leur dernier message. Les épinglées et les non lues restent ; Favoris, Archives et la recherche les montrent toujours."))
                            .font(Theme.police(13)).foregroundStyle(Theme.textePale)
                    }
                    Spacer(minLength: 12)
                    Text(nomCacherApres(CRANS_CACHER[indice])).font(Theme.police(17, .semibold))
                        .foregroundStyle(jours > 0 ? Theme.accent : Theme.textePale)
                }
                Slider(value: Binding(get: { Double(indice) }, set: {
                    let j = CRANS_CACHER[min(max(Int($0.rounded()), 0), CRANS_CACHER.count - 1)]
                    if j != depot.cacherApresJours { depot.choisirCacherApresJours(j) }
                }), in: 0...Double(CRANS_CACHER.count - 1), step: 1)
            }
            .disabled(!depot.marquesRecues)
            Toggle(isOn: Binding(get: { depot.marques.presenceEnLigne }, set: { depot.choisirPresenceEnLigne($0) })) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(t("Afficher qui est en ligne et qui écrit"))
                    Text(t("Point vert sur les contacts actifs et « … » quand on vous écrit."))
                        .font(Theme.police(13)).foregroundStyle(Theme.textePale)
                }
            }
            .disabled(!depot.marquesRecues)
        }
    }
}

/// Réglages > Spam: the folder, each with « Pas du spam ».
struct SpamView: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        let l = depot.listeSpam
        List {
            if l.isEmpty {
                Text(t("Aucune conversation marquée comme spam. « Marquer comme spam » est dans le menu d'une conversation, sous « Classer… »."))
                    .font(Theme.police(16)).foregroundStyle(Theme.textePale)
                    .listRowBackground(Theme.surface)
            } else {
                Section {
                    ForEach(l) { c in
                        HStack(spacing: 12) {
                            AvatarConv(conv: c, taille: 44)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(depot.nomAffiche(c).isEmpty ? "…" : depot.nomAffiche(c)).font(Theme.police(17, .semibold)).lineLimit(1)
                                let quand = depot.marques.spam[c.id] ?? 0
                                let marque = quand > 0 ? (Langue.partagee.anglais ? "Marked \(heureListe(quand))" : "Marquée \(heureListe(quand))") : ""
                                Text([marque, c.preview].filter { !$0.isEmpty }.joined(separator: " · "))
                                    .font(Theme.police(13)).foregroundStyle(Theme.textePale).lineLimit(1)
                            }
                            Spacer()
                            Button(t("Pas du spam")) { depot.pasSpam(c.id) }
                                .buttonStyle(.borderless)
                                .foregroundStyle(Theme.accent)
                        }
                        .listRowBackground(Theme.surface)
                    }
                } header: {
                    Text(Langue.partagee.anglais ? "\(l.count) conversation(s) · No notifications, out of the inbox"
                         : "\(l.count) conversation(s) · Sans notification, hors de la boîte")
                }
            }
        }
        .scrollContentBackground(.hidden)
        .background(FondTheme().ignoresSafeArea())
        .navigationTitle(t("Spam"))
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// Réglages > Poubelle: the conversations put there by « Supprimer », each with « Remettre »; « Vider ».
struct PoubelleView: View {
    @Environment(Depot.self) private var depot
    @State private var vider = false

    var body: some View {
        let ids = depot.dansLaPoubelle
        let caches = depot.videesCachees
        List {
            if ids.isEmpty {
                Text(t("La poubelle est vide. « Effacer » est dans le menu d'une conversation, ou par un glissement (Réglages > Conversations)."))
                    .font(Theme.police(16)).foregroundStyle(Theme.textePale)
                    .listRowBackground(Theme.surface)
            } else {
                Section {
                    ForEach(ids, id: \.self) { id in
                        let c = depot.conv(id)
                        HStack(spacing: 12) {
                            if let c { AvatarConv(conv: c, taille: 44) }
                            VStack(alignment: .leading, spacing: 2) {
                                Text(c.map { depot.nomAffiche($0).isEmpty ? "…" : depot.nomAffiche($0) } ?? id).font(Theme.police(17, .semibold)).lineLimit(1)
                                let quand = depot.marques.poubelle[id] ?? 0
                                let le = Langue.partagee.anglais ? "Deleted \(heureListe(quand))" : "Effacée \(heureListe(quand))"
                                Text([le, c?.preview ?? ""].filter { !$0.isEmpty }.joined(separator: " · "))
                                    .font(Theme.police(13)).foregroundStyle(Theme.textePale).lineLimit(1)
                            }
                            Spacer()
                            Button(t("Remettre")) { depot.remettre(id) }
                                .buttonStyle(.borderless)
                                .foregroundStyle(Theme.accent)
                        }
                        .listRowBackground(Theme.surface)
                    }
                } header: {
                    Text(t("Rien n'est supprimé chez le service. Une conversation revient si la personne réécrit (pour bloquer pour de bon : Spam)."))
                        .textCase(nil)
                }
            }
            if caches > 0 {
                Text(Langue.partagee.anglais
                     ? "\(caches) conversation(s) already emptied: hidden on every device, until the person writes again."
                     : "\(caches) conversation(s) déjà vidée(s) : cachées sur tous les appareils, jusqu'à ce que la personne réécrive.")
                    .font(Theme.police(13)).foregroundStyle(Theme.textePale)
                    .listRowBackground(Color.clear)
            }
        }
        .scrollContentBackground(.hidden)
        .background(FondTheme().ignoresSafeArea())
        .navigationTitle(t("Poubelle"))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if !ids.isEmpty {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(t("Vider"), role: .destructive) { vider = true }.foregroundStyle(Theme.danger)
                }
            }
        }
        .confirmationDialog(t("Vider la poubelle ?"), isPresented: $vider, titleVisibility: .visible) {
            Button(t("Vider"), role: .destructive) { depot.viderPoubelle() }
            Button(t("Annuler"), role: .cancel) {}
        } message: {
            Text(t("Ces conversations ne seront plus listées ici. Elles reviennent si la personne réécrit. Rien n'est supprimé chez le service."))
        }
    }
}
