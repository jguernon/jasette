// Jasette iOS — Snapchat (EXPERIMENTAL, pont-snapchat/INTEGRATION.md §4), like
// the desktop's src/snapchat.rs and Android's Snapchat.kt. A server-only
// service: its login (warning, web.snapchat.com window) happens in Jasette on
// the computer. Here: its stop states (`locked`, `relogin_required`,
// `unavailable`) and their bilingual text, the media placeholder in the UI
// language, JPEG/PNG photos only. Never retried by Jasette.

import Foundation

enum Snapchat {
    /// The bridge's text for received photos and videos (pont-snapchat/commandes.go).
    static let texteMedia = "📷 Média Snapchat — ouvrez Snapchat pour le voir / Snapchat media — open Snapchat to see it"

    /// The stop states.
    static let etatsArret: Set<String> = ["locked", "relogin_required", "unavailable"]

    /// « français / English »: one half. A text without « / » stays whole.
    static func moitie(_ texte: String, anglais: Bool = Langue.partagee.anglais) -> String {
        guard let r = texte.range(of: " / "), r.lowerBound > texte.startIndex, r.upperBound < texte.endIndex else { return texte }
        let s = anglais ? texte[r.upperBound...] : texte[..<r.lowerBound]
        return s.trimmingCharacters(in: .whitespaces)
    }

    /// A light colour (« #fffc00 »): dark ink on it.
    static func couleurClaire(_ texte: String) -> Bool {
        let h = texte.hasPrefix("#") ? String(texte.dropFirst()) : texte
        guard h.count >= 6, let v = UInt32(h.prefix(6), radix: 16) else { return false }
        let r = Double((v >> 16) & 0xff), g = Double((v >> 8) & 0xff), b = Double(v & 0xff)
        return 0.299 * r + 0.587 * g + 0.114 * b > 186
    }

    /// Snapchat takes JPEG or PNG photos only (experimental).
    static func photoPermise(_ mime: String) -> Bool { mime == "image/jpeg" || mime == "image/png" }

    /// The media placeholder, anywhere in an event, in the UI language.
    static func traduire(_ x: Any) -> Any {
        if let s = x as? String { return s == texteMedia ? moitie(s) : s }
        if let o = x as? [String: Any] { return o.mapValues(traduire) }
        if let a = x as? [Any] { return a.map(traduire) }
        return x
    }
}

/// One of the three stop states, as the bridge sent it.
struct BlocageSnap: Equatable {
    let etat: String
    let raison: String
    let texte: String

    /// The text in the UI language.
    var texteAffiche: String {
        let m = Snapchat.moitie(texte)
        if !m.isEmpty { return m }
        switch etat {
        case "locked": return t("Snapchat a bloqué l'accès : Jasette s'est arrêté.")
        case "relogin_required": return t("Snapchat demande de vous reconnecter.")
        default: return t("Snapchat est indisponible.")
        }
    }

    /// `unavailable`: why, in a few words.
    var raisonAffichee: String? {
        guard etat == "unavailable" else { return nil }
        switch raison {
        case "node_missing": return t("Node.js manquant")
        case "helper": return t("module Snapchat introuvable")
        case "bundle_download": return t("téléchargement de Snapchat Web impossible")
        case "bundle_incompatible": return t("Snapchat Web a changé (mise à jour de Jasette requise)")
        case "bundle_missing": return t("Snapchat Web incomplet")
        case "instance": return t("déjà ouvert ailleurs")
        default: return nil
        }
    }

    /// The full line: text, and the reason for `unavailable`.
    var ligne: String { raisonAffichee.map { "\(texteAffiche) (\($0))" } ?? texteAffiche }
}
