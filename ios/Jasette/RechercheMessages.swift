import Foundation

extension Depot {
    // The list owns the task. Ignore late replies, including after dismissal.
    func chercherMessages(_ texte: String) async {
        let q = texte.trimmingCharacters(in: .whitespacesAndNewlines)
        requeteMessages = ""
        trouvesMessages = []
        guard q.count >= 2, !plier(q).isEmpty else { return }
        do { try await Task.sleep(for: .milliseconds(300)) } catch { return }
        requeteMessages = q
        for s in servicesMontres where s != .google && s != .claude && pret(s) {
            commande(s, ["cmd": "search_messages", "text": q, "limit": 50])
        }
        // Google and IA have no search bridge. Scan a snapshot off the UI thread.
        let locaux = messages.filter { id, _ in
            let s = Service.de(id)
            return (s == .google || s == .claude) && !estPrivee(id)
        }
        let travail = Task.detached(priority: .userInitiated) {
            let pli = plier(q)
            var resultat: [ResultatMessage] = []
            for (conv, liste) in locaux {
                for m in liste where !m.local {
                    if Task.isCancelled { return [] as [ResultatMessage] }
                    if plier(m.text).contains(pli) {
                        resultat.append(.init(id: .init(conv: conv, message: m.id), texte: m.text, date: m.time))
                    }
                }
            }
            return Array(resultat.sorted { $0.date > $1.date }.prefix(150))
        }
        let trouves = await withTaskCancellationHandler { await travail.value } onCancel: { travail.cancel() }
        guard !Task.isCancelled, requeteMessages == q else { return }
        ajouterMessagesTrouves(trouves)
    }

    func recevoirMessagesTrouves(_ v: [String: Any], _ s: Service) {
        guard let trouves = ResultatMessage.lire(v, service: s, requete: requeteMessages) else { return }
        trouvesMessages.removeAll { Service.de($0.id.conv) == s }
        ajouterMessagesTrouves(trouves)
    }

    private func ajouterMessagesTrouves(_ nouveaux: [ResultatMessage]) {
        trouvesMessages = ResultatMessage.fusion(trouvesMessages + nouveaux, privee: estPrivee)
    }

    func resultatsMessages(_ filtre: Filtre, _ q: String) -> [ResultatMessage] {
        guard q == requeteMessages else { return [] }
        return Array(trouvesMessages.filter { r in
            let id = r.id.conv
            let service = Service.de(id)
            if case .service(let s) = filtre, s != service { return false }
            guard services.contains(service.cle), !estPrivee(id), !estSpam(id) else { return false }
            if let c = conv(id) { return !enPoubelle(c) }
            return marques.poubelle[id] == nil
        }.prefix(100))
    }
}
