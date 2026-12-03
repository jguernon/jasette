// Jasette iOS — the phone's contacts (the Contacts framework), like Android's
// Contacts.kt and ContactsUi.kt: read on the device and kept in memory, never
// sent to the server nor to the services (only the number chosen in « Nouveau
// message » goes out, in Google Messages' `new`, as on Android). The access is
// asked only when the user taps « Accès aux contacts » (Nouveau message,
// Réglages), after Android's short explanation. Used for:
//  - « Nouveau message »: the matching contacts (« Contact · numéro ») for Google Messages;
//  - a person's card: « Nom d'un contact du téléphone qui a ce numéro » suggestions;
//  - automatic grouping: a number in the contacts is a contact, never classified.

import Contacts
import SwiftUI
import UIKit

/// A phone contact's number.
struct NumeroTel {
    /// As written in the address book (for display).
    let brut: String
    /// Digits only.
    let chiffres: String
    /// The last 10 digits: the key for North America.
    let cle: String
    let mobile: Bool
}

/// A phone contact: name, numbers, small photo.
struct ContactTel {
    let nom: String
    let numeros: [NumeroTel]
    let photo: Data?
}

/// A person found among the phone's contacts (one row per number).
struct ContactTrouve: Identifiable {
    let nom: String
    /// The displayed number (« Contact · numéro »).
    let numero: String
    /// The number sent in Google Messages' `new` command.
    let envoi: String
    let cle: String
    let photo: Data?
    var id: String { cle }
}

@MainActor
@Observable
final class ContactsTel {
    static let partage = ContactsTel()

    /// Is access granted (all or some contacts)?
    private(set) var permis = false
    /// The system refused (the user said no, or a restriction).
    private(set) var refusee = false
    /// Never asked yet: « Accès aux contacts » can be offered.
    private(set) var aDemander = false
    /// All contacts, sorted by name.
    private(set) var liste: [ContactTel] = []
    /// Contacts by number key (last 10 digits).
    @ObservationIgnored private var parCle: [String: [ContactTel]] = [:]
    /// Contacts by folded name (no accents or case).
    @ObservationIgnored private var parNom: [String: [ContactTel]] = [:]
    @ObservationIgnored private var chargement: Task<Void, Never>?
    /// Réglages > Apparence (Android's ChoixContacts), on this device.
    private(set) var prefPhotos: Bool
    private(set) var prefMeta: Bool

    private init() {
        prefPhotos = UserDefaults.standard.object(forKey: "contacts_photos") as? Bool ?? true
        prefMeta = UserDefaults.standard.bool(forKey: "contacts_meta")
        verifier()
    }

    /// « Utiliser les photos de mes contacts »: on by default once access is granted.
    var photosActives: Bool { permis && prefPhotos }
    /// « Aussi pour Messenger et Instagram (par le nom) »: off by default.
    var metaActives: Bool { photosActives && prefMeta }

    func choisirPhotos(_ oui: Bool) {
        prefPhotos = oui
        UserDefaults.standard.set(oui, forKey: "contacts_photos")
    }

    func choisirMeta(_ oui: Bool) {
        prefMeta = oui
        UserDefaults.standard.set(oui, forKey: "contacts_meta")
    }

    /**
     * The contact photo to show for [conv], or nil (the usual avatar is kept), like
     * Android's photoPour: Google one-to-one by number (last 10 digits); the other
     * services by exact name (no accents or case), if a single contact has it.
     */
    func photoPour(_ conv: Conv) -> Data? {
        guard photosActives, !conv.group, !liste.isEmpty else { return nil }
        if conv.service == .google {
            let numero = conv.number.isEmpty ? (conv.members.count == 1 && estNumero(conv.members[0]) ? conv.members[0] : "") : conv.number
            let k = ContactsTel.cleDe(numero)
            return k.isEmpty ? nil : parCle[k]?.first { $0.photo != nil }?.photo
        }
        guard metaActives else { return nil }
        let p = plier(conv.name).trimmingCharacters(in: .whitespaces)
        guard !p.isEmpty, let l = parNom[p], l.count == 1 else { return nil }
        return l[0].photo
    }

    /// Rereads the authorization (at startup and each return to the foreground); loads if allowed. Asks nothing.
    func verifier() {
        let s = CNContactStore.authorizationStatus(for: .contacts)
        var ok = s == .authorized
        if #available(iOS 18.0, *), s == .limited { ok = true }
        refusee = s == .denied || s == .restricted
        aDemander = s == .notDetermined
        let avant = permis
        permis = ok
        if !ok {
            chargement?.cancel()
            liste = []
            parCle = [:]
            parNom = [:]
        } else if !avant || liste.isEmpty {
            recharger()
        }
    }

    /// The system dialog, only after a tap on « Continuer ».
    func demander() async -> Bool {
        _ = try? await CNContactStore().requestAccess(for: .contacts)
        verifier()
        return permis
    }

    /// Reads the address book off the main thread.
    func recharger() {
        chargement?.cancel()
        chargement = Task {
            let lus = await Task.detached(priority: .utility) { ContactsTel.lire() }.value
            guard !Task.isCancelled, let lus else { return }
            var cles: [String: [ContactTel]] = [:]
            for c in lus {
                var vues = Set<String>()
                for n in c.numeros where vues.insert(n.cle).inserted { cles[n.cle, default: []].append(c) }
            }
            var noms: [String: [ContactTel]] = [:]
            for c in lus { noms[plier(c.nom).trimmingCharacters(in: .whitespaces), default: []].append(c) }
            liste = lus
            parCle = cles
            parNom = noms
        }
    }

    private nonisolated static func lire() -> [ContactTel]? {
        let cles: [CNKeyDescriptor] = [
            CNContactFormatter.descriptorForRequiredKeys(for: .fullName),
            CNContactPhoneNumbersKey as CNKeyDescriptor,
            CNContactThumbnailImageDataKey as CNKeyDescriptor,
        ]
        let r = CNContactFetchRequest(keysToFetch: cles)
        r.sortOrder = .userDefault
        var l: [ContactTel] = []
        do {
            try CNContactStore().enumerateContacts(with: r) { c, _ in
                let nom = (CNContactFormatter.string(from: c, style: .fullName) ?? "").trimmingCharacters(in: .whitespaces)
                guard !nom.isEmpty else { return }
                var vus = Set<String>()
                let numeros: [NumeroTel] = c.phoneNumbers.compactMap { v in
                    let brut = v.value.stringValue.trimmingCharacters(in: .whitespaces)
                    let ch = chiffres(brut)
                    guard ch.count >= 3, vus.insert(ch).inserted else { return nil }
                    let mobile = v.label == CNLabelPhoneNumberMobile || v.label == CNLabelPhoneNumberiPhone
                    return NumeroTel(brut: brut, chiffres: ch, cle: cle(ch), mobile: mobile)
                }
                l.append(ContactTel(nom: nom, numeros: numeros, photo: c.thumbnailImageData))
            }
        } catch {
            // Access withdrawn meanwhile: nothing personal in the log.
            return nil
        }
        return l
    }

    /// Digits only.
    nonisolated static func chiffres(_ s: String) -> String { s.filter { $0 >= "0" && $0 <= "9" } }

    /// A number's key: its last 10 digits (North America), otherwise all.
    nonisolated static func cle(_ chiffres: String) -> String { chiffres.count > 10 ? String(chiffres.suffix(10)) : chiffres }

    /// The key of a number written any which way; empty if there aren't enough digits.
    nonisolated static func cleDe(_ numero: String) -> String {
        let c = chiffres(numero)
        return c.count < 7 ? "" : cle(c)
    }

    /// Is [numero] in the phone's contacts (by its last 10 digits)?
    func connu(_ numero: String) -> Bool {
        let k = ContactsTel.cleDe(numero)
        return !k.isEmpty && parCle[k] != nil
    }

    /// (name, E.164 number) of the contacts: the card's « same person » suggestions.
    var nomsNumeros: [(String, String)] {
        liste.flatMap { c in c.numeros.compactMap { n in e164(n.brut).map { (c.nom, $0) } } }
    }

    /**
     * The contacts matching [texte] (name without accents, or number): one row
     * per mobile number, otherwise the first; no duplicate numbers.
     */
    func chercher(_ texte: String, max: Int = 8) -> [ContactTrouve] {
        guard permis else { return [] }
        let brut = texte.trimmingCharacters(in: .whitespaces)
        let q = plier(brut)
        guard q.count >= 2 else { return [] }
        let parNumero = estNumero(brut)
        let qChiffres = ContactsTel.chiffres(brut)
        var vus = Set<String>()
        var sortie: [ContactTrouve] = []
        for c in liste where !c.numeros.isEmpty {
            let rangs: [NumeroTel]
            if parNumero && qChiffres.count >= 3 {
                rangs = c.numeros.filter { $0.chiffres.contains(qChiffres) }
            } else if plier(c.nom).contains(q) {
                let m = c.numeros.filter(\.mobile)
                rangs = m.isEmpty ? [c.numeros[0]] : m
            } else {
                rangs = []
            }
            for n in rangs where vus.insert(n.cle).inserted {
                sortie.append(ContactTrouve(nom: c.nom, numero: n.brut, envoi: e164(n.brut) ?? n.brut, cle: n.cle, photo: c.photo))
                if sortie.count >= max { return sortie }
            }
        }
        return sortie
    }
}

/**
 * « Accès aux contacts »: a row that explains, then asks (Android's
 * rememberDemandeContacts); refused: « Accès aux contacts refusé » and
 * « Paramètres ». Nothing when access is already granted.
 */
struct LigneAccesContacts: View {
    @State private var expliquer = false
    private var ct: ContactsTel { ContactsTel.partage }

    var body: some View {
        if ct.refusee {
            HStack(spacing: 10) {
                Circle().fill(Theme.danger).frame(width: 8, height: 8)
                Text(t("Accès aux contacts refusé")).font(Theme.police(15)).foregroundStyle(Theme.texteFort)
                Spacer(minLength: 0)
                Button(t("Paramètres")) {
                    if let u = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(u) }
                }
                .foregroundStyle(Theme.accent)
            }
        } else if ct.aDemander {
            Button { expliquer = true } label: {
                HStack(spacing: 10) {
                    Image(systemName: "person.crop.circle.badge.plus").font(.system(size: 20)).foregroundStyle(Theme.accent)
                    Text(t("Accès aux contacts")).foregroundStyle(Theme.texteFort)
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .alert(t("Accès aux contacts"), isPresented: $expliquer) {
                Button(t("Continuer")) { Task { _ = await ct.demander() } }
                Button(t("Plus tard"), role: .cancel) {}
            } message: {
                Text(t("Jasette peut montrer les photos de tes contacts et les proposer dans « Nouveau message ». Tes contacts restent sur ce téléphone : ils ne sont jamais envoyés au serveur ni aux services."))
            }
        }
    }
}

/// A phone contact's photo, round, with the Google Messages badge (the logo alone without a photo), like Android's PhotoContact.
struct PhotoContact: View {
    let photo: Data?
    var taille: CGFloat = 42

    var body: some View {
        if let photo, let ui = UIImage(data: photo) {
            Image(uiImage: ui).resizable().scaledToFill()
                .frame(width: taille, height: taille)
                .clipShape(Circle())
                .overlay(alignment: .bottomTrailing) {
                    Image(Service.google.logo).resizable()
                        .frame(width: taille * 0.36, height: taille * 0.36)
                        .clipShape(RoundedRectangle(cornerRadius: taille * 0.09))
                        .overlay(RoundedRectangle(cornerRadius: taille * 0.09).stroke(Theme.fond, lineWidth: 2))
                }
        } else {
            Image(Service.google.logo).resizable().frame(width: taille, height: taille)
                .clipShape(RoundedRectangle(cornerRadius: taille * 0.26))
        }
    }
}
