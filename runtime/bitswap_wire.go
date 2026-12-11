package per

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	bitswapProtocolV10 = "/ipfs/bitswap/1.0.0"
	bitswapProtocolV11 = "/ipfs/bitswap/1.1.0"
	bitswapProtocolV12 = "/ipfs/bitswap/1.2.0"

	bitswapMaxMessageSize = 4 << 20
	bitswapMaxBlockSize   = 2 << 20
	bitswapMaxWantEntries = 4096
	bitswapMaxPayloads    = 256
	bitswapMaxPresences   = 4096
	bitswapMaxCIDSize     = 128
	bitswapMaxPrefixSize  = 32
)

var (
	errBitswapMalformed = errors.New("per: malformed Bitswap message")
	errBitswapLimit     = errors.New("per: Bitswap message exceeds protocol limits")
)

// BitswapWantType is the Bitswap 1.2.0 want type.
type BitswapWantType int32

const (
	BitswapWantBlock BitswapWantType = 0
	BitswapWantHave  BitswapWantType = 1
)

// BitswapPresenceType is the Bitswap 1.2.0 block-presence result.
type BitswapPresenceType int32

const (
	BitswapHave     BitswapPresenceType = 0
	BitswapDontHave BitswapPresenceType = 1
)

// BitswapWantEntry is a bounded, protocol-level request for one CID.
type BitswapWantEntry struct {
	CID          []byte
	Priority     int32
	Cancel       bool
	WantType     BitswapWantType
	SendDontHave bool
}

// BitswapWantlist is either a complete peer wantlist or a delta.
type BitswapWantlist struct {
	Entries []BitswapWantEntry
	Full    bool
}

// BitswapBlockPayload carries the CID prefix and raw block bytes.
type BitswapBlockPayload struct {
	CIDPrefix []byte
	Data      []byte
}

// BitswapBlockPresence reports whether a peer has a requested CID.
type BitswapBlockPresence struct {
	CID  []byte
	Type BitswapPresenceType
}

// BitswapWireMessage is the Bitswap 1.2.0 protobuf message model.
// It is deliberately a wire DTO: it grants no PER identity or content authority.
type BitswapWireMessage struct {
	Wantlist     *BitswapWantlist
	Payload      []BitswapBlockPayload
	Presences    []BitswapBlockPresence
	PendingBytes int32
}

// MarshalBitswapMessage encodes a Bitswap 1.2.0 message using the standard
// protobuf wire schema. It does not write the outer unsigned-varint frame.
func MarshalBitswapMessage(message BitswapWireMessage) ([]byte, error) {
	if err := validateBitswapMessage(message); err != nil {
		return nil, err
	}
	var out []byte
	if message.Wantlist != nil {
		nested, err := marshalBitswapWantlist(*message.Wantlist)
		if err != nil {
			return nil, err
		}
		out = appendBytesField(out, 1, nested)
	}
	for _, payload := range message.Payload {
		var nested []byte
		nested = appendBytesField(nested, 1, payload.CIDPrefix)
		nested = appendBytesField(nested, 2, payload.Data)
		out = appendBytesField(out, 3, nested)
	}
	for _, presence := range message.Presences {
		var nested []byte
		nested = appendBytesField(nested, 1, presence.CID)
		nested = appendVarintField(nested, 2, uint64(presence.Type))
		out = appendBytesField(out, 4, nested)
	}
	if message.PendingBytes != 0 {
		out = appendVarintField(out, 5, uint64(message.PendingBytes))
	}
	if len(out) > bitswapMaxMessageSize {
		return nil, errBitswapLimit
	}
	return out, nil
}

// UnmarshalBitswapMessage decodes one unframed Bitswap protobuf message.
// Unknown protobuf fields are skipped for forward compatibility.
func UnmarshalBitswapMessage(data []byte) (BitswapWireMessage, error) {
	if len(data) == 0 || len(data) > bitswapMaxMessageSize {
		return BitswapWireMessage{}, errBitswapLimit
	}
	var message BitswapWireMessage
	for offset := 0; offset < len(data); {
		field, wire, next, err := consumeTag(data, offset)
		if err != nil {
			return BitswapWireMessage{}, err
		}
		offset = next
		switch field {
		case 1:
			if wire != 2 {
				return BitswapWireMessage{}, errBitswapMalformed
			}
			value, next, err := consumeBytes(data, offset, bitswapMaxMessageSize)
			if err != nil {
				return BitswapWireMessage{}, err
			}
			wantlist, err := unmarshalBitswapWantlist(value)
			if err != nil {
				return BitswapWireMessage{}, err
			}
			message.Wantlist = &wantlist
			offset = next
		case 3:
			if wire != 2 || len(message.Payload) >= bitswapMaxPayloads {
				return BitswapWireMessage{}, errBitswapLimit
			}
			value, next, err := consumeBytes(data, offset, bitswapMaxBlockSize+bitswapMaxPrefixSize+32)
			if err != nil {
				return BitswapWireMessage{}, err
			}
			payload, err := unmarshalBitswapPayload(value)
			if err != nil {
				return BitswapWireMessage{}, err
			}
			message.Payload = append(message.Payload, payload)
			offset = next
		case 4:
			if wire != 2 || len(message.Presences) >= bitswapMaxPresences {
				return BitswapWireMessage{}, errBitswapLimit
			}
			value, next, err := consumeBytes(data, offset, bitswapMaxCIDSize+32)
			if err != nil {
				return BitswapWireMessage{}, err
			}
			presence, err := unmarshalBitswapPresence(value)
			if err != nil {
				return BitswapWireMessage{}, err
			}
			message.Presences = append(message.Presences, presence)
			offset = next
		case 5:
			if wire != 0 {
				return BitswapWireMessage{}, errBitswapMalformed
			}
			value, next, err := consumeVarint(data, offset)
			if err != nil || value > uint64(^uint32(0)>>1) {
				return BitswapWireMessage{}, errBitswapMalformed
			}
			message.PendingBytes = int32(value)
			offset = next
		default:
			next, err := skipProtoField(data, offset, wire)
			if err != nil {
				return BitswapWireMessage{}, err
			}
			offset = next
		}
	}
	if err := validateBitswapMessage(message); err != nil {
		return BitswapWireMessage{}, err
	}
	return message, nil
}

// WriteBitswapFrame writes the standard unsigned-varint length-prefixed frame.
func WriteBitswapFrame(writer io.Writer, message BitswapWireMessage) error {
	if writer == nil {
		return ErrInvalidConfig
	}
	payload, err := MarshalBitswapMessage(message)
	if err != nil {
		return err
	}
	var prefix [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(prefix[:], uint64(len(payload)))
	if err := writeBitswapBytes(writer, prefix[:n]); err != nil {
		return err
	}
	return writeBitswapBytes(writer, payload)
}

func writeBitswapBytes(writer io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := writer.Write(data)
		if n < 0 || n > len(data) {
			return io.ErrShortWrite
		}
		data = data[n:]
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

// ReadBitswapFrame reads exactly one bounded unsigned-varint length-prefixed frame.
func ReadBitswapFrame(reader io.ByteReader, source io.Reader) (BitswapWireMessage, error) {
	if reader == nil || source == nil {
		return BitswapWireMessage{}, ErrInvalidConfig
	}
	size, err := binary.ReadUvarint(reader)
	if err != nil {
		return BitswapWireMessage{}, err
	}
	if size == 0 || size > bitswapMaxMessageSize {
		return BitswapWireMessage{}, errBitswapLimit
	}
	payload := make([]byte, int(size))
	if _, err := io.ReadFull(source, payload); err != nil {
		return BitswapWireMessage{}, err
	}
	return UnmarshalBitswapMessage(payload)
}

func validateBitswapMessage(message BitswapWireMessage) error {
	if len(message.Payload) > bitswapMaxPayloads || len(message.Presences) > bitswapMaxPresences || message.PendingBytes < 0 {
		return errBitswapLimit
	}
	if message.Wantlist != nil {
		if len(message.Wantlist.Entries) > bitswapMaxWantEntries {
			return errBitswapLimit
		}
		for _, entry := range message.Wantlist.Entries {
			if len(entry.CID) == 0 || len(entry.CID) > bitswapMaxCIDSize ||
				(entry.WantType != BitswapWantBlock && entry.WantType != BitswapWantHave) {
				return errBitswapMalformed
			}
		}
	}
	for _, payload := range message.Payload {
		if len(payload.CIDPrefix) == 0 || len(payload.CIDPrefix) > bitswapMaxPrefixSize ||
			len(payload.Data) == 0 || len(payload.Data) > bitswapMaxBlockSize {
			return errBitswapLimit
		}
	}
	for _, presence := range message.Presences {
		if len(presence.CID) == 0 || len(presence.CID) > bitswapMaxCIDSize ||
			(presence.Type != BitswapHave && presence.Type != BitswapDontHave) {
			return errBitswapMalformed
		}
	}
	return nil
}

func marshalBitswapWantlist(wantlist BitswapWantlist) ([]byte, error) {
	if len(wantlist.Entries) > bitswapMaxWantEntries {
		return nil, errBitswapLimit
	}
	var out []byte
	for _, entry := range wantlist.Entries {
		if len(entry.CID) == 0 || len(entry.CID) > bitswapMaxCIDSize ||
			(entry.WantType != BitswapWantBlock && entry.WantType != BitswapWantHave) {
			return nil, errBitswapMalformed
		}
		var nested []byte
		nested = appendBytesField(nested, 1, entry.CID)
		nested = appendVarintField(nested, 2, uint64(int64(entry.Priority)))
		if entry.Cancel {
			nested = appendVarintField(nested, 3, 1)
		}
		if entry.WantType != BitswapWantBlock {
			nested = appendVarintField(nested, 4, uint64(entry.WantType))
		}
		if entry.SendDontHave {
			nested = appendVarintField(nested, 5, 1)
		}
		out = appendBytesField(out, 1, nested)
	}
	if wantlist.Full {
		out = appendVarintField(out, 2, 1)
	}
	return out, nil
}

func unmarshalBitswapWantlist(data []byte) (BitswapWantlist, error) {
	var wantlist BitswapWantlist
	for offset := 0; offset < len(data); {
		field, wire, next, err := consumeTag(data, offset)
		if err != nil {
			return BitswapWantlist{}, err
		}
		offset = next
		switch field {
		case 1:
			if wire != 2 || len(wantlist.Entries) >= bitswapMaxWantEntries {
				return BitswapWantlist{}, errBitswapLimit
			}
			value, next, err := consumeBytes(data, offset, bitswapMaxCIDSize+64)
			if err != nil {
				return BitswapWantlist{}, err
			}
			entry, err := unmarshalBitswapWantEntry(value)
			if err != nil {
				return BitswapWantlist{}, err
			}
			wantlist.Entries = append(wantlist.Entries, entry)
			offset = next
		case 2:
			if wire != 0 {
				return BitswapWantlist{}, errBitswapMalformed
			}
			value, next, err := consumeVarint(data, offset)
			if err != nil {
				return BitswapWantlist{}, err
			}
			wantlist.Full = value != 0
			offset = next
		default:
			next, err := skipProtoField(data, offset, wire)
			if err != nil {
				return BitswapWantlist{}, err
			}
			offset = next
		}
	}
	return wantlist, nil
}

func unmarshalBitswapWantEntry(data []byte) (BitswapWantEntry, error) {
	var entry BitswapWantEntry
	for offset := 0; offset < len(data); {
		field, wire, next, err := consumeTag(data, offset)
		if err != nil {
			return BitswapWantEntry{}, err
		}
		offset = next
		switch field {
		case 1:
			if wire != 2 {
				return BitswapWantEntry{}, errBitswapMalformed
			}
			value, next, err := consumeBytes(data, offset, bitswapMaxCIDSize)
			if err != nil {
				return BitswapWantEntry{}, err
			}
			entry.CID = append([]byte(nil), value...)
			offset = next
		case 2, 3, 4, 5:
			if wire != 0 {
				return BitswapWantEntry{}, errBitswapMalformed
			}
			value, next, err := consumeVarint(data, offset)
			if err != nil {
				return BitswapWantEntry{}, err
			}
			switch field {
			case 2:
				entry.Priority = int32(value)
			case 3:
				entry.Cancel = value != 0
			case 4:
				entry.WantType = BitswapWantType(value)
			case 5:
				entry.SendDontHave = value != 0
			}
			offset = next
		default:
			next, err := skipProtoField(data, offset, wire)
			if err != nil {
				return BitswapWantEntry{}, err
			}
			offset = next
		}
	}
	if len(entry.CID) == 0 || (entry.WantType != BitswapWantBlock && entry.WantType != BitswapWantHave) {
		return BitswapWantEntry{}, errBitswapMalformed
	}
	return entry, nil
}

func unmarshalBitswapPayload(data []byte) (BitswapBlockPayload, error) {
	var payload BitswapBlockPayload
	for offset := 0; offset < len(data); {
		field, wire, next, err := consumeTag(data, offset)
		if err != nil {
			return BitswapBlockPayload{}, err
		}
		offset = next
		if field != 1 && field != 2 {
			next, err := skipProtoField(data, offset, wire)
			if err != nil {
				return BitswapBlockPayload{}, err
			}
			offset = next
			continue
		}
		if wire != 2 {
			return BitswapBlockPayload{}, errBitswapMalformed
		}
		limit := bitswapMaxPrefixSize
		if field == 2 {
			limit = bitswapMaxBlockSize
		}
		value, next, err := consumeBytes(data, offset, limit)
		if err != nil {
			return BitswapBlockPayload{}, err
		}
		if field == 1 {
			payload.CIDPrefix = append([]byte(nil), value...)
		} else {
			payload.Data = append([]byte(nil), value...)
		}
		offset = next
	}
	if len(payload.CIDPrefix) == 0 || len(payload.Data) == 0 {
		return BitswapBlockPayload{}, errBitswapMalformed
	}
	return payload, nil
}

func unmarshalBitswapPresence(data []byte) (BitswapBlockPresence, error) {
	var presence BitswapBlockPresence
	for offset := 0; offset < len(data); {
		field, wire, next, err := consumeTag(data, offset)
		if err != nil {
			return BitswapBlockPresence{}, err
		}
		offset = next
		switch field {
		case 1:
			if wire != 2 {
				return BitswapBlockPresence{}, errBitswapMalformed
			}
			value, next, err := consumeBytes(data, offset, bitswapMaxCIDSize)
			if err != nil {
				return BitswapBlockPresence{}, err
			}
			presence.CID = append([]byte(nil), value...)
			offset = next
		case 2:
			if wire != 0 {
				return BitswapBlockPresence{}, errBitswapMalformed
			}
			value, next, err := consumeVarint(data, offset)
			if err != nil {
				return BitswapBlockPresence{}, err
			}
			presence.Type = BitswapPresenceType(value)
			offset = next
		default:
			next, err := skipProtoField(data, offset, wire)
			if err != nil {
				return BitswapBlockPresence{}, err
			}
			offset = next
		}
	}
	if len(presence.CID) == 0 || (presence.Type != BitswapHave && presence.Type != BitswapDontHave) {
		return BitswapBlockPresence{}, errBitswapMalformed
	}
	return presence, nil
}

func appendBytesField(dst []byte, field int, value []byte) []byte {
	dst = append(dst, byte(field<<3|2))
	dst = appendUvarint(dst, uint64(len(value)))
	return append(dst, value...)
}

func appendVarintField(dst []byte, field int, value uint64) []byte {
	dst = append(dst, byte(field<<3))
	return appendUvarint(dst, value)
}

func appendUvarint(dst []byte, value uint64) []byte {
	for value >= 0x80 {
		dst = append(dst, byte(value)|0x80)
		value >>= 7
	}
	return append(dst, byte(value))
}

func consumeTag(data []byte, offset int) (int, int, int, error) {
	tag, next, err := consumeVarint(data, offset)
	if err != nil || tag>>3 == 0 {
		return 0, 0, offset, errBitswapMalformed
	}
	return int(tag >> 3), int(tag & 7), next, nil
}

func consumeVarint(data []byte, offset int) (uint64, int, error) {
	if offset < 0 || offset >= len(data) {
		return 0, offset, errBitswapMalformed
	}
	value, n := binary.Uvarint(data[offset:])
	if n <= 0 {
		return 0, offset, errBitswapMalformed
	}
	return value, offset + n, nil
}

func consumeBytes(data []byte, offset, limit int) ([]byte, int, error) {
	size, next, err := consumeVarint(data, offset)
	if err != nil || size > uint64(limit) || size > uint64(len(data)-next) {
		return nil, offset, errBitswapLimit
	}
	end := next + int(size)
	return data[next:end], end, nil
}

func skipProtoField(data []byte, offset, wire int) (int, error) {
	switch wire {
	case 0:
		_, next, err := consumeVarint(data, offset)
		return next, err
	case 1:
		if len(data)-offset < 8 {
			return offset, errBitswapMalformed
		}
		return offset + 8, nil
	case 2:
		_, next, err := consumeBytes(data, offset, len(data))
		return next, err
	case 5:
		if len(data)-offset < 4 {
			return offset, errBitswapMalformed
		}
		return offset + 4, nil
	default:
		return offset, fmt.Errorf("%w: unsupported protobuf wire type %d", errBitswapMalformed, wire)
	}
}

// Ensure bytes.Buffer can be used with ReadBitswapFrame's paired Reader/ByteReader.
var _ io.ByteReader = (*bytes.Buffer)(nil)
