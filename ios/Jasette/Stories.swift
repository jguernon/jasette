// Jasette iOS — contacts' stories (PROTOCOLE.md §5.15), like Android's
// Stories.kt: who has an active Instagram or Facebook story, for a ring
// around their avatar. Jasette does not show the story: tapping the ring
// opens its link (the official app takes it if installed), and remembers
// « opened » in the shared `stories_ouvertes` mark. Nothing is ever marked
// seen at Meta, and Android has no player of its own either.

import SwiftUI
import UIKit

/// A contact's active story (`stories` event).
struct Story: Equatable {
    let conv: String
    let latest: Int64
    let until: Int64
    let seen: Bool
    let link: String
    /// « instagram » or « facebook ».
    let service: String

    var instagram: Bool { service == "instagram" }
}

/// `stories_ouvertes`: kept 48 h, 2000 at most (Android's nettoyerStoriesOuvertes).
private let STORIES_OUVERTES_DUREE: Int64 = 48 * 3_600_000
private let STORIES_OUVERTES_MAX = 2000

func nettoyerStoriesOuvertes(_ m: [String: Int64], maintenant: Int64 = maintenantMs()) -> [String: Int64] {
    let limite = maintenant - STORIES_OUVERTES_DUREE
    let r = m.filter { !$0.key.isEmpty && $0.key.utf8.count <= 512 && $0.value > limite }
    if r.count <= STORIES_OUVERTES_MAX { return r }
    return Dictionary(uniqueKeysWithValues: r.sorted { $0.value > $1.value }.prefix(STORIES_OUVERTES_MAX).map { ($0.key, $0.value) })
}

/**
 * The ring shows if the story is not expired, not already seen, and more
 * recent than the one opened from Jasette ([ouverte], nil: never). An unknown
 * time (0, Facebook): visible as long as it has not been opened.
 */
func cercleVisible(latest: Int64, until: Int64, seen: Bool, ouverte: Int64?, maintenant: Int64) -> Bool {
    until > maintenant && !seen && (ouverte == nil || latest > ouverte!)
}

extension Depot {
    /// A `stories` event from a bridge (ids already prefixed): the complete list for that service.
    func recevoirStories(_ v: [String: Any], _ service: Service) {
        guard marques.stories, service == .instagram || service == .messenger else { return }
        var n: [String: Story] = [:]
        for o in v.objets("items") {
            let conv = o.chaine("conv")
            let lien = o.chaine("link")
            guard !conv.isEmpty, lien.hasPrefix("https://www.instagram.com/") || lien.hasPrefix("https://www.facebook.com/") else { continue }
            let svc = o.chaine("service")
            n[conv] = Story(conv: conv, latest: o.entier("latest"), until: o.entier("until"), seen: o.booleen("seen"), link: lien,
                            service: svc.isEmpty ? (service == .instagram ? "instagram" : "facebook") : svc)
        }
        let raison = v.chaine("indispo")
        storiesIndispo[service] = raison.isEmpty ? nil : raison
        storiesParService[service] = n
    }

    /// The service is unpaired, or no longer served here: its stories are worthless.
    func oublierStories(_ service: Service) {
        storiesParService[service] = nil
        storiesIndispo[service] = nil
    }

    /// The story of [id] to ring, or nil (setting, expiry, already seen, already opened).
    func storyActive(_ id: String) -> Story? {
        guard marques.stories else { return nil }
        let s = storiesParService[Service.de(id)]?[id]
        guard let s, cercleVisible(latest: s.latest, until: s.until, seen: s.seen,
                                   ouverte: marques.storiesOuvertes[id], maintenant: maintenantMs()) else { return nil }
        return s
    }

    /// The first active story among [ids], Instagram before Facebook.
    func premiereStory(_ ids: [String]) -> Story? {
        let a = ids.compactMap { storyActive($0) }
        return a.first { $0.instagram } ?? a.first
    }

    /**
     * The story to ring for [c]'s avatar: its own, otherwise that of another
     * conversation of its person (Instagram before Facebook); [propre]: its
     * own only. Never for a group.
     */
    func storyPour(_ c: Conv, propre: Bool = false) -> Story? {
        guard !c.group, !c.large, marques.stories, !storiesParService.isEmpty else { return nil }
        if propre { return storyActive(c.id) }
        let ids = marques.personnes.first { $0.convs.contains(c.id) }?.convs ?? [c.id]
        return premiereStory(ids)
    }

    /// Opens the story outside Jasette, then remembers it was opened (on every device).
    func ouvrirStory(_ s: Story) {
        if let u = URL(string: s.link) { UIApplication.shared.open(u) }
        let t = max(s.latest, 1)
        changerMarques([.storiesOuvertes]) { m in
            guard (m.storiesOuvertes[s.conv] ?? 0) < t else { return }
            m.storiesOuvertes[s.conv] = t
            m.storiesOuvertes = nettoyerStoriesOuvertes(m.storiesOuvertes)
        }
    }
}

/// The Instagram gradient (yellow, orange, pink, purple, blue), from the bottom-left corner to the top-right one.
private let DEGRADE_INSTAGRAM: [Color] = [Color(hex: 0xfeda75), Color(hex: 0xfa7e1e), Color(hex: 0xd62976), Color(hex: 0x962fbf), Color(hex: 0x4f5bd5)]
/// Facebook's blue gradient.
private let DEGRADE_FACEBOOK: [Color] = [Color(hex: 0x1877f2), Color(hex: 0x00c6ff)]

/**
 * The « active story » ring (§5.15) all around [taille], [anneau] thick:
 * Instagram's gradient or Facebook's blue; EGA: solid (bright magenta or
 * EGA light blue); Live and Sirène: solid. Its shape follows the theme's
 * avatar frame (round, EGA and Sirène square, Live rounded).
 */
struct CercleStory: View {
    let instagram: Bool
    let taille: CGFloat
    let anneau: CGFloat

    var body: some View {
        let style: AnyShapeStyle = Theme.ega ? AnyShapeStyle(Color(hex: instagram ? 0xff55ff : 0x5555ff))
            : Theme.retro ? AnyShapeStyle(Color(hex: instagram ? 0xd62976 : 0x1877f2))
            : AnyShapeStyle(LinearGradient(colors: instagram ? DEGRADE_INSTAGRAM : DEGRADE_FACEBOOK,
                                           startPoint: .bottomLeading, endPoint: .topTrailing))
        FormeAvatar(taille: taille)
            .strokeBorder(style, lineWidth: anneau)
            .frame(width: taille, height: taille)
    }
}
