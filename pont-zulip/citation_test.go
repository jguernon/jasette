package main

import (
	"context"
	"testing"
)

func TestLigneCitation(t *testing.T) {
	p := newPont(context.Background())
	p.me = 1
	// A quoted reply: its own quote block doesn't come along.
	raw := "@_**Emma|2** [a dit](https://z.org/#narrow/dm/1,2-dm/near/3):\n````quote\navant\n````\nla  réponse\nsuite"
	if got := p.ligneCitation("Emma", "2", raw); got != "Emma : la réponse suite" {
		t.Fatalf("got %q", got)
	}
	if got := p.ligneCitation("Jo", "1", "[photo.png](/user_uploads/2/ab/photo.png)"); got != "Vous : 📷 Photo" {
		t.Fatalf("attachment: %q", got)
	}
}
