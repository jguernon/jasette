// Jasette iOS — voice messages and videos in the thread, like Android's
// ui/Vocal.kt: a voice message plays in its bubble (one at a time, pause
// and resume, its waveform and time); the microphone of the send bar
// records one (AAC in an `.m4a`, what Android writes when it can't write
// Ogg), sent through the usual file path (Envoi.swift). A received video
// is fetched when it appears in the thread (as on Android and the desktop),
// shows its first frame and plays full screen (AVKit). A voice message is
// fetched at the first tap.

import AVFoundation
import AVKit
import SwiftUI
import UIKit

/// Number of bars in a voice message's waveform (as on the desktop and Android).
let BARRES_VOCAL = 34

/// A voice message's waveform (bars from 0.08 to 1) and its length in seconds (0 if unknown).
struct Onde {
    let barres: [Double]
    let duree: Double
}

/// The voice messages being played (one at a time).
@MainActor
@Observable
final class Vocal: NSObject, AVAudioPlayerDelegate {
    static let partage = Vocal()

    /// The waveforms already computed, by attachment.
    var ondes: [String: Onde] = [:]
    /// The attachment playing now, and where it is (seconds).
    private(set) var enCours: String?
    private(set) var position: Double = 0
    /// Where each paused voice message stopped.
    var pauses: [String: Double] = [:]
    /// Tapped before its file had arrived: played as soon as it is there.
    var attente: String?
    /// Could not be read (unknown format, damaged file).
    var illisibles: Set<String> = []

    @ObservationIgnored private var lecteur: AVAudioPlayer?
    @ObservationIgnored private var suivi: Timer?
    @ObservationIgnored private var calculs: Set<String> = []

    /// Play, or pause if it is the one playing.
    func basculer(_ id: String, _ url: URL) {
        if enCours == id {
            pauses[id] = position
            arreter()
            return
        }
        arreter()
        illisibles.remove(id)
        let duree = ondes[id]?.duree ?? 0
        var depuis = pauses.removeValue(forKey: id) ?? 0
        if duree > 0 && depuis >= duree - 0.05 { depuis = 0 }
        do {
            let s = AVAudioSession.sharedInstance()
            try? s.setCategory(.playback, mode: .spokenAudio)
            try? s.setActive(true)
            let l = try AVAudioPlayer(contentsOf: url)
            l.delegate = self
            l.currentTime = depuis
            guard l.play() else { throw ErreurLien(texte: "lecture") }
            lecteur = l
            enCours = id
            position = depuis
            suivi = Timer.scheduledTimer(withTimeInterval: 0.05, repeats: true) { [weak self] _ in
                MainActor.assumeIsolated { self?.suivre() }
            }
        } catch {
            illisibles.insert(id)
            arreter()
        }
    }

    /// Stops whatever plays (the position is not kept: see [basculer] for a pause).
    func arreter() {
        suivi?.invalidate()
        suivi = nil
        lecteur?.stop()
        lecteur = nil
        enCours = nil
        position = 0
    }

    private func suivre() {
        guard let l = lecteur, l.isPlaying else { return }
        position = l.currentTime
    }

    nonisolated func audioPlayerDidFinishPlaying(_ player: AVAudioPlayer, successfully flag: Bool) {
        MainActor.assumeIsolated {
            if lecteur === player { arreter() }
        }
    }

    nonisolated func audioPlayerDecodeErrorDidOccur(_ player: AVAudioPlayer, error: Error?) {
        MainActor.assumeIsolated {
            if lecteur === player, let id = enCours {
                illisibles.insert(id)
                arreter()
            }
        }
    }

    /// Computes the waveform of [url] once, off the main thread.
    func demanderOnde(_ id: String, _ url: URL) {
        guard ondes[id] == nil, calculs.insert(id).inserted else { return }
        Task.detached(priority: .utility) {
            let o = calculerOnde(url)
            await MainActor.run {
                // Kept even when unreadable (flat bars): never computed twice.
                Vocal.partage.ondes[id] = o ?? Onde(barres: Array(repeating: 0.15, count: BARRES_VOCAL), duree: 0)
            }
        }
    }
}

/**
 * The waveform and length of a sound file: decoded by AVAudioFile (whatever
 * iOS reads: m4a, mp3, wav, Ogg Opus on recent systems), one energy value
 * every 50 ms, then gathered into [BARRES_VOCAL] bars normalised like
 * Android's. Nil if the file can't be decoded. At most 15 minutes are read.
 */
nonisolated func calculerOnde(_ url: URL) -> Onde? {
    guard let f = try? AVAudioFile(forReading: url) else { return nil }
    let format = f.processingFormat
    let taux = format.sampleRate
    guard taux > 0, let tampon = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 8192) else { return nil }
    let parBloc = max(1, Int(taux / 20))
    var energies: [Double] = []
    var somme = 0.0
    var n = 0
    var total: Int64 = 0
    while energies.count < 15 * 60 * 20 {
        do { try f.read(into: tampon) } catch { break }
        let k = Int(tampon.frameLength)
        if k == 0 { break }
        guard let canaux = tampon.floatChannelData else { return nil }
        let nc = Int(format.channelCount)
        for i in 0..<k {
            var v = 0.0
            for c in 0..<nc { v += Double(canaux[c][i]) }
            v /= Double(max(1, nc))
            somme += v * v
            n += 1
            if n >= parBloc {
                energies.append((somme / Double(n)).squareRoot())
                somme = 0
                n = 0
            }
        }
        total += Int64(k)
    }
    if n > 0 { energies.append((somme / Double(n)).squareRoot()) }
    if energies.isEmpty { return nil }
    return Onde(barres: barresDe(energies), duree: Double(total) / taux)
}

/// [BARRES_VOCAL] bars from the energy values: mean per slice, then the loudest at 1 (power 0.7, 0.08 at least).
nonisolated func barresDe(_ energies: [Double]) -> [Double] {
    let par = max(1, (energies.count + BARRES_VOCAL - 1) / BARRES_VOCAL)
    var brut: [Double] = []
    var i = 0
    while i < energies.count {
        let tranche = energies[i..<min(i + par, energies.count)]
        brut.append((tranche.reduce(0) { $0 + $1 * $1 } / Double(tranche.count)).squareRoot())
        i += par
    }
    let max = Swift.max(brut.max() ?? 0, 0.0001)
    return (0..<BARRES_VOCAL).map { k in k < brut.count ? Swift.max(pow(brut[k] / max, 0.7), 0.08) : 0.08 }
}

/// « 0:15 ».
func dureeVocale(_ secondes: Double) -> String {
    let s = Swift.max(0, Int(secondes))
    return "\(s / 60):\(String(format: "%02d", s % 60))"
}

/**
 * A voice message being recorded (the microphone of the send bar): one at a
 * time, into Envoi.dossier. AAC in an `.m4a` (iOS doesn't write Ogg/Opus),
 * as Android does where it can't write Ogg.
 */
@MainActor
enum Enregistrement {
    private static var enregistreur: AVAudioRecorder?

    /// Asks for the microphone (only on the user's tap), then whether it may be used.
    static func permission() async -> Bool {
        switch AVAudioApplication.shared.recordPermission {
        case .granted: return true
        case .denied: return false
        default: return await AVAudioApplication.requestRecordPermission()
        }
    }

    /// Starts recording; false if the microphone can't be opened.
    static func commencer() -> Bool {
        annuler()
        Vocal.partage.arreter()
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "yyyyMMdd-HHmmss"
        let u = Envoi.dossier.appendingPathComponent("vocal-\(f.string(from: Date())).m4a")
        let reglages: [String: Any] = [
            AVFormatIDKey: kAudioFormatMPEG4AAC,
            AVSampleRateKey: 44_100,
            AVNumberOfChannelsKey: 1,
            AVEncoderBitRateKey: 64_000,
        ]
        do {
            let s = AVAudioSession.sharedInstance()
            try s.setCategory(.playAndRecord, mode: .default, options: [.defaultToSpeaker, .allowBluetooth])
            try s.setActive(true)
            let e = try AVAudioRecorder(url: u, settings: reglages)
            guard e.record() else { throw ErreurLien(texte: "micro") }
            enregistreur = e
            return true
        } catch {
            try? FileManager.default.removeItem(at: u)
            return false
        }
    }

    /// Stops and gives the file to send; nil if nothing usable was recorded (too short).
    static func terminer() -> URL? {
        guard let e = enregistreur else { return nil }
        enregistreur = nil
        let duree = e.currentTime
        e.stop()
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
        let u = e.url
        let taille = (try? u.resourceValues(forKeys: [.fileSizeKey]))?.fileSize ?? 0
        if duree < 0.5 || taille == 0 {
            try? FileManager.default.removeItem(at: u)
            return nil
        }
        return u
    }

    /// Stops and throws the recording away.
    static func annuler() {
        if let u = terminer() { try? FileManager.default.removeItem(at: u) }
    }
}

/// The local file of an attachment: a send from here, or the server's copy (fetched).
@MainActor
func fichierPiece(_ p: Piece, _ depot: Depot) async -> URL? {
    if let u = depot.fichiersLocaux[p.mediaId] { return u }
    guard let chemin = depot.medias[p.mediaId] else { return nil }
    return await depot.fichierLocal(chemin)
}

/**
 * A voice message in the thread: play or pause, the waveform (played bars
 * strong, the rest pale) and the time, in a bubble of the message's colors.
 * The file is fetched at the first tap, then played right away.
 */
struct PieceVocale: View {
    @Environment(Depot.self) private var depot
    @Environment(\.moodFil) private var mood
    let deMoi: Bool
    let p: Piece
    @State private var url: URL?
    private var v: Vocal { Vocal.partage }

    var body: some View {
        let id = p.mediaId
        let joue = v.enCours == id
        let echec = v.illisibles.contains(id) || (url == nil && depot.echecsMedias.contains(id))
        let attente = url == nil && v.attente == id && !echec
        let onde = v.ondes[id]
        let duree = onde?.duree ?? 0
        let pos = joue ? v.position : (v.pauses[id] ?? 0)
        let fraction = duree > 0 ? min(1, max(0, pos / duree)) : 0
        let fort: Color = deMoi ? (mood?.texteEnvoye ?? .white) : (mood != nil ? Theme.texteFort : Theme.accent)
        let pale = fort.opacity(deMoi ? 0.45 : 0.3)
        HStack(spacing: 10) {
            ZStack {
                if attente {
                    ProgressView().tint(fort).controlSize(.small)
                } else if joue {
                    HStack(spacing: 5) {
                        ForEach(0..<2, id: \.self) { _ in RoundedRectangle(cornerRadius: Theme.carre ? 0 : 2).fill(fort).frame(width: 6, height: 20) }
                    }
                } else {
                    Image(systemName: "play.fill").font(.system(size: 22)).foregroundStyle(fort)
                }
            }
            .frame(width: 26, height: 26)
            HStack(spacing: 2) {
                ForEach(0..<BARRES_VOCAL, id: \.self) { i in
                    let h = onde?.barres[i] ?? 0.15
                    let jouee = (Double(i) + 0.5) / Double(BARRES_VOCAL) <= fraction
                    RoundedRectangle(cornerRadius: Theme.carre ? 0 : 2).fill(jouee ? fort : pale).frame(width: 3, height: 4 + 26 * h)
                }
            }
            .frame(height: 30)
            Text(echec ? t("Indisponible") : joue || pos > 0 ? dureeVocale(pos) : duree > 0 ? dureeVocale(duree) : "–:––")
                .font(.caption.monospacedDigit())
                .foregroundStyle(echec && !deMoi ? Theme.danger : fort)
        }
        .padding(.leading, 12).padding(.trailing, 14).padding(.vertical, 9)
        .background {
            let forme = RoundedRectangle(cornerRadius: Theme.carre ? 0 : 20)
            if deMoi {
                if let mood { forme.fill(mood.envoye) } else { forme.fill(Theme.accent) }
            } else {
                forme.fill(mood?.recue ?? Theme.surface)
            }
        }
        .contentShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 20))
        .onTapGesture { toucher() }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(joue ? t("Pause") : t("Écouter le message vocal"))
        .accessibilityAddTraits(.isButton)
        // The file arrived: its waveform, and the playback asked for by the tap that fetched it.
        .task(id: "\(depot.medias[id] ?? "")|\(depot.fichiersLocaux[id] != nil)") {
            guard url == nil, depot.medias[id] != nil || depot.fichiersLocaux[id] != nil else { return }
            guard let u = await fichierPiece(p, depot) else { return }
            url = u
            v.demanderOnde(id, u)
            if v.attente == id {
                v.attente = nil
                v.basculer(id, u)
            }
        }
    }

    private func toucher() {
        let id = p.mediaId
        if let url {
            v.basculer(id, url)
            return
        }
        // Not there yet: fetched, then played when it arrives (a failure is retried this way).
        v.attente = id
        v.illisibles.remove(id)
        if depot.medias[id] == nil { depot.reessayerMedia(p) }
    }
}

/**
 * A video in the thread: a frame with ▶ in the video's own shape, its first
 * image once the file is here (fetched as soon as it appears, at full
 * resolution), played full screen at a tap.
 */
struct PieceVideo: View {
    @Environment(Depot.self) private var depot
    let deMoi: Bool
    let p: Piece
    @State private var url: URL?
    @State private var vignette: UIImage?
    @State private var attente = false
    @State private var lire = false

    private var ratio: CGFloat {
        if let v = vignette, v.size.height > 0 { return max(0.5, min(2, v.size.width / v.size.height)) }
        return p.w > 0 && p.h > 0 ? max(0.5, min(2, CGFloat(p.w) / CGFloat(p.h))) : 16.0 / 9.0
    }

    var body: some View {
        let echec = url == nil && depot.echecsMedias.contains(p.mediaId)
        ZStack {
            if let vignette {
                Image(uiImage: vignette).resizable().scaledToFill()
            } else {
                Theme.surface
            }
            if attente && !echec {
                ProgressView().tint(.white)
            } else {
                Image(systemName: "play.circle.fill").font(.system(size: 44))
                    .foregroundStyle(.white.opacity(0.92))
                    .shadow(radius: 4)
            }
            if vignette == nil {
                VStack {
                    Spacer()
                    Text(echec ? t("Indisponible · réessayer") : attente ? t("Téléchargement…") : (p.name.isEmpty ? t("Vidéo") : p.name))
                        .font(Theme.police(12))
                        .foregroundStyle(echec ? Theme.danger : Theme.texte)
                        .lineLimit(1)
                        .padding(8)
                }
            }
        }
        .frame(width: 240, height: 240 / ratio)
        .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16))
        .contentShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16))
        .onTapGesture {
            if url != nil {
                lire = true
            } else {
                attente = true
                if depot.medias[p.mediaId] == nil || echec { depot.reessayerMedia(p, original: true) }
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(p.name.isEmpty ? t("Vidéo") : p.name)
        .accessibilityAddTraits(.isButton)
        .onAppear { depot.demanderMedia(p, original: true) }
        .task(id: depot.medias[p.mediaId] ?? "") {
            guard url == nil, depot.medias[p.mediaId] != nil else { return }
            guard let u = await fichierPiece(p, depot) else {
                attente = false
                return
            }
            url = u
            vignette = await Task.detached { premiereImage(u) }.value
            if attente {
                attente = false
                lire = true
            }
        }
        .fullScreenCover(isPresented: $lire) {
            if let url { LecteurVideo(url: url) }
        }
    }
}

/// A video's first frame, reduced (nil if unreadable).
nonisolated func premiereImage(_ u: URL) -> UIImage? {
    let g = AVAssetImageGenerator(asset: AVURLAsset(url: u))
    g.appliesPreferredTrackTransform = true
    g.maximumSize = CGSize(width: 600, height: 600)
    guard let cg = try? g.copyCGImage(at: .zero, actualTime: nil) else { return nil }
    return UIImage(cgImage: cg)
}

/// Full screen playback (AVKit), started at once; ✕ closes.
struct LecteurVideo: View {
    let url: URL
    @Environment(\.dismiss) private var fermer
    @State private var lecteur: AVPlayer?

    var body: some View {
        ZStack(alignment: .topTrailing) {
            Color.black.ignoresSafeArea()
            if let lecteur {
                VideoPlayer(player: lecteur).ignoresSafeArea(edges: .bottom)
            }
            Button { fermer() } label: {
                Image(systemName: "xmark").font(.system(size: 17, weight: .semibold)).foregroundStyle(.white)
                    .frame(width: 44, height: 44).background(Circle().fill(.black.opacity(0.5)))
            }
            .padding(16)
            .accessibilityLabel(t("Fermer"))
        }
        .onAppear {
            Vocal.partage.arreter()
            try? AVAudioSession.sharedInstance().setCategory(.playback, mode: .moviePlayback)
            try? AVAudioSession.sharedInstance().setActive(true)
            let l = AVPlayer(url: url)
            lecteur = l
            l.play()
        }
        .onDisappear { lecteur?.pause() }
    }
}
