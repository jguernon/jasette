// Jasette iOS — the small shared pieces: avatar, server image, times.

import SwiftUI
import UIKit

/// The already decoded images (small copies), in memory.
final class CacheImages: @unchecked Sendable {
    static let partage = CacheImages()
    private let c = NSCache<NSString, UIImage>()

    func oublierPhoto(_ url: URL) {
        for taille in [384, 2048] { c.removeObject(forKey: "\(url.path)#\(taille)" as NSString) }
    }

    func image(_ url: URL, cote: CGFloat) -> UIImage? {
        let cle = "\(url.path)#\(Int(cote))" as NSString
        if let i = c.object(forKey: cle) { return i }
        guard let brute = UIImage(contentsOfFile: url.path) else { return nil }
        let echelle = UIScreen.main.scale
        let max = cote * echelle
        var i = brute
        if brute.size.width * brute.scale > max || brute.size.height * brute.scale > max {
            let r = min(max / (brute.size.width * brute.scale), max / (brute.size.height * brute.scale))
            let taille = CGSize(width: brute.size.width * brute.scale * r, height: brute.size.height * brute.scale * r)
            i = brute.preparingThumbnail(of: taille) ?? brute
        }
        c.setObject(i, forKey: cle)
        return i
    }
}

/// An image from the server (absolute server path), copied into the local cache.
struct ImageDistante<Repli: View>: View {
    @Environment(Depot.self) private var depot
    let chemin: String?
    var cote: CGFloat = 96
    var remplir = true
    @ViewBuilder var repli: () -> Repli
    @State private var image: UIImage?

    var body: some View {
        Group {
            if let image {
                Image(uiImage: image).resizable().aspectRatio(contentMode: remplir ? .fill : .fit)
            } else {
                repli()
            }
        }
        .task(id: chemin) {
            image = nil
            guard let chemin, let url = await depot.fichierLocal(chemin) else { return }
            let c = cote
            image = await Task.detached { CacheImages.partage.image(url, cote: c) }.value
        }
    }
}

/// A conversation's avatar: its photo, otherwise its initials; the service logo in the corner.
/// « Expérimental », next to Snapchat's name: dark on yellow.
struct BadgeExperimental: View {
    var body: some View {
        Text(t("Expérimental"))
            .font(.system(size: 10, weight: .bold))
            .foregroundStyle(Color(red: 0.1, green: 0.1, blue: 0.1))
            .padding(.horizontal, 6).padding(.vertical, 1)
            .background(Color(red: 1, green: 0.988, blue: 0), in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 6))
            .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 6).stroke(Color(red: 0.1, green: 0.1, blue: 0.1), lineWidth: 1))
    }
}

struct AvatarConv: View {
    @Environment(Depot.self) private var depot
    let conv: Conv
    var taille: CGFloat = 52
    var logo = true
    /// The ✨ of a near deadline (§10 bis), top right (list, Head, the thread's header).
    var etincelle = false
    /// Its own photo and name only (a person card's lines), not the ones chosen by hand or its person's.
    var propre = false
    /// The « active story » ring (§5.15) around a contact's avatar.
    var story = false
    /// Tapping the ring opens the story (otherwise the ring only shows; the row's tap and long press stay).
    var ouvrirStory = false
    /// The person's conversations where to look for the story (card); nil: those of [conv].
    var storyIds: [String]?
    /// The green « online » dot (§5.10), bottom left, on a ring of [fondPoint].
    var presence = false
    var fondPoint: Color = Theme.liste
    /// Grayed: a marked conversation whose service is disconnected (Absentes.swift).
    var grise = false
    /// Stacked row (Empiler.swift): how many fake cards behind the service logo (4 at most).
    var pile = 0

    var body: some View {
        let laStory: Story? = !story || conv.group ? nil
            : storyIds.map { depot.premiereStory($0) } ?? depot.storyPour(conv, propre: propre)
        // With a ring: the photo shrinks inside (ring, then a small gap), the outer size does not change.
        let anneau = min(max(taille * 0.05, 1.5), 3.5)
        let espace = min(max(taille * 0.04, 1.5), 3)
        let dedans = laStory != nil ? taille - (anneau + espace) * 2 : taille
        ZStack {
            if let s = laStory { CercleStory(instagram: s.instagram, taille: taille, anneau: anneau) }
            photo(dedans)
                .frame(width: dedans, height: dedans)
                .saturation(grise ? 0 : 1)
                .opacity(grise ? 0.7 : 1)
        }
        .frame(width: taille, height: taille)
        .contentShape(FormeAvatar(taille: taille))
        .modifier(ToucherStory(story: ouvrirStory ? laStory : nil))
        .overlay(alignment: .bottomLeading) {
            if presence, depot.presenceDe(conv)?.online == true {
                PointPresence(taille: taille, fond: fondPoint)
            }
        }
        .overlay(alignment: .bottomTrailing) {
            if logo {
                let b = taille * 0.38
                let coin = Theme.carre ? 0 : taille * 0.11
                // The fake stack: plain cards behind the logo towards the left,
                // their face light and their ring the list's color, the oldest drawn first.
                ForEach(Array(stride(from: pile, through: 1, by: -1)), id: \.self) { i in
                    RoundedRectangle(cornerRadius: coin)
                        .fill(Theme.schema == .light ? Color(red: 0.82, green: 0.82, blue: 0.84) : Color(red: 0.56, green: 0.56, blue: 0.58))
                        .frame(width: b, height: b)
                        .overlay(RoundedRectangle(cornerRadius: coin).stroke(Theme.liste, lineWidth: 2))
                        .offset(x: 3 - (b * 0.22).rounded() * CGFloat(i), y: 3)
                }
                Image(conv.logoMarque)
                    .resizable()
                    .frame(width: taille * 0.38, height: taille * 0.38)
                    .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : taille * 0.11))
                    .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : taille * 0.11).stroke(Theme.liste, lineWidth: 2))
                    .offset(x: 3, y: 3)
            }
        }
        .overlay(alignment: .topTrailing) {
            if etincelle, let retard = depot.etincelle(conv.id) {
                // White sparkles on a blue disc (red when the deadline is past), same rim as the service logo.
                Image(systemName: "sparkles")
                    .font(.system(size: taille * 0.2, weight: .semibold))
                    .foregroundStyle(.white)
                    .frame(width: taille * 0.38, height: taille * 0.38)
                    .background(Circle().fill(retard ? Theme.danger : Theme.accent))
                    .overlay(Circle().stroke(Theme.liste, lineWidth: 2))
                    .offset(x: 3, y: -3)
                    .accessibilityLabel(t(retard ? "Échéance passée" : "Échéance proche"))
            }
        }
    }

    /// The photo, the group's mosaic, or the initials, in the theme's frame.
    @ViewBuilder private func photo(_ cote: CGFloat) -> some View {
        let photo = depot.photoAffichee(conv, propre: propre)
        let nom = propre ? conv.name : depot.nomAffiche(conv)
        let forme = FormeAvatar(taille: cote)
        // Another assistant has no photo: its mark is the profile.
        if let ia = iaAutre(conv.id), photo == nil {
            Image(ia.logo).resizable().scaledToFit()
                .frame(width: cote, height: cote)
                .clipShape(forme)
                .cadreAvatar(cote)
        } else if photo == nil, conv.group, let m = depot.mosaiques[conv.id], !m.isEmpty {
            Mosaique(membres: m, taille: cote)
        } else if !propre, let d = ContactsTel.partage.photoPour(conv), let ui = UIImage(data: d) {
            // Réglages > Apparence: « Utiliser les photos de mes contacts ».
            Image(uiImage: ui).resizable().scaledToFill()
                .frame(width: cote, height: cote)
                .clipped()
                .clipShape(forme)
                .cadreAvatar(cote)
        } else {
            ImageDistante(chemin: photo, cote: cote) {
                ZStack {
                    forme.fill(grise ? Color(hex: 0x6e6e73) : Color(texte: conv.color) ?? Theme.avatarDefaut)
                    // A very light colour (Snapchat's yellow): dark letters, readable.
                    let encre: Color = Snapchat.couleurClaire(conv.color) ? Color(red: 0.1, green: 0.1, blue: 0.1) : .white
                    if conv.group {  // A group without a photo: the icon, never initials (as on Android).
                        Image(systemName: "person.2.fill").foregroundStyle(encre).font(.system(size: cote * 0.38))
                    } else if initiales(nom).isEmpty {
                        Image(systemName: "person.fill").foregroundStyle(encre).font(.system(size: cote * 0.42))
                    } else {
                        Text(initiales(nom))
                            .font(Theme.police(cote * 0.38, .semibold))
                            .foregroundStyle(encre)
                    }
                }
            }
            // The square frame first, then the clip: a portrait or landscape photo is cropped at the center
            // (Android's ContentScale.Crop), never stretched into an oval.
            .frame(width: cote, height: cote)
            .clipped()
            .clipShape(forme)
            .cadreAvatar(cote)
        }
    }
}

/// Tapping a story's ring opens it (§5.15); without a story, the row's own tap is untouched.
private struct ToucherStory: ViewModifier {
    @Environment(Depot.self) private var depot
    let story: Story?

    func body(content: Content) -> some View {
        if let s = story {
            content
                .highPriorityGesture(TapGesture().onEnded { depot.ouvrirStory(s) })
                .accessibilityAction(named: Text(t("Voir la story"))) { depot.ouvrirStory(s) }
        } else {
            content
        }
    }
}

/// A group's mosaic (Android's Mosaique): two diagonally, three in a triangle, four in a grid.
struct Mosaique: View {
    let membres: [MembreMosaique]
    let taille: CGFloat

    var body: some View {
        let n = min(membres.count, 4)
        let d: CGFloat = n <= 1 ? 1 : n == 2 ? 0.66 : n == 3 ? 0.54 : 0.5
        let places: [(CGFloat, CGFloat)] = switch n {
        case 0, 1: [(0, 0)]
        case 2: [(0, 0), (1 - d, 1 - d)]
        case 3: [((1 - d) / 2, 0), (0, 1 - d), (1 - d, 1 - d)]
        default: [(0, 0), (1 - d, 0), (0, 1 - d), (1 - d, 1 - d)]
        }
        ZStack(alignment: .topLeading) {
            ForEach(Array(zip(membres.prefix(4), places).enumerated()), id: \.offset) { _, e in
                membre(e.0, taille * d)
                    .offset(x: taille * e.1.0, y: taille * e.1.1)
            }
        }
        .frame(width: taille, height: taille, alignment: .topLeading)
    }

    private func membre(_ m: MembreMosaique, _ cote: CGFloat) -> some View {
        ImageDistante(chemin: m.photo, cote: cote) {
            ZStack {
                Circle().fill(Color(texte: m.couleur) ?? Theme.avatarDefaut)
                let i = initiales(m.nom)
                if i.isEmpty {
                    Image(systemName: "person.fill").foregroundStyle(.white).font(.system(size: cote * 0.45))
                } else {
                    Text(i).font(.system(size: cote * 0.38, weight: .semibold)).foregroundStyle(.white)
                }
            }
        }
        .frame(width: cote, height: cote)
        .clipped()
        .clipShape(Circle())
        .overlay(Circle().stroke(Theme.liste, lineWidth: max(1, cote * 0.04)))
    }
}

/// My avatar (the « Moi » button): the chosen photo, otherwise my initial; [source]: another choice's preview.
struct AvatarMoi: View {
    @Environment(Depot.self) private var depot
    var taille: CGFloat = 30
    var source: String?

    var body: some View {
        let p = depot.photoMoi(source ?? depot.avatarSource)
        Group {
            if let u = p.local, let i = CacheImages.partage.image(u, cote: taille) {
                Image(uiImage: i).resizable().aspectRatio(contentMode: .fill)
            } else {
                ImageDistante(chemin: p.distant, cote: taille) {
                    ZStack {
                        Circle().fill(Theme.avatarDefaut)
                        if let i = depot.initialeMoi {
                            Text(i).font(.system(size: taille * 0.42, weight: .semibold)).foregroundStyle(.white)
                        } else {
                            Image(systemName: "person.fill").font(.system(size: taille * 0.5)).foregroundStyle(.white)
                        }
                    }
                }
            }
        }
        .frame(width: taille, height: taille)
        .clipped()
        .clipShape(Circle())
    }
}

func initiales(_ nom: String) -> String {
    let mots = nom.split(whereSeparator: { $0.isWhitespace }).filter { $0.first?.isLetter == true }
    return mots.prefix(2).compactMap { $0.first.map { String($0).uppercased() } }.joined()
}

/// A conversation's time in the list: « 14:05 », « Hier », « lun. », « 12/03/25 ».
func heureListe(_ ms: Int64) -> String {
    guard ms > 0 else { return "" }
    let d = Date(timeIntervalSince1970: Double(ms) / 1000)
    let cal = Calendar.current
    let f = DateFormatter()
    f.locale = Locale(identifier: Langue.partagee.anglais ? "en_CA" : "fr_CA")
    if cal.isDateInToday(d) {
        f.dateStyle = .none
        f.timeStyle = .short
        return f.string(from: d)
    }
    if cal.isDateInYesterday(d) { return t("Hier") }
    if let jours = cal.dateComponents([.day], from: d, to: Date()).day, jours < 7 {
        f.setLocalizedDateFormatFromTemplate("EEE")
        return f.string(from: d)
    }
    f.dateStyle = .short
    f.timeStyle = .none
    return f.string(from: d)
}

func heureBulle(_ ms: Int64) -> String {
    let f = DateFormatter()
    f.locale = Locale(identifier: Langue.partagee.anglais ? "en_CA" : "fr_CA")
    f.dateStyle = .none
    f.timeStyle = .short
    return f.string(from: Date(timeIntervalSince1970: Double(ms) / 1000))
}

func jourFil(_ ms: Int64) -> String {
    let d = Date(timeIntervalSince1970: Double(ms) / 1000)
    if Calendar.current.isDateInToday(d) { return t("Aujourd'hui") }
    if Calendar.current.isDateInYesterday(d) { return t("Hier") }
    let f = DateFormatter()
    f.locale = Locale(identifier: Langue.partagee.anglais ? "en_CA" : "fr_CA")
    f.setLocalizedDateFormatFromTemplate("EEEEdMMMMy")
    return f.string(from: d)
}

#if DEBUG
/// `-essaiEcran avatars`: portrait (3:4) and landscape (16:9) images through the avatars' crop (display only).
struct EssaiAvatars: View {
    private func image(_ l: CGFloat, _ h: CGFloat) -> UIImage {
        UIGraphicsImageRenderer(size: CGSize(width: l, height: h)).image { c in
            UIColor.systemTeal.setFill(); c.fill(CGRect(x: 0, y: 0, width: l, height: h))
            UIColor.systemOrange.setFill(); c.fill(CGRect(x: l / 2 - 20, y: h / 2 - 20, width: 40, height: 40))
            UIColor.black.setStroke(); c.stroke(CGRect(x: 2, y: 2, width: l - 4, height: h - 4))
        }
    }

    var body: some View {
        VStack(spacing: 24) {
            ForEach([CGSize(width: 300, height: 400), CGSize(width: 640, height: 360)], id: \.width) { t in
                HStack(spacing: 20) {
                    ForEach([52.0, 84.0, 30.0], id: \.self) { cote in
                        Image(uiImage: image(t.width, t.height)).resizable().aspectRatio(contentMode: .fill)
                            .frame(width: cote, height: cote)
                            .clipped()
                            .clipShape(FormeAvatar(taille: cote))
                    }
                }
            }
        }
        .padding(40)
    }
}
#endif
