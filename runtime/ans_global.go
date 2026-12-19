package per

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	datastore "github.com/ipfs/go-datastore"
)

const maxANSValueSize = 16 << 10

// ANSValueRouter is the narrow value-routing contract used by global ANS.
// A PER Kademlia adapter implements this interface; GossipSub is not a
// substitute because it cannot provide cold-start lookup.
type ANSValueRouter interface {
	PutValue(context.Context, string, []byte) error
	GetValue(context.Context, string) ([]byte, error)
}

// ANSGlobalDiscovery resolves globally scoped ANS records through a
// value-routing network. The router transports signed records only; ownership,
// monotonic local state, and application authorization remain in PER.
type ANSGlobalDiscovery struct {
	registry *ANSRegistry
	router   ANSValueRouter
}

func NewANSGlobalDiscovery(registry *ANSRegistry, router ANSValueRouter) (*ANSGlobalDiscovery, error) {
	if registry == nil || registry.store == nil || registry.store.db == nil || router == nil {
		return nil, ErrInvalidConfig
	}
	return &ANSGlobalDiscovery{registry: registry, router: router}, nil
}

func ansGlobalRoutingKey(name string) (string, error) {
	if err := validateANSName(name); err != nil {
		return "", err
	}
	return "/ans/" + name, nil
}

// Publish publishes a globally signed ANS record. Local-scope records are
// rejected before they reach the routing layer. Values are bounded and encoded
// canonically as JSON.
func (d *ANSGlobalDiscovery) Publish(ctx context.Context, record ANSRecord) error {
	if d == nil || d.registry == nil || d.router == nil {
		return ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if record.Scope != ANSScopeGlobal || record.NetworkID != "" {
		return ErrANSInvalidRecord
	}
	if err := d.registry.authorizeRecord(ctx, record); err != nil {
		return err
	}
	key, err := ansGlobalRoutingKey(record.Name)
	if err != nil {
		return err
	}
	record.Providers = canonicalANSProviders(record.Providers)
	value, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if len(value) > maxANSValueSize {
		return fmt.Errorf("%w: ANS value exceeds %d bytes", ErrANSInvalidRecord, maxANSValueSize)
	}
	return d.router.PutValue(ctx, key, value)
}

// Resolve honors a durable local checkpoint only while its owner remains
// authorized by the current PER history. A stale previous-owner checkpoint is
// refreshed from the global routing layer; an authorized tombstone stays final.
func (d *ANSGlobalDiscovery) Resolve(ctx context.Context, name string) (ANSRecord, error) {
	if d == nil || d.registry == nil || d.router == nil {
		return ANSRecord{}, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return ANSRecord{}, err
	}
	key, err := ansGlobalRoutingKey(name)
	if err != nil {
		return ANSRecord{}, err
	}

	cached, err := d.registry.store.db.Get(ctx, ansRecordKey(ANSScopeGlobal, "", name))
	if err == nil {
		if len(cached) == 0 || len(cached) > maxANSValueSize {
			return ANSRecord{}, ErrCorruptRecord
		}
		var record ANSRecord
		if err := decodeANSValue(cached, &record); err != nil || verifyANSRecord(record) != nil {
			return ANSRecord{}, ErrCorruptRecord
		}
		if record.Scope != ANSScopeGlobal || record.Name != name || record.NetworkID != "" {
			return ANSRecord{}, ErrCorruptRecord
		}
		// A durable checkpoint signed by a previous owner must not mask a
		// newer globally published record after a legitimate PER transfer.
		if d.registry.authorizer == nil || d.registry.authorizer.AuthorizeANSRecord(ctx, record) == nil {
			if record.Tombstone {
				return ANSRecord{}, ErrANSNotFound
			}
			return record, nil
		}
		// Continue to the routing layer. RegisterDiscovered below will verify
		// the replacement record against the same RootCID authority.
		err = datastore.ErrNotFound
	}
	if !errors.Is(err, datastore.ErrNotFound) {
		return ANSRecord{}, err
	}

	value, err := d.router.GetValue(ctx, key)
	if err != nil {
		return ANSRecord{}, err
	}
	if len(value) == 0 || len(value) > maxANSValueSize {
		return ANSRecord{}, ErrANSInvalidRecord
	}
	var record ANSRecord
	if err := decodeANSValue(value, &record); err != nil {
		return ANSRecord{}, err
	}
	if record.Scope != ANSScopeGlobal || record.NetworkID != "" || record.Name != name {
		return ANSRecord{}, ErrANSInvalidRecord
	}
	if err := verifyANSRecord(record); err != nil {
		return ANSRecord{}, err
	}
	if record.Tombstone {
		// Persist the signed tombstone so subsequent lookups cannot resurrect
		// an older live value from another routing peer.
		if err := d.registry.RegisterDiscovered(ctx, record); err != nil {
			return ANSRecord{}, err
		}
		return ANSRecord{}, ErrANSNotFound
	}
	if err := d.registry.RegisterDiscovered(ctx, record); err != nil {
		return ANSRecord{}, err
	}
	return record, nil
}

func decodeANSValue(value []byte, record *ANSRecord) error {
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(record); err != nil {
		return fmt.Errorf("%w: decode global ANS value: %v", ErrANSInvalidRecord, err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("%w: trailing data in global ANS value", ErrANSInvalidRecord)
	}
	return nil
}
