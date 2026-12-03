// Jasette iOS — the conversation sounds, like Android's Sons.kt and
// Messenger (`sons_conversation` mark, PROTOCOLE.md §5.5): a set (Bulle,
// Bois, Verre) for sending and receiving, plus the quick emoji's. Only in
// the open conversation, with the app in the foreground; the « ambient »
// audio session keeps them quiet when the ringer switch is on silent, and
// they never interrupt the music. The mp3s are Android's res/raw copies
// (normalized), played lower by the same gains (GAIN_RAW).

import AVFoundation
import Foundation

@MainActor @Observable
final class Sons {
    static let partage = Sons()

    enum Son { case envoye, recu, ecrit, emoji }

    /// The sets, in Réglages order: (id, name).
    nonisolated static let JEUX = [("bulle", "Bulle"), ("bois", "Bois"), ("verre", "Verre"), ("aucun", "Aucun son")]

    /// The volume slider's steps, in %: 100 keeps the base volume, up to 200, 0 mutes (the set stays).
    static let CRANS_VOLUME = [0, 25, 50, 75, 100, 125, 150, 175, 200]
    /// The volume at the 100 % step.
    private static let VOLUME: Float = 0.5
    /// The res/raw copies are normalized: played lower by as much, in dB (Android's GAIN_RAW).
    private static let GAIN_RAW: [String: Float] = [
        "ecrit": 4.62, "emoji": 27.1,
        "envoye_bois": 20.96, "recu_bois": 17.15,
        "envoye_bulle": 17.18, "recu_bulle": 19.25,
        "envoye_verre": 19.65, "recu_verre": 20.25,
    ]
    /// At most one receive sound per 400 ms; an older message (sync, catch-up) is not new.
    private static let ECART_RECU: TimeInterval = 0.4
    private static let RECU_RECENT_MS: Int64 = 120_000

    /// The volume chosen on this device (never synced).
    private(set) var volume: Int
    @ObservationIgnored private var lecteurs: [String: AVAudioPlayer] = [:]
    @ObservationIgnored private var dernierRecu = Date.distantPast
    @ObservationIgnored private var session = false
    /// When each conversation's « … » last went away (Android's `ecritParti`).
    @ObservationIgnored private var ecritParti: [String: Date] = [:]
    private static let ECART_ECRIT: TimeInterval = 3
    @ObservationIgnored private var derniereFrappe = Date.distantPast

    private init() {
        let v = UserDefaults.standard.object(forKey: "volume_sons") as? Int ?? 100
        volume = Sons.CRANS_VOLUME[Sons.cran(v)]
    }

    /// The nearest step's index for a volume.
    static func cran(_ v: Int) -> Int {
        CRANS_VOLUME.indices.min { abs(CRANS_VOLUME[$0] - v) < abs(CRANS_VOLUME[$1] - v) } ?? 4
    }

    func choisirVolume(_ v: Int) {
        guard v != volume else { return }
        volume = v
        UserDefaults.standard.set(v, forKey: "volume_sons")
    }

    private func fichier(_ jeu: String, _ son: Son) -> String? {
        switch (jeu, son) {
        case ("aucun", _): return nil
        case (_, .ecrit): return "ecrit"
        case (_, .emoji): return "emoji"
        case ("bois", .envoye): return "envoye_bois"
        case ("bois", _): return "recu_bois"
        case ("verre", .envoye): return "envoye_verre"
        case ("verre", _): return "recu_verre"
        case (_, .envoye): return "envoye_bulle"
        default: return "recu_bulle"
        }
    }

    /// Plays a sound of [jeu] at the chosen volume (silent with the ringer switch off).
    func jouer(_ jeu: String, _ son: Son) {
        guard volume > 0, let nom = fichier(jeu, son) else { return }
        if !session {
            session = true
            try? AVAudioSession.sharedInstance().setCategory(.ambient, options: [.mixWithOthers])
        }
        let l: AVAudioPlayer
        if let x = lecteurs[nom] {
            l = x
        } else {
            guard let u = Bundle.main.url(forResource: nom, withExtension: "mp3"),
                  let x = try? AVAudioPlayer(contentsOf: u) else { return }
            x.prepareToPlay()
            lecteurs[nom] = x
            l = x
        }
        let r = Float(min(max(volume, 0), 200)) / 100
        let gain = Sons.VOLUME * r * r * powf(10, -(Sons.GAIN_RAW[nom] ?? 0) / 20)
        l.volume = min(gain, 1)
        l.currentTime = 0
        l.play()
    }

    /// The conversation is open and visible, and the sounds are on.
    private func ici(_ conv: String, _ depot: Depot) -> Bool {
        depot.premierPlan && depot.ouverte == conv && depot.marques.sonsConversation != "aucun" && volume > 0
    }

    /// My message goes out (local bubble); [emoji]: the quick emoji.
    func envoi(_ conv: String, emoji: Bool, _ depot: Depot) {
        if ici(conv, depot) { jouer(depot.marques.sonsConversation, emoji ? .emoji : .envoye) }
    }

    /// A new received message (not history, nor a reaction), at [temps] (ms).
    func recu(_ conv: String, temps: Int64, _ depot: Depot) {
        guard ici(conv, depot), temps >= maintenantMs() - Sons.RECU_RECENT_MS else { return }
        guard Date().timeIntervalSince(dernierRecu) >= Sons.ECART_RECU else { return }
        dernierRecu = Date()
        jouer(depot.marques.sonsConversation, .recu)
    }

    /// The « … » appear (§5.11): the typing sound, not again within 3 s of their leaving.
    func ecrit(_ conv: String, _ depot: Depot) {
        if let parti = ecritParti[conv], Date().timeIntervalSince(parti) < Sons.ECART_ECRIT { return }
        if ici(conv, depot) { jouer(depot.marques.sonsConversation, .ecrit) }
    }

    /**
     * Claude writes a draft or a summary (« Répondre avec le contexte »): the
     * typing sound as the text arrives, at most every 420 ms (the sound lasts 0.36 s).
     */
    func redaction(_ conv: String, _ depot: Depot) {
        guard Date().timeIntervalSince(derniereFrappe) >= 0.42 else { return }
        derniereFrappe = Date()
        if ici(conv, depot) { jouer(depot.marques.sonsConversation, .ecrit) }
    }

    /// The « … » just went away.
    func ecritParti(_ conv: String) {
        let t = Date()
        ecritParti = ecritParti.filter { t.timeIntervalSince($0.value) < Sons.ECART_ECRIT }
        ecritParti[conv] = t
    }

    /// Réglages > Sons: a set's preview, the send then the receive 0.5 s later.
    func apercu(_ jeu: String) {
        guard jeu != "aucun" else { return }
        jouer(jeu, .envoye)
        Task {
            try? await Task.sleep(nanoseconds: 500_000_000)
            jouer(jeu, .recu)
        }
    }
}
