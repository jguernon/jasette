// Jasette iOS — a reply's quote (like Android's Citation.kt, src/citation.rs).
// Every bridge puts the message replied to in the text's first line:
// « ↪ Alice : the quoted text » (or « ↪ Vous : … » for mine), or
// « ↪ « the quoted text » » without its author (Messenger, LinkedIn); the
// real text follows on the next line (serveur/PROTOCOLE.md §5.1 bis). The
// thread shows it above the bubble, like Messenger (FilView.swift).

import Foundation

/// The quote: its author when known (« Vous »: [moi]), and its text.
struct Citation: Equatable {
    let auteur: String?
    let moi: Bool
    let texte: String
}

/// The quote and the rest of the text, or nil when [texte] doesn't start with one.
func citation(_ texte: String) -> (Citation, String)? {
    guard texte.hasPrefix("↪ "), let fin = texte.firstIndex(of: "\n") else { return nil }
    let reste = String(texte[texte.index(after: fin)...])
    if reste.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return nil }
    let ligne = texte[texte.index(texte.startIndex, offsetBy: 2)..<fin].trimmingCharacters(in: .whitespaces)
    if ligne.hasPrefix("«") && ligne.hasSuffix("»") && ligne.count >= 2 {
        let cite = ligne.dropFirst().dropLast().trimmingCharacters(in: .whitespaces)
        return (Citation(auteur: nil, moi: false, texte: cite), reste)
    }
    if let r = ligne.range(of: " : ") {
        let n = ligne.distance(from: ligne.startIndex, to: r.lowerBound)
        if n > 0 && n <= 60 {
            let auteur = ligne[..<r.lowerBound].trimmingCharacters(in: .whitespaces)
            let moi = auteur == "Vous" || auteur == "Moi"
            let cite = ligne[r.upperBound...].trimmingCharacters(in: .whitespaces)
            return (Citation(auteur: moi ? nil : auteur, moi: moi, texte: cite), reste)
        }
    }
    return (Citation(auteur: nil, moi: false, texte: ligne), reste)
}

/// A message's text without its own quote line.
func sansCitation(_ texte: String) -> String { citation(texte)?.1 ?? texte }

/**
 * The message quoted: the most recent earlier message whose text (without
 * its own quote) starts with the quoted text (shortened: « … »). Nil if none.
 */
func messageCite(_ c: Citation, avant: [Msg]) -> Msg? {
    var cle = c.texte
    for s in ["…", "..."] where cle.hasSuffix(s) { cle = String(cle.dropLast(s.count)) }
    cle = cle.trimmingCharacters(in: .whitespaces)
    guard cle.count >= 2 else { return nil }
    return avant.last { m in
        let t = sansCitation(m.text).trimmingCharacters(in: .whitespacesAndNewlines)
        return t == cle || t.hasPrefix(cle)
    }
}
