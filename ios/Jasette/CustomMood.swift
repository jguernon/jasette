import SwiftUI
import PhotosUI
import ImageIO

/// Same wire format as desktop and Android. The image is a private photo, never a message.
struct CustomMood: Equatable {
    var sent: UInt32 = 0x326aff
    var received: UInt32 = 0x303034
    var opacity = 70
    var blur = 0
    var white = false
    var token = "-"
    var key: String? { token == "-" ? nil : "@mood/" + token }
    var id: String {
        String(format: "c1:%06x:%06x:%d:%d:", sent, received, opacity, blur) + (white ? "w:" : "b:") + token
    }
    init() {}
    init?(_ value: String?) {
        guard let value, value.utf8.count <= 64 else { return nil }
        let p = value.components(separatedBy: ":")
        func hex(_ s: String, _ n: Int) -> Bool { s.count == n && s.allSatisfy { $0.isHexDigit && $0.isASCII } }
        guard p.count == 7, p[0] == "c1", hex(p[1],6), hex(p[2],6),
              let a = UInt32(p[1], radix: 16), let b = UInt32(p[2], radix: 16),
              let o = Int(p[3]), (0...100).contains(o), let r = Int(p[4]), (0...30).contains(r),
              ["b","w"].contains(p[5]), p[6] == "-" || hex(p[6],32) else { return nil }
        sent = a; received = b; opacity = o; blur = r; white = p[5] == "w"; token = p[6]
    }
    static func ink(_ rgb: UInt32) -> UInt32 {
        func channel(_ shift: UInt32) -> Double {
            let x = Double((rgb >> shift) & 255) / 255
            return x <= 0.04045 ? x / 12.92 : pow((x+0.055)/1.055,2.4)
        }
        return 0.2126 * channel(16) + 0.7152 * channel(8) + 0.0722 * channel(0) > 0.17912878 ? 0 : 0xffffff
    }
    var mood: Mood {
        Mood(id: id, nomFr: "Sur mesure", nomEn: "Custom", envoyeA: sent, envoyeB: sent,
             texte: Self.ink(sent), t1: received, t2: white ? 0xffffff : 0, t3: 0, custom: self)
    }

    static func jpeg(_ data: Data) -> Data? {
        let options: [CFString: Any] = [kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true, kCGImageSourceThumbnailMaxPixelSize: 1920]
        guard let src = CGImageSourceCreateWithData(data as CFData,nil),
              let image = CGImageSourceCreateThumbnailAtIndex(src,0,options as CFDictionary) else { return nil }
        return UIImage(cgImage: image).jpegData(compressionQuality: 0.88)
    }
}

struct MoodWallpaper: View {
    @Environment(Depot.self) private var depot
    let value: CustomMood
    let preview: UIImage?
    @State private var loaded: UIImage?
    @State private var source: String?
    var body: some View {
        let path = value.key.flatMap { depot.marques.contactsPerso[$0]?.photo }
        GeometryReader { g in
            let w = g.size.width, h = g.size.height
            let radius = CGFloat(value.blur) * min(w,h) / 400
            ZStack {
                (value.white ? Color.white : Color.black)
                if let image = preview ?? (source == path ? loaded : nil) {
                    Image(uiImage: image).resizable().scaledToFill()
                        .frame(width: w + 4*radius, height: h + 4*radius)
                        .blur(radius: radius).opacity(Double(value.opacity)/100)
                }
            }.frame(width: w, height: h).clipped()
        }
        .task(id: path) {
            loaded = nil
            guard let path, preview == nil, let url = await depot.fichierLocal(path),
                  !Task.isCancelled else { return }
            source = path
            loaded = UIImage(contentsOfFile: url.path)
        }
    }
}

struct CustomMoodControls: View {
    @Binding var value: CustomMood
    @Binding var jpeg: Data?
    @Binding var busy: Bool
    @Binding var failed: Bool
    @State private var selection: PhotosPickerItem?
    private var english: Bool { Langue.partagee.anglais }
    private func color(_ rgb: Binding<UInt32>) -> Binding<Color> {
        Binding(get: { Color(hex: rgb.wrappedValue) }, set: { c in
            var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
            guard UIColor(c).getRed(&r, green: &g, blue: &b, alpha: &a) else { return }
            func byte(_ f: CGFloat) -> UInt32 { UInt32((min(1,max(0,f))*255).rounded()) }
            rgb.wrappedValue = byte(r)<<16 | byte(g)<<8 | byte(b)
        })
    }
    var body: some View {
        VStack(spacing: 12) {
            ColorPicker(english ? "Bubble 1 · Sent" : "Bulle 1 · Envoi", selection: color($value.sent), supportsOpacity: false)
            ColorPicker(english ? "Bubble 2 · Received" : "Bulle 2 · Réception", selection: color($value.received), supportsOpacity: false)
            HStack {
                PhotosPicker(selection: $selection, matching: .images) {
                    Label(english ? "Wallpaper" : "Fond d’écran", systemImage: "photo")
                }
                Spacer()
                if value.key != nil {
                    Button(english ? "Remove" : "Retirer") {
                        jpeg = nil; value.token = "-"; failed = false
                    }
                }
            }
            Picker(english ? "Background" : "Fond", selection: $value.white) {
                Text(english ? "Black" : "Noir").tag(false)
                Text(english ? "White" : "Blanc").tag(true)
            }.pickerStyle(.segmented)
            if value.key != nil {
                HStack {
                    Text((english ? "Opacity " : "Opacité ") + String(value.opacity) + "%")
                    Slider(value: Binding(get: { Double(value.opacity) }, set: { value.opacity = Int($0) }), in: 0...100, step: 1)
                }
                HStack {
                    Text((english ? "Blur " : "Flou ") + String(value.blur))
                    Slider(value: Binding(get: { Double(value.blur) }, set: { value.blur = Int($0) }), in: 0...30, step: 1)
                }
            }
        }
        .foregroundStyle(Theme.texteFort)
        .onChange(of: selection) { _, item in
            guard let item else { return }
            busy = true; failed = false
            Task {
                defer { busy = false; selection = nil }
                guard let data = try? await item.loadTransferable(type: Data.self),
                      let bytes = await Task.detached(priority: .userInitiated, operation: { CustomMood.jpeg(data) }).value
                else { failed = true; return }
                jpeg = bytes
                value.token = UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased()
            }
        }
    }
}
