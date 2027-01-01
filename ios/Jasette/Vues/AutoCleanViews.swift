import SwiftUI

private func local(_ fr: String, _ en: String) -> String {
    Langue.partagee.anglais ? en : fr
}

private func interval(_ value: Int) -> String { AutoCleanState.interval(value, english: Langue.partagee.anglais) }

private func problem(_ code: String) -> String {
    switch code {
    case "offline": return local("Connecte-toi à ton serveur Jasette.", "Connect to your Jasette server.")
    case "unsupported": return local("Auto-clean indisponible pour cette conversation.", "This conversation does not support Auto-clean.")
    case "timeout": return local("Aucune réponse. Vérifie la connexion et la version du serveur.", "No reply. Check your server connection and version.")
    case "busy": return local("Nettoyage en cours.", "Cleanup in progress.")
    case "invalid": return local("Réglages invalides.", "Invalid settings.")
    default: return local("Nettoyage incomplet. Vérifie la connexion au service.", "Cleanup incomplete. Check your service connection.")
    }
}

struct AutoCleanBanner: View {
    @Environment(Depot.self) private var depot
    let id: String
    let open: () -> Void

    var body: some View {
        if let state = depot.autoClean[id], state.supported {
            let error = depot.autoCleanErrors[id] ?? state.error
            if state.minutes > 0 || state.last > 0 || !error.isEmpty {
                TimelineView(.periodic(from: .now, by: 10)) { time in
                    let left = state.minutesLeft(at: time.date)
                    let soon = state.minutes > 0 && state.next > 0 && left <= 60
                    Button(action: open) {
                        HStack {
                            Image(systemName: "timer")
                                .foregroundStyle(soon || !error.isEmpty ? Theme.danger : Theme.accent)
                            VStack(alignment: .leading, spacing: 2) {
                                if state.last > 0 {
                                    Text(local("Dernier nettoyage le ", "Last cleanup ") + AutoCleanState.formatted(state.last))
                                }
                                if !error.isEmpty {
                                    Text(problem(error))
                                } else if state.busy {
                                    Text(problem("busy"))
                                } else if state.minutes > 0 && state.next > 0 {
                                    if left == 0 {
                                        Text(local("Échéance atteinte, en attente du serveur.", "Cleanup due, waiting for the server."))
                                    } else if soon {
                                        let warning = state.keepFlagged
                                            ? local(". Marque tes messages importants avec un drapeau.", ". Flag important messages.")
                                            : local(". Tous les messages seront effacés, même avec un drapeau.", ". All messages will be cleared, including flagged ones.")
                                        Text(local("Attention, nettoyage dans ", "Cleanup in ") + interval(left) + warning)
                                    } else {
                                        Text(local("Prochain nettoyage le ", "Next cleanup ") + AutoCleanState.formatted(state.next))
                                    }
                                }
                            }
                            .font(Theme.police(12, soon ? .bold : .regular))
                            .foregroundStyle(Theme.texteFort)
                            .multilineTextAlignment(.leading)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .padding(.horizontal, 14).padding(.vertical, 6)
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }
}

struct AutoCleanSheet: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var dismiss
    let id: String
    let name: String
    @State private var minutes: Int?
    @State private var keep: Bool?
    @State private var confirm = false
    @State private var saving = false
    private var state: AutoCleanState? { depot.autoClean[id] }
    private var duration: Int { minutes ?? state?.minutes ?? 0 }
    private var protected: Bool { keep ?? state?.keepFlagged ?? true }
    private var error: String { depot.autoCleanErrors[id] ?? state?.error ?? "" }
    private var pending: Bool { depot.autoCleanPending[id] != nil }
    private var enabled: Bool {
        state?.supported == true && !pending && state?.busy == false && !["offline", "timeout", "unsupported"].contains(error)
    }
    private var changed: Bool { duration != state?.minutes || (duration > 0 && protected != state?.keepFlagged) }

    private func apply() {
        guard enabled && changed else { return }
        saving = true
        depot.setAutoClean(id, minutes: duration, keep: protected)
        if !pending { saving = false }
    }

    private var notice: String {
        let period = interval(duration)
        let detail = local("À chaque intervalle de \(period), le serveur effacera les messages de cette conversation connus du pont dans Jasette et sur ton compte du service, sans les retirer aux autres participants. Cette action est irréversible.",
                           "Every \(period) the server will clear the messages known to this bridge in Jasette and on your service account, without removing them for other participants. This cannot be undone.")
        let exception = protected ? local("Les messages marqués seront conservés.", "Flagged messages will be kept.")
                                  : local("Même les messages marqués seront effacés.", "Even flagged messages will be cleared.")
        return name + "\n\n" + detail + "\n\n" + exception
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                HStack {
                    Label("Auto-clean", systemImage: "timer").font(Theme.police(22, .bold))
                    Spacer()
                    Button(t("Annuler")) { dismiss() }.foregroundStyle(Theme.accent)
                }
                Text(name).foregroundStyle(Theme.textePale)
                if pending {
                    ProgressView()
                } else if !error.isEmpty || state?.supported == false {
                    Text(problem(error.isEmpty ? "unsupported" : error))
                    if ["offline", "timeout", "failure"].contains(error) {
                        Button(local("Réessayer", "Retry")) { depot.requestAutoClean(id) }.foregroundStyle(Theme.accent)
                    }
                }
                if let state, state.supported {
                    if state.last > 0 { Text(local("Dernier nettoyage le ", "Last cleanup ") + AutoCleanState.formatted(state.last)) }
                    if state.minutes > 0 && state.next > 0 { Text(local("Prochain nettoyage le ", "Next cleanup ") + AutoCleanState.formatted(state.next)) }
                    settings.disabled(!enabled)
                    Button {
                        if duration > 0 { confirm = true } else { apply() }
                    } label: {
                        Text(t("Appliquer")).padding(.vertical, 12).frame(maxWidth: .infinity)
                            .background(Theme.accent, in: Capsule()).foregroundStyle(Color.white)
                    }
                    .disabled(!enabled || !changed)
                    .opacity(enabled && changed ? 1 : 0.45)
                }
            }
            .font(Theme.police(15)).foregroundStyle(Theme.texteFort)
            .padding(20)
        }
        .background(FondTheme().ignoresSafeArea())
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        .preferredColorScheme(Theme.schema)
        .task(id: id) { depot.requestAutoClean(id) }
        .onChange(of: pending) { _, waiting in
            if saving && !waiting {
                saving = false
                if error.isEmpty && !changed { dismiss() }
            }
        }
        .alert(local("Activer Auto-clean ?", "Enable Auto-clean?"), isPresented: $confirm) {
            Button(t("Annuler"), role: .cancel) {}
            Button(local("Activer", "Enable"), role: .destructive) { apply() }
        } message: { Text(notice) }
    }

    private var settings: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text(local("Fréquence", "Frequency"))
                Spacer()
                Picker(local("Fréquence", "Frequency"), selection: Binding(get: { duration }, set: { minutes = $0 })) {
                    ForEach(AutoCleanState.intervals, id: \.self) { Text(interval($0)).tag($0) }
                }.labelsHidden().tint(Theme.accent)
            }
            if duration > 0 {
                ForEach([true,false], id: \.self) { choice in
                    Button { keep = choice } label: {
                        HStack {
                            Image(systemName: choice == protected ? "checkmark.circle.fill" : "circle").foregroundStyle(Theme.accent)
                            Text(choice ? local("Tout effacer sauf les messages marqués", "Clear all except flagged messages")
                                 : local("Tout effacer", "Clear all")).multilineTextAlignment(.leading)
                        }
                    }.buttonStyle(.plain)
                }
                Text(protected ? local("Appuie longuement sur un message ou une photo, puis touche le drapeau pour le conserver.", "Long-press a message or photo and tap the flag to keep it.")
                     : local("Les messages marqués seront aussi effacés.", "Flagged messages will also be cleared."))
                    .foregroundStyle(Theme.textePale)
            }
        }
    }
}
