import SwiftUI
import WebKit

/// One foreground call, scoped to the authenticated connection's room.
@MainActor
final class AppelIntegre: NSObject, Identifiable, WKScriptMessageHandler, WKNavigationDelegate, WKUIDelegate {
    let id: String
    let conv: String
    let video: Bool
    private weak var depot: Depot?
    private weak var page: WKWebView?
    private var attente: [[String: Any]] = []
    private var fini = false
    private var autorise: Bool
    static let origine = URL(string: "https://appel.jasette.invalid/")!

    init(_ depot: Depot, conv: String, nom: String, video: Bool, invitation: [String: Any]? = nil) {
        self.depot = depot
        self.conv = conv
        self.video = video
        id = invitation?["call_id"] as? String ?? UUID().uuidString
        autorise = invitation == nil
        super.init()
        let service = Service.de(conv)
        let notice = service == .signal ? "Signal" : (service == .telegram ? "Telegram" : "")
        fini = !notice.isEmpty
        recevoir(["action": "init", "noticeService": notice, "name": nom, "video": video, "incoming": invitation != nil,
                  "english": Langue.partagee.anglais, "remaining": invitation?["remaining"] ?? 65000])
    }

    func recevoir(_ v: [String: Any]) {
        if ["failed", "taken", "end"].contains(v.chaine("action")) { fini = true }
        if let page {
            page.callAsyncJavaScript("receive(eventData)", arguments: ["eventData": v], in: nil, in: .page, completionHandler: nil)
        } else if attente.count < 64 { attente.append(v) }
    }

    func fermer() {
        guard let depot, depot.appel === self else { return }
        if !fini {
            depot.commande(Service.de(conv), ["cmd": "call", "call_id": id, "conv": conv, "action": autorise ? "hangup" : "reject"])
        }
        fini = true
        depot.appel = nil
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
        guard message.frameInfo.isMainFrame, let depot, depot.appel === self,
              let s = message.body as? String, let data = s.data(using: .utf8),
              var v = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return }
        let a = v.chaine("action")
        if a == "close" { fermer(); return }
        guard !fini, ["start", "accept", "reject", "hangup", "sdp", "alive"].contains(a) else { return }
        if a == "accept" { autorise = true }
        if a == "reject" || a == "hangup" { fini = true }
        v["conv"] = conv
        v["cmd"] = "call"
        v["call_id"] = id
        depot.commande(Service.de(conv), v)
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        page = webView
        for v in attente { recevoir(v) }
        attente.removeAll()
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        decisionHandler(page == nil && action.navigationType == .other && action.targetFrame?.isMainFrame == true ? .allow : .cancel)
    }

    func webView(_ webView: WKWebView, requestMediaCapturePermissionFor origin: WKSecurityOrigin,
                 initiatedByFrame frame: WKFrameInfo, type: WKMediaCaptureType,
                 decisionHandler: @escaping (WKPermissionDecision) -> Void) {
        let ok = page === webView && !fini && autorise && frame.isMainFrame &&
            origin.host == Self.origine.host && (video || type == .microphone)
        decisionHandler(ok ? .grant : .deny)
    }
}

struct FenetreAppel: UIViewRepresentable {
    let appel: AppelIntegre
    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.allowsInlineMediaPlayback = true
        config.mediaTypesRequiringUserActionForPlayback = []
        config.websiteDataStore = .nonPersistent()
        config.userContentController.add(appel, name: "jasette")
        let view = WKWebView(frame: .zero, configuration: config)
        view.isOpaque = false
        view.backgroundColor = UIColor(red: 11/255, green: 14/255, blue: 21/255, alpha: 1)
        view.scrollView.backgroundColor = .clear
        view.navigationDelegate = appel
        view.uiDelegate = appel
        if let url = Bundle.main.url(forResource: "appel", withExtension: "html"),
           let html = try? String(contentsOf: url, encoding: .utf8) {
            view.loadHTMLString(html, baseURL: AppelIntegre.origine)
        } else { DispatchQueue.main.async { appel.fermer() } }
        return view
    }
    func updateUIView(_ view: WKWebView, context: Context) {}
    static func dismantleUIView(_ view: WKWebView, coordinator: ()) {
        view.configuration.userContentController.removeScriptMessageHandler(forName: "jasette")
        view.setMicrophoneCaptureState(.none)
        view.setCameraCaptureState(.none)
        view.stopLoading()
    }
}
