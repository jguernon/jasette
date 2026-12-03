package main

// The demo's made-up conversations (demo mode, demo.go). Every person,
// place and address is invented; addresses use example.org. Times are in
// minutes before the bridge starts (today, yesterday, last week), so the
// screenshots always look alive.

const (
	mDemo = 1.0
	hDemo = 60 * mDemo
	jDemo = 24 * hDemo
)

type demoMsg struct {
	id        string
	de        string  // "" = me
	texte     string  // may be empty with a piece
	avant     float64 // minutes before now
	reactions [][2]string
	piece     string // "" or a drawn file: "lac", "coucher", "tableau", "vocal"
	repondA   string // id of the quoted message (same conversation)
	mentionne bool
}

type demoConv struct {
	id      string
	nom     string
	avatar  string // a drawn avatar ("" none: initials)
	groupe  bool
	membres []string
	nonLu   bool
	extra   map[string]any // §5.13 fields (large, kind, parent…)
	msgs    []demoMsg
	// presence: minutes since last seen (0: online now; <0: none).
	presence float64
	// lecture: read-only (a channel).
	lecture bool
}

type demoCompte struct {
	nom, id, email string
}

type demoDonnees struct {
	comptes map[string]demoCompte
	convs   map[string][]*demoConv
	// parents: the icons of the parents of large spaces (avatar event).
	parents  map[string]map[string]string // svc → parent id → drawn avatar
	reponses []string                     // automatic replies to a sent message
}

func donneesDemo(fr bool) demoDonnees {
	t := func(f, e string) string {
		if fr {
			return f
		}
		return e
	}
	r := func(emoji, qui string) [2]string { return [2]string{emoji, qui} }
	d := demoDonnees{
		comptes: map[string]demoCompte{
			"telegram": {"Alex", "100001", ""},
			"bluesky":  {"Alex", "did:plc:demoalex", ""},
			"irc":      {"alex (" + t("Réseau Exemple", "Example Network") + ")", "alex", ""},
			"matrix":   {"Alex", "@alex:example.org", ""},
			"mastodon": {"Alex", "@alex@mastodon.example.org", ""},
			"xmpp":     {"alex", "alex@example.org", ""},
			"zulip":    {"Alex", "7", "alex@example.org"},
		},
		parents: map[string]map[string]string{
			"matrix": {"!collectif:example.org": "collectif"},
			"zulip":  {"s12": "atelier"},
			"irc":    {"n:exemple": "reseau"},
			"xmpp":   {"muc:salons.example.org": "cuisine"},
		},
		reponses: []string{
			t("Haha, d'accord ! 😄", "Haha, sounds good! 😄"),
			t("Bonne idée 👍", "Good idea 👍"),
			t("Parfait, merci !", "Perfect, thanks!"),
			t("Oh, j'adore 😍", "Oh, I love it 😍"),
			t("Ça marche, à plus tard !", "Deal, talk later!"),
			t("Je te reviens là-dessus ce soir 🙂", "I'll get back to you on that tonight 🙂"),
		},
	}
	d.convs = map[string][]*demoConv{
		"telegram": {
			{
				id: "u201", nom: "Maya", avatar: "maya", nonLu: true, presence: 0,
				msgs: []demoMsg{
					{id: "1", de: "Maya", texte: t("Tu as vu la météo pour samedi ? ☀️", "Did you see the forecast for Saturday? ☀️"), avant: 27 * hDemo},
					{id: "2", texte: t("Oui ! Grand soleil, parfait pour le sentier du lac", "Yes! Full sun, perfect for the lake trail"), avant: 26*hDemo + 40, reactions: [][2]string{r("🙌", "Maya")}},
					{id: "3", de: "Maya", texte: t("Regarde la vue du belvédère 😍", "Look at the view from the lookout 😍"), avant: 35, piece: "lac", reactions: [][2]string{r("😍", "")}},
					{id: "4", texte: t("Wow ! On s'arrête là pour le pique-nique ?", "Wow! Picnic stop up there?"), avant: 31, repondA: "3"},
					{id: "5", de: "Maya", texte: t("Bonne idée ! Tu prends la tente ou je m'en occupe ?", "Great idea! Are you bringing the tent or should I?"), avant: 4},
				},
			},
			{
				id: "g202", nom: t("Randonnée du samedi 🥾", "Saturday hike 🥾"), avatar: "rando", groupe: true, nonLu: true, presence: -1,
				membres: []string{"Maya", "Théo", "Inès"},
				msgs: []demoMsg{
					{id: "1", de: "Théo", texte: t("Je peux conduire, j'ai trois places 🚗", "I can drive, I have three seats 🚗"), avant: 5 * hDemo},
					{id: "2", de: "Inès", texte: t("Je prends une place !", "I'll take a seat!"), avant: 4*hDemo + 50, reactions: [][2]string{r("👍", "Maya")}},
					{id: "3", texte: t("Moi aussi, merci Théo !", "Me too, thanks Théo!"), avant: 4*hDemo + 30, repondA: "1"},
					{id: "4", de: "Théo", avant: 4 * hDemo, piece: "vocal"},
					{id: "5", de: "Maya", texte: t("J'apporte les sandwichs 🥪", "I'll bring sandwiches 🥪"), avant: 50, reactions: [][2]string{r("❤️", "Inès"), r("❤️", "")}},
					{id: "6", de: "Inès", texte: t("Départ 8 h devant la bibliothèque ?", "Leave at 8 am in front of the library?"), avant: 12},
				},
			},
			{
				id: "c203", nom: t("Club photo · Nouvelles", "Photo club · News"), avatar: "photo", groupe: true, lecture: true, presence: -1,
				extra: map[string]any{"large": true, "kind": "channel"},
				msgs: []demoMsg{
					{id: "1", de: t("Club photo", "Photo club"), texte: t("Concours de décembre : le thème est « Lumières d'hiver » ❄️", "December contest: the theme is « Winter lights » ❄️"), avant: 30 * hDemo, reactions: [][2]string{r("🔥", "Maya"), r("❤️", "")}},
					{id: "2", de: t("Club photo", "Photo club"), texte: t("Photo de la semaine : bravo à Inès !", "Photo of the week: congrats Inès!"), avant: 2 * hDemo, piece: "coucher"},
				},
			},
		},
		"matrix": {
			{
				id: "!noah:example.org", nom: "Noah", avatar: "noah", presence: -1,
				extra: map[string]any{"e2ee": true},
				msgs: []demoMsg{
					{id: "$1", de: "Noah", texte: t("Merci pour ton aide avec le serveur hier 🙏", "Thanks for your help with the server yesterday 🙏"), avant: 6 * jDemo},
					{id: "$2", texte: t("Avec plaisir ! Ça tourne bien maintenant ?", "My pleasure! Is it running well now?"), avant: 6*jDemo - 10},
					{id: "$3", de: "Noah", texte: t("Oui, impeccable. L'atelier de jeudi est à 18 h, salle B 📍", "Yes, flawless. Thursday's workshop is at 6 pm, room B 📍"), avant: 3 * hDemo},
					{id: "$4", texte: t("Noté, j'y serai", "Noted, I'll be there"), avant: 2*hDemo + 50, reactions: [][2]string{r("👍", "Noah")}},
				},
			},
			{
				id: "!famille:example.org", nom: t("Famille 🏡", "Family 🏡"), avatar: "famille", groupe: true, nonLu: true, presence: -1,
				membres: []string{"Hélène", "Marc", "Lucie"},
				extra:   map[string]any{"e2ee": true},
				msgs: []demoMsg{
					{id: "$1", de: "Hélène", texte: t("Qui apporte quoi pour dimanche ?", "Who's bringing what on Sunday?"), avant: 2 * jDemo},
					{id: "$2", de: "Marc", texte: t("Je fais la soupe à la courge 🎃", "I'm making squash soup 🎃"), avant: 2*jDemo - 20},
					{id: "$3", texte: t("Moi le dessert !", "I've got dessert!"), avant: 2*jDemo - 25, reactions: [][2]string{r("❤️", "Hélène")}},
					{id: "$4", de: "Lucie", texte: t("Mon nouveau tableau, pour le salon d'Hélène 🎨", "My new painting, for Hélène's living room 🎨"), avant: 2 * hDemo, piece: "tableau", reactions: [][2]string{r("😍", "Marc"), r("😍", "Hélène")}},
					{id: "$5", de: "Hélène", texte: t("Magnifique ! Dimanche midi, ça marche pour tout le monde ?", "Gorgeous! Sunday noon works for everyone?"), avant: 20},
				},
			},
			{
				id: "!jardin:example.org", nom: t("#jardin-communautaire", "#community-garden"), avatar: "", groupe: true, nonLu: true, presence: -1,
				extra: map[string]any{"large": true, "kind": "room", "parent": "!collectif:example.org", "parent_name": t("Collectif du quartier", "Neighbourhood collective"), "section": t("Projets", "Projects"), "section_order": 0, "order": 0, "mentions": 1},
				msgs: []demoMsg{
					{id: "$1", de: "Sam", texte: t("Les semis de tomates sont prêts 🌱", "The tomato seedlings are ready 🌱"), avant: 6 * hDemo},
					{id: "$2", de: "Noah", texte: t("Super ! Je passe les chercher samedi", "Great! I'll pick them up on Saturday"), avant: 5 * hDemo},
					{id: "$3", de: "Inès", texte: t("@Alex tu peux imprimer l'affiche de la corvée ?", "@Alex can you print the poster for the work day?"), avant: 40, mentionne: true},
				},
			},
			{
				id: "!annonces:example.org", nom: t("#annonces", "#announcements"), groupe: true, lecture: true, presence: -1,
				extra: map[string]any{"large": true, "kind": "room", "parent": "!collectif:example.org", "parent_name": t("Collectif du quartier", "Neighbourhood collective"), "announce": true, "read_only": true},
				msgs: []demoMsg{
					{id: "$1", de: "Sam", texte: t("Corvée de ruelle samedi 10 h, café offert ☕", "Alley clean-up Saturday 10 am, coffee on us ☕"), avant: 26 * hDemo},
				},
			},
		},
		"bluesky": {
			{
				id: "conv-lea", nom: "Léa", avatar: "lea", presence: -1,
				msgs: []demoMsg{
					{id: "b1", de: "Léa", texte: t("Tes photos du lac sont magnifiques 🦋", "Your lake photos are stunning 🦋"), avant: 5 * hDemo, reactions: [][2]string{r("❤️", "")}},
					{id: "b2", texte: t("Merci ! Voici l'article dont je te parlais : https://example.org/sentiers-d-hiver", "Thanks! Here's the article I mentioned: https://example.org/sentiers-d-hiver"), avant: 4*hDemo + 50},
					{id: "b3", de: "Léa", texte: t("Je le lis ce soir !", "I'll read it tonight!"), avant: 4*hDemo + 30},
					{id: "b4", texte: t("Et tu as les diapos de ta conférence ?", "And do you have the slides from your talk?"), avant: 55},
				},
			},
			{
				id: "conv-camille", nom: "Camille", avatar: "camille", presence: -1,
				msgs: []demoMsg{
					{id: "b1", de: "Camille", texte: t("Bon anniversaire en retard ! 🎂", "Happy belated birthday! 🎂"), avant: 4 * jDemo, reactions: [][2]string{r("❤️", "")}},
					{id: "b2", texte: t("Merci beaucoup 😊 On se fait un café bientôt ?", "Thank you so much 😊 Coffee soon?"), avant: 4*jDemo - 30},
					{id: "b3", de: "Camille", texte: t("Avec plaisir, la semaine prochaine ?", "Gladly, next week?"), avant: 3 * jDemo},
				},
			},
		},
		"mastodon": {
			{
				id: "901", nom: "Inès", avatar: "ines", presence: -1,
				msgs: []demoMsg{
					{id: "1101", de: "Inès", texte: t("J'ai adoré ton billet sur les logiciels libres !", "Loved your post about free software!"), avant: 3 * jDemo},
					{id: "1102", texte: t("Merci ! Écoute le balado dont je parlais 🎧", "Thanks! Check out the podcast I mentioned 🎧"), avant: 3*jDemo - 15},
					{id: "1103", de: "Inès", texte: t("Je l'écoute en ce moment, l'épisode sur le chiffrement est génial", "Listening right now, the encryption episode is great"), avant: 7 * hDemo},
				},
			},
			{
				id: "902", nom: t("Bibliothèque du quartier", "Neighbourhood library"), avatar: "biblio", presence: -1,
				msgs: []demoMsg{
					{id: "1201", de: t("Bibliothèque du quartier", "Neighbourhood library"), texte: t("Bonjour ! Votre réservation « Le Petit Prince » est arrivée 📚", "Hello! Your hold « The Little Prince » is in 📚"), avant: 8 * jDemo},
					{id: "1202", texte: t("Super, merci ! Je passe demain.", "Great, thanks! I'll come by tomorrow."), avant: 8*jDemo - 30},
					{id: "1203", de: t("Bibliothèque du quartier", "Neighbourhood library"), texte: t("Rappel : club de lecture jeudi 19 h", "Reminder: book club Thursday 7 pm"), avant: 1 * jDemo},
				},
			},
		},
		"xmpp": {
			{
				id: "jules@example.org", nom: "Jules", avatar: "jules", presence: -1,
				msgs: []demoMsg{
					{id: "x1", de: "Jules", texte: t("Le chalet a enfin le Wi-Fi 🎉", "The cabin finally has Wi-Fi 🎉"), avant: 22 * hDemo},
					{id: "x2", texte: t("Enfin ! Tu m'envoies le mot de passe ?", "Finally! Will you send me the password?"), avant: 21 * hDemo},
					{id: "x3", de: "Jules", texte: t("Je te l'écris sur un papier, c'est plus sûr 😄", "I'll write it on paper, it's safer 😄"), avant: 20 * hDemo},
					{id: "x4", texte: "😂👍", avant: 19 * hDemo, repondA: "x3"},
				},
			},
			{
				id: "recettes@salons.example.org", nom: t("Recettes du dimanche", "Sunday recipes"), groupe: true, presence: -1,
				extra: map[string]any{"large": true, "kind": "muc", "parent": "muc:salons.example.org", "parent_name": "salons.example.org"},
				msgs: []demoMsg{
					{id: "x1", de: "Hugo", texte: t("Quelqu'un a une recette de pain sans pétrissage ?", "Anyone have a no-knead bread recipe?"), avant: 9 * hDemo},
					{id: "x2", de: "Zoé", texte: t("Farine, eau, sel, un peu de levure, et 18 h de patience 🍞", "Flour, water, salt, a little yeast, and 18 hours of patience 🍞"), avant: 8 * hDemo, reactions: [][2]string{r("👏", "Hugo")}},
				},
			},
		},
		"zulip": {
			{
				id: "d42", nom: "Sam", avatar: "sam", presence: -1,
				msgs: []demoMsg{
					{id: "5001", de: "Sam", texte: t("Tu peux relire ma proposition avant demain ?", "Could you review my proposal before tomorrow?"), avant: 90},
					{id: "5002", texte: t("Oui, je regarde ça ce soir", "Sure, I'll look at it tonight"), avant: 80, reactions: [][2]string{r("🙏", "Sam")}},
				},
			},
			{
				id: "t12:" + t("Planification", "Planning"), nom: t("Planification", "Planning"), groupe: true, presence: -1,
				extra: map[string]any{"large": true, "kind": "topic", "parent": "s12", "parent_name": t("#atelier-vélo", "#bike-workshop")},
				msgs: []demoMsg{
					{id: "5101", de: "Sam", texte: t("Prochaine séance : samedi 10 h", "Next session: Saturday 10 am"), avant: 1 * jDemo},
					{id: "5102", de: "Maya", texte: t("Je m'occupe des chambres à air 🚲", "I'll handle the inner tubes 🚲"), avant: 23 * hDemo},
					{id: "5103", texte: t("Je prends les clés de l'atelier", "I'll get the workshop keys"), avant: 22 * hDemo, reactions: [][2]string{r("👍", "Sam")}},
				},
			},
			{
				id: "t12:" + t("Idées", "Ideas"), nom: t("Idées", "Ideas"), groupe: true, nonLu: true, presence: -1,
				extra: map[string]any{"large": true, "kind": "topic", "parent": "s12", "parent_name": t("#atelier-vélo", "#bike-workshop")},
				msgs: []demoMsg{
					{id: "5201", de: "Théo", texte: t("Et si on faisait une journée portes ouvertes au printemps ?", "What about an open house day in the spring?"), avant: 3 * hDemo, reactions: [][2]string{r("🎉", "Sam")}},
				},
			},
		},
		"irc": {
			{
				id: "exemple/#cafe-linux", nom: "#cafe-linux", groupe: true, nonLu: true, presence: -1,
				extra: map[string]any{"large": true, "kind": "irc_channel", "parent": "n:exemple", "parent_name": t("Réseau Exemple", "Example Network"), "topic": t("Entraide et café ☕", "Help and coffee ☕"), "mentions": 1},
				msgs: []demoMsg{
					{id: "i1", de: "robin", texte: t("quelqu'un a essayé le nouveau noyau ?", "anyone tried the new kernel?"), avant: 3 * hDemo},
					{id: "i2", de: "kim", texte: t("oui, rien à signaler, ça roule", "yes, nothing to report, runs fine"), avant: 2*hDemo + 55},
					{id: "i3", texte: t("pareil ici 👍", "same here 👍"), avant: 2*hDemo + 50},
					{id: "i4", de: "robin", texte: t("alex: merci pour le script de sauvegarde, il marche nickel", "alex: thanks for the backup script, works great"), avant: 25, mentionne: true},
				},
			},
			{
				id: "exemple/robin", nom: "robin", avatar: "robin", presence: -1,
				msgs: []demoMsg{
					{id: "i1", de: "robin", texte: t("tu viens à l'install-party samedi ?", "coming to the install party on Saturday?"), avant: 2 * jDemo},
					{id: "i2", texte: t("oui, j'apporte des clés USB", "yes, I'll bring USB sticks"), avant: 2*jDemo - 5},
				},
			},
		},
	}
	return d
}
