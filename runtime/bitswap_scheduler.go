package per

import (
	"context"
	"sync"

	"github.com/libp2p/go-libp2p/core/peer"
)

// bitswapOutboundScheduler bounds outbound work and applies peer round-robin
// fairness. Within each peer, higher-priority wantlist entries are dispatched
// first while equal-priority messages retain FIFO order.
type bitswapOutboundScheduler struct {
	ctx       context.Context
	cancel    context.CancelFunc
	send      func(context.Context, peer.ID, BitswapWireMessage) error
	workers   int
	maxQueue  int
	wake      chan struct{}

	mu      sync.Mutex
	queues  map[peer.ID][]*bitswapScheduledMessage
	peers   []peer.ID
	queued  int
	started bool
	closed  bool
	wg      sync.WaitGroup
}

type bitswapScheduledMessage struct {
	ctx      context.Context
	peer     peer.ID
	message  BitswapWireMessage
	priority int32
	result   chan error
}

func newBitswapOutboundScheduler(
	parent context.Context,
	send func(context.Context, peer.ID, BitswapWireMessage) error,
	workers, maxQueue int,
) (*bitswapOutboundScheduler, error) {
	if parent == nil || send == nil || workers <= 0 || maxQueue <= 0 {
		return nil, ErrInvalidConfig
	}
	if workers > bitswapMaxConcurrentStreams {
		workers = bitswapMaxConcurrentStreams
	}
	if maxQueue > 256 {
		maxQueue = 256
	}
	ctx, cancel := context.WithCancel(parent)
	return &bitswapOutboundScheduler{
		ctx: ctx, cancel: cancel, send: send,
		workers: workers, maxQueue: maxQueue, wake: make(chan struct{}, 1),
		queues: make(map[peer.ID][]*bitswapScheduledMessage),
	}, nil
}

func (s *bitswapOutboundScheduler) Start() error {
	if s == nil {
		return ErrInvalidConfig
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrInvalidConfig
	}
	if s.started {
		return nil
	}
	s.started = true
	for i := 0; i < s.workers; i++ {
		s.wg.Add(1)
		go s.worker()
	}
	return nil
}

func (s *bitswapOutboundScheduler) Submit(ctx context.Context, id peer.ID, message BitswapWireMessage) error {
	if s == nil || ctx == nil || id == "" {
		return ErrInvalidConfig
	}
	item := &bitswapScheduledMessage{
		ctx: ctx, peer: id, message: message,
		priority: bitswapMessagePriority(message),
		result: make(chan error, 1),
	}
	s.mu.Lock()
	if s.closed || !s.started {
		s.mu.Unlock()
		return ErrInvalidConfig
	}
	if s.queued >= s.maxQueue {
		s.mu.Unlock()
		return ErrCommunicationQueueFull
	}
	if len(s.queues[id]) == 0 {
		s.peers = append(s.peers, id)
	}
	s.queues[id] = append(s.queues[id], item)
	s.queued++
	s.mu.Unlock()
	s.signal()

	select {
	case err := <-item.result:
		return err
	case <-ctx.Done():
		s.remove(item)
		return ctx.Err()
	case <-s.ctx.Done():
		s.remove(item)
		return ErrInvalidConfig
	}
}

func (s *bitswapOutboundScheduler) worker() {
	defer s.wg.Done()
	for {
		item, ok := s.next()
		if !ok {
			return
		}
		opCtx, cancel := context.WithCancel(item.ctx)
		stop := context.AfterFunc(s.ctx, cancel)
		err := opCtx.Err()
		if err == nil {
			err = s.send(opCtx, item.peer, item.message)
		}
		stop()
		cancel()
		item.result <- err
	}
}

func (s *bitswapOutboundScheduler) next() (*bitswapScheduledMessage, bool) {
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, false
		}
		if len(s.peers) > 0 {
			id := s.peers[0]
			s.peers = s.peers[1:]
			queue := s.queues[id]
			index := highestPriorityMessage(queue)
			item := queue[index]
			queue = append(queue[:index], queue[index+1:]...)
			s.queued--
			if len(queue) == 0 {
				delete(s.queues, id)
			} else {
				s.queues[id] = queue
				s.peers = append(s.peers, id)
			}
			s.mu.Unlock()
			return item, true
		}
		s.mu.Unlock()
		select {
		case <-s.wake:
		case <-s.ctx.Done():
			return nil, false
		}
	}
}

func (s *bitswapOutboundScheduler) remove(target *bitswapScheduledMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	queue := s.queues[target.peer]
	for index, item := range queue {
		if item != target {
			continue
		}
		queue = append(queue[:index], queue[index+1:]...)
		s.queued--
		if len(queue) == 0 {
			delete(s.queues, target.peer)
			for i, id := range s.peers {
				if id == target.peer {
					s.peers = append(s.peers[:i], s.peers[i+1:]...)
					break
				}
			}
		} else {
			s.queues[target.peer] = queue
		}
		return
	}
}

func (s *bitswapOutboundScheduler) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		s.wg.Wait()
		return nil
	}
	s.closed = true
	pending := make([]*bitswapScheduledMessage, 0, s.queued)
	for _, queue := range s.queues {
		pending = append(pending, queue...)
	}
	s.queues = make(map[peer.ID][]*bitswapScheduledMessage)
	s.peers = nil
	s.queued = 0
	s.cancel()
	s.mu.Unlock()
	for _, item := range pending {
		item.result <- ErrInvalidConfig
	}
	s.signal()
	s.wg.Wait()
	return nil
}

func (s *bitswapOutboundScheduler) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func highestPriorityMessage(queue []*bitswapScheduledMessage) int {
	best := 0
	for i := 1; i < len(queue); i++ {
		if queue[i].priority > queue[best].priority {
			best = i
		}
	}
	return best
}

func bitswapMessagePriority(message BitswapWireMessage) int32 {
	var priority int32
	if message.Wantlist == nil {
		return priority
	}
	for _, entry := range message.Wantlist.Entries {
		if !entry.Cancel && entry.Priority > priority {
			priority = entry.Priority
		}
	}
	return priority
}
