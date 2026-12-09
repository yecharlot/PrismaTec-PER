package per

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"crypto/sha256"
	"encoding/hex"

	"github.com/libp2p/go-libp2p/core/protocol"
	"sync"

	pubsub "github.com/libp2p/go-libp2p-pubsub"
	"github.com/libp2p/go-libp2p/core/host"
)

const (
	ansTopicPrefix = "/prismatec-per/ans/1.0.0"
	maxANSMessage  = 16 << 10
)

// ANSNetwork gossips signed ANS records among nodes in one explicitly scoped
// network. Local and global names use different topics. It uses the caller's
// libp2p host and never creates a public DHT or external pinning dependency.
type ANSNetwork struct {
	registry *ANSRegistry
	scope    ANSScope
	network  string
	topic    *pubsub.Topic
	sub      *pubsub.Subscription
	ctx      context.Context
	cancel   context.CancelFunc
	received chan ANSRecord
	done     chan struct{}
	wg       sync.WaitGroup
	close    sync.Once
}

func NewANSNetwork(parent context.Context, h host.Host, registry *ANSRegistry, scope ANSScope, networkID string) (*ANSNetwork, error) {
	if parent == nil || h == nil || registry == nil ||
		(scope != ANSScopeLocal && scope != ANSScopeGlobal) ||
		(scope == ANSScopeLocal && networkID == "") ||
		(scope == ANSScopeGlobal && networkID != "") {
		return nil, ErrInvalidConfig
	}
	ctx, cancel := context.WithCancel(parent)
	router, err := pubsub.NewGossipSub(ctx, h,
		pubsub.WithMessageSigning(true),
		pubsub.WithStrictSignatureVerification(true),
		pubsub.WithFloodPublish(true),
		pubsub.WithGossipSubProtocols(
			[]protocol.ID{perGossipSubV13, perGossipSubV12, perGossipSubV11, perGossipSubV10},
			perGossipSubFeature,
		),
		pubsub.WithMaxMessageSize(maxANSMessage),
	)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("per: create ANS GossipSub router: %w", err)
	}
	topicName := ansTopicPrefix + "/" + string(scope)
	if scope == ANSScopeLocal {
		digest := sha256.Sum256([]byte(networkID))
		topicName += "/" + hex.EncodeToString(digest[:])
	}
	topic, err := router.Join(topicName)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("per: join ANS topic: %w", err)
	}
	sub, err := topic.Subscribe(pubsub.WithBufferSize(entityEventBuffer))
	if err != nil {
		cancel()
		_ = topic.Close()
		return nil, fmt.Errorf("per: subscribe to ANS topic: %w", err)
	}
	network := &ANSNetwork{
		registry: registry, scope: scope, network: networkID, topic: topic,
		sub: sub, ctx: ctx, cancel: cancel,
		received: make(chan ANSRecord, entityEventBuffer), done: make(chan struct{}),
	}
	network.wg.Add(1)
	go network.consume()
	go func() {
		network.wg.Wait()
		close(network.received)
		close(network.done)
	}()
	return network, nil
}

// Publish persists locally before announcing the signed record to peers.
// If the network is offline the local name remains usable and the caller gets
// the publish error; it can retry publication later without changing the record.
func (n *ANSNetwork) Publish(ctx context.Context, record ANSRecord) error {
	if n == nil || n.topic == nil || record.Scope != n.scope || record.NetworkID != n.network {
		return ErrANSInvalidRecord
	}
	if err := verifyANSRecord(record); err != nil {
		return err
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if len(payload) > maxANSMessage {
		return ErrANSInvalidRecord
	}
	if err := n.registry.Register(ctx, record); err != nil {
		return err
	}
	if len(n.topic.ListPeers()) == 0 {
		return errors.New("per: no connected ANS peers; record is persisted locally and publication can be retried")
	}
	return n.topic.Publish(ctx, payload)
}

// Received exposes records accepted from authenticated GossipSub peers and
// persisted after independent owner-signature verification.
func (n *ANSNetwork) Received() <-chan ANSRecord {
	if n == nil {
		return nil
	}
	return n.received
}

func (n *ANSNetwork) consume() {
	defer n.wg.Done()
	for {
		message, err := n.sub.Next(n.ctx)
		if err != nil {
			return
		}
		if message.GetFrom() == "" {
			continue
		}
		var record ANSRecord
		decoder := json.NewDecoder(bytes.NewReader(message.Data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&record); err != nil {
			continue
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			continue
		}
		if record.Scope != n.scope || record.NetworkID != n.network {
			continue
		}
		if err := verifyANSRecord(record); err != nil {
			continue
		}
		if err := n.registry.Register(n.ctx, record); err != nil && !errors.Is(err, ErrANSConflict) {
			continue
		} else if errors.Is(err, ErrANSConflict) {
			continue
		}
		select {
		case n.received <- record:
		case <-n.ctx.Done():
			return
		default:
			// The durable registry is authoritative; a slow observer may
			// miss this notification and can resolve the name on demand.
		}
	}
}

func (n *ANSNetwork) Close() error {
	if n == nil {
		return nil
	}
	var closeErr error
	n.close.Do(func() {
		n.cancel()
		n.sub.Cancel()
		closeErr = n.topic.Close()
	})
	<-n.done
	return closeErr
}
