//! Several accounts of one service (Messenger, Matrix, Mastodon, XMPP, Zulip): the
//! `comptes` event and its rows in Accounts (pont-matrix/comptes.go, PROTOCOLE.md).

use super::*;
use crate::ouverts::tr;

/// A known account of a service.
#[derive(Clone, Debug, PartialEq)]
pub(crate) struct CompteServ {
    /// « 1 », « 2 »…: what commands say in `compte`.
    pub id: String,
    pub numero: u32,
    /// Position shown in the UI only. Routing always uses id / numero.
    pub rang: u32,
    pub nom: String,
    pub adresse: String,
    pub etat: Etat,
    /// Matrix: its recovery key is awaited.
    pub besoin_cle: bool,
}

impl CompteServ {
    /// The same stable number as the bridge, even after another account is removed.
    pub fn numero(&self) -> u32 {
        self.numero
    }

    pub fn libelle(&self) -> String {
        let adresse = self.etiquette().trim();
        let texte = if adresse.is_empty() {
            tr("Compte", "Account")
        } else {
            adresse
        };
        format!("{} - {texte}", self.rang)
    }

    /// Short: whose conversation or question it is.
    pub fn etiquette(&self) -> &str {
        if self.adresse.trim().is_empty() {
            &self.nom
        } else {
            &self.adresse
        }
    }
}

/// The `comptes` event. Ids arrive with the service's prefix (prefixer_meta).
pub(crate) fn lire_comptes(v: &Value, svc: Service) -> Vec<CompteServ> {
    let l = v["items"].as_array().map(Vec::as_slice).unwrap_or_default();
    let mut vus = HashSet::new();
    l.iter()
        .filter_map(|x| {
            let c = |k: &str| {
                x.get(k)
                    .and_then(Value::as_str)
                    .unwrap_or_default()
                    .to_string()
            };
            let id = c("id");
            let id = id.strip_prefix(svc.prefixe()).unwrap_or(&id).to_string();
            let n = id.parse::<u32>().ok()?;
            (n != 0 && n.to_string() == id && vus.insert(n)).then(|| CompteServ {
                id,
                numero: n,
                rang: vus.len() as u32,
                nom: c("name"),
                adresse: c("address"),
                etat: match c("state").as_str() {
                    "ready" => Etat::Pret,
                    "pairing" => Etat::Association,
                    "connecting" => Etat::Connexion,
                    "reconnecting" => Etat::Reconnexion,
                    _ => Etat::NonAssocie,
                },
                besoin_cle: x.get("needs_key").and_then(Value::as_bool) == Some(true),
            })
        })
        .collect()
}

/// PROTOCOLE.md — the first account has no prefix, the others use N~.
pub(super) fn appartient(id: &str, service: Service, numero: Option<u32>) -> bool {
    if service_de(id) != service {
        return false;
    }
    let Some(n) = numero else { return true };
    numero_id(id) == n
}

pub(super) fn separer(brut: &str) -> (u32, &str) {
    if let Some((prefixe, reste)) = brut.split_once('~')
        && let Ok(n) = prefixe.parse::<u32>()
        && n > 1
    {
        return (n, reste);
    }
    (1, brut)
}

pub(super) fn numero_id(id: &str) -> u32 {
    separer(id.strip_prefix(service_de(id).prefixe()).unwrap_or(id)).0
}

pub(super) fn nom_numero(nom: &str, numero: Option<u32>) -> String {
    numero.map_or_else(|| nom.to_owned(), |n| format!("{nom} ({n})"))
}

impl Jasette {
    pub(super) fn nom_numero(&self, id: &str, nom: &str) -> String {
        nom_numero(nom, self.rang_compte(service_de(id), Some(numero_id(id))))
    }

    pub(super) fn rang_compte(&self, svc: Service, numero: Option<u32>) -> Option<u32> {
        if !self.plusieurs_comptes(svc) { return None; }
        self.compte_numero(svc, numero).map(|c| c.rang)
    }

    pub(super) fn par_compte(
        &self,
        services: impl IntoIterator<Item = Service>,
    ) -> Vec<(Service, Option<u32>)> {
        let mut tuiles = Vec::new();
        for s in services {
            if self.plusieurs_comptes(s) {
                tuiles.extend(self.comptes_de(s).iter().map(|c| (s, Some(c.numero))));
            } else {
                tuiles.push((s, None));
            }
        }
        tuiles
    }

    pub(super) fn compte_numero(&self, s: Service, n: Option<u32>) -> Option<&CompteServ> {
        let numero = n?;
        self.comptes_de(s).iter().find(|c| c.numero == numero)
    }

    /// The service's known accounts (none: a bridge from before, or not signed in).
    pub(crate) fn comptes_de(&self, svc: Service) -> &[CompteServ] {
        self.ouverts
            .comptes
            .get(&svc)
            .map(Vec::as_slice)
            .unwrap_or_default()
    }

    /// Several accounts here? Then each one has its row and its button.
    pub(crate) fn plusieurs_comptes(&self, svc: Service) -> bool {
        self.comptes_de(svc).len() > 1
    }

    pub(crate) fn comptes_recus(&mut self, svc: Service, v: &Value) {
        let comptes = lire_comptes(v, svc);
        if let Vue::Service(s, numero) = self.vue
            && s == svc
        {
            let selection = if comptes.len() > 1 {
                numero
                    .filter(|n| comptes.iter().any(|c| c.numero() == *n))
                    .or_else(|| comptes.first().map(CompteServ::numero))
            } else {
                None
            };
            self.vue = Vue::Service(svc, selection);
        }
        if self.choix_nouveau.filtre == Some(svc)
            && let Some(n) = self.choix_nouveau.compte
        {
            if !comptes.iter().any(|c| c.numero == n) {
                self.choix_nouveau = Default::default();
                self.groupe_neuf = Default::default();
            } else if comptes.len() == 1 {
                self.choix_nouveau.compte = None;
            }
        }
        self.ouverts.comptes.insert(svc, comptes);
    }

    /// « Ajouter un compte » (`vers`: « nouveau ») or « Reconnecter » (its id).
    fn compte_connecter(&mut self, svc: Service, vers: &str) {
        // Its window keeps the session of the account before.
        if !matches!(svc, Service::Matrix | Service::Mastodon | Service::Xmpp | Service::Zulip) {
            if !self.meta(svc).connexion_ouverte {
                self.cibles_connexion.insert(svc, vers.to_owned());
                self.connecter_meta(svc);
            }
            return;
        }
        if svc == Service::Mastodon {
            oublier_fenetre("connexion-mastodon");
        }
        self.ouverts_connecter(svc);
        self.ouverts.ajout_vers = Some(vers.to_string());
    }

    /// Sends a login. For one more account, the service's own state doesn't
    /// move: only the form waits.
    pub(crate) fn envoyer_connexion(&mut self, svc: Service, mut cmd: Value) {
        if let Some(vers) = &self.ouverts.ajout_vers {
            cmd["compte"] = json!(vers);
            self.ouverts.ajout_occupe = true;
        } else {
            self.meta_mut(svc).etat = Etat::Association;
        }
        self.commande_svc(svc, cmd);
    }

    /// Is the form of this service waiting for its server?
    pub(crate) fn connexion_occupee(&self, svc: Service) -> bool {
        if self.ouverts.ajout_vers.is_some() {
            return self.ouverts.ajout_occupe;
        }
        matches!(self.meta(svc).etat, Etat::Association | Etat::Connexion)
    }

    /// The added account is signed in: back to the list. True if it was ours.
    pub(crate) fn ajout_reussi(&mut self, svc: Service) -> bool {
        if self.ajout_service != Some(svc)
            || self.ouverts.ajout_vers.is_none()
            || !self.ouverts.ajout_occupe
        {
            return false;
        }
        self.ajout_service = None;
        self.ouverts.ajout_vers = None;
        self.ouverts.ajout_occupe = false;
        self.ouverts.md_url = None;
        self.erreur = None;
        true
    }

    /// Under a service's row: one line per account when there are several, and
    /// « Ajouter un compte ».
    pub(crate) fn lignes_comptes(
        &self,
        svc: Service,
        cx: &mut Context<Self>,
    ) -> Option<AnyElement> {
        let comptes = self.comptes_de(svc);
        if comptes.is_empty() {
            return None;
        }
        let mut l = div()
            .flex()
            .flex_col()
            .gap(px(6.))
            .px(px(16.))
            .pb(px(12.))
            .pl(px(70.));
        if comptes.len() > 1 {
            for c in comptes {
                let (id_c, id_d) = (c.id.clone(), c.id.clone());
                let perdu = c.etat == Etat::NonAssocie;
                l = l.child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(8.))
                        .child(
                            div()
                                .flex_none()
                                .size(px(8.))
                                .rounded(px(8.))
                                .bg(super::c(c.etat.couleur())),
                        )
                        .child(
                            div()
                                .flex_1()
                                .min_w(px(0.))
                                .flex()
                                .flex_col()
                                .child(
                                    div()
                                        .truncate()
                                        .text_size(px(13.))
                                        .text_color(th().texte_fort)
                                        .child(c.libelle()),
                                )
                                .child(
                                    div()
                                        .truncate()
                                        .text_size(px(12.))
                                        .text_color(th().texte_pale)
                                        .child(if c.nom.is_empty() || c.nom == c.etiquette() {
                                            t(c.etat.texte()).to_string()
                                        } else {
                                            format!("{} · {}", c.nom, t(c.etat.texte()))
                                        }),
                                ),
                        )
                        .when(perdu, |d| {
                            d.child(
                                bouton_texte(
                                    SharedString::from(format!("compte-re-{}-{}", svc.cle(), c.id)),
                                    tr("Reconnecter", "Sign in again"),
                                    ACCENT,
                                )
                                .on_click(cx.listener(
                                    move |this, _, _, cx| {
                                        this.compte_connecter(svc, &id_c);
                                        cx.notify();
                                    },
                                )),
                            )
                        })
                        .child(
                            bouton_texte(
                                SharedString::from(format!("compte-deco-{}-{}", svc.cle(), c.id)),
                                t("Déconnecter"),
                                DANGER,
                            )
                            .on_click(cx.listener(
                                move |this, _, _, cx| {
                                    this.commande_svc(
                                        svc,
                                        json!({"cmd": "unpair", "compte": id_d}),
                                    );
                                    cx.notify();
                                },
                            )),
                        ),
                );
            }
        }
        l = l.child(
            div()
                .id(SharedString::from(format!("compte-ajouter-{}", svc.cle())))
                .flex()
                .flex_row()
                .items_center()
                .gap(px(6.))
                .text_size(px(13.))
                .text_color(th().accent)
                .cursor_pointer()
                .hover(|s| s.opacity(0.7))
                .child(icone("plus", 14., th().accent))
                .child(
                    tr("Ajouter un autre compte %s", "Add another %s account")
                        .replace("%s", svc.court()),
                )
                .on_click(cx.listener(move |this, _, _, cx| {
                    this.compte_connecter(svc, "nouveau");
                    cx.notify();
                })),
        );
        Some(l.into_any_element())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn lecture() {
        let mut v = json!({"ev": "comptes", "items": [
            {"id": "1", "name": "Zoé", "address": "@zoe:un", "state": "ready"},
            {"id": "2", "name": "zed", "address": "zed@deux", "state": "unpaired", "needs_key": true}]});
        prefixer_meta(&mut v, Service::Matrix);
        let l = lire_comptes(&v, Service::Matrix);
        assert_eq!(
            l.iter().map(|c| c.id.as_str()).collect::<Vec<_>>(),
            ["1", "2"]
        );
        assert_eq!(
            (l[0].etiquette(), l[1].etiquette()),
            ("@zoe:un", "zed@deux")
        );
        assert!(
            l[0].etat == Etat::Pret
                && l[1].etat == Etat::NonAssocie
                && l[1].besoin_cle
                && !l[0].besoin_cle
        );
    }

    #[test]
    fn messenger_numeros_stables_et_libelles() {
        let mut v = json!({"ev":"comptes","items":[
            {"id":"1","name":"Alex","address":"alex@example.test"},
            {"id":"3","name":"Sam","address":" "},
            {"id":"3"},{"id":"0"},{"id":"abc"}
        ]});
        prefixer_meta(&mut v, Service::Messenger);
        let comptes = lire_comptes(&v, Service::Messenger);
        assert_eq!(comptes.len(), 2);
        assert_eq!(comptes[0].libelle(), "1 - alex@example.test");
        assert_eq!(comptes[1].libelle(), "2 - Sam");
        assert_eq!(comptes[1].numero, numero_id("m:3~42"));
        assert_eq!(comptes[1].id, "3");
        assert_eq!(nom_numero("Messenger", Some(comptes[1].rang)), "Messenger (2)");
        assert_eq!(nom_numero("Messenger", None), "Messenger");
        assert!(appartient("m:42", Service::Messenger, Some(1)));
        assert!(!appartient("m:3~42", Service::Messenger, Some(1)));
        assert!(appartient("m:3~42", Service::Messenger, Some(3)));
    }

    /// A second account's ids go through the app and back untouched.
    #[test]
    fn ids_d_un_autre_compte() {
        let mut v = json!({"ev": "message", "item": {"id": "$x", "conv": "2~!abc:deux"}});
        prefixer_meta(&mut v, Service::Matrix);
        assert_eq!(v["item"]["conv"], "e:2~!abc:deux");
        assert!(service_de("e:2~!abc:deux") == Service::Matrix);
        let mut c = json!({"cmd": "send", "conv": "e:2~!abc:deux"});
        assert!(deprefixer_meta(&mut c) == Some(Service::Matrix));
        assert_eq!(c["conv"], "2~!abc:deux");
    }
}
