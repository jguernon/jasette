// Jasette iOS — the dark theme colors (palette `sombre()` from Android's
// ui/Theme.kt, itself taken from the desktop app).

import SwiftUI
import UIKit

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
    static var expressive: Bool { p.theme == .expressive || p.theme == .expressiveDark }
    static var verre: Bool { p.theme == .verre }
    static var sirene: Bool { p.sirene }
    /// Live and Sirène (Retro.swift).
    static var retro: Bool { p.retro }
    /// Square corners: EGA, Live and Sirène (dots, bubbles, the « … »).
    static var carre: Bool { p.ega || p.retro }
    /// A text font of [taille] points: the system's, or IBM VGA 8x16 in EGA (Android's `P.police`).
    /// Every text of the app goes through it, so EGA's font is everywhere; it follows the system text size (Dynamic Type).
    static func police(_ taille: CGFloat, _ poids: Font.Weight = .regular) -> Font {
        let t = UIFontMetrics.default.scaledValue(for: taille)
        if expressive {
            return .system(size: t, weight: poids == .semibold ? .bold : poids, design: .rounded)
        }
        return p.ega ? .custom(POLICE_IBM, size: t * 1.05) : .system(size: t, weight: poids)
    }
}

/**
 * A screen's background (Android's FOND): the theme's flat color, and in
 * Verre its color halos (radial gradients, the desktop's measurements scaled
 * to the screen), under the translucent glass of the lists and cards.
 */
struct FondTheme: View {
    /// The list's or the thread's own color, in the themes without halos (in Verre, the rows' glass is enough).
    var couche: Color?

    var body: some View {
        let halos = MainActor.assumeIsolated { Apparence.partagee.palette.halos }
        (halos.isEmpty ? couche ?? Theme.fond : Theme.fond).overlay {
            if !halos.isEmpty {
                GeometryReader { g in
                    let k = max(g.size.width / 1280, g.size.height / 820)
                    ZStack(alignment: .topLeading) {
                        ForEach(Array(halos.enumerated()), id: \.offset) { _, h in
                            let d = h.taille * k
                            RadialGradient(colors: [h.couleur.opacity(h.opacite), h.couleur.opacity(0)], center: .center,
                                           startRadius: 0, endRadius: d / 2)
                                .frame(width: d, height: d)
                                .offset(x: h.x * k, y: h.y * k)
                        }
                    }
                    .frame(width: g.size.width, height: g.size.height, alignment: .topLeading)
                    .clipped()
                }
            }
        }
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
        if Theme.expressive {
            voile ?? Theme.liste
        } else {
            Rectangle().fill(.ultraThinMaterial)
                .overlay((voile ?? Theme.fond).opacity(0.3))
        }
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

// MARK: - Live and Sirène (Android's Retro.kt)

/// The text indent under the header of a run of messages.
var retraitLigne: CGFloat { Theme.live ? 14 : 10 }

/// A message's text in the bubble-less thread: dark blue for me in Live, black in Sirène.
func couleurTexteLigne(_ moi: Bool) -> Color {
    Theme.live ? Color(hex: moi ? 0x0b3c8a : 0x1d2f4a) : .black
}

/**
 * The header of a run of messages: « Camille dit (19:24) : » in gray (Live),
 * or the name in color, red for the other and blue for me, then the time in
 * gray (Sirène). [qui]: the name (nil for me with no known name).
 */
struct EnteteLigne: View {
    let qui: String?
    let moi: Bool
    let quand: String
    var taille: CGFloat = 12

    var body: some View {
        if Theme.live {
            let prenom = qui?.split(whereSeparator: \.isWhitespace).first.map(String.init)
            Text(prenom.map { remplir(t("%s dit (%s) :"), [$0, quand]) } ?? remplir(t("Moi (%s) :"), [quand]))
                .font(.system(size: taille)).foregroundStyle(Color(hex: 0x5d7088))
        } else {
            (Text(qui ?? t("Moi")).bold().foregroundColor(Color(hex: moi ? 0x1838c0 : 0xc01818))
                + Text(" (\(quand))").foregroundColor(Color(hex: 0x6a6a6a)))
                .font(.system(size: taille * 1.15))
        }
    }

    /// Each « %s » in turn by [valeurs] (the name, then the time).
    private func remplir(_ s: String, _ valeurs: [String]) -> String {
        var r = s
        for v in valeurs {
            guard let i = r.range(of: "%s") else { break }
            r.replaceSubrange(i, with: v)
        }
        return r
    }
}

/**
 * The Windows 2000 bevel (Sirène), drawn over the content: raised, light at
 * the top and left, dark at the bottom and right; sunken, the reverse.
 */
struct Relief: ViewModifier {
    let enfonce: Bool
    var epaisseur: CGFloat = 2
    var clair: Color = .white
    var sombre: Color?

    func body(content: Content) -> some View {
        let s = sombre ?? Color(hex: enfonce ? 0x808080 : 0x404040)
        let (hg, bd) = enfonce ? (s, clair) : (clair, s)
        content.overlay {
            GeometryReader { g in
                let e = epaisseur
                ZStack(alignment: .topLeading) {
                    hg.frame(width: g.size.width, height: e)
                    hg.frame(width: e, height: g.size.height)
                    bd.frame(width: g.size.width, height: e).offset(y: g.size.height - e)
                    bd.frame(width: e, height: g.size.height).offset(x: g.size.width - e)
                }
            }
            .allowsHitTesting(false)
        }
    }
}

extension View {
    func relief(enfonce: Bool, epaisseur: CGFloat = 2, clair: Color = .white, sombre: Color? = nil) -> some View {
        modifier(Relief(enfonce: enfonce, epaisseur: epaisseur, clair: clair, sombre: sombre))
    }
}

/// Live's shiny blue (Send button): highlight at the top, cut in the middle.
let BRILLANT_LIVE = LinearGradient(stops: [.init(color: Color(hex: 0x9fd0ff), location: 0), .init(color: Color(hex: 0x4a96ec), location: 0.48),
                                           .init(color: Color(hex: 0x2f7ee0), location: 0.52), .init(color: Color(hex: 0x5aa6f2), location: 1)],
                                   startPoint: .top, endPoint: .bottom)
/// Live's shiny green photo frame.
let VERT_LIVE = LinearGradient(colors: [Color(hex: 0xb7f08f), Color(hex: 0x4bb52a)], startPoint: .top, endPoint: .bottom)

extension View {
    /**
     * An input field's background (Android's champRond): the theme's field
     * color, a pill (square in EGA, Live and Sirène); EGA: black with a light
     * gray line; Live: white with a blue border; Sirène: white, sunken.
     */
    @ViewBuilder func champTheme(_ rayon: CGFloat) -> some View {
        let forme = RoundedRectangle(cornerRadius: Theme.carre ? 0 : rayon)
        if Theme.ega {
            background(Color.black, in: forme).overlay(forme.stroke(Theme.bordBulle, lineWidth: 1))
        } else if Theme.sirene {
            background(Color.white).relief(enfonce: true)
        } else if Theme.expressive {
            background(Theme.champ, in: RoundedRectangle(cornerRadius: min(28, rayon + 5), style: .continuous))
        } else if Theme.live {
            background(Color.white, in: forme).overlay(forme.stroke(Color(hex: 0x7aa6dc), lineWidth: 1))
        } else {
            background(Theme.champ, in: forme)
        }
    }

    /// An avatar's frame (Android's cadreAvatar): Live's shiny green border, Sirène's sunken square, otherwise nothing.
    @ViewBuilder func cadreAvatar(_ taille: CGFloat) -> some View {
        if Theme.live {
            overlay(FormeAvatar(taille: taille).strokeBorder(VERT_LIVE, lineWidth: max(taille * 0.055, 2)))
                .shadow(color: Color(hex: 0x1e5a14).opacity(0.35), radius: 1.5, y: 1)
        } else if Theme.sirene {
            relief(enfonce: true, epaisseur: taille >= 40 ? 2 : 1)
        } else {
            self
        }
    }
}

/// The Send button of Live (shiny blue circle) and Sirène (raised green square), with its arrow.
struct BoutonEnvoiRetro: View {
    let actif: Bool

    var body: some View {
        Group {
            if Theme.live {
                Image(systemName: "arrow.up").font(.system(size: 16, weight: .bold)).foregroundStyle(.white)
                    .frame(width: 34, height: 34)
                    .background(Circle().fill(BRILLANT_LIVE))
                    .overlay(Circle().stroke(Color(hex: 0x2f6fc4), lineWidth: 1))
            } else {
                Image(systemName: "arrow.up").font(.system(size: 16, weight: .bold)).foregroundStyle(.white)
                    .frame(width: 34, height: 34)
                    .background(Color(hex: 0x2e9a3f))
                    .relief(enfonce: false, clair: Color(hex: 0x8fe39a), sombre: Color(hex: 0x0b4a15))
            }
        }
        .opacity(actif ? 1 : 0.5)
    }
}
