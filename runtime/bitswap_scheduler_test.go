package per

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

func schedulerTestMessage(priority int32) BitswapWireMessage {
	return BitswapWireMessage{Wantlist: &BitswapWantlist{Entries: []BitswapWantEntry{{
		Priority: priority, WantType: BitswapWantBlock,
	}}}}
}

func waitForSchedulerQueue(t *testing.T, scheduler *bitswapOutboundScheduler, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		scheduler.mu.Lock()
		got := scheduler.queued
		scheduler.mu.Unlock()
		if got == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	scheduler.mu.Lock()
	got := scheduler.queued
	scheduler.mu.Unlock()
	t.Fatalf("scheduler queued items = %d, want %d", got, want)
}

func TestBitswapSchedulerPrioritizesPerPeerAndRotatesPeersFairly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	type dispatched struct {
		peer     peer.ID
		priority int32
	}
	var mu sync.Mutex
	var order []dispatched
	scheduler, err := newBitswapOutboundScheduler(ctx, func(_ context.Context, id peer.ID, message BitswapWireMessage) error {
		mu.Lock()
		order = append(order, dispatched{peer: id, priority: bitswapMessagePriority(message)})
		first := len(order) == 1
		mu.Unlock()
		if first {
			close(started)
			<-release
		}
		return nil
	}, 1, 8)
	if err != nil {
		t.Fatal(err)
	}
	if err := scheduler.Start(); err != nil {
		t.Fatal(err)
	}
	defer scheduler.Close()

	done := make(chan error, 4)
	go func() { done <- scheduler.Submit(ctx, peer.ID("peer-a"), schedulerTestMessage(1)) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("first scheduled message did not start")
	}
	go func() { done <- scheduler.Submit(ctx, peer.ID("peer-a"), schedulerTestMessage(1)) }()
	waitForSchedulerQueue(t, scheduler, 1)
	go func() { done <- scheduler.Submit(ctx, peer.ID("peer-a"), schedulerTestMessage(9)) }()
	waitForSchedulerQueue(t, scheduler, 2)
	go func() { done <- scheduler.Submit(ctx, peer.ID("peer-b"), schedulerTestMessage(1)) }()
	waitForSchedulerQueue(t, scheduler, 3)
	close(release)

	for i := 0; i < 4; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("scheduled messages did not drain")
		}
	}
	mu.Lock()
	got := append([]dispatched(nil), order...)
	mu.Unlock()
	want := []dispatched{
		{peer: peer.ID("peer-a"), priority: 1},
		{peer: peer.ID("peer-a"), priority: 9},
		{peer: peer.ID("peer-b"), priority: 1},
		{peer: peer.ID("peer-a"), priority: 1},
	}
	if len(got) != len(want) {
		t.Fatalf("dispatch count = %d, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("dispatch[%d] = %+v, want %+v; full order: %+v", i, got[i], want[i], got)
		}
	}
}

func TestBitswapSchedulerBoundsQueueAndRemovesCanceledWork(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	scheduler, err := newBitswapOutboundScheduler(ctx, func(context.Context, peer.ID, BitswapWireMessage) error {
		close(started)
		<-release
		return nil
	}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := scheduler.Start(); err != nil {
		t.Fatal(err)
	}
	defer scheduler.Close()

	firstDone := make(chan error, 1)
	go func() { firstDone <- scheduler.Submit(ctx, peer.ID("peer-a"), schedulerTestMessage(1)) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("first scheduled message did not start")
	}

	queuedCtx, queuedCancel := context.WithCancel(ctx)
	queuedDone := make(chan error, 1)
	go func() { queuedDone <- scheduler.Submit(queuedCtx, peer.ID("peer-b"), schedulerTestMessage(1)) }()
	waitForSchedulerQueue(t, scheduler, 1)
	if err := scheduler.Submit(ctx, peer.ID("peer-c"), schedulerTestMessage(1)); err != ErrCommunicationQueueFull {
		t.Fatalf("queue-full error = %v, want ErrCommunicationQueueFull", err)
	}
	queuedCancel()
	select {
	case err := <-queuedDone:
		if err != context.Canceled {
			t.Fatalf("canceled queued submission error = %v, want context.Canceled", err)
		}
	case <-ctx.Done():
		t.Fatal("canceled queued submission did not return")
	}
	waitForSchedulerQueue(t, scheduler, 0)
	close(release)
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("active scheduled message did not finish")
	}
}


// BenchmarkBitswapOutboundSchedulerSubmit measures bounded queue dispatch
// overhead with a live worker and a no-op transport. It intentionally excludes
// libp2p stream setup, encoding, and network transfer.
func BenchmarkBitswapOutboundSchedulerSubmit(b *testing.B) {
	scheduler, err := newBitswapOutboundScheduler(context.Background(), func(context.Context, peer.ID, BitswapWireMessage) error {
		return nil
	}, 4, 32)
	if err != nil {
		b.Fatal(err)
	}
	if err := scheduler.Start(); err != nil {
		b.Fatal(err)
	}
	defer scheduler.Close()

	ctx := context.Background()
	message := schedulerTestMessage(1)
	id := peer.ID("benchmark-peer")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := scheduler.Submit(ctx, id, message); err != nil {
			b.Fatal(err)
		}
	}
}
