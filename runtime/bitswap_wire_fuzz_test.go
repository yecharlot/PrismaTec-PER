package per

import (
	"bytes"
	"reflect"
	"testing"
)

// These fuzz targets are also useful as deterministic seed-corpus tests in
// ordinary CI. The decoder must never panic on attacker-controlled protobuf
// or length-prefixed input, and every accepted message must survive a
// canonical encode/decode cycle without changing its meaning.
func FuzzUnmarshalBitswapMessageNeverPanics(f *testing.F) {
	seeds := [][]byte{
		nil,
		{},
		{0x00},
		{0x0e},
		{0x0a, 0x05, 0x01},
		{0x1a, 0x00},
		{0x22, 0x05, 0x0a, 0x01, 0x01, 0x10, 0x02},
		{0x28, 0x01},
		{0xff, 0xff, 0xff, 0xff, 0x0f},
	}
	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > bitswapMaxMessageSize {
			t.Skip()
		}
		message, err := UnmarshalBitswapMessage(data)
		if err != nil {
			return
		}
		encoded, err := MarshalBitswapMessage(message)
		if err != nil {
			t.Fatalf("accepted message cannot be marshaled: %v", err)
		}
		roundTrip, err := UnmarshalBitswapMessage(encoded)
		if err != nil {
			t.Fatalf("canonical encoding cannot be decoded: %v", err)
		}
		if !reflect.DeepEqual(message, roundTrip) {
			t.Fatalf("message changed after canonical round trip: %#v != %#v", message, roundTrip)
		}
	})
}

func FuzzReadBitswapFrameNeverPanics(f *testing.F) {
	for _, seed := range [][]byte{
		nil,
		{0x00},
		{0x01, 0x00},
		{0x05, 0x08, 0x01},
		{0x80},
		{0xff, 0xff, 0xff, 0xff, 0x0f},
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > bitswapMaxMessageSize+binaryMaxVarintLen64 {
			t.Skip()
		}
		reader := bytes.NewReader(data)
		_, _ = ReadBitswapFrame(reader, reader)
	})
}

const binaryMaxVarintLen64 = 10
