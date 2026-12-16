package main

import (
	"testing"
	"time"
)

func TestUARobot(t *testing.T) {
	for hote, robot := range map[string]bool{
		"www.tiktok.com": true, "vm.tiktok.com": true, "tiktok.com": true, "www.instagram.com": true,
		"nottiktok.com": false, "tiktok.com.exemple.org": false, "exemple.org": false,
	} {
		if got := uaPour(hote) == apercuUARobotFB; got != robot {
			t.Errorf("%s : robot %v", hote, got)
		}
	}
}

// TikTok's empty page kept by an earlier version is asked again after six
// hours; another site's preview without an image stays a week.
func TestApercuTiktokSansImage(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	garderApercu("k", &Apercu{Title: "TikTok - Make Your Day", Quand: time.Now().Add(-7 * time.Hour).UnixMilli()})
	if apercuEnCache("k", "www.tiktok.com") != nil {
		t.Error("TikTok sans image gardé")
	}
	if apercuEnCache("k", "exemple.org") == nil {
		t.Error("autre site oublié")
	}
}
