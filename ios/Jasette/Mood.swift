// Jasette iOS — a conversation's « Mood » (Android's ui/Mood.kt, the
// desktop's src/mood.rs): the colors of my bubbles, a tint of the received
// ones and the thread's background (a gradient with three blurred blobs,
// the dark variant: iOS has only the dark theme), and the « Emoji rapide »
// sent by a tap when the field is empty. Kept in the shared marks
// (`moods`, `emojis`, PROTOCOLE.md §5.5): same ids and colors everywhere.

import SwiftUI

struct Mood: Identifiable, Equatable {
    let id: String
    let nomFr: String
    let nomEn: String
    let envoyeA: UInt32
    let envoyeB: UInt32
    let texte: UInt32
    let t1: UInt32
    let t2: UInt32
    let t3: UInt32
    var custom: CustomMood? = nil
    var texteRecu: Color { custom == nil ? Theme.texteFort : Color(hex: CustomMood.ink(t1)) }

    var nom: String { Langue.partagee.anglais ? nomEn : nomFr }

    /// My bubbles: a 135° gradient.
    var envoye: LinearGradient {
        LinearGradient(colors: [Color(hex: envoyeA), Color(hex: envoyeB)], startPoint: .topLeading, endPoint: .bottomTrailing)
    }
    var texteEnvoye: Color { Color(hex: texte) }
    var heureEnvoyee: Color { Color(hex: texte).opacity(0.7) }
    /// The received bubble: the mood's first color, darkened.
    var recue: Color { custom != nil ? Color(hex: t1) : Mood.mix(t1, 0x1c1c1e, 0.80) }
    var haut: Color { Mood.mix(t1, 0x000000, 0.84) }
    var bas: Color { Mood.mix(t2, 0x000000, 0.88) }

    /// RGB interpolation: [k] = 0 gives [a], 1 gives [b].
    static func mix(_ a: UInt32, _ b: UInt32, _ k: Double) -> Color {
        func c(_ x: UInt32, _ d: UInt32) -> Double { Double((x >> d) & 0xff) }
        func m(_ d: UInt32) -> Double { (c(a, d) + (c(b, d) - c(a, d)) * k) / 255 }
        return Color(.sRGB, red: m(16), green: m(8), blue: m(0), opacity: 1)
    }

    static let tous: [Mood] = [
        Mood(id: "rose_bebe", nomFr: "Rose bébé", nomEn: "Baby pink", envoyeA: 0xffb8d2, envoyeB: 0xf7a1c6, texte: 0x4a1130, t1: 0xff9ec4, t2: 0xffc4dc, t3: 0xe9a8ff),
        Mood(id: "amour", nomFr: "Amour", nomEn: "Love", envoyeA: 0xe11d48, envoyeB: 0xbe123c, texte: 0xffffff, t1: 0xff3b5c, t2: 0xff7a8a, t3: 0xb0174f),
        Mood(id: "bleu_bebe", nomFr: "Bleu bébé", nomEn: "Baby blue", envoyeA: 0xaedcff, envoyeB: 0x8ec5ff, texte: 0x0d2a4a, t1: 0x8ecbff, t2: 0xbde3ff, t3: 0xa9b6ff),
        Mood(id: "vert_pomme", nomFr: "Vert pomme", nomEn: "Apple green", envoyeA: 0x9be15d, envoyeB: 0x6fd14a, texte: 0x123508, t1: 0x9be15d, t2: 0xc6f27a, t3: 0x4fd18b),
        Mood(id: "lavande", nomFr: "Lavande", nomEn: "Lavender", envoyeA: 0x7c5cf0, envoyeB: 0x6544dc, texte: 0xffffff, t1: 0xb69cff, t2: 0xd4c2ff, t3: 0x8fa8ff),
        Mood(id: "peche", nomFr: "Pêche", nomEn: "Peach", envoyeA: 0xffbf98, envoyeB: 0xffa07e, texte: 0x4a1d08, t1: 0xffb38a, t2: 0xffd3b0, t3: 0xff9aa2),
        Mood(id: "menthe", nomFr: "Menthe", nomEn: "Mint", envoyeA: 0x0c8470, envoyeB: 0x0b7a76, texte: 0xffffff, t1: 0x6ee7c5, t2: 0xa7f3d0, t3: 0x5ccfe6),
        Mood(id: "soleil", nomFr: "Soleil", nomEn: "Sunshine", envoyeA: 0xffd84a, envoyeB: 0xffb92e, texte: 0x3d2a00, t1: 0xffd93d, t2: 0xffe98a, t3: 0xffa94d),
        Mood(id: "ocean", nomFr: "Océan", nomEn: "Ocean", envoyeA: 0x0a78b8, envoyeB: 0x0b5aa0, texte: 0xffffff, t1: 0x1fb6ff, t2: 0x3ad1c6, t3: 0x2a5bd7),
        Mood(id: "aurore", nomFr: "Aurore", nomEn: "Aurora", envoyeA: 0x7c3aed, envoyeB: 0xc0267a, texte: 0xffffff, t1: 0xa78bfa, t2: 0xf472b6, t3: 0x60a5fa),
        Mood(id: "nuit", nomFr: "Nuit étoilée", nomEn: "Starry night", envoyeA: 0x3346c8, envoyeB: 0x5233b8, texte: 0xffffff, t1: 0x3949ab, t2: 0x5e35b1, t3: 0x1e88e5),
        Mood(id: "coucher", nomFr: "Coucher de soleil", nomEn: "Sunset", envoyeA: 0xcc3f0c, envoyeB: 0xbe2a5a, texte: 0xffffff, t1: 0xff8a3d, t2: 0xff5e7e, t3: 0x8b5cf6),
    ]

    static func de(_ id: String?) -> Mood? { CustomMood(id)?.mood ?? id.flatMap { i in tous.first { $0.id == i } } }

    /// The suggested quick emojis (« Aucun » before, « Autre… » after).
    static let emojis = ["👍", "❤️", "😂", "😍", "🥰", "🔥", "🎉", "😘", "🤗", "👋", "🌹", "✨", "🙏", "😎", "💯", "😊"]
}

/// The mood of the thread being drawn (nil: the theme's colors).
private struct CleMood: EnvironmentKey { static let defaultValue: Mood? = nil }
extension EnvironmentValues {
    var moodFil: Mood? {
        get { self[CleMood.self] }
        set { self[CleMood.self] = newValue }
    }
}

/// A mood's background: a soft vertical gradient, then three blurred blobs (Android's fondMood, Dark variant).
struct FondMood: View {
    let m: Mood
    var preview: UIImage? = nil

    var body: some View {
        if let value = m.custom { MoodWallpaper(value: value, preview: preview) } else {
        GeometryReader { g in
            let w = g.size.width, h = g.size.height, r = w * 0.75
            ZStack {
                LinearGradient(colors: [m.haut, m.bas], startPoint: .top, endPoint: .bottom)
                ForEach(Array([(m.t1, 0.55, 0.15, 0.20), (m.t2, 0.45, 0.85, 0.55), (m.t3, 0.42, 0.35, 0.92)].enumerated()), id: \.offset) { _, x in
                    RadialGradient(stops: [.init(color: Color(hex: x.0, alpha: x.1), location: 0),
                                           .init(color: Color(hex: x.0, alpha: x.1 * 0.45), location: 0.55),
                                           .init(color: Color(hex: x.0, alpha: 0), location: 1)],
                                   center: UnitPoint(x: x.2, y: x.3), startRadius: 0, endRadius: r)
                        .frame(width: w, height: h)
                }
            }
        }
        .clipped()
        }
    }
}

extension Marques {
    /// `moods`, `emojis`: id → name, id → emoji (empty or too long removed, like the server).
    static func moodsDe(_ m: [String: Any], _ cle: String, max: Int) -> [String: String] {
        var r: [String: String] = [:]
        for (id, v) in m.objet(cle) ?? [:] {
            if let s = v as? String, !id.isEmpty, !s.isEmpty, s.utf8.count <= max { r[id] = s }
        }
        return r
    }
}

extension Depot {
    /// The conversation's mood (an unknown name: none).
    func mood(_ id: String) -> Mood? { Mood.de(marques.moods[id]) }

    func emojiRapide(_ id: String) -> String? { marques.emojis[id] }

    func reactionParDefaut(_ id: String) -> String? {
        let service = Service.de(id)
        guard service.accepte("react"), let emoji = marques.emojis["@double:" + id],
              service.reactions.isEmpty || service.reactions.contains(emoji) else { return nil }
        return emoji
    }

    /// The Mood sheet's « Appliquer »: the mood (nil: « Par défaut ») and the quick emoji (nil: « Aucun »).
    func poserMoodEtEmoji(_ id: String, mood: String?, emoji: String?, reaction: String?, wallpaper: String? = nil) {
        guard marques.moods[id] != mood || marques.emojis[id] != emoji || marques.emojis["@double:" + id] != reaction else { return }
        let old = CustomMood(marques.moods[id])?.key
        let new = CustomMood(mood)?.key
        var fields: Set<Marques.Champ> = [.moods, .emojis]
        if old != new || wallpaper != nil { fields.insert(.contactsPerso) }
        changerMarques(fields) { m in
            if let old, old != new { m.contactsPerso.removeValue(forKey: old) }
            if let new, let wallpaper { m.contactsPerso[new] = ContactPerso(photo: wallpaper) }
            m.moods[id] = mood
            m.emojis[id] = emoji
            m.emojis["@double:" + id] = reaction
        }
    }
}

/// « Mood »: the conversation waiting for its sheet.
struct DemandeMood: Identifiable {
    let id: String
    let nom: String
}

/**
 * The Mood sheet: live preview, the grid (« Par défaut », then the moods,
 * three per row), the « Emoji rapide » row; « Appliquer » sets both.
 */
struct FeuilleMood: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var fermer
    let demande: DemandeMood
    @State private var choix: String?
    @State private var emoji: String?
    @State private var reaction: String?
    @State private var pret = false
    @State private var custom = CustomMood()
    @State private var jpeg: Data?
    @State private var preview: UIImage?
    @State private var busy = false
    @State private var failed = false
    private var editing: Bool { choix == "custom" }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(t("Ambiance")).font(Theme.police(22, .bold)).foregroundStyle(Theme.texteFort)
                        if !demande.nom.isEmpty {
                            Text(demande.nom).font(Theme.police(13)).foregroundStyle(Theme.textePale).lineLimit(1)
                        }
                    }
                    Spacer()
                    Button(action: appliquer) {
                        Text(t("Appliquer")).font(Theme.police(15, .semibold)).foregroundStyle(.white)
                            .padding(.horizontal, 18).padding(.vertical, 9)
                            .background(Theme.accent, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                    }
                    .buttonStyle(.plain)
                }
                ApercuMood(m: editing ? custom.mood : Mood.de(choix), emoji: emoji, preview: editing ? preview : nil)
                if busy { ProgressView() }
                if failed {
                    Text(Langue.partagee.anglais ? "Could not load or upload the image. Try again." : "Lecture ou envoi de l’image impossible. Réessaie.").foregroundStyle(.red)
                }
                if editing {
                    CustomMoodControls(value: $custom, jpeg: $jpeg, busy: $busy, failed: $failed)
                }
                LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 12), count: 3), spacing: 12) {
                    CarteMood(m: nil, choisi: choix == nil) {
                        if choix == nil { appliquer() } else { choix = nil }
                    }
                    CarteMood(m: custom.mood, choisi: editing, preview: preview) {
                        choix = "custom"
                    }
                    ForEach(Mood.tous.map { Optional($0) }, id: \.?.id) { m in
                        CarteMood(m: m, choisi: m?.id == choix) {
                            if m?.id == choix { appliquer() } else { choix = m?.id }
                        }
                    }
                }
                RangeeEmojiRapide(emoji: $emoji)
                if Service.de(demande.id).accepte("react") {
                    RangeeEmojiRapide(emoji: $reaction, service: Service.de(demande.id))
                }
            }
            .padding(18)
        }
        .background(FondTheme().ignoresSafeArea())
        .disabled(busy)
        .interactiveDismissDisabled(busy)
        .onChange(of: jpeg) { _, data in preview = data.flatMap { UIImage(data: $0) } }
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        .preferredColorScheme(Theme.schema)
        .onAppear {
            guard !pret else { return }
            pret = true
            choix = depot.marques.moods[demande.id]
            if let saved = CustomMood(choix) { custom = saved; choix = "custom" }
            emoji = depot.emojiRapide(demande.id)
            reaction = depot.reactionParDefaut(demande.id)
        }
    }

    private func appliquer() {
        guard !busy else { return }
        if editing, let jpeg {
            busy = true; failed = false
            Task {
                defer { busy = false }
                guard let remote = try? await depot.televerser(jpeg, nom: "wallpaper.jpg", garder: "contact") else {
                    failed = true; return
                }
                depot.poserMoodEtEmoji(demande.id, mood: custom.id, emoji: emoji, reaction: reaction, wallpaper: remote)
                fermer()
            }
            return
        }
        depot.poserMoodEtEmoji(demande.id, mood: editing ? custom.id : choix, emoji: emoji, reaction: reaction)
        fermer()
    }
}

/// The « Emoji rapide » row: Aucun, the common emojis (and the one chosen elsewhere), Autre….
struct RangeeEmojiRapide: View {
    @Binding var emoji: String?
    var service: Service? = nil
    @State private var autre = false
    @State private var saisi = ""

    var body: some View {
        let titre = service == nil ? t("Emoji rapide") : t("Réaction par défaut")
        let limites = service?.reactions ?? []
        let liste = !limites.isEmpty ? limites : emoji.map { Mood.emojis.contains($0) ? Mood.emojis : Mood.emojis + [$0] } ?? Mood.emojis
        VStack(alignment: .leading, spacing: 8) {
            Text(titre).font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort)
            Text(service != nil ? t("Touche deux fois un message pour ajouter ou retirer cette réaction.") : t("Un bouton à droite de la zone d'écriture l'envoie d'un appui quand le champ est vide."))
                .font(Theme.police(13)).foregroundStyle(Theme.textePale)
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 44), spacing: 4)], alignment: .leading, spacing: 4) {
                pastille(emoji == nil) { emoji = nil } contenu: { Text(t("Aucun")).font(Theme.police(15)).fixedSize() }
                    .gridCellColumns(2)
                ForEach(liste, id: \.self) { e in
                    pastille(emoji == e) { emoji = e } contenu: { Text(e).font(.system(size: 24)) }
                }
                if limites.isEmpty {
                    pastille(false) { saisi = ""; autre = true } contenu: { Text(t("Autre…")).font(Theme.police(15)).fixedSize() }
                        .gridCellColumns(2)
                }
            }
        }
        .alert(titre, isPresented: $autre) {
            TextField("🙂", text: $saisi)
            Button(t("OK")) {
                // One grapheme (👍, ❤️, 👨‍👩‍👧…), 32 bytes at most like the server.
                if let c = saisi.trimmingCharacters(in: .whitespaces).first, String(c).utf8.count <= 32,
                   c.unicodeScalars.contains(where: { $0.properties.isEmojiPresentation || $0.properties.isEmoji && $0.value > 0x238C }) {
                    emoji = String(c)
                }
            }
            Button(t("Annuler"), role: .cancel) {}
        }
    }

    private func pastille<C: View>(_ choisi: Bool, action: @escaping () -> Void, @ViewBuilder contenu: () -> C) -> some View {
        Button(action: action) {
            contenu()
                .foregroundStyle(Theme.texteFort)
                .padding(.horizontal, 6)
                .frame(minWidth: 44, minHeight: 44)
                .background(choisi ? Theme.surface : Color.clear, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                .overlay(Capsule().stroke(choisi ? Theme.accent : Color.clear, lineWidth: 2))
        }
        .buttonStyle(.plain)
    }
}

/// The live preview: the mood's background, three sample bubbles and the input in miniature.
private struct ApercuMood: View {
    let m: Mood?
    let emoji: String?
    let preview: UIImage?

    var body: some View {
        VStack(spacing: 6) {
            bulle(t("Tu viens au chalet vendredi ?"), moi: false)
            bulle(t("Oui ! J'apporte les guimauves 🔥"), moi: true)
            bulle(t("Parfait, on t'attend !"), moi: false)
            Spacer(minLength: 4)
            HStack(spacing: 6) {
                Image(systemName: "plus").font(.system(size: 14, weight: .semibold)).foregroundStyle(Theme.texteFort)
                    .frame(width: 36, height: 36).background(Circle().fill(Theme.champ))
                Text(t("Message")).font(Theme.police(15)).foregroundStyle(Theme.textePale)
                    .frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal, 12).frame(height: 36)
                    .background(Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                if let emoji {
                    Text(emoji).font(.system(size: 19)).frame(width: 36, height: 36)
                        .background(Circle().fill(Theme.surface)).overlay(Circle().stroke(Theme.accent, lineWidth: 1))
                } else {
                    Image(systemName: "arrow.up").font(.system(size: 15, weight: .bold)).foregroundStyle(.white)
                        .frame(width: 36, height: 36).background(Circle().fill(Theme.accent))
                }
            }
        }
        .padding(14)
        .frame(height: 246)
        .background { if let m { FondMood(m: m, preview: preview) } else { Theme.fil } }
        .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 22))
        .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 22).stroke(Theme.traitFin, lineWidth: 1))
    }

    private func bulle(_ s: String, moi: Bool) -> some View {
        HStack {
            if moi { Spacer(minLength: 40) }
            Text(s).font(Theme.police(15))
                .foregroundStyle(moi ? (m?.texteEnvoye ?? .white) : (m?.texteRecu ?? Theme.texteFort))
                .padding(.horizontal, 12).padding(.vertical, 7)
                .background {
                    if moi {
                        if let m { RoundedRectangle(cornerRadius: Theme.carre ? 0 : 18).fill(m.envoye) } else { RoundedRectangle(cornerRadius: Theme.carre ? 0 : 18).fill(Theme.accent) }
                    } else {
                        RoundedRectangle(cornerRadius: Theme.carre ? 0 : 18).fill(m?.recue ?? Theme.surface)
                    }
                }
            if !moi { Spacer(minLength: 40) }
        }
    }
}

/// A grid card: the background in miniature, a received and a sent bubble, the name below.
struct CarteMood: View {
    let m: Mood?
    let choisi: Bool
    var preview: UIImage? = nil
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            VStack(spacing: 6) {
                ZStack(alignment: .topTrailing) {
                    VStack(spacing: 5) {
                        Spacer()
                        HStack {
                            RoundedRectangle(cornerRadius: Theme.carre ? 0 : 6).fill(m?.recue ?? Theme.surface).frame(width: 42, height: 11)
                            Spacer()
                        }
                        HStack {
                            Spacer()
                            Group {
                                if let m { RoundedRectangle(cornerRadius: Theme.carre ? 0 : 6).fill(m.envoye) } else { RoundedRectangle(cornerRadius: Theme.carre ? 0 : 6).fill(Theme.accent) }
                            }
                            .frame(width: 34, height: 11)
                        }
                    }
                    .padding(.horizontal, 8).padding(.vertical, 10)
                    if choisi {
                        Image(systemName: "checkmark").font(.system(size: 10, weight: .bold)).foregroundStyle(.white)
                            .frame(width: 20, height: 20).background(Circle().fill(Theme.accent)).padding(6)
                    }
                }
                .aspectRatio(0.82, contentMode: .fit)
                .background { if let m { FondMood(m: m, preview: preview) } else { Theme.fil } }
                .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 14))
                .overlay {
                    if m?.custom != nil {
                        Image(systemName: "pencil").font(.system(size: 21, weight: .bold))
                            .foregroundStyle(Theme.surAccent).frame(width: 38, height: 38)
                            .background(Theme.accentPlein, in: Circle())
                            .overlay(Circle().stroke(Theme.fil, lineWidth: 2)).accessibilityHidden(true)
                    }
                }
                .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 14).stroke(m == nil ? Theme.traitFin : Color.clear, lineWidth: 1))
                .padding(4)
                .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 18).stroke(choisi ? Theme.accent : Color.clear, lineWidth: 2.5))
                Text(m?.nom ?? t("Par défaut")).font(.caption.weight(choisi ? .semibold : .regular))
                    .foregroundStyle(choisi ? Theme.texteFort : Theme.texte).lineLimit(1)
            }
        }
        .buttonStyle(.plain)
    }
}

struct FenetreMood: ViewModifier {
    @Binding var demande: DemandeMood?

    func body(content: Content) -> some View {
        content.sheet(item: $demande) { d in FeuilleMood(demande: d) }
    }
}

extension View {
    func feuilleMood(_ demande: Binding<DemandeMood?>) -> some View { modifier(FenetreMood(demande: demande)) }
}
