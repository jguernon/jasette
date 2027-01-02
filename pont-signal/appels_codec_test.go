package main

import (
	"bufio"
	"fmt"
	"os"
	"testing"

	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Use the exact protobuf version linked in the bridge, without a live Signal account.
func TestNativeSignalCodec(t *testing.T) {
	if os.Getenv("JASETTE_TEST_BRIDGE") != "signal" {
		t.Skip("native integration only")
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 96<<10)
	for in.Scan() {
		var raw signalpb.CallMessage
		if protojson.Unmarshal(in.Bytes(), &raw) != nil {
			t.Fatal("invalid Signal frame")
		}
		data, err := proto.Marshal(&signalpb.Content{Content: &signalpb.Content_CallMessage{CallMessage: &raw}})
		if err != nil {
			t.Fatal("protobuf marshal")
		}
		var frame signalpb.Content
		if proto.Unmarshal(data, &frame) != nil || frame.GetCallMessage() == nil {
			t.Fatal("protobuf unmarshal")
		}
		b, err := (protojson.MarshalOptions{UseEnumNumbers: true}).Marshal(frame.GetCallMessage())
		if err != nil {
			t.Fatal("JSON encode")
		}
		fmt.Println(string(b))
	}
	if in.Err() != nil {
		t.Fatal("invalid stream")
	}
}
