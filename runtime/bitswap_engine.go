package per

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	cid "github.com/ipfs/go-cid"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
)

const (
	bitswapStreamTimeout        = 20 * time.Second
	bitswapMaxConcurrentStreams = 32
)

// NativeBitswapEngine serves and retrieves public PER raw/SHA-256 blocks over
// the standard Bitswap 1.2.0 stream protocol. The caller owns the shared host
// and IPFSStore; closing this engine never closes either resource.
type NativeBitswapEngine struct {
	host   host.Host
	store  *IPFSStore
	sem    chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	closed bool
	active map[network.Stream]struct{}
	wg     sync.WaitGroup
}

func NewNativeBitswapEngine(h host.Host, store *IPFSStore, maxConcurrent int) (*NativeBitswapEngine, error) {
	if h == nil || store == nil {
		return nil, ErrInvalidConfig
	}
	if maxConcurrent <= 0 {
		maxConcurrent = bitswapMaxConcurrentStreams
	}
	if maxConcurrent > bitswapMaxConcurrentStreams {
		maxConcurrent = bitswapMaxConcurrentStreams
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &NativeBitswapEngine{host: h, store: store, sem: make(chan struct{}, maxConcurrent), ctx: ctx, cancel: cancel, active: make(map[network.Stream]struct{})}, nil
}

// Start registers the standard Bitswap 1.2.0 handler on the caller-owned host.
func (e *NativeBitswapEngine) Start() error {
	if e == nil || e.host == nil || e.store == nil {
		return ErrInvalidConfig
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidConfig
	}
	e.host.SetStreamHandler(protocol.ID(bitswapProtocolV12), e.handleStream)
	return nil
}

// Close stops accepting new sessions and waits for active handlers. The host
// and durable store remain caller-owned and must be closed after this returns.
func (e *NativeBitswapEngine) Close() error {
	if e == nil || e.host == nil {
		return nil
	}
	e.mu.Lock()
	if !e.closed {
		e.closed = true
		e.cancel()
		e.host.RemoveStreamHandler(protocol.ID(bitswapProtocolV12))
	}
	streams := make([]network.Stream, 0, len(e.active))
	for stream := range e.active {
		streams = append(streams, stream)
	}
	e.mu.Unlock()
	for _, stream := range streams {
		_ = stream.Reset()
	}
	e.wg.Wait()
	return nil
}

// GetBlock requests one public raw/SHA-256 CID from a connected Bitswap peer.
// The response is checked against both the CID prefix and the complete CID
// before bytes are returned to the caller.
func (e *NativeBitswapEngine) GetBlock(ctx context.Context, id peer.ID, contentCID string) ([]byte, error) {
	if e == nil || e.host == nil || ctx == nil || id == "" || contentCID == "" {
		return nil, ErrInvalidConfig
	}
	decoded, err := cid.Decode(contentCID)
	if err != nil || decoded.Version() != 1 || decoded.Prefix().Codec != cid.Raw {
		return nil, fmt.Errorf("%w: unsupported Bitswap CID", ErrInvalidConfig)
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, ErrInvalidConfig
	}
	e.wg.Add(1)
	e.mu.Unlock()
	defer e.wg.Done()

	opCtx, cancel := context.WithTimeout(ctx, bitswapStreamTimeout)
	stopEngineCancel := context.AfterFunc(e.ctx, cancel)
	defer func() {
		stopEngineCancel()
		cancel()
	}()
	// The same bounded semaphore governs inbound and outbound streams. This
	// prevents concurrent CID fetches from multiplying resource use without
	// limit across callers.
	select {
	case e.sem <- struct{}{}:
		defer func() { <-e.sem }()
	case <-opCtx.Done():
		return nil, opCtx.Err()
	}
	stream, err := e.host.NewStream(opCtx, id, protocol.ID(bitswapProtocolV12))
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		_ = stream.Reset()
		return nil, ErrInvalidConfig
	}
	e.active[stream] = struct{}{}
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.active, stream)
		e.mu.Unlock()
		_ = stream.Close()
	}()
	_ = stream.SetDeadline(time.Now().Add(bitswapStreamTimeout))
	request := BitswapWireMessage{Wantlist: &BitswapWantlist{Entries: []BitswapWantEntry{{
		CID: decoded.Bytes(), Priority: 1, WantType: BitswapWantBlock, SendDontHave: true,
	}}}}
	if err := WriteBitswapFrame(stream, request); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(stream)
	response, err := ReadBitswapFrame(reader, reader)
	if err != nil {
		return nil, err
	}
	for _, payload := range response.Payload {
		if !bytes.Equal(payload.CIDPrefix, decoded.Prefix().Bytes()) {
			continue
		}
		actual, cidErr := ContentCID(payload.Data)
		if cidErr == nil && actual == contentCID {
			return append([]byte(nil), payload.Data...), nil
		}
	}
	for _, presence := range response.Presences {
		if bytes.Equal(presence.CID, decoded.Bytes()) && presence.Type == BitswapDontHave {
			return nil, errors.New("per: Bitswap peer does not have requested block")
		}
	}
	return nil, ErrCorruptRecord
}

func (e *NativeBitswapEngine) handleStream(stream network.Stream) {
	if stream == nil {
		return
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		_ = stream.Reset()
		return
	}
	e.wg.Add(1)
	e.active[stream] = struct{}{}
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.active, stream)
		e.mu.Unlock()
		e.wg.Done()
	}()
	select {
	case e.sem <- struct{}{}:
		defer func() { <-e.sem }()
	case <-time.After(bitswapStreamTimeout):
		_ = stream.Reset()
		return
	}
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(bitswapStreamTimeout))
	reader := bufio.NewReader(stream)
	message, err := ReadBitswapFrame(reader, reader)
	if err != nil || message.Wantlist == nil {
		_ = stream.Reset()
		return
	}
	response := BitswapWireMessage{}
	ctx, cancel := context.WithTimeout(context.Background(), bitswapStreamTimeout)
	defer cancel()
	for _, want := range message.Wantlist.Entries {
		if want.Cancel {
			continue
		}
		requested, decodeErr := cid.Cast(want.CID)
		if decodeErr != nil || requested.Version() != 1 || requested.Prefix().Codec != cid.Raw {
			continue
		}
		content, getErr := e.store.GetPublicBlock(ctx, requested.String())
		if errors.Is(getErr, ErrPrivateBlockRequired) {
			// Never reveal private content, including through HAVE/DONT_HAVE.
			continue
		}
		if getErr != nil {
			if want.SendDontHave {
				response.Presences = append(response.Presences, BitswapBlockPresence{CID: want.CID, Type: BitswapDontHave})
			}
			continue
		}
		if want.WantType == BitswapWantHave {
			response.Presences = append(response.Presences, BitswapBlockPresence{CID: want.CID, Type: BitswapHave})
			continue
		}
		response.Payload = append(response.Payload, BitswapBlockPayload{
			CIDPrefix: requested.Prefix().Bytes(),
			Data:      content,
		})
	}
	if len(response.Payload) == 0 && len(response.Presences) == 0 {
		return
	}
	if err := WriteBitswapFrame(stream, response); err != nil {
		_ = stream.Reset()
	}
}

// NativeBitswapFetcher adapts the native engine to AdaptivePublicBlockFetcher.
// Provider selection is refreshed per CID; stale or unverified capability
// snapshots never authorize a public transfer.
type NativeBitswapFetcher struct {
	engine *NativeBitswapEngine
	probe  func(context.Context, string) (CommunicationCapabilities, error)
}

func NewNativeBitswapFetcher(
	engine *NativeBitswapEngine,
	probe func(context.Context, string) (CommunicationCapabilities, error),
) (*NativeBitswapFetcher, error) {
	if engine == nil || probe == nil {
		return nil, ErrInvalidConfig
	}
	return &NativeBitswapFetcher{engine: engine, probe: probe}, nil
}

func (f *NativeBitswapFetcher) GetBlock(ctx context.Context, contentCID string) ([]byte, error) {
	if f == nil || f.engine == nil || f.probe == nil || ctx == nil {
		return nil, ErrInvalidConfig
	}
	capabilities, err := f.probe(ctx, contentCID)
	if err != nil {
		return nil, err
	}
	if capabilities.ContentCID != contentCID {
		return nil, ErrInvalidConfig
	}
	capabilities = enableNativeBitswapCapability(capabilities)
	if err := ValidateCommunicationCapabilities(capabilities); err != nil {
		return nil, err
	}
	if SelectCommunicationTransport(capabilities, false, false) != TransportBitswap {
		return nil, errors.New("per: no reachable Bitswap provider for requested CID")
	}
	providers := capabilities.BitswapProviders
	if len(providers) > defaultCommunicationMaxProviders {
		providers = providers[:defaultCommunicationMaxProviders]
	}
	if len(providers) == 0 {
		return nil, errors.New("per: no Bitswap provider available")
	}

	fetchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	type fetchResult struct {
		content []byte
		err     error
	}
	results := make(chan fetchResult, len(providers))
	var workers sync.WaitGroup
	for _, provider := range providers {
		provider := provider
		workers.Add(1)
		go func() {
			defer workers.Done()
			content, fetchErr := f.engine.GetBlock(fetchCtx, provider, contentCID)
			results <- fetchResult{content: content, err: fetchErr}
		}()
	}
	go func() {
		workers.Wait()
		close(results)
	}()

	var lastErr error
	for result := range results {
		if result.err == nil {
			cancel()
			return result.content, nil
		}
		lastErr = result.err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if lastErr == nil {
		lastErr = errors.New("per: no Bitswap provider available")
	}
	return nil, lastErr
}

// enableNativeBitswapCapability marks the first-party engine as available only
// when the fresh probe found at least one reachable peer that negotiated the
// exact wire protocol implemented by this engine.
func enableNativeBitswapCapability(capabilities CommunicationCapabilities) CommunicationCapabilities {
	capabilities.BitswapEngineReady = true
	capabilities.PublicBitswapAvailable = len(capabilities.BitswapProviders) > 0
	return capabilities
}
