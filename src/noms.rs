//! People's names in Claude's texts (continuity points, group summary):
//! the server asks Claude to write them between ⟦ and ⟧ (serveur/contexte.go,
//! serveur/resume.go); here each one becomes a small framed chip: a round
//! with its first letter, the name in the accent color.

use super::*;

/// A piece of text: plain, or a person's name.
#[derive(Debug, PartialEq)]
pub(crate) enum Morceau<'a> {
    Texte(&'a str),
    Nom(&'a str),
}

/// Splits a line on ⟦…⟧. An unclosed ⟦ (text still being written) is dropped.
pub(crate) fn morceaux(ligne: &str) -> Vec<Morceau<'_>> {
    let mut l = Vec::new();
    let mut reste = ligne;
    while let Some(i) = reste.find('⟦') {
        if i > 0 {
            l.push(Morceau::Texte(&reste[..i]));
        }
        let apres = &reste[i + '⟦'.len_utf8()..];
        match apres.find('⟧') {
            Some(j) => {
                let nom = apres[..j].trim();
                if !nom.is_empty() {
                    l.push(Morceau::Nom(nom));
                }
                reste = &apres[j + '⟧'.len_utf8()..];
            }
            None => {
                reste = apres;
                break;
            }
        }
    }
    if !reste.is_empty() {
        l.push(Morceau::Texte(reste));
    }
    l
}

/// A name's chip: the round with the first letter, then the name.
fn puce_nom(nom: &str, taille: f32) -> Div {
    let initiale: String = nom.chars().find(|c| c.is_alphanumeric()).map(|c| c.to_uppercase().collect()).unwrap_or_else(|| "?".into());
    let rond = taille * 1.05;
    div()
        .flex()
        .flex_row()
        .items_center()
        .gap(px(5.))
        .pl(px(3.))
        .pr(px(8.))
        .py(px(1.))
        .rounded(rayon(999.))
        .bg(alpha(th().accent, 0.12))
        .border_1()
        .border_color(alpha(th().accent, 0.35))
        .child(
            div()
                .size(px(rond))
                .flex_none()
                .rounded(rayon(999.))
                .bg(th().accent)
                .flex()
                .items_center()
                .justify_center()
                // The letter in a box of its own height, centered both ways
                // (a line as tall as the round left it low and off-center).
                .child(
                    div()
                        .text_size(px(taille * 0.62))
                        .line_height(px(taille * 0.62))
                        .font_weight(FontWeight::BOLD)
                        .text_color(hsla(0., 0., 1., 1.))
                        .text_center()
                        // The font's glyphs sit a pixel left of center, and a
                        // little high (capitals have no descender).
                        .ml(px(1.))
                        .mt(px(1.5))
                        .child(initiale),
                ),
        )
        .child(div().text_size(px(taille * 0.95)).font_weight(FontWeight::SEMIBOLD).text_color(th().accent).child(nom.to_string()))
}

/// Claude's text with its names as chips: one row per line, words wrapping.
pub(crate) fn texte_noms(texte: &str, taille: f32, interligne: f32, couleur: Hsla) -> Div {
    let mut col = div().flex().flex_col().text_size(px(taille)).line_height(px(interligne)).text_color(couleur);
    for ligne in texte.split('\n') {
        let mut rangee = div().flex().flex_row().flex_wrap().items_center().min_h(px(interligne));
        for m in morceaux(ligne) {
            match m {
                // Word by word, each keeping its space, so the line wraps naturally.
                Morceau::Texte(t) => {
                    for mot in t.split_inclusive(' ') {
                        rangee = rangee.child(div().whitespace_nowrap().child(mot.replace(' ', "\u{a0}")));
                    }
                }
                Morceau::Nom(n) => rangee = rangee.child(div().mx(px(1.)).child(puce_nom(n, taille))),
            }
        }
        col = col.child(rangee);
    }
    col
}

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn decoupe() {
        assert_eq!(
            morceaux("Tu as demandé à ⟦Geneviève⟧ de parler à ⟦Will⟧."),
            vec![Morceau::Texte("Tu as demandé à "), Morceau::Nom("Geneviève"), Morceau::Texte(" de parler à "), Morceau::Nom("Will"), Morceau::Texte(".")]
        );
        // Still being written: the open bracket is dropped.
        assert_eq!(morceaux("Selon ⟦Gene"), vec![Morceau::Texte("Selon "), Morceau::Texte("Gene")]);
        assert_eq!(morceaux("rien"), vec![Morceau::Texte("rien")]);
    }
}
