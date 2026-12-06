package per

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	cid "github.com/ipfs/go-cid"
	pubsub "github.com/libp2p/go-libp2p-pubsub"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
)

const (
	entityEventsTopic      = "/prismatec-per/entity-events/1.0.0"
	maxEntityEventSize     = 16 << 10
	revocationReplayPeriod = 30 * time.Second
	entityEventBuffer      = 128
)

// EntityEventKind identifies a small signalling event. Payloads and encryption
// keys are deliberately excluded; consumers retrieve content through the
// authenticated entity and private-block protocols.
type EntityEventKind string

const (
	EntityEventHead       EntityEventKind = "entity_head"
	EntityEventRevocation EntityEventKind = "capability_revocation"
)

// EntityEvent carries a signed manifest announcement or an issuer-signed
// revocation. GossipSub additionally authenticates the transport publisher;
// the embedded signatures remain verifiable when events are relayed.
type EntityEvent struct {
	SchemaVersion int             `json:"schema_version"`
	Kind          EntityEventKind `json:"kind"`
	RootCID       RootCID         `json:"root_cid,omitempty"`
	Version       uint64          `json:"version,omitempty"`
	HeadCommitCID string          `json:"head_commit_cid,omitempty"`
	EvidenceHash  string          `json:"evidence_hash,omitempty"`
	SignerPeerID  string          `json:"signer_peer_id,omitempty"`
	IssuerPeerID  string          `json:"issuer_peer_id,omitempty"`
	Serial        string          `json:"serial,omitempty"`
	IssuedAt      time.Time       `json:"issued_at"`
	Signature     []byte          `json:"signature"`
}

// EntityEventBus provides authenticated, bounded GossipSub signalling over an
// existing libp2p host. It does not create a host, DHT, or custody authority.
type EntityEventBus struct {
	host  host.Host
	store *IPFSStore
	topic *pubsub.Topic
	sub   *pubsub.Subscription

	ctx    context.Context
	cancel context.CancelFunc
	heads  chan EntityEvent
	done   chan struct{}
	wg     sync.WaitGroup
	close  sync.Once
}

// NewEntityEventBus joins the PER event topic using the caller's existing host.
// Incoming revocations are verified and persisted before processing continues.
// Periodic replay makes signed local revocations converge after reconnecting,
// provided at least one node retaining each fact is online.
func NewEntityEventBus(parent context.Context, h host.Host, store *IPFSStore) (*EntityEventBus, error) {
	if parent == nil || h == nil || store == nil {
		return nil, ErrInvalidConfig
	}
	ctx, cancel := context.WithCancel(parent)
	ps, err := pubsub.NewGossipSub(ctx, h,
		pubsub.WithMessageSigning(true),
		pubsub.WithStrictSignatureVerification(true),
		pubsub.WithMaxMessageSize(maxEntityEventSize),
	)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("per: create GossipSub event router: %w", err)
	}
	topic, err := ps.Join(entityEventsTopic)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("per: join entity event topic: %w", err)
	}
	sub, err := topic.Subscribe(pubsub.WithBufferSize(entityEventBuffer))
	if err != nil {
		cancel()
		_ = topic.Close()
		return nil, fmt.Errorf("per: subscribe to entity events: %w", err)
	}
	bus := &EntityEventBus{
		host: h, store: store, topic: topic, sub: sub,
		ctx: ctx, cancel: cancel, heads: make(chan EntityEvent, entityEventBuffer),
		done: make(chan struct{}),
	}
	bus.wg.Add(2)
	go bus.consume()
	go bus.replayRevocations()
	go func() {
		bus.wg.Wait()
		close(bus.heads)
		close(bus.done)
	}()
	return bus, nil
}

// HeadEvents exposes validated head announcements. A consumer must still call
// EntitySync with its explicit CustodyAuthorizer; an announcement is only a hint.
func (b *EntityEventBus) HeadEvents() <-chan EntityEvent {
	if b == nil {
		return nil
	}
	return b.heads
}

// PublishEntityHead announces the signed manifest locator and its causal head.
// No snapshot, state payload, or private content is placed on the event topic.
func (b *EntityEventBus) PublishEntityHead(ctx context.Context, manifest EntityManifest) error {
	if b == nil || b.topic == nil {
		return ErrInvalidConfig
	}
	event := EntityEvent{
		SchemaVersion: 1, Kind: EntityEventHead,
		RootCID: manifest.RootCID, Version: manifest.Version,
		HeadCommitCID: manifest.HeadCommitCID, EvidenceHash: manifest.EvidenceHash,
		SignerPeerID: manifest.SignerPeerID, IssuedAt: time.Now().UTC(),
		Signature: append([]byte(nil), manifest.Signature...),
	}
	if err := validateEntityEvent(event); err != nil {
		return err
	}
	return b.publish(ctx, event)
}

// PublishCapabilityRevocation first signs and durably records the issuer's
// revocation, then publishes it. If publication fails, periodic replay retries.
func (b *EntityEventBus) PublishCapabilityRevocation(ctx context.Context, serial string) error {
	if b == nil || b.host == nil || b.store == nil {
		return ErrInvalidConfig
	}
	revocation, err := SignCapabilityRevocation(b.host, serial)
	if err != nil {
		return err
	}
	if err := b.store.RevokeCapabilitySigned(ctx, revocation); err != nil {
		return err
	}
	event := EntityEvent{
		SchemaVersion: 1, Kind: EntityEventRevocation,
		IssuerPeerID: revocation.IssuerPeerID, Serial: revocation.Serial,
		IssuedAt: revocation.RecordedAt, Signature: append([]byte(nil), revocation.Signature...),
	}
	return b.publish(ctx, event)
}

func (b *EntityEventBus) publish(ctx context.Context, event EntityEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b == nil || b.topic == nil {
		return ErrInvalidConfig
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if len(payload) > maxEntityEventSize {
		return ErrInvalidConfig
	}
	return b.topic.Publish(ctx, payload)
}

func (b *EntityEventBus) consume() {
	defer b.wg.Done()
	for {
		message, err := b.sub.Next(b.ctx)
		if err != nil {
			return
		}
		// GetFrom is the signed message author; ReceivedFrom is only the
		// immediate forwarding peer. The embedded signature allows relaying.
		if message.GetFrom() == "" {
			continue
		}
		var event EntityEvent
		decoder := json.NewDecoder(bytes.NewReader(message.Data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&event); err != nil {
			continue
		}
		if err := validateEntityEvent(event); err != nil {
			continue
		}
		switch event.Kind {
		case EntityEventHead:
			select {
			case b.heads <- event:
			case <-b.ctx.Done():
				return
			}
		case EntityEventRevocation:
			revocation := CapabilityRevocation{
				IssuerPeerID: event.IssuerPeerID, Serial: event.Serial,
				RecordedAt: event.IssuedAt, Signature: append([]byte(nil), event.Signature...),
			}
			if err := b.store.RevokeCapabilitySigned(b.ctx, revocation); err != nil {
				continue
			}
		}
	}
}

func validateEntityEvent(event EntityEvent) error {
	if event.SchemaVersion != 1 || event.IssuedAt.IsZero() ||
		event.IssuedAt.After(time.Now().Add(5*time.Minute)) || len(event.Signature) == 0 {
		return ErrCorruptRecord
	}
	switch event.Kind {
	case EntityEventHead:
		if event.RootCID == "" || event.Version == 0 || event.HeadCommitCID == "" ||
			len(event.EvidenceHash) != 64 || event.SignerPeerID == "" ||
			event.IssuerPeerID != "" || event.Serial != "" {
			return ErrCorruptRecord
		}
		if _, err := cid.Decode(event.HeadCommitCID); err != nil {
			return ErrCorruptRecord
		}
		if _, err := hex.DecodeString(event.EvidenceHash); err != nil {
			return ErrCorruptRecord
		}
		signer, err := peer.Decode(event.SignerPeerID)
		if err != nil {
			return ErrCorruptRecord
		}
		publicKey, err := signer.ExtractPublicKey()
		if err != nil || publicKey == nil {
			return ErrCorruptRecord
		}
		manifest := EntityManifest{
			SchemaVersion: 1, RootCID: event.RootCID, Version: event.Version,
			HeadCommitCID: event.HeadCommitCID, EvidenceHash: event.EvidenceHash,
			SignerPeerID: event.SignerPeerID, Signature: event.Signature,
		}
		payload, err := manifestSigningBytes(manifest)
		if err != nil {
			return err
		}
		valid, err := publicKey.Verify(payload, event.Signature)
		if err != nil || !valid {
			return ErrCorruptRecord
		}
	case EntityEventRevocation:
		if event.IssuerPeerID == "" || event.Serial == "" || len(event.Serial) > 256 ||
			event.RootCID != "" || event.HeadCommitCID != "" || event.Version != 0 ||
			event.EvidenceHash != "" || event.SignerPeerID != "" {
			return ErrInvalidCapability
		}
		if err := VerifyCapabilityRevocation(CapabilityRevocation{
			IssuerPeerID: event.IssuerPeerID, Serial: event.Serial,
			RecordedAt: event.IssuedAt, Signature: event.Signature,
		}); err != nil {
			return err
		}
	default:
		return ErrCorruptRecord
	}
	return nil
}

func (b *EntityEventBus) replayRevocations() {
	defer b.wg.Done()
	ticker := time.NewTicker(revocationReplayPeriod)
	defer ticker.Stop()
	for {
		_ = b.replayOnce()
		select {
		case <-b.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (b *EntityEventBus) replayOnce() error {
	revocations, err := b.store.ListCapabilityRevocations(b.ctx)
	if err != nil {
		return err
	}
	for _, revocation := range revocations {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		event := EntityEvent{
			SchemaVersion: 1, Kind: EntityEventRevocation,
			IssuerPeerID: revocation.IssuerPeerID, Serial: revocation.Serial,
			IssuedAt: revocation.RecordedAt, Signature: append([]byte(nil), revocation.Signature...),
		}
		if validateEntityEvent(event) != nil {
			continue
		}
		if err := b.publish(b.ctx, event); err != nil && b.ctx.Err() != nil {
			return b.ctx.Err()
		}
	}
	return nil
}

// Close stops subscriptions and background workers. Host and store ownership
// remain with the caller.
func (b *EntityEventBus) Close() error {
	if b == nil {
		return nil
	}
	var closeErr error
	b.close.Do(func() {
		b.cancel()
		b.sub.Cancel()
		<-b.done
		// Cancelling the parent context already shuts down PubSub. Topic.Close
		// after shutdown can only report context cancellation, so it is omitted.
	})
	return closeErr
}
