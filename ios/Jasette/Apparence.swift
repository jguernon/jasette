// Jasette iOS — Réglages > Apparence, like Android's (ui/Theme.kt, Marques,
// Taille, Pastilles, Apercus): the themes (Sombre, Material 3 Expressive, Verre and its tints,
// EGA, Live, Sirène), the Head grid, the message text size, the bigger list,
// each message's time, the tab badges, link previews, two panes and the app
// icon. All of it on this device only (UserDefaults), as on Android.

import SwiftUI
import UIKit

/// The themes, kept by their id (Android's `Theme`).
enum ThemeApp: String, CaseIterable, Identifiable {
    case sombre, expressive, expressiveDark = "expressive_dark", verre, ega, live, sirene
    var id: String { rawValue }
}

/// A pastel tint of the Glass theme (the desktop's `TEINTES`).
struct Teinte: Identifiable, Equatable {
    let id: String
    let nom: String
    let angle: Double
    let accent: UInt32
    let accent2: UInt32
    let halo: UInt32
}

let TEINTES: [Teinte] = [
    Teinte(id: "lavande", nom: "Lavande", angle: 250, accent: 0x3b82f6, accent2: 0x8b5cf6, halo: 0xffa878),
    Teinte(id: "rose", nom: "Rose", angle: 335, accent: 0xdb2f74, accent2: 0xb03fd0, halo: 0xffb38a),
    Teinte(id: "peche", nom: "Pêche", angle: 20, accent: 0xe0552b, accent2: 0xd93a6a, halo: 0xffd166),
    Teinte(id: "citron", nom: "Citron", angle: 52, accent: 0xb07a00, accent2: 0xd08a00, halo: 0x9be27a),
    Teinte(id: "menthe", nom: "Menthe", angle: 155, accent: 0x0b8f6a, accent2: 0x14a3a0, halo: 0xb8e86a),
    Teinte(id: "ciel", nom: "Ciel", angle: 200, accent: 0x0a7fc4, accent2: 0x1aa6c9, halo: 0x7be0c4),
    Teinte(id: "lilas", nom: "Lilas", angle: 285, accent: 0x9333ea, accent2: 0xc026d3, halo: 0xf9a8d4),
    Teinte(id: "corail", nom: "Corail", angle: 5, accent: 0xd93b3b, accent2: 0xe0613a, halo: 0xffc078),
]

/// An HSL color (hue in degrees), like gpui's `hsla()`.
func hsl(_ h: Double, _ s: Double, _ l: Double, _ a: Double = 1) -> Color {
    let hh = (h.truncatingRemainder(dividingBy: 360) + 360).truncatingRemainder(dividingBy: 360) / 360
    let c = (1 - abs(2 * l - 1)) * s
    let x = c * (1 - abs((hh * 6).truncatingRemainder(dividingBy: 2) - 1))
    let m = l - c / 2
    let (r, g, b): (Double, Double, Double)
    switch Int(hh * 6) {
    case 0: (r, g, b) = (c, x, 0)
    case 1: (r, g, b) = (x, c, 0)
    case 2: (r, g, b) = (0, c, x)
    case 3: (r, g, b) = (0, x, c)
    case 4: (r, g, b) = (x, 0, c)
    default: (r, g, b) = (c, 0, x)
    }
    return Color(.sRGB, red: r + m, green: g + m, blue: b + m, opacity: a)
}

/// [dessus] at opacity [a] laid on the opaque [dessous] (iOS screens are opaque: Android's translucent glass, flattened).
private func sur(_ dessous: UInt32, _ dessus: UInt32, _ a: Double) -> Color {
    func canal(_ v: UInt32, _ d: Int) -> Double { Double((v >> d) & 0xff) / 255 }
    func mix(_ d: Int) -> Double { canal(dessous, d) * (1 - a) + canal(dessus, d) * a }
    return Color(.sRGB, red: mix(16), green: mix(8), blue: mix(0), opacity: 1)
}

/// A theme's colors (Android's `Palette`), what iOS uses of it.
struct Palette {
    let theme: ThemeApp
    let fond, liste, fil, surface, champ, choisi, traitFin: Color
    let texteFort, texte, textePale, apercu, accent, accentPlein: Color
    let expediteur, heureEnvoyee, echecSurBulle, danger, succes, averti, avatarDefaut: Color
    /// The sent bubble (the glass gradient's second color, otherwise the accent).
    let accent2: Color
    /// The text on the filled accent.
    let surAccent: Color
    /// A received bubble's border (none in dark).
    var bordBulle: Color = .clear
    /// Verre: the color halos under the glass (Android's `halos`, the desktop's `halo()`).
    var halos: [Halo] = []

    var clair: Bool { theme == .verre || theme == .expressive || theme == .live || theme == .sirene }
    var ega: Bool { theme == .ega }
    var live: Bool { theme == .live }
    var sirene: Bool { theme == .sirene }
    /// Live and Sirène, the two light « 2000s » themes (Android's `P.retro`).
    var retro: Bool { live || sirene }
}

private let EGA_NOIR: UInt32 = 0x000000, EGA_BLEU: UInt32 = 0x0000aa, EGA_GRIS_CLAIR: UInt32 = 0xaaaaaa
private let EGA_GRIS: UInt32 = 0x555555, EGA_CYAN_VIF: UInt32 = 0x55ffff, EGA_VERT_VIF: UInt32 = 0x55ff55
private let EGA_ROUGE_VIF: UInt32 = 0xff5555, EGA_JAUNE: UInt32 = 0xffff55, EGA_BLANC: UInt32 = 0xffffff
private let GRIS_2000: UInt32 = 0xd4d0c8

private func c(_ h: UInt32) -> Color { Color(hex: h) }

private let SOMBRE = Palette(
    theme: .sombre, fond: c(0x1c1c1e), liste: c(0x252527), fil: c(0x000000), surface: c(0x2c2c2e),
    champ: c(0x333336), choisi: c(0x3a3a3c), traitFin: c(0x333335),
    texteFort: .white, texte: c(0xc7c7cc), textePale: c(0x8e8e93), apercu: c(0xa0a0a5), accent: c(0x2f6bff), accentPlein: c(0x2f6bff),
    expediteur: c(0xf08a6c), heureEnvoyee: .white.opacity(0.7), echecSurBulle: c(0xffb4ae),
    danger: c(0xff453a), succes: c(0x30d158), averti: c(0xd97706), avatarDefaut: c(0x3b82f6),
    accent2: c(0x2f6bff), surAccent: .white)

/// Material 3 Expressive: tonal surfaces, violet actions and mint selection.
private let EXPRESSIVE = Palette(
    theme: .expressive, fond: c(0xf1eafa), liste: c(0xfffaff), fil: c(0xf7f2ff), surface: c(0xe9dffd),
    champ: c(0xe9dffd), choisi: c(0xafeedd), traitFin: c(0xdad1e6),
    texteFort: c(0x241837), texte: c(0x453955), textePale: c(0x60556f), apercu: c(0x544963),
    accent: c(0x5a2bb8), accentPlein: c(0x6638cb), expediteur: c(0x994059),
    heureEnvoyee: .white.opacity(0.9), echecSurBulle: c(0xffdfd7),
    danger: c(0xb3261e), succes: c(0x00664e), averti: c(0x904100), avatarDefaut: c(0x6638cb),
    accent2: c(0x6638cb), surAccent: .white)

private let EXPRESSIVE_DARK = Palette(
    theme: .expressiveDark, fond: c(0x000000), liste: c(0x191520), fil: c(0x000000), surface: c(0x292338),
    champ: c(0x292338), choisi: c(0x12483f), traitFin: c(0x473e56),
    texteFort: c(0xfbf6ff), texte: c(0xeae0f7), textePale: c(0xc0b5d1), apercu: c(0xd5c8e7),
    accent: c(0xccb4ff), accentPlein: c(0x7041cc), expediteur: c(0xffb2ca),
    heureEnvoyee: .white.opacity(0.9), echecSurBulle: c(0xffdfd7),
    danger: c(0xffaba5), succes: c(0x79e3c8), averti: c(0xffb78b), avatarDefaut: c(0x7041cc),
    accent2: c(0x7041cc), surAccent: .white)

/// The glass background of a tint (lavender keeps its original background, --ss-well).
private func fondVerre(_ t: Teinte) -> UInt32 {
    if t.id == "lavande" { return 0xebe9f5 }
    let u = UIColor(hsl(t.angle, 0.4, 0.935))
    var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
    u.getRed(&r, green: &g, blue: &b, alpha: &a)
    return UInt32(r * 255) << 16 | UInt32(g * 255) << 8 | UInt32(b * 255)
}

private func verre(_ t: Teinte) -> Palette {
    let f = fondVerre(t)
    // Translucent white over the halos (Android's `blanc(…)`), not opaque blends: the glass lets the color through.
    return Palette(
        theme: .verre, fond: c(f), liste: .white.opacity(0.5), fil: .white.opacity(0.42), surface: .white.opacity(0.85),
        champ: .white.opacity(0.7), choisi: .white.opacity(0.82), traitFin: .white.opacity(0.55),
        texteFort: c(0x262628), texte: c(0x6a6a72), textePale: c(0x9a9a9d), apercu: c(0x6a6a72), accent: c(t.accent), accentPlein: c(t.accent),
        expediteur: c(t.accent2), heureEnvoyee: .white.opacity(0.8), echecSurBulle: c(0xfca5a5),
        danger: c(0xdc2626), succes: c(0x16a34a), averti: c(0xd97706), avatarDefaut: c(0x3b82f6),
        accent2: c(t.accent2), surAccent: .white, bordBulle: .white.opacity(0.95),
        halos: [Halo(couleur: c(t.accent), opacite: 0.42, x: -180, y: -220, taille: 760),
                Halo(couleur: c(t.accent2), opacite: 0.36, x: 760, y: -160, taille: 720),
                Halo(couleur: c(t.halo), opacite: 0.40, x: 300, y: 520, taille: 760)])
}

/// A glass halo, with the desktop's measurements (color, opacity, x, y, size, in a 1280 × 820 window).
struct Halo {
    let couleur: Color
    let opacite: Double
    let x, y, taille: CGFloat
}

/// Claude Desktop's EGA (ega-theme.css): everything on black, light gray text, yellow names, bright cyan accent, blue fills.
private let EGA = Palette(
    theme: .ega, fond: c(EGA_NOIR), liste: c(EGA_NOIR), fil: c(EGA_NOIR), surface: c(EGA_NOIR),
    champ: c(EGA_NOIR), choisi: c(EGA_BLEU), traitFin: c(EGA_GRIS),
    texteFort: c(EGA_BLANC), texte: c(EGA_GRIS_CLAIR), textePale: c(EGA_GRIS_CLAIR), apercu: c(EGA_GRIS_CLAIR),
    accent: c(EGA_CYAN_VIF), accentPlein: c(EGA_BLEU),
    expediteur: c(EGA_JAUNE), heureEnvoyee: c(EGA_GRIS_CLAIR), echecSurBulle: c(EGA_ROUGE_VIF),
    danger: c(EGA_ROUGE_VIF), succes: c(EGA_VERT_VIF), averti: c(0xaa5500), avatarDefaut: c(EGA_BLEU),
    accent2: c(EGA_BLEU), surAccent: c(EGA_BLANC), bordBulle: c(EGA_GRIS_CLAIR))

/// Live: the blue messenger of the 2000s (very pale blue screens, white cards, blue borders).
private let LIVE = Palette(
    theme: .live, fond: c(0xd7e9fb), liste: c(0xd6e8fb), fil: c(0xf7fbff), surface: c(0xffffff),
    champ: c(0xf6faff), choisi: c(0xd4e6fa), traitFin: c(0xb9d3f1),
    texteFort: c(0x12335e), texte: c(0x1d2f4a), textePale: c(0x4d6584), apercu: c(0x3f5d85), accent: c(0x0b5bc4), accentPlein: c(0x2f7ee0),
    expediteur: c(0x0b5bc4), heureEnvoyee: .white.opacity(0.85), echecSurBulle: c(0xffc2b8),
    danger: c(0xc0281a), succes: c(0x2f8a22), averti: c(0xc07a12), avatarDefaut: c(0x2f7ee0),
    accent2: c(0x2a6fcf), surAccent: .white, bordBulle: c(0x94bbe8))

/// Sirène: the green messenger of the 2000s, Windows 2000 gray, green accents.
private let SIRENE = Palette(
    theme: .sirene, fond: c(GRIS_2000), liste: c(GRIS_2000), fil: c(0xffffff), surface: c(0xffffff),
    champ: c(0xffffff), choisi: c(0xc9d3ea), traitFin: c(0x808080),
    texteFort: c(0x000000), texte: c(0x202020), textePale: c(0x505050), apercu: c(0x404040), accent: c(0x1f6f2a), accentPlein: c(0x2e9a3f),
    expediteur: c(0xc01818), heureEnvoyee: .white.opacity(0.85), echecSurBulle: c(0xffb4ae),
    danger: c(0xc01818), succes: c(0x1f8a2f), averti: c(0x8a6200), avatarDefaut: c(0x2e9a3f),
    accent2: c(0x2e9a3f), surAccent: .white, bordBulle: c(0x808080))

private let VERRES: [String: Palette] = Dictionary(uniqueKeysWithValues: TEINTES.map { ($0.id, verre($0)) })

/// The PostScript name of the IBM VGA 8x16 font (PxPlus, CC BY-SA 4.0), EGA's.
let POLICE_IBM = "PxPlus_IBM_VGA_8x16"

/**
 * The appearance chosen on this device. Observed: a view that reads a
 * `Theme` color (which reads [palette]) is redrawn when the theme changes.
 */
@MainActor @Observable
final class Apparence {
    static let partagee = Apparence()
    @ObservationIgnored private let d = UserDefaults.standard

    private(set) var theme: ThemeApp
    private(set) var teinte: Teinte
    /// « Grosseur du texte des messages » (0.85 to 1.6).
    private(set) var tailleMessages: Double
    /// « Liste des conversations plus grosse »: names, previews, times and the Head 1.5 pt bigger.
    private(set) var listeGrosse: Bool
    /// The Head grid: 3, 4, 5 or 6 wide.
    private(set) var headGrille: Int
    /// « Afficher l'heure de chaque message » (and its date when not today).
    private(set) var heureChaqueMessage: Bool
    /// The badges of the Canaux and Archives tabs.
    private(set) var pastilleCanaux: Bool
    private(set) var pastilleArchives: Bool
    /// « Aperçus des liens »: Jasette fetches a link's title and image (through the server).
    private(set) var apercus: Bool
    /// « Affichage en deux volets sur grand écran » (iPad): the list and the conversation side by side.
    private(set) var deuxVolets: Bool

    static let CRANS_TAILLE: [Double] = [0.85, 0.92, 1, 1.1, 1.2, 1.32, 1.45, 1.6]
    static let GRILLES = [3, 4, 5, 6]

    private init() {
        let d = UserDefaults.standard
        theme = ThemeApp(rawValue: d.string(forKey: "theme") ?? "") ?? .sombre
        teinte = TEINTES.first { $0.id == d.string(forKey: "teinte") } ?? TEINTES[0]
        tailleMessages = min(max(d.object(forKey: "taille_messages") as? Double ?? 1, 0.85), 1.6)
        listeGrosse = d.bool(forKey: "liste_grosse")
        let g = d.integer(forKey: "head_grille")
        headGrille = Apparence.GRILLES.contains(g) ? g : 4
        heureChaqueMessage = d.object(forKey: "heure_chaque_message") as? Bool ?? true
        pastilleCanaux = d.object(forKey: "pastille_canaux") as? Bool ?? true
        pastilleArchives = d.object(forKey: "pastille_archives") as? Bool ?? true
        apercus = d.object(forKey: "apercus_liens") as? Bool ?? true
        deuxVolets = d.object(forKey: "deux_volets") as? Bool ?? true
        #if DEBUG
        // `-essaiTheme expressive|verre|ega|live|sirene` (`-essaiTeinte menthe`): shown for this launch only, nothing saved.
        if let e = Essai.valeur("essaiTheme"), let th = ThemeApp(rawValue: e) { theme = th }
        if let e = Essai.valeur("essaiTeinte"), let te = TEINTES.first(where: { $0.id == e }) { teinte = te }
        #endif
    }

    var palette: Palette {
        switch theme {
        case .sombre: return SOMBRE
        case .expressive: return EXPRESSIVE
        case .expressiveDark: return EXPRESSIVE_DARK
        case .ega: return EGA
        case .live: return LIVE
        case .sirene: return SIRENE
        case .verre: return VERRES[teinte.id] ?? SOMBRE
        }
    }

    func choisirTheme(_ t: ThemeApp) { theme = t; d.set(t.rawValue, forKey: "theme") }
    func choisirTeinte(_ t: Teinte) { teinte = t; d.set(t.id, forKey: "teinte") }
    func choisirTailleMessages(_ v: Double) { tailleMessages = min(max(v, 0.85), 1.6); d.set(tailleMessages, forKey: "taille_messages") }
    func choisirListeGrosse(_ v: Bool) { listeGrosse = v; d.set(v, forKey: "liste_grosse") }
    func choisirHeadGrille(_ v: Int) { headGrille = v; d.set(v, forKey: "head_grille") }
    func choisirHeureChaqueMessage(_ v: Bool) { heureChaqueMessage = v; d.set(v, forKey: "heure_chaque_message") }
    func choisirPastilleCanaux(_ v: Bool) { pastilleCanaux = v; d.set(v, forKey: "pastille_canaux") }
    func choisirPastilleArchives(_ v: Bool) { pastilleArchives = v; d.set(v, forKey: "pastille_archives") }
    func choisirApercus(_ v: Bool) { apercus = v; d.set(v, forKey: "apercus_liens") }
    func choisirDeuxVolets(_ v: Bool) { deuxVolets = v; d.set(v, forKey: "deux_volets") }

    /// [base] enlarged by one and a half points if the list is « bigger » (Android's Taille.liste).
    func liste(_ base: CGFloat) -> CGFloat { listeGrosse ? base + 1.5 : base }

    // MARK: - The app icon (Android's ChoixIcone: Sombre or Blanche)

    var iconeBlanche: Bool { UIApplication.shared.alternateIconName == "AppIconBlanche" }

    func choisirIcone(blanche: Bool) {
        guard UIApplication.shared.supportsAlternateIcons, blanche != iconeBlanche else { return }
        UIApplication.shared.setAlternateIconName(blanche ? "AppIconBlanche" : nil) { _ in }
    }
}
