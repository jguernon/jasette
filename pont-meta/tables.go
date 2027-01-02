package main

// The « lightspeed » tables Meta pushes (page, socket, responses):
// threads, contacts, participants, messages, attachments, reactions, reads.

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/table"
)

// Messenger's « thumbs up » stickers, shown as the emoji.
var thumbsUp = map[int64]bool{369239263222822: true, 369239343222814: true, 369239383222810: true}

func (p *Pont) handleTable(tbl *table.LSTable, initial bool) {
	if tbl == nil {
		return
	}
	p.tableMu.Lock()
	defer p.tableMu.Unlock()

	touched := map[string]bool{}
	p.mu.Lock()
	me := p.me

	// Contacts.
	for _, ct := range tbl.LSDeleteThenInsertContact {
		p.upsertContact(ct.Id, ct.Name, ct.FirstName, ct.GetAvatarURL())
	}
	for _, ct := range tbl.LSVerifyContactRowExists {
		p.upsertContact(ct.ContactId, ct.Name, "", ct.ProfilePictureUrl)
		if ct.IsSelf && ct.ProfilePictureUrl != "" {
			p.myAvatar = ct.ProfilePictureUrl
		}
	}

	// Threads replaced by an encrypted thread.
	mapsChanged := false
	for _, m := range tbl.LSUpdateThreadAuthorityAndMappingWithOTIDFromJID {
		if m.ThreadKey != 0 && m.ThreadJID != 0 && m.ThreadKey != m.ThreadJID {
			p.threadMap[m.ThreadKey] = m.ThreadJID
			mapsChanged = true
		}
	}
	for _, h := range tbl.LSVerifyHybridThreadExists {
		if h.ThreadKey != 0 && h.ThreadJID != 0 && h.ThreadKey != h.ThreadJID {
			p.threadMap[h.ThreadKey] = h.ThreadJID
			mapsChanged = true
			if old := p.convs[idStr(h.ThreadKey)]; old != nil && !old.Type.IsWhatsApp() {
				old.Hidden = true
				p.saveConv(idStr(h.ThreadKey), old)
			}
			c := p.getOrMakeConv(h.ThreadJID, h.ThreadType)
			c.LastActivity = max(c.LastActivity, h.LastActivityTimestampMS)
			c.ReadWM = max(c.ReadWM, h.LastReadWatermarkTimestampMS)
			touched[idStr(h.ThreadJID)] = true
		}
	}
	for _, cut := range tbl.LSCreateOpenToE2EEThreadLink {
		if cut.OpenThreadID != 0 && cut.ArmadilloThreadID != 0 {
			p.openThread[cut.OpenThreadID] = cut.ArmadilloThreadID
			mapsChanged = true
			if cut.OpenThreadID != cut.ArmadilloThreadID {
				if old := p.convs[idStr(cut.OpenThreadID)]; old != nil && !old.Type.IsWhatsApp() {
					old.Hidden = true
					p.saveConv(idStr(cut.OpenThreadID), old)
				}
			}
		}
	}
	if mapsChanged {
		p.saveKV("thread_map", p.threadMap)
		p.saveKV("open_threads", p.openThread)
	}

	// Threads.
	now := time.Now().UnixMilli()
	for _, th := range tbl.LSDeleteThenInsertThread {
		key := p.canon(th.ThreadKey)
		_, connu := p.convs[idStr(key)]
		c := p.getOrMakeConv(key, th.ThreadType)
		p.recus.noter(true, th.ThreadKey, th.ThreadType, th.LastActivityTimestampMs, !connu, th.LastActivityTimestampMs > c.LastActivity, now)
		if ancienFilOuvert(th.ThreadKey, key, th.LastActivityTimestampMs, c) {
			// The previous open thread, replaced by this encrypted thread: it
			// takes neither its name, nor its preview, nor its folder.
			c.ReadWM = max(c.ReadWM, th.LastReadWatermarkTimestampMs)
			touched[idStr(key)] = true
			continue
		}
		c.Name = th.ThreadName
		if th.Snippet != "" || th.LastActivityTimestampMs >= c.LastActivity {
			c.Snippet = th.Snippet
			c.SnippetFrom = th.SnippetSenderContactId
		}
		c.Picture = th.ThreadPictureUrl
		if th.FolderName != "" {
			c.Folder = dossierNormal(th.FolderName)
		}
		if th.ParentThreadKey > 0 {
			c.Parent = th.ParentThreadKey
		}
		c.LastActivity = max(c.LastActivity, th.LastActivityTimestampMs)
		c.ReadWM = max(c.ReadWM, th.LastReadWatermarkTimestampMs)
		c.Hidden = false
		touched[idStr(key)] = true
	}
	for _, th := range tbl.LSUpdateOrInsertThread {
		key := p.canon(th.ThreadKey)
		_, connu := p.convs[idStr(key)]
		c := p.getOrMakeConv(key, th.ThreadType)
		p.recus.noter(false, th.ThreadKey, th.ThreadType, th.LastActivityTimestampMs, !connu, th.LastActivityTimestampMs > c.LastActivity, now)
		if ancienFilOuvert(th.ThreadKey, key, th.LastActivityTimestampMs, c) {
			c.ReadWM = max(c.ReadWM, th.LastReadWatermarkTimestampMs)
			touched[idStr(key)] = true
			continue
		}
		if th.ThreadName != "" {
			c.Name = th.ThreadName
		}
		if th.Snippet != "" {
			c.Snippet = th.Snippet
			c.SnippetFrom = th.SnippetSenderContactId
		}
		if th.ThreadPictureUrl != "" {
			c.Picture = th.ThreadPictureUrl
		}
		if th.FolderName != "" {
			c.Folder = dossierNormal(th.FolderName)
		}
		// No ParentThreadKey here: Meta added a column before it
		// (around index 11..35), messagix reads ThemeFbid in its place. Fields
		// 0 to 10 (date, preview, name, image, key, type, folder)
		// are in place, though. The parent comes from LSDeleteThenInsertThread.
		c.LastActivity = max(c.LastActivity, th.LastActivityTimestampMs)
		c.ReadWM = max(c.ReadWM, th.LastReadWatermarkTimestampMs)
		c.Hidden = false
		touched[idStr(key)] = true
	}
	for _, th := range tbl.LSVerifyThreadExists {
		key := p.canon(th.ThreadKey)
		c := p.getOrMakeConv(key, th.ThreadType)
		if th.FolderName != "" && c.Folder == "" {
			c.Folder = dossierNormal(th.FolderName)
		}
		if th.ParentThreadKey > 0 && c.Parent == 0 {
			c.Parent = th.ParentThreadKey
		}
		touched[idStr(key)] = true
	}
	for _, s := range tbl.LSUpdateThreadSnippet {
		key := p.canon(s.ThreadKey)
		if c := p.convs[idStr(key)]; c != nil {
			c.Snippet = s.Snippet
			c.SnippetFrom = s.SnippetSenderContactId
			touched[idStr(key)] = true
		}
	}
	for _, m := range tbl.LSMoveThreadToArchivedFolder {
		if c := p.convs[idStr(p.canon(m.ThreadKey))]; c != nil {
			c.Folder = "archived"
			touched[idStr(p.canon(m.ThreadKey))] = true
		}
	}
	for _, m := range tbl.LSMoveThreadToInboxAndUpdateParent {
		if c := p.convs[idStr(p.canon(m.ThreadKey))]; c != nil {
			c.Folder = "inbox"
			touched[idStr(p.canon(m.ThreadKey))] = true
		}
	}
	for _, m := range tbl.LSMoveThreadToE2EECutoverFolder {
		if c := p.convs[idStr(m.ThreadKey)]; c != nil && !c.Type.IsWhatsApp() {
			c.Hidden = true
			touched[idStr(m.ThreadKey)] = true
		}
	}
	for _, d := range tbl.LSDeleteThread {
		if c := p.convs[idStr(p.canon(d.ThreadKey))]; c != nil {
			// Deleted elsewhere (or by « delete »): the interface removes it.
			if !c.Hidden {
				emit("deleted", map[string]any{"conv": idStr(p.canon(d.ThreadKey))})
			}
			c.Hidden = true
			touched[idStr(p.canon(d.ThreadKey))] = true
		}
	}

	// Participants.
	for _, pa := range tbl.LSAddParticipantIdToGroupThread {
		key := p.canon(pa.ThreadKey)
		c := p.convs[idStr(key)]
		if c == nil {
			c = p.getOrMakeConv(key, table.UNKNOWN_THREAD_TYPE)
		}
		if !containsID(c.Members, pa.ContactId) {
			c.Members = append(c.Members, pa.ContactId)
		}
		if pa.Nickname != "" {
			if ct := p.contacts[pa.ContactId]; ct == nil || ct.Name == "" {
				p.upsertContact(pa.ContactId, pa.Nickname, "", "")
			}
		}
		touched[idStr(key)] = true
	}
	for _, r := range tbl.LSRemoveParticipantFromThread {
		key := p.canon(r.ThreadKey)
		if c := p.convs[idStr(key)]; c != nil {
			c.Members = removeID(c.Members, r.ParticipantId)
			touched[idStr(key)] = true
		}
	}

	// Reads: mine (thread read) and others' (my messages read).
	for _, r := range tbl.LSMarkThreadRead {
		if c := p.convs[idStr(p.canon(r.ThreadKey))]; c != nil {
			c.ReadWM = max(c.ReadWM, r.LastReadWatermarkTimestampMs)
			touched[idStr(p.canon(r.ThreadKey))] = true
		}
	}
	for _, r := range tbl.LSMarkThreadReadV2 {
		if c := p.convs[idStr(p.canon(r.ThreadKey))]; c != nil {
			c.ReadWM = max(c.ReadWM, r.LastReadWatermarkTimestampMs)
			touched[idStr(p.canon(r.ThreadKey))] = true
		}
	}
	type receipt struct {
		conv string
		ts   int64
	}
	var receipts []receipt
	for _, r := range tbl.LSUpdateReadReceipt {
		if r.ContactId != me && r.ReadWatermarkTimestampMs > 0 {
			receipts = append(receipts, receipt{idStr(p.canon(r.ThreadKey)), r.ReadWatermarkTimestampMs})
		}
	}

	// Message ranges: are there older ones?
	for _, rng := range tbl.LSInsertNewMessageRange {
		if c := p.convs[idStr(p.canon(rng.ThreadKey))]; c != nil {
			more := rng.HasMoreBefore
			c.MoreBefore = &more
		}
	}
	type typing struct {
		conv string
		on   bool
	}
	var typings []typing
	for _, t := range tbl.LSUpdateTypingIndicator {
		if t.SenderId != me {
			typings = append(typings, typing{idStr(p.canon(t.ThreadKey)), t.IsTyping})
		}
	}
	if len(typings) > 0 && !p.ecritVuFB {
		p.ecritVuFB = true
		log.Info().Str("fil", "non chiffré").Msg("premier « en train d'écrire » Messenger reçu")
	}
	presences := p.handlePresenceTable(tbl, me)
	for id := range touched {
		if c := p.convs[id]; c != nil {
			p.saveConv(id, c)
		}
	}
	if len(touched) > 0 {
		p.listDirty = true
	}
	p.mu.Unlock()

	// Messages.
	upserts, inserts := tbl.WrapMessages()
	var live []*msgRow
	for _, up := range upserts {
		for _, wm := range up.Messages {
			r := p.fbRow(wm)
			if r == nil {
				continue
			}
			if p.storeRow(r, false) && !initial {
				live = append(live, r)
			}
		}
	}
	for _, wm := range inserts {
		r := p.fbRow(wm)
		if r == nil {
			continue
		}
		if p.storeRow(r, true) && !initial {
			live = append(live, r)
		}
	}
	for _, r := range live {
		p.emitMsg(r, true)
	}

	// Edits to already-known messages.
	for _, e := range tbl.LSEditMessage {
		if r := p.getMsg(e.MessageID); r != nil {
			r.Text = e.Text
			p.putMsg(r)
			p.emitMsg(r, false)
		}
	}
	for _, d := range tbl.LSDeleteMessage {
		if r := p.getMsg(d.MessageId); r != nil {
			r.Text, r.Media, r.Attachments, r.System = "🚫 Message retiré", "", nil, "deleted"
			p.putMsg(r)
			p.emitMsg(r, false)
		}
	}
	for _, re := range tbl.LSUpsertReaction {
		if r := p.getMsg(re.MessageId); r != nil {
			r.Reactions = setReaction(r.Reactions, re.ActorId, re.Reaction, re.ActorId == me)
			p.putMsg(r)
			p.emitMsg(r, false)
		}
	}
	for _, re := range tbl.LSDeleteReaction {
		if r := p.getMsg(re.MessageId); r != nil {
			r.Reactions = setReaction(r.Reactions, re.ActorId, "", false)
			p.putMsg(r)
			p.emitMsg(r, false)
		}
	}
	for _, rc := range receipts {
		p.markMineRead(rc.conv, rc.ts, "OUTGOING_READ")
	}
	for _, d := range tbl.LSUpdateDeliveryReceipt {
		if d.ContactId != me && d.DeliveredWatermarkTimestampMs > 0 {
			p.mu.Lock()
			conv := idStr(p.canon(d.ThreadKey))
			p.mu.Unlock()
			p.markMineRead(conv, d.DeliveredWatermarkTimestampMs, "OUTGOING_DELIVERED")
		}
	}
	for _, t := range typings {
		emit("typing", map[string]any{"conv": t.conv, "on": t.on})
	}
	for _, ev := range presences {
		emit("presence", ev)
	}
}

// Call with p.mu held.
func (p *Pont) upsertContact(id int64, name, first, avatar string) {
	if id == 0 {
		return
	}
	c := p.contacts[id]
	if c == nil {
		c = &contact{}
		p.contacts[id] = c
	}
	changed := false
	if name != "" && name != c.Name {
		c.Name, changed = name, true
	}
	if first != "" && first != c.First {
		c.First, changed = first, true
	}
	if avatar != "" && avatar != c.Avatar {
		c.Avatar, changed = avatar, true
	}
	if changed {
		p.saveContact(id, c)
		p.listDirty = true
	}
}

func containsID(l []int64, id int64) bool {
	for _, x := range l {
		if x == id {
			return true
		}
	}
	return false
}

func removeID(l []int64, id int64) []int64 {
	out := l[:0]
	for _, x := range l {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

func setReaction(l []Reaction, actor int64, emoji string, fromMe bool) []Reaction {
	out := l[:0]
	for _, r := range l {
		if r.Actor != actor {
			out = append(out, r)
		}
	}
	if emoji != "" {
		out = append(out, Reaction{Emoji: emoji, Actor: actor, FromMe: fromMe})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// A message from a table, in the UI format.
func (p *Pont) fbRow(wm *table.WrappedMessage) *msgRow {
	if wm == nil || wm.LSInsertMessage == nil || wm.MessageId == "" {
		return nil
	}
	p.mu.Lock()
	me := p.me
	conv := idStr(p.canon(wm.ThreadKey))
	tmp := p.pending[wm.OfflineThreadingId]
	p.mu.Unlock()
	r := &msgRow{
		Message: Message{
			ID:     wm.MessageId,
			Conv:   conv,
			Text:   wm.Text,
			FromMe: wm.SenderId == me && me != 0,
			Time:   wm.TimestampMs,
			Kind:   "messenger",
			TmpID:  tmp,
		},
		SenderID: wm.SenderId,
	}
	if wm.IsAdminMessage {
		r.Kind = "admin"
	}
	if r.FromMe {
		r.Status = "OUTGOING_COMPLETE"
	} else {
		r.Status = "INCOMING_COMPLETE"
	}
	if thumbsUp[wm.StickerId] && r.Text == "" {
		r.Text = "👍"
	}
	add := func(fbid string, url, mime, name string, size, w, h int64, kind table.AttachmentType) {
		if url == "" {
			return
		}
		if mime == "" {
			switch kind {
			case table.AttachmentTypeImage, table.AttachmentTypeSticker, table.AttachmentTypeEphemeralImage:
				mime = "image/jpeg"
			case table.AttachmentTypeAnimatedImage:
				mime = "image/gif"
			case table.AttachmentTypeVideo, table.AttachmentTypeEphemeralVideo:
				mime = "video/mp4"
			case table.AttachmentTypeAudio:
				mime = "audio/mpeg"
			default:
				mime = "application/octet-stream"
			}
		}
		id := "fb:" + fbid
		if fbid == "" {
			id = "fb:" + wm.MessageId + ":" + idStr(int64(len(r.Attachments)))
		}
		key, _ := json.Marshal(mediaKey{URL: url, Mime: mime, Msg: wm.MessageId})
		r.Attachments = append(r.Attachments, Attachment{MediaID: id, Key: key, Mime: mime, Name: name, Size: size, W: w, H: h})
	}
	for _, a := range wm.Attachments {
		url := a.PlayableUrl
		mime := a.AttachmentMimeType
		if url == "" || a.AttachmentType == table.AttachmentTypeImage {
			url = firstOf(a.PreviewUrl, a.PlayableUrl)
			if a.AttachmentType == table.AttachmentTypeImage {
				mime = firstOf(a.PreviewUrlMimeType, a.ImageUrlMimeType, mime)
			}
		}
		mime = firstOf(mime, a.PlayableUrlMimeType, a.PreviewUrlMimeType)
		add(a.AttachmentFbid, url, mime, a.Filename, a.Filesize, a.PreviewWidth, a.PreviewHeight, a.AttachmentType)
	}
	for _, a := range wm.BlobAttachments {
		url := firstOf(a.PlayableUrl, a.PreviewUrl)
		mime := firstOf(a.AttachmentMimeType, a.PlayableUrlMimeType, a.PreviewUrlMimeType)
		if a.AttachmentType == table.AttachmentTypeImage {
			url = firstOf(a.PreviewUrl, a.PlayableUrl)
		}
		add(a.AttachmentFbid, url, mime, a.Filename, a.Filesize, a.PreviewWidth, a.PreviewHeight, a.AttachmentType)
	}
	for _, s := range wm.Stickers {
		if thumbsUp[wm.StickerId] {
			continue
		}
		url := firstOf(s.PlayableUrl, s.PreviewUrl, s.ImageUrl)
		mime := firstOf(s.PlayableUrlMimeType, s.PreviewUrlMimeType, s.ImageUrlMimeType, "image/png")
		add(s.AttachmentFbid, url, mime, "autocollant", 0, s.PreviewWidth, s.PreviewHeight, table.AttachmentTypeSticker)
	}
	// Unencrypted Facebook replies carry the comment in Text, and the
	// Story in a separate card. Explicit shares keep their normal preview.
	story := (wm.ReplySourceTypeV2 == table.ReplySourceTypeStory ||
		wm.ReplySourceTypeV2 == table.ReplySourceTypeStoryBase64Encoded) &&
		wm.Text != "" && !wm.IsUnsent
	if story {
		r.Text = ligneCitation("Story Facebook") + r.Text
	}
	for _, x := range wm.XMAAttachments {
		if story {
			link := x.ActionUrl
			if x.CTA != nil {
				link = firstOf(link, x.CTA.ActionUrl, x.CTA.NativeUrl)
			}
			if u, err := url.Parse(deballerLien(link)); err == nil && strings.HasPrefix(u.Path, "/stories/") {
				host := strings.ToLower(u.Hostname())
				if host == "facebook.com" || strings.HasSuffix(host, ".facebook.com") {
					continue
				}
			}
		}
		// A shared link: its preview (title, description, thumbnail) goes into
		// link_preview, and the text keeps only the address (apercu.go).
		if lp := apercuXMA(x.TitleText, x.SubtitleText, x.ActionUrl, x.CTA); lp != nil && r.LinkPreview == nil {
			if !contientLien(r.Text) {
				r.Text = joindre(r.Text, lp.URL)
			}
			if x.PreviewUrl != "" {
				n := len(r.Attachments)
				add(x.AttachmentFbid, x.PreviewUrl, firstOf(x.PreviewUrlMimeType, "image/jpeg"), "", 0, x.PreviewWidth, x.PreviewHeight, table.AttachmentTypeImage)
				if len(r.Attachments) > n {
					a := r.Attachments[n]
					lp.ImageMedia = &a
					r.Attachments = r.Attachments[:n]
				}
			}
			r.LinkPreview = lp
			continue
		}
		var parts []string
		if x.TitleText != "" {
			parts = append(parts, x.TitleText)
		}
		if x.SubtitleText != "" {
			parts = append(parts, x.SubtitleText)
		}
		link := x.ActionUrl
		if x.CTA != nil {
			link = firstOf(link, x.CTA.ActionUrl, x.CTA.NativeUrl)
		}
		if strings.HasPrefix(link, "http") && !strings.Contains(r.Text, link) {
			parts = append(parts, link)
		}
		if len(parts) > 0 {
			extra := strings.Join(parts, "\n")
			if r.Text == "" {
				r.Text = extra
			} else if !strings.Contains(r.Text, extra) {
				r.Text += "\n\n" + extra
			}
		}
		if x.PreviewUrl != "" {
			add(x.AttachmentFbid, x.PreviewUrl, firstOf(x.PreviewUrlMimeType, "image/jpeg"), "", 0, x.PreviewWidth, x.PreviewHeight, table.AttachmentTypeImage)
		}
	}
	if len(wm.Reactions) > 0 {
		for _, re := range wm.Reactions {
			r.Reactions = setReaction(r.Reactions, re.ActorId, re.Reaction, re.ActorId == me)
		}
	}
	if wm.IsUnsent {
		r.Text, r.Attachments, r.System = "🚫 Message retiré", nil, "deleted"
	}
	if wm.PollQuestion != "" {
		r.Text = "📊 Sondage : " + wm.PollQuestion
		for _, o := range wm.PollOptions {
			r.Text += "\n• " + o.Text
		}
	}
	// A reply (mine too, sent from Messenger): the quoted message on the first line.
	if wm.ReplySourceId != "" && !wm.IsUnsent && r.Text != "" {
		cite := ""
		if q := p.getMsg(wm.ReplySourceId); q != nil {
			cite = firstOf(q.Text, mediaSummary(q.Attachments))
		}
		cite = firstOf(cite, wm.ReplyMessageText, wm.ReplySnippet)
		if cite == "" && wm.ReplyAttachmentId != 0 {
			cite = "📎 Pièce jointe"
		}
		if l := ligneCitation(cite); l != "" && !strings.HasPrefix(r.Text, "↪ ") {
			r.Text = l + r.Text
		}
	}
	if !r.FromMe && me != 0 && r.Kind != "admin" {
		r.MentionsMe = mentionneMoi(wm.MentionIds, me)
		r.ReplyToMe = wm.ReplyToUserId == me
	}
	r.Media = mediaSummary(r.Attachments)
	if r.Text == "" && len(r.Attachments) == 0 {
		if wm.IsAdminMessage {
			return nil
		}
		r.Text = "(message non pris en charge : ouvre Messenger)"
	}
	return r
}

// True if my id is among a message's mentions (MentionIds:
// comma-separated ids).
func mentionneMoi(ids string, me int64) bool {
	if ids == "" || me == 0 {
		return false
	}
	moi := strconv.FormatInt(me, 10)
	for _, s := range strings.Split(ids, ",") {
		if strings.TrimSpace(s) == moi {
			return true
		}
	}
	return false
}

func mediaSummary(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	return firstOf(atts[0].Name, atts[0].Mime, "pièce jointe")
}

// The first non-empty string.
func firstOf(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// Stores a message. True if it is new or changed (to show live).
func (p *Pont) storeRow(r *msgRow, isInsert bool) bool {
	old := p.getMsg(r.ID)
	if old != nil {
		if old.TmpID != "" && r.TmpID == "" {
			r.TmpID = old.TmpID
		}
		if r.Status == "OUTGOING_COMPLETE" && strings.HasPrefix(old.Status, "OUTGOING_") {
			r.Status = old.Status
		}
		if len(r.Reactions) == 0 {
			r.Reactions = old.Reactions
		}
		r.Read = old.Read
	}
	p.mu.Lock()
	c := p.convs[r.Conv]
	if c == nil {
		if k, err := strconv.ParseInt(r.Conv, 10, 64); err == nil {
			c = p.getOrMakeConv(k, table.UNKNOWN_THREAD_TYPE)
			c.LastActivity = r.Time
			p.listDirty = true
		}
	}
	p.mu.Unlock()
	p.putMsg(r)
	p.noteLast(r.Conv, r)
	p.signal(r.Conv)
	if c == nil {
		return false
	}
	if old == nil {
		// New activity if it's recent or if the thread is open in the UI.
		p.mu.Lock()
		_, loaded := p.loaded[r.Conv]
		fetching := p.fetching[r.Conv]
		p.mu.Unlock()
		if fetching {
			return false
		}
		return isInsert || loaded || time.Since(time.UnixMilli(r.Time)) < 10*time.Minute
	}
	return old.Text != r.Text || len(old.Attachments) != len(r.Attachments) || old.TmpID != r.TmpID || !sameReactions(old.Reactions, r.Reactions)
}

// Keeps a thread's last message for the preview.
func (p *Pont) noteLast(conv string, r *msgRow) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.convs[conv]
	if c == nil || r.Time < c.LastTime {
		return
	}
	text := r.Text
	if text == "" {
		switch {
		case len(r.Attachments) > 0 && strings.HasPrefix(r.Attachments[0].Mime, "image/"):
			text = "📷 Photo"
		case len(r.Attachments) > 0 && strings.HasPrefix(r.Attachments[0].Mime, "audio/"):
			text = "🎤 Message vocal"
		default:
			text = "📎 Pièce jointe"
		}
	}
	c.LastText, c.LastFromMe, c.LastTime = text, r.FromMe, r.Time
	if r.FromMe {
		c.ReadWM = max(c.ReadWM, r.Time)
	}
	p.listDirty = true
	p.saveConv(conv, c)
}

// Announces a message to the interface. An update (nouveau=false) is only
// sent if the interface already shows this message, so as not to
// ring a notification for an old message.
func (p *Pont) emitMsg(r *msgRow, nouveau bool) {
	p.mu.Lock()
	oldest, ok := p.loaded[r.Conv]
	if !nouveau && r.System != "deleted" && (!ok || r.Time < oldest) {
		p.mu.Unlock()
		return
	}
	out := p.msgOut(r)
	p.mu.Unlock()
	emit("message", map[string]any{"item": out})
}

// Receipts: my messages up to « ts » become read / delivered.
func (p *Pont) markMineRead(conv string, ts int64, status string) {
	for _, r := range p.myRecentMsgs(conv, ts, 30) {
		if r.Status == status || r.Status == "OUTGOING_READ" {
			continue
		}
		r.Status = status
		p.putMsg(r)
		p.emitMsg(r, false)
	}
}
