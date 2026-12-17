use super::{Msg, fusionner_copie, fusionner_page};
use serde::Deserialize;

#[derive(Deserialize)]
struct Scenario {
    nom: String,
    avant: Vec<Msg>,
    recus: Vec<Msg>,
    page: Vec<String>,
    copie: Vec<String>,
}

#[test]
fn scenarios_communs() {
    let scenarios: Vec<Scenario> =
        serde_json::from_str(include_str!("../../essais/synchronisation.json")).unwrap();
    assert!(!scenarios.is_empty());
    for s in scenarios {
        for (mode, resultat, attendu) in [
            ("page", fusionner_page(&s.avant, s.recus.clone()), s.page),
            ("copie", fusionner_copie(&s.avant, s.recus), s.copie),
        ] {
            let ids: Vec<_> = resultat.into_iter().map(|m| m.id).collect();
            assert_eq!(ids, attendu, "{} ({mode})", s.nom);
        }
    }
}
