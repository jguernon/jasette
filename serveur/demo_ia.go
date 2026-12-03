package main

// The demo's AI (demo mode, demo.go): the continuity (§10), the deadlines'
// ✨ (§10 bis) and the summaries answer with points written in advance, for a
// few conversations of demo_donnees.go. Never a call to the Claude API, no
// key needed. Link previews (§5.9) are written in advance too: nothing is
// fetched.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type iaDemo struct {
	points    []PointContexte
	resume    string
	brouillon string
}

// echeanceDemo: the dated point of the demo (Sam's proposal, Zulip), due
// tonight at 21:00, or in two hours if it is later than that.
func echeanceDemo(maintenant time.Time) time.Time {
	soir := time.Date(maintenant.Year(), maintenant.Month(), maintenant.Day(), 21, 0, 0, 0, maintenant.Location())
	if maintenant.After(soir.Add(-time.Hour)) {
		return maintenant.Add(2 * time.Hour).Truncate(time.Hour)
	}
	return soir
}

func iaDemoDe(conv string, fr bool, maintenant time.Time) (iaDemo, bool) {
	t := func(f, e string) string {
		if fr {
			return f
		}
		return e
	}
	ech := echeanceDemo(maintenant)
	switch conv {
	case "t:u201":
		return iaDemo{
			points: []PointContexte{
				{Genre: "attend_ma_reponse", Texte: t("⟦Maya⟧ te demande si tu prends la tente pour samedi.", "⟦Maya⟧ is asking whether you'll bring the tent on Saturday."), Conversation: "t:u201"},
				{Genre: "contexte", Texte: t("Dans « Randonnée du samedi », ⟦Théo⟧ conduit (trois places) et ⟦Inès⟧ propose un départ à 8 h devant la bibliothèque.", "In « Saturday hike », ⟦Théo⟧ is driving (three seats) and ⟦Inès⟧ suggests leaving at 8 am from the library."), Conversation: "t:g202"},
			},
			brouillon: t("Je prends la tente ! Et Théo nous emmène : départ 8 h devant la bibliothèque 🏕️", "I'll bring the tent! And Théo is driving us: we leave at 8 am from the library 🏕️"),
		}, true
	case "b:conv-lea":
		return iaDemo{
			points: []PointContexte{
				{Genre: "attend_sa_reponse", Texte: t("Tu as demandé à ⟦Léa⟧ les diapos de sa conférence ; pas encore de réponse.", "You asked ⟦Léa⟧ for the slides from her talk; no answer yet."), Conversation: "b:conv-lea"},
				{Genre: "contexte", Texte: t("⟦Léa⟧ a dit qu'elle lirait ton article sur les sentiers d'hiver ce soir.", "⟦Léa⟧ said she'd read your winter trails article tonight."), Conversation: "b:conv-lea"},
			},
			brouillon: t("Pas de presse pour les diapos ! Dis-moi ce que tu as pensé de l'article 😊", "No rush on the slides! Let me know what you think of the article 😊"),
		}, true
	case "z:d42":
		return iaDemo{
			points: []PointContexte{
				{Genre: "attend_ma_reponse", Texte: t("Tu as promis à ⟦Sam⟧ de relire sa proposition ce soir.", "You promised ⟦Sam⟧ you'd review the proposal tonight."), Conversation: "z:d42",
					Echeance: ech.Format("2006-01-02T15:04"), UtileJusqua: ech.Add(12 * time.Hour).Format("2006-01-02T15:04")},
			},
			brouillon: t("C'est relu ! Deux petites suggestions dans le document, sinon c'est parfait 👍", "Done reviewing! Two small suggestions in the doc, otherwise it's perfect 👍"),
		}, true
	case "e:!famille:example.org":
		return iaDemo{
			points: []PointContexte{
				{Genre: "attend_ma_reponse", Texte: t("⟦Hélène⟧ demande si dimanche midi convient à tout le monde ; tu n'as pas encore répondu.", "⟦Hélène⟧ is asking if Sunday noon works for everyone; you haven't answered yet."), Conversation: "e:!famille:example.org"},
				{Genre: "contexte", Texte: t("Tu as dit que tu apportais le dessert ; ⟦Marc⟧ fait la soupe à la courge.", "You said you'd bring dessert; ⟦Marc⟧ is making squash soup."), Conversation: "e:!famille:example.org"},
			},
			resume: t("Le dîner de famille de dimanche.\n• Marc apporte la soupe à la courge, toi le dessert.\n• Lucie a montré son nouveau tableau pour le salon d'Hélène.\n→ Hélène attend ta confirmation pour dimanche midi.",
				"Sunday's family lunch.\n• Marc brings squash soup, you bring dessert.\n• Lucie showed her new painting for Hélène's living room.\n→ Hélène is waiting for you to confirm Sunday noon."),
			brouillon: t("Dimanche midi, parfait pour moi ! J'apporte une tarte aux pommes 🍎", "Sunday noon is perfect for me! I'll bring an apple pie 🍎"),
		}, true
	case "t:g202":
		return iaDemo{
			resume: t("La randonnée de samedi au sentier du lac.\n• Théo conduit et a trois places ; Inès et toi en prenez une.\n• Maya apporte les sandwichs.\n→ Inès propose un départ à 8 h devant la bibliothèque : à confirmer.",
				"Saturday's hike on the lake trail.\n• Théo is driving with three seats; Inès and you take one each.\n• Maya brings the sandwiches.\n→ Inès suggests leaving at 8 am from the library: to confirm."),
			brouillon: t("8 h devant la bibliothèque, ça me va ! 🥾", "8 am at the library works for me! 🥾"),
		}, true
	case "c:exemple/#cafe-linux":
		return iaDemo{
			resume: t("Le nouveau noyau Linux.\n• kim l'utilise sans problème, toi aussi.\n• robin te remercie pour ton script de sauvegarde.",
				"The new Linux kernel.\n• kim runs it without issues, and so do you.\n• robin thanks you for your backup script."),
		}, true
	}
	return iaDemo{}, false
}

// echeancesDemo: the ✨ list of the demo (listeEcheances in demo mode),
// minus the points marked done or put off.
func echeancesDemo() []Echeance {
	maintenant := time.Now()
	r := []Echeance{}
	ia, _ := iaDemoDe("z:d42", langueDemo == "fr", maintenant)
	ech := echeanceDemo(maintenant)
	for _, pt := range ia.points {
		if pt.Echeance == "" || pointRegle("z:d42", pt.Texte) {
			continue
		}
		r = append(r, Echeance{Conv: "z:d42", Texte: pt.Texte, Genre: pt.Genre, Echeance: pt.Echeance,
			Quand: ech.UnixMilli(), Utile: ech.Add(12 * time.Hour).UnixMilli(), Retard: ech.Before(maintenant)})
	}
	return r
}

func pointRegle(conv, texte string) bool {
	for _, r := range reglesDe(conv) {
		if r.Etat != "retenir" && r.Texte == texte {
			return true
		}
	}
	return false
}

// trameContexteDemo: trameContexte in demo mode.
func (c *Client) trameContexteDemo(brut json.RawMessage) {
	var t struct {
		ID     int64  `json:"id"`
		Action string `json:"action"`
		Conv   string `json:"conv"`
		Texte  string `json:"texte"`
		Etat   string `json:"etat"`
		Flux   bool   `json:"flux"`
		Langue string `json:"langue"`
		Garde  bool   `json:"garde"`
	}
	if json.Unmarshal(brut, &t) != nil {
		return
	}
	// The written points follow the demo's language (its conversations').
	fr := langueDemo == "fr"
	r := map[string]any{"id": t.ID, "action": t.Action, "actif": true, "cle": "sk-ant-…demo"}
	var err error
	ia, connu := iaDemoDe(t.Conv, fr, time.Now())
	points := func() []PointContexte {
		l := []PointContexte{}
		fil, _ := c.srv.derniers(context.Background(), t.Conv)
		heure := ""
		for i := len(fil.Messages) - 1; i >= 0; i-- {
			if !fil.Messages[i].DeMoi {
				heure = fil.Messages[i].Heure
				break
			}
		}
		for _, p := range ia.points {
			if pointRegle(t.Conv, p.Texte) {
				continue
			}
			p.Heure = heure
			l = append(l, p)
		}
		return l
	}
	dernier := func() string {
		fil, _ := c.srv.derniers(context.Background(), t.Conv)
		if n := len(fil.Messages); n > 0 {
			return fil.Messages[n-1].ID
		}
		return ""
	}
	// flux: the text in a few `partiel` frames, as if it were being written.
	ecrireEnFlux := func(texte string) {
		if !t.Flux {
			return
		}
		mots := strings.Fields(texte)
		for i := 1; i < len(mots); i += max(1, len(mots)/4) {
			c.envoyerA(map[string]any{"contexte": map[string]any{"id": t.ID, "action": t.Action, "conv": t.Conv, "partiel": strings.Join(mots[:i], " ")}})
			time.Sleep(180 * time.Millisecond)
		}
	}
	switch t.Action {
	case "etat":
	case "cle", "retirer":
		err = fmt.Errorf("mode démo : l'IA répond avec des exemples écrits d'avance, sans clé / demo mode: the AI answers with examples written in advance, no key")
	case "analyser", "retenir":
		r["conv"] = t.Conv
		if t.Action == "retenir" {
			err = marquerPoint(t.Conv, t.Texte, "retenir")
		}
		time.Sleep(600 * time.Millisecond) // as if it were thinking
		l := points()
		r["msg"], r["pertinent"], r["points"] = dernier(), len(l) > 0, l
	case "marquer":
		r["conv"] = t.Conv
		err = marquerPoint(t.Conv, t.Texte, t.Etat)
		r["points"] = points()
		go c.srv.annoncerEcheances(false)
	case "echeances":
		r["echeances"] = echeancesDemo()
	case "repondre":
		r["conv"] = t.Conv
		b := ia.brouillon
		if !connu || b == "" {
			b = map[bool]string{true: "Merci pour ton message ! Je te reviens très vite 🙂", false: "Thanks for your message! I'll get back to you very soon 🙂"}[fr]
		}
		ecrireEnFlux(b)
		r["brouillon"] = b
	case "resumer":
		r["conv"] = t.Conv
		res := ia.resume
		if res == "" && !t.Garde {
			res = map[bool]string{true: "Une conversation tranquille.\n• Rien n'attend ta réponse pour l'instant.", false: "A quiet conversation.\n• Nothing is waiting for your answer right now."}[fr]
		}
		if !t.Garde {
			ecrireEnFlux(res)
		}
		r["msg"], r["resume"] = dernier(), res
	default:
		err = fmt.Errorf("action inconnue : %q", t.Action)
	}
	if err != nil {
		r["erreur"] = err.Error()
	}
	c.envoyerA(map[string]any{"contexte": r})
}

// apercuDemo: apercuDe in demo mode; only the demo's own link has one.
func apercuDemo(brute string) *Apercu {
	if strings.TrimSuffix(strings.TrimSpace(brute), "/") == "https://example.org/sentiers-d-hiver" {
		fr := langueDemo == "fr"
		a := &Apercu{URL: brute, Site: "example.org", Image: photoDemo("lac"), Quand: time.Now().UnixMilli()}
		if fr {
			a.Title, a.Description = "Cinq sentiers d'hiver à découvrir", "Raquettes, lacs gelés et belvédères : nos itinéraires préférés pour la saison froide."
		} else {
			a.Title, a.Description = "Five winter trails to discover", "Snowshoes, frozen lakes and lookouts: our favourite routes for the cold season."
		}
		return a
	}
	return &Apercu{URL: brute, Erreur: "aperçu indisponible en mode démo"}
}
