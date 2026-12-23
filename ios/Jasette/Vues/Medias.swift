// Jasette iOS — « Médias » (the thread's ⋮ menu), like Android's Galerie
// (ui/Fil.kt): a grid of the images of the loaded messages, most recent
// first, then the other files. Only the thumbnails on screen are asked for
// (`download`); tapping an image opens it full size.

import SwiftUI
import QuickLook

struct GalerieMedias: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var fermer
    let messages: [Msg]?
    private enum Source: String, CaseIterable {
        case conversations = "Conversations", canaux = "Canaux", tous = "Tous"
    }
    private enum Genre: String, CaseIterable {
        case visuels = "Photos et vidéos", vocaux = "Vocaux", fichiers = "Fichiers"

        func accepte(_ p: Piece) -> Bool {
            if p.estImage || p.estVideo { return self == .visuels }
            return p.estAudio ? self == .vocaux : self == .fichiers
        }
    }
    @State private var genre = Genre.visuels
    @State private var source = Source.conversations
    @State private var demandes = Set<String>()

    private var fils: [Conv] {
        guard messages == nil else { return [] }
        let directs = source == .canaux ? [] : depot.liste(.tout, anciennes: true, caches: true)
        let canaux = source == .conversations ? [] : depot.liste(.groupes)
        return directs + canaux
    }

    private func medias(_ liste: [Conv]) -> [Msg] {
        liste.flatMap { depot.messages[$0.id] ?? [] }
            .filter { !$0.attachments.isEmpty }
            .sorted { $0.time < $1.time }
    }

    @State private var agrandie: String?
    private static let corbeilleCanaux = false // PROJETS.md
    @State private var confirmer = false

    private func vignette(_ p: Piece) -> some View {
        let chemin = depot.medias[p.mediaId]
        return Color.clear
            .aspectRatio(1, contentMode: .fit)
            .overlay {
                ImageDistante(chemin: chemin, cote: 384, remplir: true) {
                    ZStack {
                        Theme.surface
                        if depot.echecsMedias.contains(p.mediaId) {
                            Button("✕") { depot.reessayerMedia(p) }.foregroundStyle(Theme.textePale)
                        } else {
                            ProgressView()
                        }
                    }
                }
            }
            .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 6))
            .contentShape(Rectangle())
            .onTapGesture { if let chemin { agrandie = chemin } }
            .onAppear { depot.demanderMedia(p) }
    }

    var body: some View {
        var vus = Set<String>()
        let liste = fils
        let ids = [false, true].flatMap { canal in
            liste.lazy.filter { $0.large == canal }.prefix(40).map { $0.id }
        }
        let pieces = (messages ?? medias(liste)).reversed().flatMap(\.attachments)
            .filter { !$0.mediaId.isEmpty && !$0.mediaId.hasPrefix("local:") && vus.insert($0.mediaId).inserted }
            .filter { messages != nil || genre.accepte($0) }
        let images = pieces.filter { $0.estImage || (messages == nil && $0.estVideo) }
        let autres = pieces.filter { !$0.estImage && (messages != nil || !$0.estVideo) }
        return NavigationStack {
            ScrollView {
                if pieces.isEmpty {
                    Text(t("Aucun média dans les messages chargés."))
                        .foregroundStyle(Theme.textePale).padding(24)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 110), spacing: 4)], spacing: 4) {
                    ForEach(images, id: \.mediaId) { p in
                        if p.estVideo {
                            FichierGalerie(p: p, video: true).aspectRatio(1, contentMode: .fit)
                        } else {
                            vignette(p)
                        }
                    }
                }
                .padding(.horizontal, 4)
                LazyVStack(alignment: .leading, spacing: 8) {
                    ForEach(autres, id: \.mediaId) { p in
                        if p.estAudio {
                            PieceVocale(deMoi: false, p: p)
                        } else {
                            FichierGalerie(p: p, video: false)
                        }
                    }
                }
                .padding(.horizontal, 16)
            }
            .id(source.rawValue + genre.rawValue)
            .safeAreaInset(edge: .top) {
                if messages == nil {
                    VStack(spacing: 6) {
                        Picker(t("Médias"), selection: $genre) {
                            ForEach(Genre.allCases, id: \.self) { g in
                                Text(t(g.rawValue)).tag(g)
                            }
                        }
                        Picker(t("Conversations"), selection: $source) {
                            ForEach(Source.allCases, id: \.self) { choix in
                                Text(t(choix.rawValue)).tag(choix)
                            }
                        }
                    }
                    .pickerStyle(.segmented).padding(.horizontal).padding(.vertical, 6)
                    .background(Theme.surface)
                }
            }
            .task(id: ids) {
                let nouveaux = ids.filter { demandes.insert($0).inserted }
                depot.prechargerPhotos(nouveaux)
            }
            .background(FondTheme().ignoresSafeArea())
            .navigationTitle(t("Médias"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if Self.corbeilleCanaux && messages == nil && source == .canaux && genre == .visuels {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button { confirmer = true } label: { Image(systemName: "trash") }
                            .accessibilityLabel(t("Vider le cache"))
                            .alert(t("Vider le cache photo des canaux sur cet appareil ?"), isPresented: $confirmer) {
                                Button(t("Annuler"), role: .cancel) {}
                                Button(t("Vider le cache"), role: .destructive) {
                                    source = .conversations
                                    depot.viderPhotosCanaux()
                                }
                            } message: {
                                Text(t("Les messages sont conservés. Les photos seront téléchargées à nouveau au besoin."))
                            }
                    }
                }
                ToolbarItem(placement: .cancellationAction) {
                    Button { fermer() } label: { Image(systemName: "xmark") }.accessibilityLabel(t("Fermer"))
                }
            }
        }
        .preferredColorScheme(.dark)
        .fullScreenCover(item: Binding(get: { agrandie.map { ImageAgrandie(chemin: $0) } }, set: { agrandie = $0?.chemin })) { a in
            ZStack(alignment: .topTrailing) {
                Color.black.ignoresSafeArea()
                ImageDistante(chemin: a.chemin, cote: 2048, remplir: false) { ProgressView() }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                Button { agrandie = nil } label: {
                    Image(systemName: "xmark").font(.system(size: 17, weight: .semibold)).foregroundStyle(.white)
                        .frame(width: 44, height: 44).background(Circle().fill(.black.opacity(0.5)))
                }
                .padding(16)
                .accessibilityLabel(t("Fermer"))
            }
        }
    }
}

private struct ImageAgrandie: Identifiable {
    let chemin: String
    var id: String { chemin }
}

/// Fetch originals on tap only. Scrolling the grid must not download full videos.
private struct FichierGalerie: View {
    @Environment(Depot.self) private var depot
    let p: Piece
    let video: Bool
    @State private var demande = false
    @State private var url: URL?
    @State private var echec = false

    var body: some View {
        let indisponible = echec || depot.echecsMedias.contains(p.mediaId)
        Button {
            echec = false
            demande = true
            if depot.medias[p.mediaId] == nil || indisponible {
                depot.reessayerMedia(p, original: true)
            }
        } label: {
            HStack {
                if demande && !indisponible {
                    ProgressView()
                } else {
                    Image(systemName: video ? "play.circle.fill" : "doc")
                        .font(.system(size: video ? 34 : 18))
                }
                if !video || indisponible {
                    Text(indisponible ? t("Indisponible · réessayer") : (p.name.isEmpty ? p.mime : p.name))
                        .lineLimit(2)
                }
            }
            .padding(10)
            .frame(maxWidth: .infinity, maxHeight: video ? .infinity : nil, alignment: video ? .center : .leading)
            .background(Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 8))
        }
        .disabled(demande && !indisponible)
        .task(id: demande ? depot.medias[p.mediaId] : nil) {
            guard demande, depot.medias[p.mediaId] != nil else { return }
            let fichier = await fichierPiece(p, depot)
            guard !Task.isCancelled else { return }
            url = fichier
            echec = fichier == nil
            demande = false
        }
        .quickLookPreview($url)
    }
}
