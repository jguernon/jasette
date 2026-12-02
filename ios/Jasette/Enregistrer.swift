// Jasette iOS — « Enregistrer » (the message menu, like Android's
// Enregistrer.kt): a message's images into Photos. Add-only access
// (NSPhotoLibraryAddUsageDescription): Jasette never reads the library.

import Foundation
import Photos
import UniformTypeIdentifiers

enum Enregistrer {
    /// The message's images already received: server path (tagged by Routage) and mime.
    @MainActor
    static func images(_ m: Msg, _ depot: Depot) -> [(String, String)] {
        m.attachments.filter(\.estImage).compactMap { p in depot.medias[p.mediaId].map { ($0, p.mime) } }
    }

    /// Copies them from the server and saves them; the number saved.
    @MainActor
    static func enregistrer(_ m: Msg, _ depot: Depot) async -> Int {
        let chemins = images(m, depot)
        guard !chemins.isEmpty else { return 0 }
        let acces = await PHPhotoLibrary.requestAuthorization(for: .addOnly)
        guard acces == .authorized || acces == .limited else { return 0 }
        var n = 0
        for (c, mime) in chemins {
            // The data with its type: the local copy's name may have no extension.
            guard let url = await depot.fichierLocal(c), let data = try? Data(contentsOf: url) else { continue }
            let options = PHAssetResourceCreationOptions()
            options.uniformTypeIdentifier = UTType(mimeType: mime)?.identifier
            do {
                try await PHPhotoLibrary.shared().performChanges {
                    PHAssetCreationRequest.forAsset().addResource(with: .photo, data: data, options: options)
                }
                n += 1
            } catch {}
        }
        return n
    }
}
