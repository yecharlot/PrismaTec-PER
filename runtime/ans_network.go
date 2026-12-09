package per

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	pubsub "github.com/libp2p/go-libp2p-pubsub"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/protocol"
)

const (
	ansTopicPrefix = "/prismatec-per/ans/1.0.0"
	maxANSMessage  = 16 << 10
)

// ANSNetwork carries both local and global ANS namespaces over one shared
// GossipSub router. A host must use one router for all PER GossipSub features;
// pass EntityEventBus.GossipSubRouter() when the event bus already owns it.
type ANSNetwork struct {
	registry     *ANSRegistry
	localNetwork string
	topics       map[ANSScope]*pubsub.Topic
	subs         map[ANSScope]*pubsub.Subscription
	ctx          context.Context
	cancel       context.CancelFunc
	routerCancel context.CancelFunc
	received     chan ANSRecord
	done         chan struct{}
	wg           sync.WaitGroup
	close        sync.Once
	closeErr     error
}

// NewANSNetwork creates a dedicated PER GossipSub router and joins both ANS
// scopes. Prefer NewANSNetworkWithRouter when sharing a host with EntityEventBus.
func NewANSNetwork(parent context.Context, h host.Host, registry *ANSRegistry, localNetworkID string) (*ANSNetwork, error) {
	if parent == nil || h == nil || registry == nil || localNetworkID == "" {
		return nil, ErrInvalidConfig
	}
	routerCtx, routerCancel := context.WithCancel(parent)
	router, err := pubsub.NewGossipSub(routerCtx, h,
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
		routerCancel()
		return nil, fmt.Errorf("per: create ANS GossipSub router: %w", err)
	}
	network, err := NewANSNetworkWithRouter(parent, router, registry, localNetworkID)
	if err != nil {
		routerCancel()
		return nil, err
	}
	network.routerCancel = routerCancel
	return network, nil
}

// NewANSNetworkWithRouter joins both ANS scopes on an existing PER GossipSub
// router. This avoids competing stream handlers when ANS and entity events
// share the same libp2p host.
func NewANSNetworkWithRouter(parent context.Context, router *pubsub.PubSub, registry *ANSRegistry, localNetworkID string) (*ANSNetwork, error) {
	if parent == nil || router == nil || registry == nil || localNetworkID == "" {
		return nil, ErrInvalidConfig
	}
	ctx, cancel := context.WithCancel(parent)
	network := &ANSNetwork{
		registry: registry, localNetwork: localNetworkID,
		topics: make(map[ANSScope]*pubsub.Topic), subs: make(map[ANSScope]*pubsub.Subscription),
		ctx: ctx, cancel: cancel, received: make(chan ANSRecord, entityEventBuffer),
		done: make(chan struct{}),
	}
	localDigest := sha256.Sum256([]byte(localNetworkID))
	topicNames := map[ANSScope]string{
		ANSScopeGlobal: ansTopicPrefix + "/global",
		ANSScopeLocal:  ansTopicPrefix + "/local/" + hex.EncodeToString(localDigest[:]),
	}
	for _, scope := range []ANSScope{ANSScopeGlobal, ANSScopeLocal} {
		topic, err := router.Join(topicNames[scope])
		if err != nil {
			cancel()
			network.closeTopics()
			return nil, fmt.Errorf("per: join %s ANS topic: %w", scope, err)
		}
		sub, err := topic.Subscribe(pubsub.WithBufferSize(entityEventBuffer))
		if err != nil {
			cancel()
			_ = topic.Close()
			network.closeTopics()
			return nil, fmt.Errorf("per: subscribe to %s ANS topic: %w", scope, err)
		}
		network.topics[scope] = topic
		network.subs[scope] = sub
	}
	network.wg.Add(2)
	go network.consume(ANSScopeGlobal)
	go network.consume(ANSScopeLocal)
	go func() {
		network.wg.Wait()
		close(network.received)
		close(network.done)
	}()
	return network, nil
}

// Publish persists locally before announcing the signed record to the matching
// scope. Local and global records use separate topics and never fall through.
func (n *ANSNetwork) Publish(ctx context.Context, record ANSRecord) error {
	if n == nil || record.Scope == ANSScopeLocal && record.NetworkID != n.localNetwork ||
		record.Scope == ANSScopeGlobal && record.NetworkID != "" ||
		(record.Scope != ANSScopeLocal && record.Scope != ANSScopeGlobal) {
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
	topic := n.topics[record.Scope]
	if topic == nil {
		return ErrInvalidConfig
	}
	if len(topic.ListPeers()) == 0 {
		return errors.New("per: no connected ANS peers; record is persisted locally and publication can be retried")
	}
	return topic.Publish(ctx, payload)
}

// Received exposes signed records accepted from connected PER peers and
// persisted after independent owner-signature and version verification.
func (n *ANSNetwork) Received() <-chan ANSRecord {
	if n == nil {
		return nil
	}
	return n.received
}

func (n *ANSNetwork) consume(scope ANSScope) {
	defer n.wg.Done()
	sub := n.subs[scope]
	for {
		message, err := sub.Next(n.ctx)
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
		if record.Scope != scope ||
			(scope == ANSScopeLocal && record.NetworkID != n.localNetwork) ||
			(scope == ANSScopeGlobal && record.NetworkID != "") {
			continue
		}
		if err := verifyANSRecord(record); err != nil {
			continue
		}
		if err := n.registry.Register(n.ctx, record); err != nil {
			// Duplicate, stale, and divergent updates are ignored. The local
			// registry remains authoritative and cannot be rolled back by gossip.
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

func (n *ANSNetwork) closeTopics() {
	// Keep the maps immutable after worker startup: consume reads the
	// subscription map while Close may run concurrently. Cancelling and
	// closing the values is sufficient; deleting entries would race readers.
	for _, sub := range n.subs {
		sub.Cancel()
	}
	for _, topic := range n.topics {
		if err := topic.Close(); err != nil && n.closeErr == nil {
			n.closeErr = err
		}
	}
}

func (n *ANSNetwork) Close() error {
	if n == nil {
		return nil
	}
	n.close.Do(func() {
		n.cancel()
		n.closeTopics()
		if n.routerCancel != nil {
			n.routerCancel()
		}
	})
	<-n.done
	return n.closeErr
}
