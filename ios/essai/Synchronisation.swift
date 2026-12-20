import Foundation

// No UI localization in this standalone model test.
func t(_ texte: String) -> String { texte }

@main
struct Synchronisation {
    static func main() throws {
        let eero = Conv(["id": "y:eero", "name": "Eero", "source_ia": "chatgpt"])
        precondition(eero.name == "Eero" && eero.titreService == "ChatGPT" && eero.logoMarque == "service-chatgpt")
        precondition(Conv(["id": "y:wait-for-me"]).logoMarque == "service-etoile")
        precondition(Conv(["id": "y:claude"]).titreService == "Claude")
        let service = Service.messenger
        let ev = service.prefixer(["query": "ecole", "items": [
            ["conv": "a", "id": "1", "time": 30, "text": "École"],
            ["conv": "b", "id": "1", "time": 10, "text": "École"]
        ]])
        precondition(ResultatMessage.lire(ev, service: service, requete: "autre") == nil)
        let recus = ResultatMessage.lire(ev, service: service, requete: "ecole")!
        let sms = ResultatMessage(id: .init(conv: "sms", message: "1"), texte: "École", date: 20)
        let liste = ResultatMessage.fusion(recus + recus + [sms]) { _ in false }
        precondition(liste.map { $0.date } == [30, 20, 10])
        precondition(ResultatMessage.fusion(liste) { $0 == service.prefixe + "a" }.count == 2)
        let data = try Data(contentsOf: URL(fileURLWithPath: CommandLine.arguments[1]))
        let scenarios = try JSONSerialization.jsonObject(with: data) as! [[String: Any]]
        precondition(!scenarios.isEmpty)
        var echecs = 0
        for s in scenarios {
            let avant = (s["avant"] as! [[String: Any]]).map(Msg.init)
            let recus = (s["recus"] as! [[String: Any]]).map(Msg.init)
            for mode in ["page", "copie"] {
                let attendu = (s.objet("mobile") ?? s)[mode] as! [String]
                let ids = fusionner(avant, recus, autorite: mode == "page").map(\.id)
                if ids != attendu {
                    print("\(s.chaine("nom")) (\(mode)) — attendu \(attendu), obtenu \(ids)")
                    echecs += 1
                }
            }
        }
        print("\(scenarios.count) scénarios de synchronisation, \(echecs) échec(s)")
        if echecs > 0 { exit(1) }
    }
}
