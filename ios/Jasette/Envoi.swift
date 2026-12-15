// Jasette iOS — sending photos, videos and files (Android's Envoi.kt and
// Depot.envoyerFichier): what the picker, the camera or Files gave is read
// on the device, uploaded to the server that serves the conversation's
// service (`put`, PROTOCOLE.md §6.2), then sent with `send_media` and the
// returned path. A local « Envoi… » bubble shows it right away. The text
// goes with the first file where the service takes a caption (all but
// Google Messages), otherwise as its own message. Videos are not
// recompressed: beyond the service's limit, a clear error.

import AVFoundation
import CoreTransferable
import SwiftUI
import UIKit
import UniformTypeIdentifiers

/**
 * A file chosen for sending: an image read and made upright (HEIC made JPEG),
 * kept as bytes; anything else (video, document, voice message) stays a file
 * in Envoi.dossier, read chunk by chunk when uploaded (never whole in memory).
 */
struct PieceAEnvoyer: Identifiable {
    let id = UUID()
    let donnees: Data?
    let fichier: URL?
    let nom: String
    let mime: String
    /// The thumbnail (an image or a video's first frame).
    let vignette: UIImage?
    var w: Int64 = 0
    var h: Int64 = 0
    /// Size in bytes.
    let taille: Int64

    init(donnees: Data, nom: String, mime: String, vignette: UIImage?, w: Int64 = 0, h: Int64 = 0) {
        self.donnees = donnees
        fichier = nil
        self.nom = nom
        self.mime = mime
        self.vignette = vignette
        self.w = w
        self.h = h
        taille = Int64(donnees.count)
    }

    init(fichier: URL, nom: String, mime: String, vignette: UIImage?) {
        donnees = nil
        self.fichier = fichier
        self.nom = nom
        self.mime = mime
        self.vignette = vignette
        let t = (try? fichier.resourceValues(forKeys: [.fileSizeKey]))?.fileSize ?? 0
        taille = Int64(t)
    }

    /// What `put` reads.
    var source: SourceDepot { donnees.map { .donnees($0) } ?? .fichier(fichier ?? URL(fileURLWithPath: "/dev/null")) }
}

/// A video (or any file) from the photo picker, copied out of its sandbox.
struct FichierPhotos: Transferable {
    let url: URL

    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation(contentType: .movie) { f in SentTransferredFile(f.url) } importing: { recu in
            let dest = Envoi.dossier.appendingPathComponent("\(UUID().uuidString)-\(recu.file.lastPathComponent)")
            try FileManager.default.copyItem(at: recu.file, to: dest)
            return FichierPhotos(url: dest)
        }
    }
}

enum Envoi {
    /// The Jasette server refuses uploads over 200 MiB (§6.2).
    static let limiteServeur: Int64 = 200 << 20

    /// Copies (videos from the picker, the camera's), erased two days later.
    static var dossier: URL {
        let u = FileManager.default.temporaryDirectory.appendingPathComponent("envoi", isDirectory: true)
        try? FileManager.default.createDirectory(at: u, withIntermediateDirectories: true)
        return u
    }

    static func menage() {
        let limite = Date().addingTimeInterval(-2 * 86_400)
        let fm = FileManager.default
        for u in (try? fm.contentsOfDirectory(at: dossier, includingPropertiesForKeys: [.contentModificationDateKey])) ?? [] {
            let d = (try? u.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate ?? .distantPast
            if d < limite { try? fm.removeItem(at: u) }
        }
    }

    /// The file's type from its name, otherwise from [type].
    static func mime(_ nom: String, _ type: UTType? = nil) -> String {
        let ext = (nom as NSString).pathExtension
        if !ext.isEmpty, let m = UTType(filenameExtension: ext)?.preferredMIMEType { return m }
        return type?.preferredMIMEType ?? "application/octet-stream"
    }

    /// An image made upright (EXIF orientation applied); HEIC and the like become JPEG, PNG and GIF stay as they are.
    static func image(_ d: Data, nom: String, mime: String) -> PieceAEnvoyer? {
        guard let ui = UIImage(data: d) else { return nil }
        let w = Int64(ui.size.width * ui.scale), h = Int64(ui.size.height * ui.scale)
        let vignette = reduire(ui, 300)
        if mime == "image/gif" || mime == "image/png" || (mime == "image/jpeg" && ui.imageOrientation == .up) {
            return PieceAEnvoyer(donnees: d, nom: nom, mime: mime, vignette: vignette, w: w, h: h)
        }
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        let droite = UIGraphicsImageRenderer(size: CGSize(width: CGFloat(w), height: CGFloat(h)), format: format).image { _ in
            ui.draw(in: CGRect(x: 0, y: 0, width: CGFloat(w), height: CGFloat(h)))
        }
        guard let jpeg = droite.jpegData(compressionQuality: 0.9) else { return nil }
        let base = (nom as NSString).deletingPathExtension
        return PieceAEnvoyer(donnees: jpeg, nom: (base.isEmpty ? "photo" : base) + ".jpg", mime: "image/jpeg", vignette: vignette, w: w, h: h)
    }

    /**
     * Any file (video, document, voice message): an image is read (made upright),
     * anything else stays a file, copied into [dossier] if it is not there
     * already (a picked file loses its access, a camera's is erased).
     */
    static func fichier(_ url: URL, nom: String? = nil, mime connu: String? = nil) -> PieceAEnvoyer? {
        let n = nom ?? url.lastPathComponent
        let m = connu.flatMap { $0.isEmpty ? nil : $0 } ?? mime(n)
        if m.hasPrefix("image/"), let d = try? Data(contentsOf: url), let p = image(d, nom: n, mime: m) { return p }
        var u = url
        if url.deletingLastPathComponent().standardizedFileURL.path != dossier.standardizedFileURL.path {
            u = dossier.appendingPathComponent("\(UUID().uuidString)-\(url.lastPathComponent)")
            guard (try? FileManager.default.copyItem(at: url, to: u)) != nil else { return nil }
        }
        var v: UIImage?
        if m.hasPrefix("video/") {
            let g = AVAssetImageGenerator(asset: AVURLAsset(url: u))
            g.appliesPreferredTrackTransform = true
            if let cg = try? g.copyCGImage(at: .zero, actualTime: nil) { v = reduire(UIImage(cgImage: cg), 300) }
        }
        return PieceAEnvoyer(fichier: u, nom: n, mime: m, vignette: v)
    }

    static func reduire(_ ui: UIImage, _ cote: CGFloat) -> UIImage {
        let w = ui.size.width, h = ui.size.height
        guard w > 0, h > 0 else { return ui }
        let k = min(1, cote / max(w, h))
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        return UIGraphicsImageRenderer(size: CGSize(width: w * k, height: h * k), format: format).image { _ in
            ui.draw(in: CGRect(x: 0, y: 0, width: w * k, height: h * k))
        }
    }

    /// The send limit (bytes) of a service, like Android's `limiteEnvoi`, capped by the server's.
    static func limite(_ s: Service) -> Int64 {
        let l: Int64 = switch s {
        case .google, .whatsapp, .signal, .telegram, .reddit: 100 << 20
        case .discord, .tiktok: 10 << 20
        case .linkedin, .groupme: 20 << 20
        default: 25 << 20
        }
        return min(l, limiteServeur)
    }

    /// Why [p] can't go to [s], or nil.
    static func refus(_ p: PieceAEnvoyer, _ s: Service) -> String? {
        let l = limite(s)
        if p.taille > l {
            return "« \(p.nom) » \(t("est trop gros pour")) \(s.titre) (\(l >> 20) \(t("Mo au plus")))."
        }
        if s.photosSeulement && !Snapchat.photoPermise(p.mime) {
            return "« \(p.nom) » : \(t(s == .tiktok ? "TikTok : photos JPEG ou PNG seulement." : "Snapchat : photos JPEG ou PNG seulement."))"
        }
        return nil
    }
}

extension Service {
    /// The service takes files (`send_media`): not Bluesky's direct messages, Threads, IRC or Claude.
    var fichiers: Bool { accepte("send_media") && ![.bluesky, .threads, .irc, .claude].contains(self) }

    /// The text can go with a file (`text` of `send_media`): every bridge but Google Messages'.
    var texteAvecFichier: Bool { self != .google }
}

extension Depot {
    /**
     * Sends [pieces] and [texte] into [conv], only on a user action. Returns the
     * refusals (size, type) to show; the others go out one by one.
     */
    @discardableResult
    func envoyerPieces(_ conv: String, _ pieces: [PieceAEnvoyer], texte: String, reponseA: String? = nil) -> [String] {
        let s = Service.de(conv)
        var refus: [String] = []
        var bonnes: [PieceAEnvoyer] = []
        for p in pieces {
            if let r = Envoi.refus(p, s) { refus.append(r) } else { bonnes.append(p) }
        }
        let tx = texte.trimmingCharacters(in: .whitespacesAndNewlines)
        for (i, p) in bonnes.enumerated() {
            envoyerFichier(conv, p, texte: i == 0 && s.texteAvecFichier ? tx : "", reponseA: i == 0 ? reponseA : nil)
        }
        if !s.texteAvecFichier || bonnes.isEmpty {
            envoyer(conv, tx, reponseA: bonnes.isEmpty ? reponseA : nil)
        }
        return refus
    }

    /// One file: the local bubble at once, then `put` and `send_media` (its failure marks the bubble « Échec »).
    func envoyerFichier(_ conv: String, _ p: PieceAEnvoyer, texte: String, reponseA: String?) {
        let maintenant = maintenantMs()
        let tmp = "jasette_\(maintenant)_\(p.id.uuidString.prefix(8))"
        let idLocal = "local:\(p.id.uuidString)"
        if let v = p.vignette { vignettesLocales[idLocal] = v }
        if let f = p.fichier { fichiersLocaux[idLocal] = f }
        Sons.partage.envoi(conv, emoji: false, self)
        var local = Msg(id: tmp, conv: conv, text: texte, fromMe: true, time: maintenant, status: "ENVOI", tmpId: tmp)
        local.attachments = [Piece(mediaId: idLocal, mime: p.mime, name: p.nom, w: p.w, h: p.h)]
        ajouterLocal(local)
        let e = EnvoiFichier(piece: p, texte: texte, reponseA: reponseA)
        envoisFichiers[tmp] = e
        televerserEtEnvoyer(conv, tmp, e)
    }

    /// The upload, then `send_media` with the same tmp_id (also « Réessayer » after a failure).
    func televerserEtEnvoyer(_ conv: String, _ tmp: String, _ e: EnvoiFichier) {
        let s = Service.de(conv)
        let p = e.piece
        Task {
            do {
                let chemin = try await televerser(p.source, nom: p.nom, vers: s)
                var cmd: [String: Any] = ["cmd": "send_media", "conv": conv, "path": chemin, "tmp_id": tmp, "mime": p.mime]
                if !e.texte.isEmpty { cmd["text"] = e.texte }
                if let r = e.reponseA, s.repondable { cmd["reply_to"] = r }
                commande(s, cmd)
            } catch {
                echecLocal(conv, tmp)
                erreur = "\(s.titre) : \((error as? ErreurLien)?.texte ?? error.localizedDescription)"
            }
        }
    }
}

/// A file send kept until its message comes back, to try again after a failure (Android's `envois`).
struct EnvoiFichier {
    let piece: PieceAEnvoyer
    let texte: String
    let reponseA: String?
}

/// The camera (photo or video), when the device has one.
struct Camera: UIViewControllerRepresentable {
    let fini: (PieceAEnvoyer?) -> Void

    static var disponible: Bool { UIImagePickerController.isSourceTypeAvailable(.camera) }

    func makeUIViewController(context: Context) -> UIImagePickerController {
        let c = UIImagePickerController()
        c.sourceType = .camera
        c.mediaTypes = [UTType.image.identifier, UTType.movie.identifier]
        c.delegate = context.coordinator
        return c
    }

    func updateUIViewController(_ c: UIImagePickerController, context: Context) {}

    func makeCoordinator() -> Coordinateur { Coordinateur(fini) }

    final class Coordinateur: NSObject, UIImagePickerControllerDelegate, UINavigationControllerDelegate {
        let fini: (PieceAEnvoyer?) -> Void
        init(_ f: @escaping (PieceAEnvoyer?) -> Void) { fini = f }

        func imagePickerController(_ picker: UIImagePickerController, didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
            if let u = info[.mediaURL] as? URL {
                fini(Envoi.fichier(u, nom: "video_\(maintenantMs()).\(u.pathExtension.isEmpty ? "mov" : u.pathExtension)"))
            } else if let ui = info[.originalImage] as? UIImage, let d = ui.jpegData(compressionQuality: 0.92) {
                fini(Envoi.image(d, nom: "photo_\(maintenantMs()).jpg", mime: "image/heic"))
            } else {
                fini(nil)
            }
        }

        func imagePickerControllerDidCancel(_ picker: UIImagePickerController) { fini(nil) }
    }
}
