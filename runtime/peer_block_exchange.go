package per

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	cid "github.com/ipfs/go-cid"
	datastore "github.com/ipfs/go-datastore"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
	"github.com/libp2p/go-libp2p/core/routing"
)

const (
	blockExchangeProtocol        protocol.ID = "/prismatec-per/block-exchange/1.0.0"
	privateBlockExchangeProtocol protocol.ID = "/prismatec-per/private-block-exchange/1.0.0"
	maxPrivateBlockRequestSize               = 24 << 10
	maxExchangeBlockSize                     = 32 << 20
	exchangeTimeout                          = 30 * time.Second
)

// PeerBlockExchange connects PER's verified local CID store to a libp2p
// ContentRouting implementation (normally backed by Kademlia DHT).
// The supplied host and routing service remain owned by the caller.
type PeerBlockExchange struct {
	store   ContentBlockStore
	host    host.Host
	routing routing.ContentRouting
}

func NewPeerBlockExchange(store ContentBlockStore, h host.Host, contentRouting routing.ContentRouting) (*PeerBlockExchange, error) {
	if store == nil || h == nil || contentRouting == nil {
		return nil, ErrInvalidConfig
	}
	exchange := &PeerBlockExchange{store: store, host: h, routing: contentRouting}
	h.SetStreamHandler(blockExchangeProtocol, exchange.handleBlockRequest)
	return exchange, nil
}

// ProvideBlock announces a locally retained and CID-verified block to the
// routing layer. With Kademlia DHT this publishes a provider record.
func (x *PeerBlockExchange) ProvideBlock(ctx context.Context, contentCID string) error {
	if _, err := x.store.GetPublicBlock(ctx, contentCID); err != nil {
		return err
	}
	decoded, err := decodeRawCID(contentCID)
	if err != nil {
		return err
	}
	return x.routing.Provide(ctx, decoded, true)
}

// FetchBlock retrieves a block from a discovered provider, verifies its CID,
// and only then stores it locally. A failed or malicious provider cannot
// cause unverified bytes to enter the durable block store.
func (x *PeerBlockExchange) FetchBlock(ctx context.Context, contentCID string) ([]byte, error) {
	if content, err := x.store.GetPublicBlock(ctx, contentCID); err == nil {
		return content, nil
	} else if !errors.Is(err, datastore.ErrNotFound) {
		return nil, err
	}
	decoded, err := decodeRawCID(contentCID)
	if err != nil {
		return nil, err
	}

	providerCtx, cancelProviders := context.WithCancel(ctx)
	defer cancelProviders()
	providers := x.routing.FindProvidersAsync(providerCtx, decoded, 0)
	var lastErr error
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case provider, ok := <-providers:
			if !ok {
				if lastErr != nil {
					return nil, lastErr
				}
				return nil, datastore.ErrNotFound
			}
			if provider.ID == "" || provider.ID == x.host.ID() {
				continue
			}
			content, fetchErr := x.fetchFromPeer(ctx, provider, contentCID)
			if fetchErr != nil {
				lastErr = fetchErr
				continue
			}
			storedCID, putErr := x.store.PutBlock(ctx, content)
			if putErr != nil {
				return nil, putErr
			}
			if storedCID != contentCID {
				return nil, fmt.Errorf("%w: fetched block CID mismatch", ErrCorruptRecord)
			}
			return content, nil
		}
	}
}

// FetchBlockFromPeer retrieves one public block from the explicitly selected
// PER peer. It does not rely on provider records or public Amino DHT discovery.
func (x *PeerBlockExchange) FetchBlockFromPeer(ctx context.Context, providerID peer.ID, contentCID string) ([]byte, error) {
	if providerID == "" || providerID == x.host.ID() {
		return nil, ErrInvalidConfig
	}
	if content, err := x.store.GetPublicBlock(ctx, contentCID); err == nil {
		return content, nil
	} else if !errors.Is(err, datastore.ErrNotFound) {
		return nil, err
	}
	if _, err := decodeRawCID(contentCID); err != nil {
		return nil, err
	}
	provider := x.host.Peerstore().PeerInfo(providerID)
	if provider.ID == "" {
		provider.ID = providerID
	}
	content, err := x.fetchFromPeer(ctx, provider, contentCID)
	if err != nil {
		return nil, err
	}
	storedCID, err := x.store.PutBlock(ctx, content)
	if err != nil {
		return nil, err
	}
	if storedCID != contentCID {
		return nil, fmt.Errorf("%w: fetched block CID mismatch", ErrCorruptRecord)
	}
	return content, nil
}

// Replicate implements the existing PER Replicator port. It publishes the
// immutable record block by CID; it does not claim to replicate the complete
// entity commit DAG or provide consensus.
func (x *PeerBlockExchange) Replicate(ctx context.Context, record Record) error {
	if err := verifyRecord(record); err != nil {
		return err
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return err
	}
	contentCID, err := x.store.PutBlock(ctx, payload)
	if err != nil {
		return err
	}
	return x.ProvideBlock(ctx, contentCID)
}

func decodeRawCID(value string) (cid.Cid, error) {
	decoded, err := cid.Decode(value)
	if err != nil || decoded.Version() != 1 || decoded.Type() != cid.Raw {
		return cid.Undef, fmt.Errorf("%w: invalid raw CIDv1 %q", ErrCorruptRecord, value)
	}
	return decoded, nil
}

func (x *PeerBlockExchange) handleBlockRequest(stream network.Stream) {
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(exchangeTimeout))

	var cidLength uint16
	if err := binary.Read(stream, binary.BigEndian, &cidLength); err != nil || cidLength == 0 || cidLength > 256 {
		_ = writeExchangeError(stream)
		return
	}
	cidBytes := make([]byte, cidLength)
	if _, err := io.ReadFull(stream, cidBytes); err != nil {
		_ = writeExchangeError(stream)
		return
	}
	contentCID := string(cidBytes)
	if _, err := decodeRawCID(contentCID); err != nil {
		_ = writeExchangeError(stream)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), exchangeTimeout)
	defer cancel()
	content, err := x.store.GetPublicBlock(ctx, contentCID)
	if err != nil || len(content) > maxExchangeBlockSize {
		_ = writeExchangeError(stream)
		return
	}
	if err := writeExchangeBlock(stream, content); err != nil {
		return
	}
}

func (x *PeerBlockExchange) fetchFromPeer(ctx context.Context, provider peer.AddrInfo, contentCID string) ([]byte, error) {
	connectCtx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	if err := x.host.Connect(connectCtx, provider); err != nil {
		return nil, fmt.Errorf("per: connect to block provider %s: %w", provider.ID, err)
	}
	stream, err := x.host.NewStream(connectCtx, provider.ID, blockExchangeProtocol)
	if err != nil {
		return nil, fmt.Errorf("per: open block exchange stream: %w", err)
	}
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(exchangeTimeout))

	cidBytes := []byte(contentCID)
	if len(cidBytes) == 0 || len(cidBytes) > 256 {
		return nil, ErrCorruptRecord
	}
	if err := binary.Write(stream, binary.BigEndian, uint16(len(cidBytes))); err != nil {
		return nil, err
	}
	if _, err := stream.Write(cidBytes); err != nil {
		return nil, err
	}

	status := []byte{0}
	if _, err := io.ReadFull(stream, status); err != nil {
		return nil, err
	}
	if status[0] != 0 {
		return nil, datastore.ErrNotFound
	}
	var size uint32
	if err := binary.Read(stream, binary.BigEndian, &size); err != nil {
		return nil, err
	}
	if size == 0 || size > maxExchangeBlockSize {
		return nil, fmt.Errorf("%w: invalid peer block size %d", ErrCorruptRecord, size)
	}
	content := make([]byte, size)
	if _, err := io.ReadFull(stream, content); err != nil {
		return nil, err
	}
	actualCID, err := ContentCID(content)
	if err != nil || actualCID != contentCID {
		return nil, fmt.Errorf("%w: peer returned content that does not match %s", ErrCorruptRecord, contentCID)
	}
	return content, nil
}

func writeExchangeError(writer io.Writer) error {
	_, err := writer.Write([]byte{1})
	return err
}

func writeExchangeBlock(writer io.Writer, content []byte) error {
	if len(content) == 0 || len(content) > maxExchangeBlockSize {
		return writeExchangeError(writer)
	}
	if _, err := writer.Write([]byte{0}); err != nil {
		return err
	}
	if err := binary.Write(writer, binary.BigEndian, uint32(len(content))); err != nil {
		return err
	}
	_, err := writer.Write(content)
	return err
}

type BlockAccessAuthorizer interface {
	AuthorizeBlock(context.Context, peer.ID, RootCID, string, string, []byte) error
}

type privateBlockRequest struct {
	RootCID    RootCID `json:"root_cid"`
	Namespace  string  `json:"namespace"`
	ContentCID string  `json:"content_cid"`
	Capability []byte  `json:"capability"`
}

// PrivatePeerBlockExchange serves only blocks marked private and requires a
// scoped signed capability for the authenticated remote PeerID.
type PrivatePeerBlockExchange struct {
	store      PrivateBlockExchangeStore
	host       host.Host
	routing    routing.ContentRouting
	authorizer BlockAccessAuthorizer
}

func NewPrivatePeerBlockExchange(store PrivateBlockExchangeStore, h host.Host, contentRouting routing.ContentRouting, authorizer BlockAccessAuthorizer) (*PrivatePeerBlockExchange, error) {
	if store == nil || h == nil || contentRouting == nil || authorizer == nil {
		return nil, ErrInvalidConfig
	}
	exchange := &PrivatePeerBlockExchange{store: store, host: h, routing: contentRouting, authorizer: authorizer}
	h.SetStreamHandler(privateBlockExchangeProtocol, exchange.handlePrivateBlockRequest)
	return exchange, nil
}

// ProvidePrivateBlock announces a CID only after confirming that it is stored
// with private RootCID/namespace metadata.
func (x *PrivatePeerBlockExchange) ProvidePrivateBlock(ctx context.Context, contentCID string) error {
	if _, err := x.store.PrivateBlockMetadata(ctx, contentCID); err != nil {
		return err
	}
	decoded, err := decodeRawCID(contentCID)
	if err != nil {
		return err
	}
	return x.routing.Provide(ctx, decoded, true)
}

// FetchPrivateBlock fetches ciphertext using a signed capability and persists
// its private scope marker atomically. The returned bytes remain ciphertext.
func (x *PrivatePeerBlockExchange) FetchPrivateBlock(ctx context.Context, root RootCID, namespace, contentCID string, capability []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if root == "" || namespace == "" || len(capability) == 0 || len(capability) > maxCapabilityTokenSize {
		return nil, ErrInvalidCapability
	}
	if metadata, err := x.store.PrivateBlockMetadata(ctx, contentCID); err == nil {
		if metadata.RootCID != root || metadata.Namespace != namespace {
			return nil, ErrPrivateContentAccessDenied
		}
		if err := x.authorizer.AuthorizeBlock(ctx, x.host.ID(), root, namespace, contentCID, capability); err != nil {
			return nil, err
		}
		return x.store.GetBlock(ctx, contentCID)
	} else if !errors.Is(err, datastore.ErrNotFound) {
		return nil, err
	}
	decoded, err := decodeRawCID(contentCID)
	if err != nil {
		return nil, err
	}
	request := privateBlockRequest{RootCID: root, Namespace: namespace, ContentCID: contentCID, Capability: append([]byte(nil), capability...)}
	lookupCtx, cancelLookup := context.WithCancel(ctx)
	defer cancelLookup()
	providers := x.routing.FindProvidersAsync(lookupCtx, decoded, 0)
	var lastErr error
	for {
		select {
		case <-lookupCtx.Done():
			return nil, lookupCtx.Err()
		case provider, ok := <-providers:
			if !ok {
				if lastErr != nil {
					return nil, lastErr
				}
				return nil, datastore.ErrNotFound
			}
			if provider.ID == "" || provider.ID == x.host.ID() {
				continue
			}
			content, fetchErr := x.fetchPrivateFromPeer(lookupCtx, provider, request)
			if fetchErr != nil {
				lastErr = fetchErr
				continue
			}
			storedCID, putErr := x.store.PutPrivateBlock(lookupCtx, root, namespace, content)
			if putErr != nil {
				return nil, putErr
			}
			if storedCID != contentCID {
				return nil, fmt.Errorf("%w: fetched private block CID mismatch", ErrCorruptRecord)
			}
			return content, nil
		}
	}
}

func (x *PrivatePeerBlockExchange) handlePrivateBlockRequest(stream network.Stream) {
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(exchangeTimeout))
	var size uint32
	if err := binary.Read(stream, binary.BigEndian, &size); err != nil || size == 0 || size > maxPrivateBlockRequestSize {
		_ = writeExchangeError(stream)
		return
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(stream, payload); err != nil {
		_ = writeExchangeError(stream)
		return
	}
	var request privateBlockRequest
	if err := json.Unmarshal(payload, &request); err != nil {
		_ = writeExchangeError(stream)
		return
	}
	if request.RootCID == "" || request.Namespace == "" || len(request.Capability) == 0 || len(request.Capability) > maxCapabilityTokenSize {
		_ = writeExchangeError(stream)
		return
	}
	if _, err := decodeRawCID(request.ContentCID); err != nil {
		_ = writeExchangeError(stream)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), exchangeTimeout)
	defer cancel()
	metadata, err := x.store.PrivateBlockMetadata(ctx, request.ContentCID)
	if err != nil || metadata.RootCID != request.RootCID || metadata.Namespace != request.Namespace {
		_ = writeExchangeError(stream)
		return
	}
	if err := x.authorizer.AuthorizeBlock(ctx, stream.Conn().RemotePeer(), request.RootCID, request.Namespace, request.ContentCID, request.Capability); err != nil {
		_ = writeExchangeError(stream)
		return
	}
	content, err := x.store.GetBlock(ctx, request.ContentCID)
	if err != nil || len(content) > maxExchangeBlockSize {
		_ = writeExchangeError(stream)
		return
	}
	_ = writeExchangeBlock(stream, content)
}

func (x *PrivatePeerBlockExchange) fetchPrivateFromPeer(ctx context.Context, provider peer.AddrInfo, request privateBlockRequest) ([]byte, error) {
	connectCtx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	if err := x.host.Connect(connectCtx, provider); err != nil {
		return nil, fmt.Errorf("per: connect to private block provider %s: %w", provider.ID, err)
	}
	stream, err := x.host.NewStream(connectCtx, provider.ID, privateBlockExchangeProtocol)
	if err != nil {
		return nil, fmt.Errorf("per: open private block exchange stream: %w", err)
	}
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(exchangeTimeout))
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	if len(payload) == 0 || len(payload) > maxPrivateBlockRequestSize {
		return nil, ErrInvalidCapability
	}
	if err := binary.Write(stream, binary.BigEndian, uint32(len(payload))); err != nil {
		return nil, err
	}
	if _, err := stream.Write(payload); err != nil {
		return nil, err
	}
	status := []byte{0}
	if _, err := io.ReadFull(stream, status); err != nil {
		return nil, err
	}
	if status[0] != 0 {
		return nil, ErrPrivateContentAccessDenied
	}
	var size uint32
	if err := binary.Read(stream, binary.BigEndian, &size); err != nil {
		return nil, err
	}
	if size == 0 || size > maxExchangeBlockSize {
		return nil, fmt.Errorf("%w: invalid private block size %d", ErrCorruptRecord, size)
	}
	content := make([]byte, size)
	if _, err := io.ReadFull(stream, content); err != nil {
		return nil, err
	}
	actualCID, err := ContentCID(content)
	if err != nil || actualCID != request.ContentCID {
		return nil, fmt.Errorf("%w: private peer returned content that does not match %s", ErrCorruptRecord, request.ContentCID)
	}
	return content, nil
}

var _ BlockAccessAuthorizer = (*SignedCapabilityAuthorizer)(nil)
