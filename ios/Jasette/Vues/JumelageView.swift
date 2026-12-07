// Jasette iOS — pairing with a server (PROTOCOLE.md §3.3): address and
// code, then the verification code to compare before sending anything
// that depends on the code. The same flow pairs an extra server
// (Réglages > Autres serveurs > Ajouter un serveur), with [surAjout].

import SwiftUI
import UIKit

struct JumelageView: View {
    @Environment(Depot.self) private var depot
    @State private var adresse = ""
    @State private var code = ""
    @State private var nom = UIDevice.current.name
    @State private var verification: Jumelage.Verification?
    @State private var occupe = false
    @State private var erreur: String?
    /// Set: pairing an extra server (kept beside the main one), called once it is added.
    var surAjout: (() -> Void)? = nil

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                HStack(spacing: 14) {
                    Image("Logo").resizable().frame(width: 64, height: 64)
                        .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 15))
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Jasette").font(Theme.police(34, .bold)).foregroundStyle(Theme.texteFort)
                        Text(surAjout == nil ? t("Utiliser mon serveur Jasette") : t("Ajouter un serveur"))
                            .font(Theme.police(15)).foregroundStyle(Theme.textePale)
                    }
                }
                .padding(.top, 24)

                if let v = verification {
                    confirmation(v)
                } else {
                    formulaire
                }

                if let erreur {
                    Text(erreur).font(Theme.police(16)).foregroundStyle(Theme.danger)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Text(versionAffichee).font(Theme.police(11)).foregroundStyle(Theme.textePale)
            }
            .padding(.horizontal, 20)
            .padding(.bottom, 30)
        }
        .scrollDismissesKeyboard(.interactively)
        .background(FondTheme().ignoresSafeArea())
        #if DEBUG
        .task { await essai() }
        #endif
    }

    private var formulaire: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(t("Sur un appareil déjà jumelé : Réglages > Serveur Jasette > Jumeler un appareil (ou, sur le serveur : jasette-serveur --jumeler). Entre ici son adresse et le code affiché."))
                .font(Theme.police(16)).foregroundStyle(Theme.texte)
                .fixedSize(horizontal: false, vertical: true)
            champ(t("Adresse du serveur"), texte: $adresse, exemple: t("ex.") + " serveur.tail1234.ts.net")
                .keyboardType(.URL)
            champ(t("Code de jumelage"), texte: $code, exemple: t("ex.") + " 123 456")
                .keyboardType(.numberPad)
            champ(t("Nom de cet appareil"), texte: $nom, exemple: "iPhone")
            // Never greyed out for an empty field: it says what is missing instead
            // (App Review, iPad: a greyed button read as a bug).
            Button {
                if adresse.trimmingCharacters(in: .whitespaces).isEmpty {
                    erreur = t("Entre l'adresse du serveur.")
                } else if code.filter(\.isNumber).count != 6 {
                    erreur = t("Le code de jumelage a 6 chiffres.")
                } else {
                    Task { await verifier() }
                }
            } label: {
                HStack {
                    if occupe { ProgressView().tint(.white) }
                    Text(t("Continuer")).bold()
                }
                .frame(maxWidth: .infinity, minHeight: 48)
            }
            .buttonStyle(.borderedProminent)
            .disabled(occupe)
        }
    }

    private func champ(_ titre: String, texte: Binding<String>, exemple: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(titre).font(Theme.police(13, .semibold)).foregroundStyle(Theme.textePale)
            TextField(exemple, text: texte)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .padding(12)
                .background(Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 10))
                .foregroundStyle(Theme.texteFort)
        }
    }

    private func confirmation(_ v: Jumelage.Verification) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("\(t("Le serveur")) \(v.adresse) \(t("affiche-t-il ce code de vérification ?"))")
                .font(Theme.police(17)).foregroundStyle(Theme.texte)
                .fixedSize(horizontal: false, vertical: true)
            Text(groupe(v.codeVerification))
                .font(.system(size: 44, weight: .bold, design: .monospaced))
                .foregroundStyle(Theme.texteFort)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 14)
                .background(Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12))
            Button {
                Task { await jumeler(v) }
            } label: {
                HStack {
                    if occupe { ProgressView().tint(.white) }
                    Text(t("Oui, jumeler")).bold()
                }
                .frame(maxWidth: .infinity, minHeight: 48)
            }
            .buttonStyle(.borderedProminent)
            .disabled(occupe)
            Button(role: .cancel) {
                verification = nil
                erreur = t("Jumelage annulé : les codes ne correspondaient pas.")
            } label: {
                Text(t("Non, annuler")).frame(maxWidth: .infinity, minHeight: 44)
            }
            .buttonStyle(.bordered)
            .disabled(occupe)
        }
    }

    private func groupe(_ c: String) -> String {
        c.count == 6 ? "\(c.prefix(3)) \(c.suffix(3))" : c
    }

    private func verifier() async {
        occupe = true
        erreur = nil
        defer { occupe = false }
        do {
            let v = try await Jumelage.verifier(adresse: adresse, code: code)
            if surAjout != nil && depot.dejaJumele(empreinte: v.empreinte) {
                erreur = t("Ce serveur est déjà jumelé.")
                return
            }
            verification = v
        } catch {
            erreur = error.localizedDescription
        }
    }

    private func jumeler(_ v: Jumelage.Verification) async {
        occupe = true
        erreur = nil
        defer { occupe = false }
        do {
            let c = try await Jumelage.jumeler(v, nom: nom.isEmpty ? "iPhone" : nom)
            verification = nil
            if let surAjout {
                depot.ajouterServeur(c)
                surAjout()
            } else {
                depot.jumele(c)
            }
        } catch {
            verification = nil
            erreur = error.localizedDescription
        }
    }

    #if DEBUG
    /// `-essaiSuppAdresse` / `-essaiSuppCode`: the same for an extra server.
    private func essai() async {
        let suffixe = surAjout == nil ? "" : "Supp"
        guard let a = Essai.valeur("essai\(suffixe)Adresse"), let c = Essai.valeur("essai\(suffixe)Code") else { return }
        adresse = a
        code = c
        if let n = Essai.valeur("essaiNom") { nom = n }
        try? await Task.sleep(nanoseconds: 800_000_000)
        await verifier()
        guard let v = verification, Essai.valeur("essaiArret") != "verification" else { return }
        try? await Task.sleep(nanoseconds: 800_000_000)
        await jumeler(v)
    }
    #endif
}
