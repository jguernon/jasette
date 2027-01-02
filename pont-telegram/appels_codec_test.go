package main

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func TestNativeTelegramCodec(t *testing.T) {
	if os.Getenv("JASETTE_TEST_BRIDGE") != "telegram" {
		t.Skip("native integration only")
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 96<<10)
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		var packet []byte
		if json.Unmarshal(in.Bytes(), &packet) != nil || len(packet) == 0 {
			t.Fatal("invalid telegram frame")
		}
		var buf bin.Buffer
		req := tg.PhoneSendSignalingDataRequest{Peer: tg.InputPhoneCall{ID: 42}, Data: packet}
		if req.Encode(&buf) != nil {
			t.Fatal("encode request")
		}
		var received tg.PhoneSendSignalingDataRequest
		if received.Decode(&buf) != nil {
			t.Fatal("decode request")
		}
		update := tg.UpdatePhoneCallSignalingData{PhoneCallID: received.Peer.ID, Data: received.Data}
		var response bin.Buffer
		var event tg.UpdatePhoneCallSignalingData
		if update.Encode(&response) != nil || event.Decode(&response) != nil || event.PhoneCallID != 42 {
			t.Fatal("telegram update")
		}
		if out.Encode(event.Data) != nil {
			t.Fatal("write failed")
		}
	}
	if in.Err() != nil {
		t.Fatal("invalid stream")
	}
}
