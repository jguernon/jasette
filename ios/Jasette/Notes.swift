// Jasette iOS — « Quoi de neuf ? » (PROTOCOLE.md §5.12, Android's
// Notes.kt): my note on each service (`note_moi`), the result of a
// publication (`note_result`), the contacts' Instagram notes (`notes`);
// and the photos chosen here (the card's pencil, a group's photo, my
// avatar): cropped to a centered square, 512 px at most, JPEG.

import CryptoKit
import Foundation
import UIKit

/// My note on a service (`note_moi`).
struct NoteMoi: Equatable {
    let text: String
    let time: Int64
    let expires: Int64
    let source: String

    func active(_ maintenant: Int64) -> Bool { !text.isEmpty && (expires == 0 || expires > maintenant) }
}

/// An Instagram contact's note (`notes`).
struct NoteContact: Equatable {
    let conv: String
    let text: String
    let time: Int64
}

/// A publication's result: in progress, ✓ (no error), or the error.
struct ResultatNote: Equatable {
    let enCours: Bool
    var erreur: String?
}

/// A member of a group's mosaic (`avatars_groupe`): name, colour, photo (nil: initials).
struct MembreMosaique: Equatable {
    let nom: String
    let couleur: String
    let photo: String?
}

enum Notes {
    /// The services that have a note or a status, and their limit (code points).
    static let limites: [Service: Int] = [.instagram: 60, .messenger: 60, .whatsapp: 139, .telegram: 70, .bluesky: 256, .discord: 128]

    static func longueur(_ s: String) -> Int { s.unicodeScalars.count }

    /// Cut to [max] code points, with « … » (like the bridges count).
    static func tronquer(_ s: String, _ max: Int) -> String {
        let u = Array(s.unicodeScalars)
        if u.count <= max { return s }
        if max <= 1 { return "…" }
        var r = String(String.UnicodeScalarView(u.prefix(max - 1)))
        while r.last?.isWhitespace == true { r.removeLast() }
        return r + "…"
    }

    /// The `notes_services` selection after tapping [cle] (never empty).
    static func basculer(_ actuel: [String], _ cle: String, _ compatibles: [String]) -> [String] {
        let base = actuel == ["tout"] ? compatibles : actuel
        let n = base.contains(cle) ? base.filter { $0 != cle } : base + [cle]
        return n.isEmpty ? actuel : n
    }
}

extension Depot {
    /// A `note_moi`, `note_result` or `notes` event (ids already prefixed).
    func recevoirNote(_ v: [String: Any], _ s: Service) {
        switch v.chaine("ev") {
        case "note_moi":
            notesMoi[s] = NoteMoi(text: v.chaine("text"), time: v.entier("time"), expires: v.entier("expires"),
                                  source: v.chaine("source").isEmpty ? "main" : v.chaine("source"))
        case "note_result":
            // Only the result of our own publication (`req`).
            let req = v.chaine("req")
            guard !req.isEmpty, attentesNotes[s] == req else { return }
            attentesNotes[s] = nil
            resultatsNotes[s] = v.booleen("ok") ? ResultatNote(enCours: false)
                : ResultatNote(enCours: false, erreur: v.chaine("error").isEmpty ? t("La publication a échoué.") : v.chaine("error"))
        case "notes":
            guard s == .instagram, marques.notesContacts else { return }
            var n: [String: NoteContact] = [:]
            for o in v.objets("items") where !o.chaine("conv").isEmpty && !o.chaine("text").isEmpty {
                n[o.chaine("conv")] = NoteContact(conv: o.chaine("conv"), text: o.chaine("text"), time: o.entier("time"))
            }
            notesContacts = n
        default:
            break
        }
    }

    /// A service no longer paired (or moved to another server): its photo and notes go.
    func oublierMoi(_ s: Service) {
        avatarsMoi[s] = nil
        notesMoi[s] = nil
        resultatsNotes[s] = nil
        attentesNotes[s] = nil
        if s == .instagram { notesContacts = [:] }
    }

    /// `notes_list` to the Instagram bridge (Android's Notes.demanderListe), at most every 15 minutes, if the setting is on.
    func demanderNotesContacts(force: Bool = false) {
        guard marques.notesContacts, etats[Service.instagram.cle] == "ready" else { return }
        let maintenant = maintenantMs()
        guard force || maintenant - derniereListeNotes >= 15 * 60_000 else { return }
        derniereListeNotes = maintenant
        commande(.instagram, ["cmd": "notes_list"])
    }

    /// A contact's note (the card's thought bubble), if `notes_contacts` is on.
    func noteDe(_ conv: String) -> NoteContact? { marques.notesContacts ? notesContacts[conv] : nil }

    /// The compatible services, offered and ready, in the app's order.
    var servicesNotesCompatibles: [Service] {
        servicesMontres.filter { Notes.limites[$0] != nil && etats[$0.cle] == "ready" && $0.accepte("note_set") }
    }

    /// The chosen services (`notes_services`) among the ready compatible ones.
    var servicesNotesChoisis: [Service] {
        let sel = marques.notesServices
        return servicesNotesCompatibles.filter { sel == ["tout"] || sel.contains($0.cle) }
    }

    /// My current note: the most recent active one.
    var noteActuelle: NoteMoi? {
        let m = maintenantMs()
        return notesMoi.values.filter { $0.active(m) }.max { $0.time < $1.time }
    }

    /// « Publier »: one `note_set` per chosen service, once. Returns false if nothing was sent.
    @discardableResult
    func publierNote(_ texte: String) -> Bool {
        let t = texte.trimmingCharacters(in: .whitespacesAndNewlines)
        let cibles = servicesNotesChoisis
        guard !t.isEmpty, !cibles.isEmpty else { return false }
        for s in cibles {
            guard let lim = Notes.limites[s] else { continue }
            seqNotes += 1
            let req = "n\(maintenantMs())-\(seqNotes)"
            var cmd: [String: Any] = ["cmd": "note_set", "text": Notes.tronquer(t, lim), "source": "main", "req": req]
            if s == .instagram { cmd["audience"] = audienceNotes }
            attentesNotes[s] = req
            resultatsNotes[s] = ResultatNote(enCours: true)
            commande(s, cmd)
        }
        return true
    }

    /// « Effacer »: `note_clear` to the services that have a note (otherwise the chosen ones).
    func effacerNote() {
        let m = maintenantMs()
        let avec = servicesNotesCompatibles.filter { notesMoi[$0]?.active(m) == true }
        for s in avec.isEmpty ? servicesNotesChoisis : avec {
            seqNotes += 1
            let req = "n\(maintenantMs())-\(seqNotes)"
            attentesNotes[s] = req
            resultatsNotes[s] = ResultatNote(enCours: true)
            commande(s, ["cmd": "note_clear", "req": req])
        }
    }

    /// The « Moi » screen closes: the finished results are forgotten.
    func oublierResultatsNotes() {
        resultatsNotes = resultatsNotes.filter { $0.value.enCours }
    }

    /// « Publier sur : » (`notes_services` mark).
    func choisirNotesServices(_ l: [String]) {
        let n = servicesNotes(l)
        guard n != marques.notesServices else { return }
        changerMarques([.notesServices]) { $0.notesServices = n }
    }

    // MARK: - Photos chosen here

    /**
     * The group card's « Changer la photo »: the service's own
     * (`set_group_photo`, for everyone) when its bridge can, otherwise one
     * Jasette keeps (`contacts_perso` under the group's id, photo only).
     * Returns the text to show.
     */
    func changerPhotoGroupe(_ c: Conv, _ jpeg: Data) async -> String {
        let nom = PhotoCarree.nom(jpeg)
        if PhotoCarree.servicesGroupe.contains(c.service) {
            guard let chemin = try? await televerser(jpeg, nom: nom, vers: c.service) else {
                return t("La photo du groupe n'a pas pu être envoyée")
            }
            commande(c.service, ["cmd": "set_group_photo", "conv": c.id, "photo": chemin])
            return t("Photo du groupe envoyée")
        }
        guard let chemin = try? await televerser(jpeg, nom: nom, garder: "contact") else {
            return t("La photo du groupe n'a pas pu être envoyée")
        }
        poserPhotoLocaleGroupe(c.id, chemin)
        return t("Photo gardée dans Jasette")
    }

    /// « Choisir une image… » (my avatar): kept in the app's files, then chosen.
    func choisirAvatarFichier(_ jpeg: Data) {
        let dossier = PhotoCarree.dossier
        let nom = "avatar-\(maintenantMs()).jpg"
        guard (try? jpeg.write(to: dossier.appendingPathComponent(nom))) != nil else { return }
        if let ancien = avatarFichier, ancien != nom { try? FileManager.default.removeItem(at: dossier.appendingPathComponent(ancien)) }
        avatarFichier = nom
        avatarSource = "fichier"
    }

    /// My avatar's photo according to the choice: a server path, or a local file (« fichier »).
    func photoMoi(_ source: String) -> (distant: String?, local: URL?) {
        switch source {
        case "fichier":
            guard let f = avatarFichier else { return (nil, nil) }
            let u = PhotoCarree.dossier.appendingPathComponent(f)
            return (nil, FileManager.default.fileExists(atPath: u.path) ? u : nil)
        case "initiale", "":
            return (nil, nil)
        default:
            return (Service(rawValue: source).flatMap { avatarsMoi[$0] }, nil)
        }
    }

    /// My initial: from a connected account's name.
    var initialeMoi: String? {
        for s in [Service.messenger, .instagram, .google] + Service.allCases {
            if let n = comptes[s.cle], let c = n.first(where: \.isLetter) { return String(c).uppercased() }
        }
        return nil
    }
}

/// A chosen image made square: upright, center-cropped, 512 px at most, JPEG (Android's recadrerPhotoPerso).
enum PhotoCarree {
    /// The services whose bridge changes a group's photo (`set_group_photo`, §5.6 ter).
    static let servicesGroupe: Set<Service> = [.whatsapp, .telegram, .signal, .discord, .messenger]

    static func jpeg(_ donnees: Data) -> Data? {
        guard let image = UIImage(data: donnees), image.size.width > 0, image.size.height > 0 else { return nil }
        // UIImage's size already accounts for the EXIF orientation; drawing makes it upright.
        let cote = min(image.size.width * image.scale, image.size.height * image.scale)
        let cible = min(512, cote)
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        let r = UIGraphicsImageRenderer(size: CGSize(width: cible, height: cible), format: format)
        let carre = r.image { _ in
            let echelle = cible / cote
            let l = image.size.width * image.scale * echelle
            let h = image.size.height * image.scale * echelle
            image.draw(in: CGRect(x: (cible - l) / 2, y: (cible - h) / 2, width: l, height: h))
        }
        return carre.jpegData(compressionQuality: 0.88)
    }

    /// A file name from the content (32 hex of SHA-256).
    static func nom(_ d: Data) -> String { String(hex(SHA256.hash(data: d)).prefix(32)) + ".jpg" }

    /// The app's own files (my avatar).
    static var dossier: URL {
        let u = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        try? FileManager.default.createDirectory(at: u, withIntermediateDirectories: true)
        return u
    }
}
