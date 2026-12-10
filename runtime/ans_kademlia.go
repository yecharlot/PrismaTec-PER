package per

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	datastore "github.com/ipfs/go-datastore"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	recordvalidator "github.com/libp2p/go-libp2p-record"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
)

const ANSKademliaProtocolPrefix protocol.ID = "/prismatec-per"

type ANSKademliaConfig struct {
	Host host.Host
	// Datastore must be a dedicated durable PER-owned datastore. It must not
	// be Kubo's internal datastore or an implicit in-memory default.
	Datastore      datastore.Batching
	BootstrapPeers []peer.AddrInfo
	// Mode defaults to ModeAuto. ModeServer is useful for controlled LAN deployments.
	Mode dht.ModeOpt
}

type ANSKademliaRouter struct {
	dht *dht.IpfsDHT
}

func NewANSKademliaRouter(ctx context.Context, cfg ANSKademliaConfig) (*ANSKademliaRouter, error) {
	if cfg.Host == nil || cfg.Datastore == nil {
		return nil, fmt.Errorf("%w: Kademlia requires a libp2p host and explicit durable datastore", ErrInvalidConfig)
	}
	validator := ansKademliaValidator{}
	node, err := dht.New(ctx, cfg.Host,
		dht.Datastore(cfg.Datastore),
		dht.ProtocolPrefix(ANSKademliaProtocolPrefix),
		dht.NamespacedValidator("ans", validator),
		dht.BootstrapPeers(cfg.BootstrapPeers...),
		dht.Mode(cfg.Mode),
		// A zero MaxRecordAge expires every received record immediately in
		// go-libp2p-kad-dht. Use the largest representable duration so signed
		// monotonic versions and tombstones govern ANS validity; operators
		// remain responsible for datastore retention and backups.
		dht.MaxRecordAge(time.Duration(1<<63 - 1)),
	)
	if err != nil {
		return nil, err
	}
	return &ANSKademliaRouter{dht: node}, nil
}

func (r *ANSKademliaRouter) PutValue(ctx context.Context, key string, value []byte) error {
	if r == nil || r.dht == nil {
		return ErrInvalidConfig
	}
	if err := (ansKademliaValidator{}).Validate(key, value); err != nil {
		return err
	}
	return r.dht.PutValue(ctx, key, value)
}

func (r *ANSKademliaRouter) GetValue(ctx context.Context, key string) ([]byte, error) {
	if r == nil || r.dht == nil {
		return nil, ErrInvalidConfig
	}
	if err := validateANSRoutingKey(key); err != nil {
		return nil, err
	}
	return r.dht.GetValue(ctx, key)
}

func (r *ANSKademliaRouter) Bootstrap(ctx context.Context) error {
	if r == nil || r.dht == nil {
		return ErrInvalidConfig
	}
	return r.dht.Bootstrap(ctx)
}

func (r *ANSKademliaRouter) Close() error {
	if r == nil || r.dht == nil {
		return nil
	}
	return r.dht.Close()
}

type ansKademliaValidator struct{}

func validateANSRoutingKey(key string) error {
	if !strings.HasPrefix(key, "/ans/") || strings.Count(key, "/") != 2 {
		return ErrANSInvalidRecord
	}
	name := strings.TrimPrefix(key, "/ans/")
	return validateANSName(name)
}

func (ansKademliaValidator) Validate(key string, value []byte) error {
	if err := validateANSRoutingKey(key); err != nil {
		return err
	}
	if len(value) == 0 || len(value) > maxANSValueSize {
		return ErrANSInvalidRecord
	}
	var ans ANSRecord
	if err := decodeANSValue(value, &ans); err != nil {
		return err
	}
	if ans.Scope != ANSScopeGlobal || ans.NetworkID != "" || ans.Name != strings.TrimPrefix(key, "/ans/") {
		return ErrANSInvalidRecord
	}
	return verifyANSRecord(ans)
}

func (ansKademliaValidator) Select(key string, values [][]byte) (int, error) {
	if err := validateANSRoutingKey(key); err != nil {
		return 0, err
	}
	if len(values) == 0 {
		return 0, errors.New("per: cannot select from an empty ANS value set")
	}
	var selected ANSRecord
	selectedIndex := -1
	var selectedBytes []byte
	for i, value := range values {
		if err := (ansKademliaValidator{}).Validate(key, value); err != nil {
			return 0, err
		}
		var candidate ANSRecord
		if err := json.Unmarshal(value, &candidate); err != nil {
			return 0, err
		}
		if selectedIndex < 0 {
			selected, selectedIndex, selectedBytes = candidate, i, value
			continue
		}
		if !bytes.Equal(selected.OwnerKey, candidate.OwnerKey) || selected.RootCID != candidate.RootCID {
			return 0, ErrANSConflict
		}
		switch {
		case candidate.Version > selected.Version:
			selected, selectedIndex, selectedBytes = candidate, i, value
		case candidate.Version == selected.Version && !bytes.Equal(selectedBytes, value):
			return 0, ErrANSConflict
		}
	}
	return selectedIndex, nil
}

var _ ANSValueRouter = (*ANSKademliaRouter)(nil)
var _ recordvalidator.Validator = ansKademliaValidator{}
