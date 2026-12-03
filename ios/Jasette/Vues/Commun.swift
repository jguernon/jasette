// Jasette iOS — the small shared pieces: avatar, server image,
// limited-version banner, times.

import SwiftUI
import UIKit

/// The « Version limitée (alpha) » banner (pairing screen, About).
struct BandeauLimite: View {
    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            Image(systemName: "info.circle.fill").foregroundStyle(Theme.averti)
            Text(t("Version limitée (alpha) : client d'un Serveur Jasette, sans notifications push ni connexion des services."))
                .font(.footnote)
                .foregroundStyle(Theme.texte)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.averti.opacity(0.14), in: RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(Theme.averti.opacity(0.45), lineWidth: 1))
    }
}

/// The already decoded images (small copies), in memory.
final class CacheImages: @unchecked Sendable {
    static let partage = CacheImages()
    private let c = NSCache<NSString, UIImage>()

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
            .background(Color(red: 1, green: 0.988, blue: 0), in: RoundedRectangle(cornerRadius: 6))
            .overlay(RoundedRectangle(cornerRadius: 6).stroke(Color(red: 0.1, green: 0.1, blue: 0.1), lineWidth: 1))
    }
}

struct AvatarConv: View {
    @Environment(Depot.self) private var depot
    let conv: Conv
    var taille: CGFloat = 52
    var logo = true
    /// The ✨ of a near deadline (§10 bis), top right; only in the list.
    var etincelle = false

    var body: some View {
        ImageDistante(chemin: depot.avatars[conv.id], cote: taille) {
            ZStack {
                Circle().fill(Color(texte: conv.color) ?? Theme.avatarDefaut)
                // A very light colour (Snapchat's yellow): dark letters, readable.
                let encre: Color = Snapchat.couleurClaire(conv.color) ? Color(red: 0.1, green: 0.1, blue: 0.1) : .white
                if conv.group && initiales(conv.name).isEmpty {
                    Image(systemName: "person.2.fill").foregroundStyle(encre).font(.system(size: taille * 0.38))
                } else {
                    Text(initiales(conv.name))
                        .font(.system(size: taille * 0.38, weight: .semibold))
                        .foregroundStyle(encre)
                }
            }
        }
        .frame(width: taille, height: taille)
        .clipShape(Circle())
        .overlay(alignment: .bottomTrailing) {
            if logo {
                Image(conv.service.logo)
                    .resizable()
                    .frame(width: taille * 0.38, height: taille * 0.38)
                    .clipShape(RoundedRectangle(cornerRadius: taille * 0.11))
                    .overlay(RoundedRectangle(cornerRadius: taille * 0.11).stroke(Theme.liste, lineWidth: 2))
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
