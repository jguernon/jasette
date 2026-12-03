// Jasette iOS — the dark theme colors (palette `sombre()` from Android's
// ui/Theme.kt, itself taken from the desktop app).

import SwiftUI

extension Color {
    init(hex: UInt32, alpha: Double = 1) {
        self.init(.sRGB,
                  red: Double((hex >> 16) & 0xff) / 255,
                  green: Double((hex >> 8) & 0xff) / 255,
                  blue: Double(hex & 0xff) / 255,
                  opacity: alpha)
    }

    /// « #rrggbb » or « rrggbb » (a conversation's color), otherwise nil.
    init?(texte: String) {
        let s = texte.hasPrefix("#") ? String(texte.dropFirst()) : texte
        guard s.count == 6, let n = UInt32(s, radix: 16) else { return nil }
        self.init(hex: n)
    }
}

/// The current theme's colors (Apparence.swift): each read goes through the observed
/// appearance, so changing the theme redraws the views that use them.
enum Theme {
    /// Read from the views (the main thread); the palette lives on the main actor.
    private static var p: Palette { MainActor.assumeIsolated { Apparence.partagee.palette } }
    static var fond: Color { p.fond }
    static var liste: Color { p.liste }
    static var fil: Color { p.fil }
    static var surface: Color { p.surface }
    static var champ: Color { p.champ }
    static var choisi: Color { p.choisi }
    static var traitFin: Color { p.traitFin }
    static var texteFort: Color { p.texteFort }
    static var texte: Color { p.texte }
    static var textePale: Color { p.textePale }
    static var apercu: Color { p.apercu }
    static var accent: Color { p.accent }
    static var accentPlein: Color { p.accentPlein }
    static var accent2: Color { p.accent2 }
    static var surAccent: Color { p.surAccent }
    static var bordBulle: Color { p.bordBulle }
    /// A sent bubble or a filled button: the glass gradient (flat in Sombre, blue in EGA).
    static var degrade: LinearGradient {
        LinearGradient(colors: [p.accentPlein, p.accent2], startPoint: .topLeading, endPoint: .bottomTrailing)
    }
    static var expediteur: Color { p.expediteur }
    static var heureEnvoyee: Color { p.heureEnvoyee }
    static var echecSurBulle: Color { p.echecSurBulle }
    static var danger: Color { p.danger }
    static var succes: Color { p.succes }
    static var averti: Color { p.averti }
    static var avatarDefaut: Color { p.avatarDefaut }
    /// Light (Verre, Live, Sirène) or dark (Sombre, EGA): the system's controls and bars follow.
    static var schema: ColorScheme { p.clair ? .light : .dark }
    /// EGA: the IBM VGA font.
    static var ega: Bool { p.ega }
    static var live: Bool { p.live }
    static var sirene: Bool { p.sirene }
    /// Live and Sirène (Retro.swift).
    static var retro: Bool { p.retro }
    /// Square corners: EGA, Live and Sirène (dots, bubbles, the « … »).
    static var carre: Bool { p.ega || p.retro }
    /// A text font of [taille] points: the system's, or IBM VGA 8x16 in EGA (Android's `P.police`).
    static func police(_ taille: CGFloat, _ poids: Font.Weight = .regular) -> Font {
        p.ega ? .custom(POLICE_IBM, size: taille * 1.05) : .system(size: taille, weight: poids)
    }
}

/**
 * A floating bar's background (Android's `barreFloutee`, Flou.kt): what
 * scrolls under it, blurred, with the theme's veil on top (a Mood's top
 * color in its conversation). The thread and the list run under the
 * header and the bottom bars; these only blur them.
 */
struct FondBarre: View {
    var voile: Color?

    var body: some View {
        Rectangle().fill(.ultraThinMaterial)
            .overlay((voile ?? Theme.fond).opacity(0.3))
    }
}

extension View {
    /// A blurred bar's background, reaching into the safe area of [bords] (status bar, home indicator).
    func fondBarre(_ voile: Color? = nil, bords: Edge.Set) -> some View {
        background(FondBarre(voile: voile).ignoresSafeArea(edges: bords))
    }

    /// The navigation bar left clear: the blurred bar under it (`enteteFloute`) shows through.
    func barreNavigationClaire() -> some View {
        toolbarBackground(.hidden, for: .navigationBar)
    }

    /**
     * The header's blurred block: [contenu] (search, banners; may be empty)
     * under the navigation bar, its background reaching up through the bar
     * and the status bar. Content scrolls under it.
     */
    func enteteFloute<C: View>(_ voile: Color? = nil, @ViewBuilder contenu: () -> C) -> some View {
        let c = contenu()
        return safeAreaInset(edge: .top, spacing: 0) {
            VStack(spacing: 0) { c }
                .frame(maxWidth: .infinity)
                .fondBarre(voile, bords: .top)
                .overlay(alignment: .bottom) { Rectangle().fill(Theme.traitFin.opacity(0.6)).frame(height: 0.5) }
        }
        .barreNavigationClaire()
    }
}

/**
 * The frame of an avatar (Android's `cadreAvatar`/`formeCercleStory`): round,
 * square in EGA and Sirène, rounded corners in Live. Insettable: the story
 * ring and the photo inside it share it.
 */
struct FormeAvatar: InsettableShape {
    let taille: CGFloat
    var retrait: CGFloat = 0

    func path(in rect: CGRect) -> Path {
        // Always a centered square: a non-square frame never stretches it into an oval.
        let c = min(rect.width, rect.height)
        let r = CGRect(x: rect.midX - c / 2, y: rect.midY - c / 2, width: c, height: c).insetBy(dx: retrait, dy: retrait)
        if Theme.ega || Theme.sirene { return Path(r) }
        if Theme.live { return Path(roundedRect: r, cornerRadius: max(0, taille * 0.16 - retrait), style: .continuous) }
        return Path(ellipseIn: r)
    }

    func inset(by amount: CGFloat) -> FormeAvatar {
        var f = self
        f.retrait += amount
        return f
    }
}
