// Jasette iOS — a conversation's menu (long press in the list or the
// Head), Android's MenuConversation in the desktop's order: Head,
// favorites, pin, automatic grouping (« Ce n'est pas … », « Classer… »),
// spam, archive, then « Supprimer » (into Jasette's trash, never at the
// service). Every change goes through the shared marks (Marques.swift).

import SwiftUI

struct MenuConversation: View {
    @Environment(Depot.self) private var depot
    let conv: Conv
    /// « Marquer comme spam »: the confirmation (with STOP for a one-to-one Google conversation).
    let demanderSpam: (Conv) -> Void
    /// « Mettre en sourdine… »: the durations window.
    var demanderSourdine: (Conv) -> Void = { _ in }
    /// The conversation leaves the current view (archived, private, deleted): the open thread closes.
    var retiree: (String) -> Void = { _ in }
    /// « Mood »: the conversation's Mood sheet (Mood.swift); nil: not offered here.
    var demanderMood: ((Conv) -> Void)?
    /// « Rechercher » / « Médias » in the thread (« recherche », « medias »); nil: not offered here.
    var actionFil: ((String) -> Void)?

    var body: some View {
        let c = conv
        let id = c.id
        let dansHead = depot.estDansHead(id)
        let favori = depot.estFavori(id)
        let epinglee = depot.estEpinglee(id)
        // Not loaded (a marked conversation's card): no archiving nor leaving from here.
        let chargee = depot.conv(id) != nil
        Button {
            depot.poserHead(id, !dansHead)
        } label: {
            Label(dansHead ? t("Retirer du Head") : t("Ajouter au Head"), systemImage: "square.grid.2x2")
        }
        Button {
            depot.poserFavori(id, !favori)
        } label: {
            Label(favori ? t("Retirer des favoris") : t("Ajouter aux favoris"), systemImage: favori ? "star.slash" : "star")
        }
        Button {
            depot.poserEpingle(id, !epinglee)
        } label: {
            Label(epinglee ? t("Désépingler") : t("Épingler en haut"), systemImage: epinglee ? "pin.slash" : "pin")
        }
        // Mute (Sourdine.swift): only silences notifications.
        let muette = depot.estEnSourdine(id)
        Button {
            depot.basculerSourdine([id]) { demanderSourdine(c) }
        } label: {
            Label(depot.texteSourdine([id]), systemImage: muette ? "bell" : "bell.slash")
        }
        Divider()
        // Automatic grouping, corrected by hand (`groupes_auto` mark): offered even
        // without grouping, as on Android.
        if !depot.horsClassement(c) {
            let actuel = depot.groupeAuto(c)
            if let actuel {
                Button {
                    depot.corrigerGroupe(id, "aucun")
                } label: {
                    Label(t(actuel.pasUn), systemImage: "xmark")
                }
            }
            Menu {
                ForEach(GroupeAuto.allCases) { g in
                    Button {
                        depot.corrigerGroupe(id, g.cle)
                    } label: {
                        if g == actuel {
                            Label(t(g.nomLong), systemImage: "checkmark")
                        } else {
                            Text(t(g.nomLong))
                        }
                    }
                }
                Button(t("Ne pas regrouper")) { depot.corrigerGroupe(id, "aucun") }
            } label: {
                Label(actuel != nil ? t("Reclasser…") : t("Classer…"), systemImage: "list.bullet")
            }
        }
        if depot.estSpam(id) {
            Button {
                depot.pasSpam(id)
            } label: {
                Label(t("Ce n'est pas du spam"), systemImage: "checkmark.circle")
            }
        } else {
            Button {
                demanderSpam(c)
            } label: {
                Label(t("Marquer comme spam"), systemImage: "exclamationmark.octagon")
            }
        }
        // Private list: only if it is enabled on this device.
        if Prive.partage.actif {
            let privee = depot.estPrivee(id)
            Button {
                depot.rendrePrivee(id, !privee)
                retiree(id)
            } label: {
                Label(privee ? t("Retirer des privées") : t("Rendre privée"), systemImage: privee ? "lock.open" : "lock")
            }
        }
        // The Mood (bubble colors, thread background, quick emoji).
        if let demanderMood {
            Button { demanderMood(c) } label: { Label(t("Ambiance"), systemImage: "paintpalette") }
        }
        if c.large && c.service.quitteSalons && chargee {
            Button(role: .destructive) {
                depot.quitterSalon(id)
            } label: {
                Label(t("Quitter le salon"), systemImage: "rectangle.portrait.and.arrow.right")
            }
        }
        if let actionFil {
            if chargee { Button { actionFil("auto_clean") } label: { Label("Auto-clean", systemImage: "timer") } }
            Button { actionFil("recherche") } label: { Label(t("Rechercher"), systemImage: "magnifyingglass") }
            Button { actionFil("medias") } label: { Label(t("Médias"), systemImage: "photo.on.rectangle") }
        }
        let archivee = depot.estArchivee(c)
        Button {
            depot.archiver(id, !archivee)
            retiree(id)
        } label: {
            Label(archivee ? t("Désarchiver") : t("Archiver"), systemImage: archivee ? "tray.and.arrow.up" : "archivebox")
        }
        .disabled(!c.peutArchiver || !chargee)
        if !c.peutArchiver {
            Text(t("Archivée par le service : désarchive-la dans son app."))
        }
        Divider()
        if chargee && [.google, .messenger, .instagram].contains(c.service) {
            Button(role: .destructive) { depot.suppressionService = c } label: {
                Label((Langue.partagee.anglais ? "Delete from " : "Supprimer sur ") + c.service.titre + "…", systemImage: "trash")
            }
        }
        Button(role: .destructive) {
            depot.effacer(id)
            retiree(id)
        } label: {
            Label(Langue.partagee.anglais ? "Hide in Jasette" : "Masquer dans Jasette", systemImage: "eye.slash")
        }
    }
}

/// « Marquer comme spam »: the confirmation; STOP only for a one-to-one Google Messages conversation, on its own tap.
struct ConfirmationSpam: ViewModifier {
    @Environment(Depot.self) private var depot
    @Binding var conv: Conv?

    func body(content: Content) -> some View {
        content.confirmationDialog(
            t("Marquer comme spam"),
            isPresented: Binding(get: { conv != nil }, set: { if !$0 { conv = nil } }),
            titleVisibility: .visible, presenting: conv
        ) { c in
            Button(t("Marquer comme spam"), role: .destructive) { depot.marquerSpam(c.id) }
            if c.service == .google && !c.group && !c.large {
                Button(t("Marquer comme spam et envoyer STOP"), role: .destructive) {
                    depot.envoyerStop(c.id)
                    depot.marquerSpam(c.id)
                }
            }
            Button(t("Annuler"), role: .cancel) {}
        } message: { c in
            Text("\(depot.nomAffiche(c))\n\(t("Elle quitte la boîte de réception, ne notifie plus et va dans Réglages > Spam."))")
        }
    }
}

extension View {
    func confirmationSpam(_ conv: Binding<Conv?>) -> some View { modifier(ConfirmationSpam(conv: conv)) }
}

/// A group's avatar: a circle in its color, with its white icon.
struct AvatarGroupe: View {
    let groupe: GroupeAuto
    var taille: CGFloat = 52

    var body: some View {
        Image(systemName: groupe.icone)
            .font(.system(size: taille * 0.42, weight: .semibold))
            .foregroundStyle(.white)
            .frame(width: taille, height: taille)
            .background(Circle().fill(Color(hex: groupe.couleur)))
    }
}
