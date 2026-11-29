package conntracker

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestAcquireReleaseAndMaxPerIP(t *testing.T) {
	tracker := New(2)
	ip := "192.0.2.10"

	if !tracker.Acquire(ip) {
		t.Fatal("first acquisition failed")
	}
	if !tracker.Acquire(ip) {
		t.Fatal("second acquisition failed")
	}
	if tracker.Acquire(ip) {
		t.Fatal("acquisition above max must fail")
	}

	tracker.Release(ip)
	if !tracker.Acquire(ip) {
		t.Fatal("acquisition after release must succeed")
	}
}

func TestAcquireIsPerIP(t *testing.T) {
	tracker := New(1)

	if !tracker.Acquire("192.0.2.10") {
		t.Fatal("first IP acquisition failed")
	}
	if tracker.Acquire("192.0.2.10") {
		t.Fatal("second acquisition for the same IP succeeded")
	}
	if !tracker.Acquire("192.0.2.11") {
		t.Fatal("different IP was blocked")
	}
}

func TestReleaseWithoutAcquireDoesNotUnderflow(t *testing.T) {
	tracker := New(1)
	ip := "192.0.2.10"

	tracker.Release(ip)
	if !tracker.Acquire(ip) {
		t.Fatal("tracker is stuck after release without acquire")
	}
}

func TestAcquireConcurrentRespectsLimit(t *testing.T) {
	const (
		maxPerIP   = 10
		goroutines = 100
	)
	tracker := New(maxPerIP)
	ip := "192.0.2.10"

	var acquired atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if tracker.Acquire(ip) {
				acquired.Add(1)
			}
		}()
	}
	wg.Wait()

	if got := acquired.Load(); got != maxPerIP {
		t.Fatalf("acquired = %d, want %d", got, maxPerIP)
	}

	for i := 0; i < maxPerIP; i++ {
		tracker.Release(ip)
	}
	if !tracker.Acquire(ip) {
		t.Fatal("acquisition after concurrent releases failed")
	}
}
