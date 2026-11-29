// Bubble text, selectable with the mouse: drag, double-click (a
// word), triple-click (the whole bubble), then Ctrl+C.
//
// The selection is gpui-base's (gpui-component 0.11): the window's `Root`
// draws a `TextSelectionLayer` that follows the mouse, and answers
// Ctrl+C (an input field without a selection lets the action pass through to
// it). A text takes part by registering on each frame with its
// layout (`TextSelectionRun`). gpui-base's `SelectableText` only takes
// highlights (`HighlightStyle`, no font): it would lose the color emoji
// font. Hence this element, which wraps the text as Jasette already
// draws it (`StyledText` with its pieces: emojis, found match,
// links), or the clickable links' `InteractiveText`, and only adds
// the registration and the selection background, painted under the text.

use gpui::{
    AnyElement, App, BorderStyle, Bounds, Corners, CursorStyle, Edges, Element, ElementId, GlobalElementId, HitboxBehavior,
    Hsla, InspectorElementId, LayoutId, PaintQuad, Pixels, Point, SharedString, Subscription, TextLayout,
    Window, transparent_black,
};
use gpui_base::{TextSelectionHandle, TextSelectionRegistration, TextSelectionRun};

/// A selectable bubble text.
pub(crate) struct TexteSelectionnable {
    id: ElementId,
    texte: SharedString,
    disposition: TextLayout,
    enfant: AnyElement,
    couleur: Hsla,
}

/// `enfant` draws `texte` (a `StyledText`, or the `InteractiveText` that
/// wraps it); `disposition` is that `StyledText`'s layout
/// (`StyledText::layout().clone()`, taken before wrapping it); `couleur`,
/// the selection background.
pub(crate) fn texte_selectionnable(
    id: impl Into<ElementId>,
    texte: impl Into<SharedString>,
    disposition: TextLayout,
    enfant: AnyElement,
    couleur: Hsla,
) -> TexteSelectionnable {
    TexteSelectionnable { id: id.into(), texte: texte.into(), disposition, enfant, couleur }
}

/// What the element keeps from one frame to the next: its selection.
struct Retenu {
    poignee: TextSelectionHandle,
    texte: SharedString,
    // A drag changes the selection without a frame of its own: we request one.
    _rafraichir: Subscription,
}

/// The rectangles covering the text from `debut` to `fin` (full lines in between).
pub(crate) fn rectangles_selection(
    debut: Point<Pixels>,
    fin: Point<Pixels>,
    cadre: Bounds<Pixels>,
    hauteur_ligne: Pixels,
) -> Vec<Bounds<Pixels>> {
    if debut.y == fin.y {
        return vec![Bounds::from_corners(debut, Point::new(fin.x, fin.y + hauteur_ligne))];
    }
    let mut v = vec![Bounds::from_corners(debut, Point::new(cadre.right(), debut.y + hauteur_ligne))];
    if fin.y > debut.y + hauteur_ligne {
        v.push(Bounds::from_corners(Point::new(cadre.left(), debut.y + hauteur_ligne), Point::new(cadre.right(), fin.y)));
    }
    v.push(Bounds::from_corners(Point::new(cadre.left(), fin.y), Point::new(fin.x, fin.y + hauteur_ligne)));
    v
}

impl Element for TexteSelectionnable {
    type RequestLayoutState = TextSelectionHandle;
    type PrepaintState = gpui::Hitbox;

    fn id(&self) -> Option<ElementId> {
        Some(self.id.clone())
    }

    fn source_location(&self) -> Option<&'static std::panic::Location<'static>> {
        None
    }

    fn request_layout(
        &mut self,
        global_id: Option<&GlobalElementId>,
        _: Option<&InspectorElementId>,
        window: &mut Window,
        cx: &mut App,
    ) -> (LayoutId, Self::RequestLayoutState) {
        let texte = self.texte.clone();
        let poignee = window.with_element_state(
            global_id.expect("TexteSelectionnable : un id stable"),
            |retenu: Option<Retenu>, window| {
                let retenu = match retenu {
                    Some(r) => {
                        // An edited message: Ctrl+C without a partial selection copies the new text.
                        if r.texte != texte {
                            r.poignee.set_fallback_copy_text(texte.to_string(), cx);
                        }
                        Retenu { texte: texte.clone(), ..r }
                    }
                    None => {
                        let poignee = TextSelectionHandle::new(texte.to_string(), cx);
                        let rafraichir = poignee.refresh_window_on_change(window, cx);
                        Retenu { poignee, texte: texte.clone(), _rafraichir: rafraichir }
                    }
                };
                (retenu.poignee.clone(), retenu)
            },
        );
        (self.enfant.request_layout(window, cx), poignee)
    }

    fn prepaint(
        &mut self,
        _: Option<&GlobalElementId>,
        _: Option<&InspectorElementId>,
        bounds: Bounds<Pixels>,
        poignee: &mut Self::RequestLayoutState,
        window: &mut Window,
        cx: &mut App,
    ) -> Self::PrepaintState {
        self.enfant.prepaint(window, cx);
        // A zone that blocks nothing: links, long press and right-click
        // on the bubble stay with whoever listens for them.
        let zone = window.insert_hitbox(bounds, HitboxBehavior::Normal);
        let inscription = TextSelectionRegistration::new(zone.clone(), bounds)
            .with_text_bounds(vec![bounds])
            .with_rendered_element(poignee, window, cx);
        poignee.register(inscription, window, cx);
        zone
    }

    fn paint(
        &mut self,
        _: Option<&GlobalElementId>,
        _: Option<&InspectorElementId>,
        bounds: Bounds<Pixels>,
        poignee: &mut Self::RequestLayoutState,
        zone: &mut Self::PrepaintState,
        window: &mut Window,
        cx: &mut App,
    ) {
        // The text cursor; the links' one (hand), set afterwards, wins.
        window.set_cursor_style(CursorStyle::IBeam, zone);
        let d = self.disposition.clone();
        let projection = poignee.update_runs(&[TextSelectionRun::new(self.texte.clone(), d.clone(), bounds)], cx);
        for plage in projection.ranges().iter().flatten().cloned() {
            let (Some(debut), Some(fin)) = (d.position_for_index(plage.start), d.position_for_index(plage.end)) else {
                continue;
            };
            for r in rectangles_selection(debut, fin, d.bounds(), d.line_height()) {
                window.paint_quad(PaintQuad {
                    bounds: r,
                    background: self.couleur.into(),
                    corner_radii: Corners::default(),
                    border_widths: Edges::default(),
                    border_color: transparent_black(),
                    border_style: BorderStyle::default(),
                });
            }
        }
        self.enfant.paint(window, cx);
    }
}
