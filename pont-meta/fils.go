package main

// The thread list at startup, encrypted threads included.
//
// Messenger's recent one-to-one conversations are almost all
// encrypted (ENCRYPTED_OVER_WA_ONE_TO_ONE) and live in sync
// group 95. messagix does request their first page when opening the socket
// (sendInitialThreadFetch), but discards the reply: neither the threads nor the
// range used for paging arrive. So the bridge only knew encrypted
// threads through the "hybrid" rows of former open threads (with
// the switchover date, often years old), or through a message
// received live. Here we request that first page ourselves,
// like the website, then the older pages at the usual pace.

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix"
	"go.mau.fi/mautrix-meta/pkg/messagix/graphql"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
)

// The sync group of encrypted threads.
const groupeChiffre = 95

// The "e2ee_cutover*" folders: the place of an open thread switched to
// encryption (mautrix-meta treats them as the original folder).
func dossierNormal(f string) string {
	switch f {
	case "e2ee_cutover":
		return "inbox"
	case "e2ee_cutover_archived":
		return "archived"
	case "e2ee_cutover_pending":
		return "pending"
	case "e2ee_cutover_other":
		return "other"
	}
	return f
}

// ---- Diagnostics (no names or content) ----

type bilanRecus struct {
	Chiffres, Normaux int
}

// A table's thread rows, encrypted or not.
func compteFils(tbl *table.LSTable) bilanRecus {
	var b bilanRecus
	if tbl == nil {
		return b
	}
	compte := func(tt table.ThreadType) {
		if tt.IsWhatsApp() {
			b.Chiffres++
		} else {
			b.Normaux++
		}
	}
	for _, th := range tbl.LSDeleteThenInsertThread {
		compte(th.ThreadType)
	}
	for _, th := range tbl.LSUpdateOrInsertThread {
		compte(th.ThreadType)
	}
	return b
}

type bilanListe struct {
	Total, Chiffres, Caches, Montres, MontresChiffres, Recents, RecentsChiffres, SansNom int
}

// The list's state: how many threads, encrypted, hidden, shown, and
// how many shown threads are under 30 days old. Call with p.mu held.
func (p *Pont) bilanListe(now int64) bilanListe {
	var b bilanListe
	for _, c := range p.convs {
		b.Total++
		chiffre := c.Type.IsWhatsApp()
		if chiffre {
			b.Chiffres++
		}
		if c.Hidden || hiddenFolders[c.Folder] {
			b.Caches++
			continue
		}
		b.Montres++
		if chiffre {
			b.MontresChiffres++
		}
		if t := max(c.LastActivity, c.LastTime); t > now-30*24*3600*1000 {
			b.Recents++
			if chiffre {
				b.RecentsChiffres++
			}
		}
		if !isGroupType(c.Type) && p.contactName(c.Key) == "" && c.Name == "" {
			b.SansNom++
		}
	}
	return b
}

// All thread rows received since launch, wherever they come
// from (replies to our requests or the socket stream): enough to see, without
// names or content, whether encrypted threads arrive and with what date.
type compteurFils struct {
	Remplaces, MisAJour      int // LSDeleteThenInsertThread, LSUpdateOrInsertThread
	Chiffres, Normaux        int
	Nouveaux, Rajeunis       int // thread unknown until now; activity date moved forward
	ChiffresMois, ChiffresAn int // date of the encrypted row: < 30 d, < 1 year
	ChiffresVieux, SansDate  int // older; no date
	Douteux                  int // implausible key, type or date (shifted fields?)
}

const jourMs = int64(24 * 3600 * 1000)

// Records a thread row. Call with p.mu held.
func (k *compteurFils) noter(remplace bool, cle int64, tt table.ThreadType, activite int64, nouveau, rajeuni bool, now int64) {
	if remplace {
		k.Remplaces++
	} else {
		k.MisAJour++
	}
	if nouveau {
		k.Nouveaux++
	}
	if rajeuni {
		k.Rajeunis++
	}
	if ligneDouteuse(cle, tt, activite, now) {
		k.Douteux++
	}
	if !tt.IsWhatsApp() {
		k.Normaux++
		return
	}
	k.Chiffres++
	switch {
	case activite <= 0:
		k.SansDate++
	case activite > now-30*jourMs:
		k.ChiffresMois++
	case activite > now-365*jourMs:
		k.ChiffresAn++
	default:
		k.ChiffresVieux++
	}
}

// A thread row that a field shift would have corrupted: null key,
// type unknown to messagix, date outside 2004 .. tomorrow.
func ligneDouteuse(cle int64, tt table.ThreadType, activite, now int64) bool {
	if cle <= 0 || tt <= table.UNKNOWN_THREAD_TYPE || tt > 1000 {
		return true
	}
	return activite != 0 && (activite < 1072915200000 || activite > now+jourMs)
}

func (p *Pont) logBilan(etape string) {
	p.mu.Lock()
	b := p.bilanListe(time.Now().UnixMilli())
	k := p.recus
	p.mu.Unlock()
	log.Info().Str("étape", etape).
		Int("reçus_chiffrés", k.Chiffres).Int("reçus_normaux", k.Normaux).
		Int("lignes_remplace", k.Remplaces).Int("lignes_maj", k.MisAJour).
		Int("nouveaux", k.Nouveaux).Int("rajeunis", k.Rajeunis).
		Int("chiffrés_30j", k.ChiffresMois).Int("chiffrés_1an", k.ChiffresAn).
		Int("chiffrés_vieux", k.ChiffresVieux).Int("sans_date", k.SansDate).
		Int("douteux", k.Douteux).
		Int("fils", b.Total).Int("chiffrés", b.Chiffres).Int("cachés", b.Caches).
		Int("montrés", b.Montres).Int("montrés_chiffrés", b.MontresChiffres).
		Int("récents_30j", b.Recents).Int("récents_chiffrés", b.RecentsChiffres).
		Int("sans_nom", b.SansNom).
		Msg("fils Messenger")
}

// ---- The first page of encrypted threads ----

// Re-requests the first page of group 95 (messagix's reply is
// lost), and updates the range for the paging that follows.
func (p *Pont) premierePageChiffree(cli *messagix.Client) {
	gen := cli.ThreadRangeGeneration(groupeChiffre)
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	tbl, err := cli.ExecuteTasks(ctx, &socket.FetchThreadsTask{
		IsAfter:                    0,
		ParentThreadKey:            -1,
		ReferenceThreadKey:         0,
		ReferenceActivityTimestamp: 9999999999999,
		AdditionalPagesToFetch:     0,
		SyncGroup:                  groupeChiffre,
	})
	annule()
	if err != nil {
		log.Warn().Err(err).Msg("fils chiffrés : première page")
		return
	}
	recus := compteFils(tbl)
	p.handleTable(tbl, false)
	cli.PostHandlePublishResponse(tbl)
	// The range sometimes arrives separately, via the group 95 stream.
	ctx, annule = context.WithTimeout(p.ctx, 15*time.Second)
	plage := cli.WaitForThreadRange(ctx, groupeChiffre, gen) == nil
	annule()
	log.Info().Int("réponse_chiffrés", recus.Chiffres).Int("réponse_normaux", recus.Normaux).
		Bool("plage_reçue", plage).Msg("fils Messenger : première page du groupe 95")
}

// The group 95 snapshot via GraphQL, as when the page loads
// without sync (had_page_sync=false): messagix requests it
// too, but only keeps the "open thread -> encrypted thread" links. A
// single request, without touching the stream cursors.
func (p *Pont) instantaneChiffre(cli *messagix.Client) {
	version, params, ok := paramsSynchro(cli)
	for essai := 0; !ok && essai < 5 && p.ctx.Err() == nil; essai++ {
		// The state is only readable once the socket is synced.
		time.Sleep(2 * time.Second)
		version, params, ok = paramsSynchro(cli)
	}
	if !ok {
		log.Info().Msg("fils Messenger : instantané du groupe 95 impossible (pas de paramètres)")
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	tbl, err := cli.GetHTTP().MakeLSRequest(ctx, &graphql.LSPlatformGraphQLLightspeedVariables{
		Database:          groupeChiffre,
		Version:           version,
		SyncParams:        &params,
		LastAppliedCursor: nil,
	}, 1)
	annule()
	if err != nil {
		log.Warn().Err(err).Msg("fils chiffrés : instantané")
		return
	}
	recus := compteFils(tbl)
	p.handleTable(tbl, false)
	log.Info().Int("réponse_chiffrés", recus.Chiffres).Int("réponse_normaux", recus.Normaux).
		Int("liens_chiffrés", len(tbl.LSCreateOpenToE2EEThreadLink)+len(tbl.LSVerifyHybridThreadExists)).
		Int("contacts", len(tbl.LSDeleteThenInsertContact)+len(tbl.LSVerifyContactRowExists)).
		Msg("fils Messenger : instantané du groupe 95")
}

// The "contact" sync version and parameters (the ones messagix
// gives group 95), read from messagix's state: nothing is kept or
// written to the log.
func paramsSynchro(cli *messagix.Client) (int64, string, bool) {
	raw, err := cli.DumpState()
	if err != nil || raw == nil {
		return 0, "", false
	}
	var etat struct {
		Configs *struct {
			VersionID          int64
			BrowserConfigTable *struct {
				LSPlatformMessengerSyncParams struct{ Contact string }
			}
		}
	}
	if json.Unmarshal(raw, &etat) != nil || etat.Configs == nil || etat.Configs.BrowserConfigTable == nil {
		return 0, "", false
	}
	params := etat.Configs.BrowserConfigTable.LSPlatformMessengerSyncParams.Contact
	return etat.Configs.VersionID, params, etat.Configs.VersionID != 0 && params != ""
}

// ---- Missing names ----

// The people in shown one-to-one threads (the n most recent) for whom we have
// neither a name nor a thread name. Call with p.mu held.
func (p *Pont) contactsManquants(n int) []int64 {
	type fil struct {
		key int64
		t   int64
	}
	var fils []fil
	for _, c := range p.convs {
		if c.Hidden || hiddenFolders[c.Folder] || isGroupType(c.Type) || c.Key == 0 || c.Key == p.me {
			continue
		}
		fils = append(fils, fil{c.Key, max(c.LastActivity, c.LastTime)})
	}
	slices.SortFunc(fils, func(a, b fil) int { return cmp.Compare(b.t, a.t) })
	if len(fils) > n {
		fils = fils[:n]
	}
	var ids []int64
	for _, f := range fils {
		ct := p.contacts[f.key]
		if ct == nil || strings.TrimSpace(ct.Name) == "" {
			ids = append(ids, f.key)
		}
	}
	return ids
}

// Requests, one by one and without hurrying, the profile of nameless people
// (often encrypted threads with people who aren't friends).
func (p *Pont) completerContacts(cli *messagix.Client, n, plafond int) {
	p.mu.Lock()
	ids := p.contactsManquants(n)
	if len(ids) > plafond {
		ids = ids[:plafond]
	}
	for _, id := range ids {
		p.fichesDemandees[id] = true
	}
	p.mu.Unlock()
	p.demanderFiches(cli, ids)
}

// A thread that appeared after startup with a nameless person (a new
// conversation, often encrypted): their profile is asked once, in the background.
// Called by listLoop every 2 s; at most one batch at a time.
func (p *Pont) completerNouveaux() {
	cli := p.client()
	if cli == nil || !p.fichesEnCours.CompareAndSwap(false, true) {
		return
	}
	p.mu.Lock()
	var ids []int64
	if p.ready {
		for _, id := range p.contactsManquants(p.listCount) {
			if !p.fichesDemandees[id] && len(ids) < 5 {
				p.fichesDemandees[id] = true
				ids = append(ids, id)
			}
		}
	}
	p.mu.Unlock()
	if len(ids) == 0 {
		p.fichesEnCours.Store(false)
		return
	}
	go func() {
		defer p.fichesEnCours.Store(false)
		p.demanderFiches(cli, ids)
	}()
}

func (p *Pont) demanderFiches(cli *messagix.Client, ids []int64) {
	trouves := 0
	for _, id := range ids {
		if p.client() != cli || p.ctx.Err() != nil {
			return
		}
		ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
		tbl, err := cli.ExecuteTasks(ctx, &socket.GetContactsFullTask{ContactID: id})
		annule()
		if err != nil {
			log.Debug().Err(err).Msg("fiche d'un contact")
		} else if tbl != nil {
			if len(tbl.LSDeleteThenInsertContact) > 0 || len(tbl.LSVerifyContactRowExists) > 0 {
				trouves++
			}
			p.handleTable(tbl, false)
		}
		time.Sleep(time.Second)
	}
	if len(ids) > 0 {
		log.Info().Int("demandés", len(ids)).Int("trouvés", trouves).Msg("fiches de contacts sans nom")
		p.markDirty()
	}
}

// A row of the former open thread (Facebook key filed under the encrypted
// thread that replaced it) older than what we already know of the encrypted thread.
func ancienFilOuvert(cleRecue, cle, activite int64, c *convState) bool {
	return cleRecue != cle && c.Type.IsWhatsApp() && activite < c.LastActivity
}
