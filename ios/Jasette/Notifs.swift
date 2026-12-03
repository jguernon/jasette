// Jasette iOS — local notifications, without any server change. iOS keeps
// no connection in the background (Android has a foreground service): a
// message is announced only while the app is connected, that is in the
// foreground (a banner for another conversation than the open one) and
// for about 25 s after leaving it (the connection is kept that long with
// a background task, then closed as before). Muted (sourdine), spam and
// private conversations never notify. With the app closed, the Jasette
// server sends push notifications through APNs (Push.swift, PROTOCOLE.md §11).

import Foundation
import UIKit
import UserNotifications

@MainActor
final class Notifs: NSObject, UNUserNotificationCenterDelegate {
    static let partage = Notifs()

    /// Chosen in Réglages (off until the person turns it on and iOS allows it).
    var actives: Bool {
        get { UserDefaults.standard.bool(forKey: "notifications") }
        set { UserDefaults.standard.set(newValue, forKey: "notifications") }
    }

    /// A tap on a notification: the conversation to open (kept until the list is there).
    var ouvrir: ((String) -> Void)? {
        didSet {
            if let o = ouvrir, let c = enAttente {
                enAttente = nil
                o(c)
            }
        }
    }
    fileprivate var enAttente: String?
    /// The messages already announced (an edit or a reaction comes again as `message`).
    private var annonces = Set<String>()

    override private init() {
        super.init()
        UNUserNotificationCenter.current().delegate = self
    }

    /// Turns them on: asks iOS the first time. False when iOS refuses (Settings > Jasette).
    func activer(_ oui: Bool) async -> Bool {
        guard oui else {
            actives = false
            Push.partage.desinscrire()
            return true
        }
        let c = UNUserNotificationCenter.current()
        let ok = (try? await c.requestAuthorization(options: [.alert, .sound, .badge])) ?? false
        actives = ok
        if ok { Push.partage.inscrire() }
        return ok
    }

    /// The app opened: the icon's badge (set by the server's pushes) goes back to 0.
    func remettreBadge() {
        UNUserNotificationCenter.current().setBadgeCount(0)
    }

    /// A message received: a notification, unless off, from me, too old, or its conversation is open on screen.
    func annoncer(_ m: Msg, conv: Conv, nom: String, depot: Depot, ouverteIci: Bool) {
        guard actives, !m.fromMe, !ouverteIci, maintenantMs() - m.time < 120_000 else { return }
        let id = conv.id
        guard !depot.estEnSourdine(id), !depot.estSpam(id), !depot.estPrivee(id), !depot.enPoubelle(conv),
              annonces.insert(m.id).inserted else { return }
        if annonces.count > 500 { annonces = [m.id] }
        let contenu = UNMutableNotificationContent()
        contenu.title = nom
        var sans = m
        sans.text = sansCitation(m.text)
        let texte = Resume.conversation(apercuPieces(sans), fromMe: false, snapchat: conv.service == .snapchat)
        contenu.body = conv.group && !m.sender.isEmpty ? "\(m.sender) : \(texte)" : texte
        contenu.subtitle = conv.group ? "" : conv.service.titre
        contenu.threadIdentifier = id
        contenu.sound = .default
        contenu.userInfo = ["conv": id]
        let r = UNNotificationRequest(identifier: "\(id)|\(m.id)", content: contenu, trigger: nil)
        UNUserNotificationCenter.current().add(r)
    }

    /// The conversation is read here: its notifications go.
    func effacer(_ conv: String) {
        let c = UNUserNotificationCenter.current()
        c.getDeliveredNotifications { l in
            let ids = l.filter { $0.request.content.threadIdentifier == conv }.map(\.request.identifier)
            if !ids.isEmpty { c.removeDeliveredNotifications(withIdentifiers: ids) }
        }
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                            withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void) {
        // A push while the app is open (the server sends none to a connected device, but a race
        // is possible): the local notifications already announce it, nothing is doubled.
        if notification.request.trigger is UNPushNotificationTrigger {
            completionHandler([])
            return
        }
        completionHandler([.banner, .list, .sound])
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                            withCompletionHandler completionHandler: @escaping () -> Void) {
        let conv = response.notification.request.content.userInfo["conv"] as? String
        Task { @MainActor in
            if let conv {
                if let o = Notifs.partage.ouvrir { o(conv) } else { Notifs.partage.enAttente = conv }
            }
            completionHandler()
        }
    }
}
