package main

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waArmadilloXMA"
)

func TestAppelXMA(t *testing.T) {
	if g := appelXMA(waArmadilloXMA.ExtendedContentMessage_RTC_AUDIO_CALL); g != "📞 Appel audio terminé" {
		t.Fatal(g)
	}
	if g := appelXMA(waArmadilloXMA.ExtendedContentMessage_RTC_MISSED_GROUP_VIDEO_CALL); g != "📹 Appel vidéo manqué" {
		t.Fatal(g)
	}
	if g := appelXMA(waArmadilloXMA.ExtendedContentMessage_MSG_LOCATION_SHARING_V2); g != "" {
		t.Fatal(g)
	}
}
