// Timers and flags live on the Jasette server. Never hide messages on a
// countdown alone: wait for the bridge's own-account deletion confirmation.
use super::*;
use std::collections::HashSet;

#[derive(Default)]
pub(super) struct AutoClean {
    plans: HashMap<String, Plan>,
    pub(super) draft: Option<Draft>,
    tick: i64,
}

#[derive(Default, Deserialize)]
struct Plan {
    supported: bool,
    minutes: i64,
    keep_flagged: bool,
    flags: HashSet<String>,
    removed: HashSet<String>,
    last: i64,
    next: i64,
    busy: bool,
    error: String,
}
pub(super) struct Draft {
    conv: String,
    minutes: i64,
    keep: bool,
    confirm: bool,
}
fn tr(fr: &'static str, en: &'static str) -> &'static str {
    if anglais() { en } else { fr }
}

impl Plan {
    fn status(&self, now: i64) -> String {
        let mut parts = vec![];
        if self.busy {
            parts.push(tr("Nettoyage en cours…", "Cleaning…").to_string());
        } else if !self.error.is_empty() && self.error != "unsupported" {
            parts.push(
                tr(
                    "Auto-clean en échec · vérifier les réglages",
                    "Auto-clean failed · check settings",
                )
                .to_string(),
            );
        }
        if self.last > 0
            && let Some(d) = local(self.last)
        {
            parts.push(
                d.format(tr(
                    "Dernier nettoyage le %d-%m-%Y à %H:%M",
                    "Last cleaned %d-%m-%Y at %H:%M",
                ))
                .to_string(),
            );
        }
        if self.minutes > 0 && !self.busy {
            let left = (self.next - now + 59999) / 60000;
            let label = if left <= 0 {
                tr("Nettoyage en attente", "Cleanup pending").into()
            } else if left <= 60 {
                let when = if left == 60 {
                    "1 h".into()
                } else {
                    format!("{left} min")
                };
                let hint = if self.keep_flagged {
                    tr("Marquez les messages importants", "Flag important messages")
                } else {
                    tr(
                        "Même les messages marqués seront effacés",
                        "Flagged messages will also be deleted",
                    )
                };
                format!(
                    "{} {when} · {hint}",
                    tr("Attention, nettoyage dans", "Warning, cleanup in")
                )
            } else {
                local(self.next)
                    .map(|d| {
                        d.format(tr(
                            "Prochain nettoyage le %d-%m à %H:%M",
                            "Next cleanup %d-%m at %H:%M",
                        ))
                        .to_string()
                    })
                    .unwrap_or_default()
            };
            parts.insert(0, label);
        }
        parts.join(" · ")
    }
}

impl AutoClean {
    pub(super) fn tick(&mut self, conv: Option<&str>) -> bool {
        if !conv
            .and_then(|k| self.plans.get(k))
            .is_some_and(|p| p.minutes > 0)
        {
            return false;
        }
        let now = maintenant_ms() / 10000;
        std::mem::replace(&mut self.tick, now) != now
    }
    pub(super) fn removed(&self, m: &Msg) -> bool {
        self.plans
            .get(&m.conv)
            .is_some_and(|p| p.removed.contains(&m.id))
    }
    pub(super) fn flagged(&self, m: &Msg) -> bool {
        self.plans
            .get(&m.conv)
            .is_some_and(|p| p.flags.contains(&m.id))
    }
}

impl Jasette {
    fn clean_online(&self, id: &str) -> bool {
        let svc = service_de(id);
        let bridge = if svc == Service::GoogleMessages {
            self.pont.as_ref()
        } else {
            self.meta(svc).pont.as_ref()
        };
        bridge.and_then(|p| p.serveur_joignable()) == Some(true)
    }
    pub(super) fn clean_query(&self, id: &str) {
        if self.clean_online(id)
            && matches!(
                service_de(id),
                Service::GoogleMessages | Service::WhatsApp | Service::Telegram
            )
        {
            self.commande(json!({"cmd":"auto_clean","action":"get","conv":id}));
        }
    }

    pub(super) fn remove_copies(&mut self, conv: &str, removed: &HashSet<String>) {
        if conv.is_empty() || removed.is_empty() { return; }
        self.resultats_msgs.retain(|r| r.conv != conv || !removed.contains(&r.id));
        if let Some(items) = self.messages.get_mut(conv) {
            let before = items.len();
            for c in self.convs.iter_mut().chain(self.archives.iter_mut()).filter(|c| c.id == conv) {
                if items.iter().any(|m| m.time == c.time && removed.contains(&m.id)) {
                    c.preview.clear();
                }
            }
            items.retain(|m| !removed.contains(&m.id));
            if before != items.len() {
                self.cache_sale = true;
                if self.choisie.as_deref() == Some(conv) {
                    self.galerie = None;
                    self.fil_trouves.clear();
                    self.fil_courant = None;
                    self.options.reponse = None;
                }
            }
        }
    }

    pub(super) fn clean_receive(&mut self, v: Value) {
        let Some(conv) = v["conv"].as_str().map(str::to_owned) else {
            return;
        };
        let Ok(mut plan) = serde_json::from_value::<Plan>(v) else {
            return;
        };
        let prefix = service_de(&conv).prefixe();
        for set in [&mut plan.flags, &mut plan.removed] {
            *set = set.drain().map(|id| format!("{prefix}{id}")).collect();
        }
        self.remove_copies(&conv, &plan.removed);
        if let Some(draft) = self.auto_clean.draft.as_mut()
            && draft.conv == conv
            && !self.auto_clean.plans.contains_key(&conv)
        {
            draft.minutes = plan.minutes;
            draft.keep = plan.keep_flagged;
        }
        self.auto_clean.plans.insert(conv, plan);
    }

    pub(super) fn open_clean(&mut self, id: &str) {
        self.menu_conv = false;
        self.clean_query(id);
        let plan = self.auto_clean.plans.get(id);
        self.auto_clean.draft = Some(Draft {
            conv: id.into(),
            minutes: plan.map_or(0, |p| p.minutes),
            keep: plan.is_none_or(|p| p.keep_flagged),
            confirm: false,
        });
    }

    pub(super) fn clean_header(&self, id: &str, cx: &mut Context<Self>) -> Option<AnyElement> {
        let p = self.auto_clean.plans.get(id)?;
        let text = p.status(maintenant_ms());
        if text.is_empty() {
            return None;
        }
        let id = id.to_string();
        Some(
            div()
                .id("auto-clean-status")
                .truncate()
                .cursor_pointer()
                .text_size(px(12.))
                .text_color(th().texte_fort)
                .child(text)
                .on_click(cx.listener(move |s, _, _, cx| {
                    cx.stop_propagation();
                    s.open_clean(&id);
                    cx.notify();
                }))
                .into_any_element(),
        )
    }

    pub(super) fn clean_flag(&self, m: &Msg, cx: &mut Context<Self>) -> Option<AnyElement> {
        let p = self.auto_clean.plans.get(&m.conv)?;
        if !p.supported
            || p.busy
            || !self.clean_online(&m.conv)
            || m.id.is_empty()
            || m.id == m.tmp_id
            || m.id.starts_with("tmp_")
        {
            return None;
        }
        let (conv, id, flagged) = (m.conv.clone(), m.id.clone(), !p.flags.contains(&m.id));
        Some(div().id(SharedString::from(format!("flag-{id}"))).size(px(34.)).flex().items_center().justify_center().rounded(rayon(999.)).cursor_pointer()
            .hover(|s|s.bg(th().survol)).when(!flagged,|d|d.bg(th().menu_champ)).font_family(POLICE_EMOJI).text_size(px(19.)).child(if flagged{"🚩"}else{"🏳️"})
            .on_click(cx.listener(move|s,_,_,cx|{
                cx.stop_propagation();
                s.barre_reactions=None;
                s.commande(json!({"cmd":"auto_clean","action":"flag","conv":conv,"id":id,"flagged":flagged}));
                cx.notify();
            })).into_any_element())
    }

    pub(super) fn feuille_auto_clean(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let f = self.auto_clean.draft.as_ref()?;
        let id = &f.conv;
        let plan = self.auto_clean.plans.get(id);
        let can = plan.is_some_and(|p| p.supported && !p.busy) && self.clean_online(id);
        let button = |id: &'static str, label: &'static str, active: bool| {
            div()
                .id(id)
                .px(px(14.))
                .py(px(8.))
                .rounded(rayon(18.))
                .cursor_pointer()
                .text_size(px(14.))
                .bg(th().menu_champ)
                .text_color(th().texte_fort)
                .when(active, |d| d.bg(degrade_accent()).text_color(blanc(1.)))
                .hover(|s| s.opacity(0.85))
                .child(label)
        };
        let mut body = div()
            .flex()
            .flex_col()
            .gap(px(14.))
            .text_size(px(14.))
            .text_color(th().texte_fort)
            .child(
                div()
                    .text_size(px(19.))
                    .font_weight(FontWeight::SEMIBOLD)
                    .child(format!(
                        "Auto-clean · {}",
                        self.conv(id)
                            .map(|c| self.nom_affiche(c))
                            .unwrap_or_default()
                    )),
            );
        if let Some(p) = plan {
            let status = p.status(maintenant_ms());
            if !status.is_empty() {
                body = body.child(status);
            }
        }
        if !can {
            body=body.child(tr("Un serveur Jasette et un pont compatible disponibles sont nécessaires. Aucun réglage ne peut être modifié pour le moment.","An available Jasette server and compatible bridge are required. Settings cannot be changed right now."));
        } else {
            body=body.child(tr("Effacer périodiquement tout l’historique accessible au pont, pour moi uniquement, sur mes appareils. Cette action est irréversible.","Periodically erase all history available to the bridge, just for me, on my devices. This cannot be undone."));
            let mut times = div().flex().flex_wrap().gap(px(6.));
            for (minutes, label) in [
                (0, tr("Désactivé", "Off")),
                (5, "5 min"),
                (15, "15 min"),
                (30, "30 min"),
                (60, "1 h"),
                (360, "6 h"),
                (720, "12 h"),
                (1440, "24 h"),
                (2880, "48 h"),
                (10080, tr("7 jours", "7 days")),
                (43200, tr("30 jours", "30 days")),
            ] {
                times = times.child(button(label, label, f.minutes == minutes).on_click(
                    cx.listener(move |s, _, _, cx| {
                        if let Some(d) = s.auto_clean.draft.as_mut() {
                            d.minutes = minutes;
                            d.confirm = false;
                            cx.notify();
                        }
                    }),
                ));
            }
            body = body.child(times);
            for (keep, label) in [
                (
                    true,
                    tr(
                        "Tout effacer sauf les messages marqués",
                        "Delete all except flagged messages",
                    ),
                ),
                (false, tr("Tout effacer", "Delete everything")),
            ] {
                body = body.child(button(label, label, f.keep == keep).on_click(cx.listener(
                    move |s, _, _, cx| {
                        if let Some(d) = s.auto_clean.draft.as_mut() {
                            d.keep = keep;
                            d.confirm = false;
                            cx.notify();
                        }
                    },
                )));
            }
            body=body.child(if f.keep{tr("Pour protéger un message ou une photo, utilisez le drapeau dans les réactions.","Use the flag in reactions to protect a message or photo.")}else{tr("Les messages marqués seront aussi supprimés.","Flagged messages will also be deleted.")});
        }
        let mut actions = div().flex().justify_end().gap(px(8.)).child(
            button("clean-close", t("Annuler"), false).on_click(cx.listener(|s, _, _, cx| {
                s.auto_clean.draft = None;
                cx.notify();
            })),
        );
        if can {
            actions=actions.child(button("clean-apply",if f.confirm{tr("Confirmer la suppression périodique","Confirm periodic deletion")}else{tr("Appliquer","Apply")},true)
                .on_click(cx.listener(|s,_,_,cx|{
                    if let Some(f)=s.auto_clean.draft.as_mut(){
                        if f.minutes>0&&!f.confirm {f.confirm=true;}else{
                            let cmd=json!({"cmd":"auto_clean","action":"set","conv":f.conv,"minutes":f.minutes,"keep_flagged":f.keep});
                            s.commande(cmd);
                            s.auto_clean.draft=None;
                        }
                        cx.notify();
                    }
                })));
        }
        let sheet = verre(0.97, 26.)
            .bg(th().menu)
            .id("clean-sheet")
            .w(px(500.))
            .max_h_full()
            .overflow_y_scroll()
            .p(px(22.))
            .on_click(|_, _, cx| cx.stop_propagation())
            .child(body.child(actions));
        Some(
            div()
                .id("clean-overlay")
                .occlude()
                .absolute()
                .inset_0()
                .bg(hsla(0., 0., 0., 0.5))
                .p(px(24.))
                .flex()
                .items_center()
                .justify_center()
                .on_click(cx.listener(|s, _, _, cx| {
                    s.auto_clean.draft = None;
                    cx.notify();
                }))
                .child(sheet)
                .into_any_element(),
        )
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn deadlines_are_not_local_deletions() {
        let mut plan = Plan {
            minutes: 1440,
            next: 86_400_000,
            keep_flagged: true,
            ..Default::default()
        };
        assert!(plan.status(plan.next - 3_600_000).contains("1 h"));
        assert!(plan.status(plan.next - 1_800_000).contains("30 min"));
        assert!(plan.status(plan.next - 1).contains("1 min"));
        assert!(plan.removed.is_empty());
        plan.next = 0;
        plan.minutes = 0;
        assert!(plan.status(0).is_empty());
        plan.last = 1;
        assert!(!plan.status(0).is_empty());
    }

    #[test]
    fn flag_command_uses_raw_ids() {
        let mut cmd =
            json!({"cmd":"auto_clean","conv":"t:g1","id":"t:g1/42","action":"flag","flagged":true});
        assert!(deprefixer_meta(&mut cmd) == Some(Service::Telegram));
        assert_eq!(cmd["conv"], "g1");
        assert_eq!(cmd["id"], "g1/42");
    }
}
