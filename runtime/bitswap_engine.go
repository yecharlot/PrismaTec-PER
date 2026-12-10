package per

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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
	host       host.Host
	store      *IPFSStore
	sem        chan struct{}
	requestSem chan struct{}
	scheduler  *bitswapOutboundScheduler
	ctx        context.Context
	cancel     context.CancelFunc
	mu         sync.Mutex
	closed     bool
	active     map[network.Stream]struct{}
	pending    map[peer.ID]map[string][]chan BitswapWireMessage
	wg         sync.WaitGroup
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
	engine := &NativeBitswapEngine{
		host: h, store: store,
		sem: make(chan struct{}, maxConcurrent), requestSem: make(chan struct{}, maxConcurrent),
		ctx: ctx, cancel: cancel, active: make(map[network.Stream]struct{}),
		pending: make(map[peer.ID]map[string][]chan BitswapWireMessage),
	}
	scheduler, err := newBitswapOutboundScheduler(ctx, engine.sendMessageDirect, maxConcurrent, maxConcurrent*8)
	if err != nil {
		cancel()
		return nil, err
	}
	engine.scheduler = scheduler
	return engine, nil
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
	if e.scheduler == nil {
		return ErrInvalidConfig
	}
	if err := e.scheduler.Start(); err != nil {
		return err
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
	if e.scheduler != nil {
		_ = e.scheduler.Close()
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
	select {
	case e.requestSem <- struct{}{}:
		defer func() { <-e.requestSem }()
	case <-opCtx.Done():
		return nil, opCtx.Err()
	}

	responseCh := make(chan BitswapWireMessage, 4)
	if err := e.registerPending(id, contentCID, responseCh); err != nil {
		return nil, err
	}
	defer e.unregisterPending(id, contentCID, responseCh)

	request := BitswapWireMessage{Wantlist: &BitswapWantlist{Entries: []BitswapWantEntry{{
		CID: decoded.Bytes(), Priority: 1, WantType: BitswapWantBlock, SendDontHave: true,
	}}}}
	if err := e.sendMessage(opCtx, id, request); err != nil {
		return nil, err
	}

	for {
		select {
		case <-opCtx.Done():
			return nil, opCtx.Err()
		case response := <-responseCh:
			mismatchedPayload := false
			receivedCID := ""
			for _, payload := range response.Payload {
				if !bytes.Equal(payload.CIDPrefix, decoded.Prefix().Bytes()) {
					continue
				}
				actual, cidErr := ContentCID(payload.Data)
				if cidErr == nil && actual == contentCID {
					return append([]byte(nil), payload.Data...), nil
				}
				mismatchedPayload = true
				if cidErr == nil {
					receivedCID = actual
				} else {
					receivedCID = "<invalid>"
				}
			}
			if mismatchedPayload {
				return nil, fmt.Errorf("per: Bitswap block CID mismatch: requested %s, received %s", contentCID, receivedCID)
			}
			for _, presence := range response.Presences {
				if bytes.Equal(presence.CID, decoded.Bytes()) && presence.Type == BitswapDontHave {
					return nil, errors.New("per: Bitswap peer does not have requested block")
				}
			}
		}
	}
}

func (e *NativeBitswapEngine) registerPending(id peer.ID, contentCID string, response chan BitswapWireMessage) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidConfig
	}
	if e.pending[id] == nil {
		e.pending[id] = make(map[string][]chan BitswapWireMessage)
	}
	e.pending[id][contentCID] = append(e.pending[id][contentCID], response)
	return nil
}

func (e *NativeBitswapEngine) unregisterPending(id peer.ID, contentCID string, response chan BitswapWireMessage) {
	e.mu.Lock()
	defer e.mu.Unlock()
	byCID := e.pending[id]
	waiters := byCID[contentCID]
	for i, waiter := range waiters {
		if waiter == response {
			waiters = append(waiters[:i], waiters[i+1:]...)
			break
		}
	}
	if len(waiters) == 0 {
		delete(byCID, contentCID)
	} else {
		byCID[contentCID] = waiters
	}
	if len(byCID) == 0 {
		delete(e.pending, id)
	}
}

func (e *NativeBitswapEngine) deliverResponse(id peer.ID, message BitswapWireMessage) {
	e.mu.Lock()
	var waiters []chan BitswapWireMessage
	seen := make(map[chan BitswapWireMessage]struct{})
	addWaiters := func(contentCID string) {
		for _, waiter := range e.pending[id][contentCID] {
			if _, exists := seen[waiter]; exists {
				continue
			}
			seen[waiter] = struct{}{}
			waiters = append(waiters, waiter)
		}
	}

	for _, payload := range message.Payload {
		actualCID, err := ContentCID(payload.Data)
		if err == nil && len(e.pending[id][actualCID]) > 0 {
			// Prefer an exact CID match when the payload can be identified.
			addWaiters(actualCID)
			continue
		}
		// Bitswap block payloads carry a CID prefix, not the full CID. If
		// the bytes hash to no pending CID, route the payload to pending
		// requests with the same prefix so GetBlock can reject a mismatch
		// instead of silently timing out.
		for pendingCID := range e.pending[id] {
			decoded, decodeErr := cid.Decode(pendingCID)
			if decodeErr == nil && bytes.Equal(decoded.Prefix().Bytes(), payload.CIDPrefix) {
				addWaiters(pendingCID)
			}
		}
	}
	for _, presence := range message.Presences {
		if requested, err := cid.Cast(presence.CID); err == nil {
			addWaiters(requested.String())
		}
	}
	e.mu.Unlock()

	for _, waiter := range waiters {
		select {
		case waiter <- message:
		default:
		}
	}
}

func (e *NativeBitswapEngine) sendMessage(ctx context.Context, id peer.ID, message BitswapWireMessage) error {
	if e == nil || ctx == nil || id == "" {
		return ErrInvalidConfig
	}
	e.mu.Lock()
	if e.closed || e.scheduler == nil {
		e.mu.Unlock()
		return ErrInvalidConfig
	}
	e.wg.Add(1)
	e.mu.Unlock()
	defer e.wg.Done()
	return e.scheduler.Submit(ctx, id, message)
}

// sendMessageDirect is invoked only by the bounded outbound scheduler. The
// scheduler owns worker concurrency and peer fairness; this method owns the
// short-lived libp2p stream lifecycle and wire write.
func (e *NativeBitswapEngine) sendMessageDirect(ctx context.Context, id peer.ID, message BitswapWireMessage) error {
	if e == nil || ctx == nil || id == "" {
		return ErrInvalidConfig
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return ErrInvalidConfig
	}
	e.mu.Unlock()

	opCtx, cancel := context.WithTimeout(ctx, bitswapStreamTimeout)
	stopEngineCancel := context.AfterFunc(e.ctx, cancel)
	defer func() {
		stopEngineCancel()
		cancel()
	}()
	select {
	case e.sem <- struct{}{}:
		defer func() { <-e.sem }()
	case <-opCtx.Done():
		return opCtx.Err()
	}
	stream, err := e.host.NewStream(opCtx, id, protocol.ID(bitswapProtocolV12))
	if err != nil {
		return err
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		_ = stream.Reset()
		return ErrInvalidConfig
	}
	e.active[stream] = struct{}{}
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.active, stream)
		e.mu.Unlock()
		_ = stream.Close()
	}()
	if err := stream.SetDeadline(time.Now().Add(bitswapStreamTimeout)); err != nil {
		return err
	}
	if err := WriteBitswapFrame(stream, message); err != nil {
		_ = stream.Reset()
		return err
	}
	// Bitswap messages are sent on short-lived, unidirectional streams. The
	// response arrives on a separate stream and is dispatched by handleStream.
	return stream.Close()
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
	case <-e.ctx.Done():
		_ = stream.Reset()
		return
	case <-time.After(bitswapStreamTimeout):
		_ = stream.Reset()
		return
	}
	heldSlot := true
	defer func() {
		if heldSlot {
			<-e.sem
		}
	}()
	reader := bufio.NewReader(stream)
	remote := stream.Conn().RemotePeer()
	for {
		_ = stream.SetDeadline(time.Now().Add(bitswapStreamTimeout))
		message, err := ReadBitswapFrame(reader, reader)
		if err != nil {
			if !errors.Is(err, io.EOF) && e.ctx.Err() == nil {
				_ = stream.Reset()
			}
			return
		}
		if len(message.Payload) > 0 || len(message.Presences) > 0 {
			e.deliverResponse(remote, message)
		}
		if message.Wantlist == nil {
			continue
		}
		opCtx, cancel := context.WithTimeout(e.ctx, bitswapStreamTimeout)
		response := BitswapWireMessage{}
		for _, want := range message.Wantlist.Entries {
			if want.Cancel {
				continue
			}
			requested, decodeErr := cid.Cast(want.CID)
			if decodeErr != nil || requested.Version() != 1 || requested.Prefix().Codec != cid.Raw {
				continue
			}
			content, getErr := e.store.GetPublicBlock(opCtx, requested.String())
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
			cancel()
			continue
		}
		// Avoid holding an inbound slot while opening the outbound response
		// stream. The same semaphore bounds both directions without deadlock.
		<-e.sem
		heldSlot = false
		sendErr := e.sendMessage(opCtx, remote, response)
		cancel()
		if sendErr != nil {
			return
		}
		select {
		case e.sem <- struct{}{}:
			heldSlot = true
		case <-e.ctx.Done():
			return
		}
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
