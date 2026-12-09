package per

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"

	pubsub "github.com/libp2p/go-libp2p-pubsub"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
)

const (
	entityEventsTopicPrefix             = "/prismatec-per/entity-events/1.0.0"
	maxEntityEventSize                  = 16 << 10
	revocationReplayPeriod              = 30 * time.Second
	revocationReplaySpacing             = 10 * time.Millisecond
	entityEventBuffer                   = 128
	perGossipSubV13         protocol.ID = "/prismatec-per/meshsub/1.3.0"
	perGossipSubV12         protocol.ID = "/prismatec-per/meshsub/1.2.0"
	perGossipSubV11         protocol.ID = "/prismatec-per/meshsub/1.1.0"
	perGossipSubV10         protocol.ID = "/prismatec-per/meshsub/1.0.0"
)

// EntityEventKind identifies a small signalling event. Payloads and encryption
// keys are deliberately excluded; consumers retrieve and validate content
// through the existing authenticated entity and private-block protocols.
func perGossipSubFeature(feature pubsub.GossipSubFeature, proto protocol.ID) bool {
	switch feature {
	case pubsub.GossipSubFeatureMesh:
		return proto == perGossipSubV13 || proto == perGossipSubV12 ||
			proto == perGossipSubV11 || proto == perGossipSubV10
	case pubsub.GossipSubFeaturePX:
		return proto == perGossipSubV13 || proto == perGossipSubV12 || proto == perGossipSubV11
	case pubsub.GossipSubFeatureIdontwant:
		return proto == perGossipSubV13 || proto == perGossipSubV12
	case pubsub.GossipSubFeatureExtensions:
		return proto == perGossipSubV13
	default:
		return false
	}
}

type EntityEventKind string

const (
	EntityEventHead       EntityEventKind = "entity_head"
	EntityEventRevocation EntityEventKind = "capability_revocation"
)

// EntityEvent is a signed-at-transport event. GossipSub's strict message
// signature binds the author to the authenticated libp2p PeerID.
type EntityEvent struct {
	SchemaVersion int             `json:"schema_version"`
	Kind          EntityEventKind `json:"kind"`
	RootCID       RootCID         `json:"root_cid,omitempty"`
	Version       uint64          `json:"version,omitempty"`
	HeadCommitCID string          `json:"head_commit_cid,omitempty"`
	EvidenceHash  string          `json:"evidence_hash,omitempty"`
	IssuerPeerID  string          `json:"issuer_peer_id,omitempty"`
	Serial        string          `json:"serial,omitempty"`
	Signature     []byte          `json:"signature,omitempty"`
	IssuedAt      time.Time       `json:"issued_at"`
}

// EntityEventBus provides authenticated, bounded GossipSub signalling over an
// existing libp2p host. It does not create a host, DHT, or custody authority.
type EntityEventBus struct {
	host   host.Host
	router *pubsub.PubSub
	store  CapabilityRevocationRepository
	topic  *pubsub.Topic
	sub    *pubsub.Subscription

	ctx    context.Context
	cancel context.CancelFunc
	heads  chan EntityEvent
	pulses *PulseHub
	done   chan struct{}
	wg     sync.WaitGroup
	close  sync.Once
}

// NewEntityEventBus joins a network-scoped PER event topic using the caller's
// existing host. networkID separates independent PER networks at the topic
// layer; it is not an authentication secret or an access-control mechanism.
// Incoming revocations are persisted before the consumer advances to the next
// message. Periodic replay converges after reconnects while a node retaining
// the signed fact remains online.
func NewEntityEventBus(parent context.Context, h host.Host, store CapabilityRevocationRepository, networkID string) (*EntityEventBus, error) {
	if parent == nil || h == nil || store == nil || networkID == "" || len(networkID) > 256 {
		return nil, ErrInvalidConfig
	}
	networkDigest := sha256.Sum256([]byte(networkID))
	topicName := fmt.Sprintf("%s/%x", entityEventsTopicPrefix, networkDigest[:])
	ctx, cancel := context.WithCancel(parent)
	ps, err := pubsub.NewGossipSub(ctx, h,
		pubsub.WithMessageSigning(true),
		pubsub.WithStrictSignatureVerification(true),
		// Flood-publish from each node to its subscribed neighbours. This
		// avoids losing initial signals in small PER networks that have fewer
		// peers than GossipSub's default mesh degree; onward propagation still
		// uses GossipSub's mesh.
		pubsub.WithFloodPublish(true),
		// A custom protocol prefix prevents accidental negotiation with the
		// public default GossipSub network. Every PER node uses this protocol set.
		pubsub.WithGossipSubProtocols(
			[]protocol.ID{perGossipSubV13, perGossipSubV12, perGossipSubV11, perGossipSubV10},
			perGossipSubFeature,
		),
		pubsub.WithMaxMessageSize(maxEntityEventSize),
	)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("per: create GossipSub event router: %w", err)
	}
	topic, err := ps.Join(topicName)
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
		host: h, router: ps, store: store, topic: topic, sub: sub,
		ctx: ctx, cancel: cancel, heads: make(chan EntityEvent, entityEventBuffer),
		done: make(chan struct{}), pulses: NewPulseHub(entityEventBuffer),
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

// GossipSubRouter returns the bus's shared PER GossipSub router so other
// PER network features (such as ANS) can join their own topics without
// installing a competing stream handler on the same libp2p host.
func (b *EntityEventBus) GossipSubRouter() *pubsub.PubSub {
	if b == nil {
		return nil
	}
	return b.router
}

// HeadEvents exposes validated head announcements. A consumer must still call
// EntitySync with its explicit CustodyAuthorizer; an announcement is only a hint.
func (b *EntityEventBus) HeadEvents() <-chan EntityEvent {
	if b == nil {
		return nil
	}
	return b.heads
}

// PublishEntityHead announces only the stable entity identifier and current
// signed-manifest locator data. It never publishes a snapshot or private block.
func (b *EntityEventBus) PublishEntityHead(ctx context.Context, manifest EntityManifest) error {
	if b == nil || b.topic == nil || b.pulses == nil || manifest.RootCID == "" || manifest.Version == 0 ||
		manifest.HeadCommitCID == "" || len(manifest.EvidenceHash) != 64 {
		return ErrInvalidConfig
	}
	if _, err := decodeRawCID(manifest.HeadCommitCID); err != nil {
		return ErrCorruptRecord
	}
	if _, err := hex.DecodeString(manifest.EvidenceHash); err != nil {
		return ErrCorruptRecord
	}
	event := EntityEvent{
		SchemaVersion: 1, Kind: EntityEventHead, RootCID: manifest.RootCID,
		Version: manifest.Version, HeadCommitCID: manifest.HeadCommitCID,
		EvidenceHash: manifest.EvidenceHash, IssuedAt: time.Now().UTC(),
	}
	// Emit the local Pulse only after GossipSub accepts the head announcement.
	// If publication fails, the outbox retries and no local observer sees a
	// notification that has not crossed the event-bus boundary.
	if err := b.publish(ctx, event); err != nil {
		return err
	}
	return b.pulses.Emit(pulseFromEntityHead(event, b.host.ID().String()))
}

// PublishCapabilityRevocation persists the local denial first, then gossips the
// issuer-scoped revocation fact. If publishing fails, startup/periodic replay
// will retry it from the durable local index.
func (b *EntityEventBus) PublishCapabilityRevocation(ctx context.Context, serial string) error {
	if b == nil || b.host == nil || b.store == nil || serial == "" || len(serial) > 256 {
		return ErrInvalidCapability
	}
	revocation, err := SignCapabilityRevocation(b.host, serial)
	if err != nil {
		return err
	}
	if err := b.store.RevokeCapabilitySigned(ctx, revocation); err != nil {
		return err
	}
	return b.publish(ctx, EntityEvent{
		SchemaVersion: 1, Kind: EntityEventRevocation,
		IssuerPeerID: revocation.IssuerPeerID, Serial: revocation.Serial,
		Signature: revocation.Signature, IssuedAt: revocation.RecordedAt,
	})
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
	if err := b.waitForTopicPeer(ctx); err != nil {
		return err
	}
	return b.topic.Publish(ctx, payload)
}

func (b *EntityEventBus) waitForTopicPeer(ctx context.Context) error {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if len(b.topic.ListPeers()) > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-b.ctx.Done():
			return b.ctx.Err()
		case <-ticker.C:
		}
	}
}

func (b *EntityEventBus) consume() {
	defer b.wg.Done()
	for {
		message, err := b.sub.Next(b.ctx)
		if err != nil {
			return
		}
		author := message.GetFrom()
		if author == "" || author == b.host.ID() {
			continue
		}
		var event EntityEvent
		decoder := json.NewDecoder(bytes.NewReader(message.Data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&event); err != nil {
			continue
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			continue
		}
		if err := validateEntityEvent(event, author); err != nil {
			continue
		}
		switch event.Kind {
		case EntityEventHead:
			if b.pulses != nil {
				if err := b.pulses.Emit(pulseFromEntityHead(event, author.String())); err != nil {
					continue
				}
			}
			select {
			case b.heads <- event:
			case <-b.ctx.Done():
				return
			default:
				// Head announcements are advisory. A slow consumer must not
				// block durable revocation processing behind an unbounded hint
				// backlog; the consumer can reconcile from entity manifests.
			}
		case EntityEventRevocation:
			// The issuer's embedded signature is verified independently of
			// the GossipSub author, allowing a peer to relay another issuer's fact.
			if err := b.store.RevokeCapabilitySigned(b.ctx, CapabilityRevocation{
				IssuerPeerID: event.IssuerPeerID, Serial: event.Serial,
				RecordedAt: event.IssuedAt, Signature: event.Signature,
			}); err != nil {
				continue
			}
		}
	}
}

func validateEntityEvent(event EntityEvent, author peer.ID) error {
	if author == "" {
		return ErrCorruptRecord
	}
	if event.SchemaVersion != 1 || event.IssuedAt.IsZero() ||
		event.IssuedAt.After(time.Now().Add(5*time.Minute)) {
		return ErrCorruptRecord
	}
	switch event.Kind {
	case EntityEventHead:
		if event.RootCID == "" || event.Version == 0 || event.HeadCommitCID == "" ||
			len(event.EvidenceHash) != 64 || event.IssuerPeerID != "" ||
			event.Serial != "" || len(event.Signature) != 0 {
			return ErrCorruptRecord
		}
		if _, err := decodeRawCID(event.HeadCommitCID); err != nil {
			return ErrCorruptRecord
		}
		if _, err := hex.DecodeString(event.EvidenceHash); err != nil {
			return ErrCorruptRecord
		}
	case EntityEventRevocation:
		if event.Serial == "" || len(event.Serial) > 256 ||
			event.RootCID != "" || event.HeadCommitCID != "" || event.Version != 0 || event.EvidenceHash != "" {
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
	// Replay once on startup, then periodically. The local store is the durable
	// source of truth; GossipSub's message cache is intentionally not treated as
	// a durable queue.
	for {
		if err := b.replayOnce(); err != nil && b.ctx.Err() != nil {
			return
		}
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
		if len(revocation.Signature) == 0 {
			// Legacy local markers remain enforced locally but cannot be
			// authenticated for network propagation.
			continue
		}
		if err := b.publish(b.ctx, EntityEvent{
			SchemaVersion: 1, Kind: EntityEventRevocation,
			IssuerPeerID: revocation.IssuerPeerID, Serial: revocation.Serial,
			Signature: revocation.Signature, IssuedAt: revocation.RecordedAt,
		}); err != nil {
			if b.ctx.Err() != nil {
				return b.ctx.Err()
			}
			// A temporary publish failure must not prevent later revocations
			// from being replayed or terminate the replay loop.
			continue
		}
		select {
		case <-b.ctx.Done():
			return b.ctx.Err()
		case <-time.After(revocationReplaySpacing):
		}
	}
	return nil
}

// Close stops subscriptions and background workers. The caller retains
// ownership of the libp2p host and IPFSStore.
func (b *EntityEventBus) Close() error {
	if b == nil {
		return nil
	}
	b.close.Do(func() {
		// The PubSub instance is scoped to this bus context. Cancelling it
		// terminates subscriptions and router goroutines; calling Topic.Close
		// after cancellation would only return context.Canceled.
		b.cancel()
		b.sub.Cancel()
		<-b.done
		if b.pulses != nil {
			b.pulses.Close()
		}
	})
	return nil
}
