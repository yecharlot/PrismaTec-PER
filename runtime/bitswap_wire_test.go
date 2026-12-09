package per

import (
	"bytes"
	"errors"
	"testing"
)

func TestBitswapWireMessageRoundTrip(t *testing.T) {
	want := BitswapWireMessage{
		Wantlist: &BitswapWantlist{Full: true, Entries: []BitswapWantEntry{
			{CID: []byte{1, 2, 3}, Priority: 7, WantType: BitswapWantHave, SendDontHave: true},
			{CID: []byte{4, 5}, Priority: 1, WantType: BitswapWantBlock, Cancel: true},
		}},
		Payload:      []BitswapBlockPayload{{CIDPrefix: []byte{1, 0x55, 0x12, 0x20}, Data: []byte("block bytes")}},
		Presences:    []BitswapBlockPresence{{CID: []byte{1, 2, 3}, Type: BitswapHave}, {CID: []byte{4, 5}, Type: BitswapDontHave}},
		PendingBytes: 4096,
	}
	encoded, err := MarshalBitswapMessage(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := UnmarshalBitswapMessage(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if got.PendingBytes != want.PendingBytes || len(got.Payload) != 1 ||
		!bytes.Equal(got.Payload[0].Data, want.Payload[0].Data) ||
		!bytes.Equal(got.Payload[0].CIDPrefix, want.Payload[0].CIDPrefix) ||
		len(got.Wantlist.Entries) != 2 || got.Wantlist.Entries[0].WantType != BitswapWantHave ||
		!got.Wantlist.Entries[0].SendDontHave || !got.Wantlist.Entries[1].Cancel ||
		got.Presences[1].Type != BitswapDontHave {
		t.Fatalf("round-trip mismatch: %#v", got)
	}
}

func TestBitswapFrameRoundTrip(t *testing.T) {
	message := BitswapWireMessage{Wantlist: &BitswapWantlist{Entries: []BitswapWantEntry{{CID: []byte{1, 2, 3}, Priority: 1}}}}
	var buffer bytes.Buffer
	if err := WriteBitswapFrame(&buffer, message); err != nil {
		t.Fatal(err)
	}
	got, err := ReadBitswapFrame(&buffer, &buffer)
	if err != nil {
		t.Fatal(err)
	}
	if got.Wantlist == nil || len(got.Wantlist.Entries) != 1 {
		t.Fatalf("unexpected decoded frame: %#v", got)
	}
}

func TestBitswapRejectsOversizedPayloadAndInvalidWantType(t *testing.T) {
	_, err := MarshalBitswapMessage(BitswapWireMessage{
		Payload: []BitswapBlockPayload{{CIDPrefix: []byte{1}, Data: make([]byte, bitswapMaxBlockSize+1)}},
	})
	if !errors.Is(err, errBitswapLimit) {
		t.Fatalf("expected size limit, got %v", err)
	}
	_, err = MarshalBitswapMessage(BitswapWireMessage{
		Wantlist: &BitswapWantlist{Entries: []BitswapWantEntry{{CID: []byte{1}, WantType: 9}}},
	})
	if !errors.Is(err, errBitswapMalformed) {
		t.Fatalf("expected malformed message, got %v", err)
	}
}

func TestBitswapSkipsUnknownFields(t *testing.T) {
	encoded, err := MarshalBitswapMessage(BitswapWireMessage{PendingBytes: 12})
	if err != nil {
		t.Fatal(err)
	}
	// Unknown field 15, wire type varint, value 99.
	encoded = append(encoded, 0x78, 0x63)
	got, err := UnmarshalBitswapMessage(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if got.PendingBytes != 12 {
		t.Fatalf("pending bytes changed: %d", got.PendingBytes)
	}
}

func TestBitswapRejectsTruncatedFrame(t *testing.T) {
	buffer := bytes.NewBuffer([]byte{0x05, 0x08})
	if _, err := ReadBitswapFrame(buffer, buffer); err == nil {
		t.Fatal("expected truncated frame error")
	}
}

type bitswapShortWriter struct {
	buffer bytes.Buffer
	max    int
}

func (w *bitswapShortWriter) Write(data []byte) (int, error) {
	if len(data) > w.max {
		data = data[:w.max]
	}
	return w.buffer.Write(data)
}

func TestBitswapFrameHandlesPartialWrites(t *testing.T) {
	message := BitswapWireMessage{Wantlist: &BitswapWantlist{Entries: []BitswapWantEntry{{CID: []byte{1, 2, 3}, Priority: 1}}}}
	writer := &bitswapShortWriter{max: 1}
	if err := WriteBitswapFrame(writer, message); err != nil {
		t.Fatal(err)
	}
	got, err := ReadBitswapFrame(&writer.buffer, &writer.buffer)
	if err != nil {
		t.Fatal(err)
	}
	if got.Wantlist == nil || len(got.Wantlist.Entries) != 1 {
		t.Fatalf("unexpected decoded frame: %#v", got)
	}
}

func FuzzUnmarshalBitswapMessage(f *testing.F) {
	seed, err := MarshalBitswapMessage(BitswapWireMessage{
		Wantlist: &BitswapWantlist{Entries: []BitswapWantEntry{{CID: []byte{1, 2, 3}, Priority: 5}}},
	})
	if err != nil {
		f.Fatal(err)
	}
	f.Add(seed)
	f.Add([]byte{0x0a, 0x01, 0x00})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff, 0x7f})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > bitswapMaxMessageSize {
			t.Skip()
		}
		_, _ = UnmarshalBitswapMessage(data)
	})
}
