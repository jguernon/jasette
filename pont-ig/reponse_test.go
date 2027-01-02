package main

import (
	"testing"

	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
)

func TestReplyID(t *testing.T) {
	r := &msgRow{Message: Message{ID: "mid.$x", Conv: "1", Kind: "instagram"}}
	if id := replyID(r, "1"); id == nil || *id != "mid.$x" {
		t.Fatalf("known message: %v", id)
	}
	if replyID(r, "2") != nil || replyID(nil, "1") != nil {
		t.Fatal("foreign or unknown message: no quote")
	}
	if replyID(&msgRow{Message: Message{ID: "tmp_1", Conv: "1"}}, "1") != nil {
		t.Fatal("an unconfirmed send is not quoted")
	}
	if replyID(&msgRow{Message: Message{ID: "a", Conv: "1", Kind: "admin"}}, "1") != nil {
		t.Fatal("a service line is not quoted")
	}
}

func TestQuoteLine(t *testing.T) {
	cases := []struct{ who, cite, want string }{
		{"Ana", "salut\n  toi", "↪ Ana : salut toi\n"},
		{"", "salut", "↪ « salut »\n"},
		{"Vous", "↪ Ana : avant\nma réponse", "↪ Vous : ma réponse\n"},
		{"Ana", " ", ""},
	}
	for _, c := range cases {
		if got := quoteLine(c.who, c.cite); got != c.want {
			t.Errorf("quoteLine(%q, %q) = %q, want %q", c.who, c.cite, got, c.want)
		}
	}
	if s := quoteSummary([]Attachment{{Mime: "image/jpeg"}}); s != "📷 Photo" {
		t.Errorf("photo: %q", s)
	}
	if !keepQuote("↪ Ana : salut\nOui", "Oui") || keepQuote("↪ Ana : salut\nOui", "Non") || keepQuote("Oui", "Oui") {
		t.Error("keepQuote")
	}
	if quotePart("↪ Ana : a\nb") != "↪ Ana : a\n" || quotePart("b") != "" {
		t.Error("quotePart")
	}
}

func TestIGRowReply(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	p := newPont(t.Context())
	if err := p.openStore(); err != nil {
		t.Fatal(err)
	}
	defer p.db.Close()
	p.me = 1
	p.contacts[2] = &contact{Name: "Ana"}
	txt := func(s string) slidetypes.MessageContentWrapper {
		return slidetypes.MessageContentWrapper{Content: &slidetypes.MessageContentText{TextBody: s}}
	}
	// My message, cached; Ana replies to it.
	p.putMsg(&msgRow{Message: Message{ID: "m1", Conv: "c", Text: "Tu viens ?", FromMe: true}, SenderID: 1})
	r := p.igRow("c", &slidetypes.Message{ID: "m2", SenderFBID: 2, Content: txt("Oui"), RepliedToMessageID: "m1"})
	if r.Text != "↪ Vous : Tu viens ?\nOui" {
		t.Errorf("reply to my cached message: %q", r.Text)
	}
	// Quoted message not cached: the copy sent with the reply.
	r = p.igRow("c", &slidetypes.Message{ID: "m3", SenderFBID: 1, Content: txt("Bien"), RepliedToMessageID: "zz",
		RepliedToMessage: &slidetypes.Message{ID: "zz", SenderFBID: 2, Content: txt("Ça va ?")}})
	if r.Text != "↪ Ana : Ça va ?\nBien" {
		t.Errorf("reply from the copy: %q", r.Text)
	}
}

func TestStoryReplyTextBeforeLink(t *testing.T) {
	p := &Pont{me: 1}
	const url = "https://www.instagram.com/stories/ana/123/"
	for _, sender := range []int64{1, 2} {
		for _, body := range []string{"", url, "Wow 🥳"} {
			x := &slidetypes.MessageContentXMA{
				XMA:         &slidetypes.XMAContent{TargetURL: url, TitleText: "Story"},
				XMATextBody: body,
			}
			msg := &slidetypes.Message{ID: "m", SenderFBID: sender, TextBody: "Wow 🥳", RepliedToMessageID: "s", Content: slidetypes.MessageContentWrapper{Content: x}}
			r := p.igRow("c", msg)
			if r.Text != "↪ « Story Instagram »\nWow 🥳" || r.LinkPreview != nil || r.FromMe != (sender == 1) {
				t.Fatalf("%+v", r)
			}
		}
	}
	x := &slidetypes.MessageContentXMA{XMA: &slidetypes.XMAContent{TargetURL: url, TitleText: "Story"}}
	msg := &slidetypes.Message{ID: "m", SenderFBID: 2, Content: slidetypes.MessageContentWrapper{Content: x}}
	if r := p.igRow("c", msg); r.Text != url || r.LinkPreview == nil || r.LinkPreview.URL != url {
		t.Fatalf("lost ordinary share: %+v", r)
	}
	msg.TextBody = "Un partage"
	if r := p.igRow("c", msg); r.Text != "Un partage\n\n"+url {
		t.Fatalf("lost parent text: %q", r.Text)
	}
	if storyInstagram("https://instagram.com.example.org/stories/123") || storyInstagram("https://instagram.com/reel/123") {
		t.Fatal("not a Story")
	}
}
