package per

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

// These cases model hostile wire input rather than application-level errors.
// The decoder must reject malformed structures and declared lengths before
// accepting a message or allocating an unbounded frame.
func TestBitswapRejectsAdversarialWireMessages(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want error
	}{
		{name: "empty protobuf", data: nil, want: errBitswapLimit},
		{name: "zero tag", data: []byte{0x00}, want: errBitswapMalformed},
		{name: "unsupported wire type", data: []byte{0x0e}, want: errBitswapMalformed},
		{name: "truncated length-delimited field", data: []byte{0x0a, 0x05, 0x01}, want: errBitswapLimit},
		{name: "invalid presence enum", data: []byte{0x22, 0x05, 0x0a, 0x01, 0x01, 0x10, 0x02}, want: errBitswapMalformed},
		{name: "empty payload envelope", data: []byte{0x1a, 0x00}, want: errBitswapMalformed},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := UnmarshalBitswapMessage(test.data)
			if !errors.Is(err, test.want) {
				t.Fatalf("UnmarshalBitswapMessage error = %v, want errors.Is(_, %v)", err, test.want)
			}
		})
	}
}

func TestBitswapFrameRejectsOversizedDeclaredLengthBeforeReadingBody(t *testing.T) {
	var prefix [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(prefix[:], uint64(bitswapMaxMessageSize+1))
	reader := bytes.NewReader(prefix[:n])
	_, err := ReadBitswapFrame(reader, reader)
	if !errors.Is(err, errBitswapLimit) {
		t.Fatalf("oversized frame error = %v, want %v", err, errBitswapLimit)
	}
}

func TestBitswapFrameClassifiesTruncatedBody(t *testing.T) {
	// The frame declares five bytes but supplies only two.
	reader := bytes.NewReader([]byte{0x05, 0x08, 0x01})
	_, err := ReadBitswapFrame(reader, reader)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated frame error = %v, want io.ErrUnexpectedEOF", err)
	}
}
