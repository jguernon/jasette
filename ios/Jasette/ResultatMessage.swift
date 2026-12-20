import Foundation

struct ResultatMessage: Identifiable, Sendable {
    struct Cle: Hashable, Sendable {
        let conv: String
        let message: String
    }
    let id: Cle
    let texte: String
    let date: Int64

    func extrait(_ q: String) -> String {
        let position = texte.range(of: q, options: [.caseInsensitive, .diacriticInsensitive])?.lowerBound ?? texte.startIndex
        let debut = texte.index(position, offsetBy: -14, limitedBy: texte.startIndex) ?? texte.startIndex
        return (debut == texte.startIndex ? "" : "…") + texte[debut...].prefix(120).replacingOccurrences(of: "\n", with: " ")
    }

    static func lire(_ v: [String: Any], service s: Service, requete: String) -> [Self]? {
        guard !requete.isEmpty, v.chaine("query") == requete,
              let items = v["items"] as? [[String: Any]] else { return nil }
        return items.prefix(50).compactMap { item -> ResultatMessage? in
            let conv = item.chaine("conv"), id = item.chaine("id"), texte = item.chaine("text")
            guard !conv.isEmpty, !id.isEmpty, !texte.isEmpty, Service.de(conv) == s else { return nil }
            return .init(id: .init(conv: conv, message: id), texte: texte, date: item.entier("time"))
        }
    }

    static func fusion(_ liste: [Self], privee: (String) -> Bool) -> [Self] {
        var vus = Set<Cle>()
        return Array(liste.sorted { $0.date > $1.date }.filter {
            !privee($0.id.conv) && vus.insert($0.id).inserted
        }.prefix(150))
    }
}
