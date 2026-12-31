// Copyright IBM Corp. 2020, 2026
// SPDX-License-Identifier: MPL-2.0

package tf6server

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func TestServerStoppableContext(t *testing.T) {
	t.Parallel()

	s, ok := New("registry.terraform.io/hashicorp/test", nil).(*server)
	if !ok {
		t.Fatalf("expected *server")
	}

	ctx1, cancel1 := s.stoppableContext(context.Background())
	defer cancel1()

	ctx2, cancel2 := s.stoppableContext(context.Background())
	cancel2()

	if ctx2.Err() == nil {
		t.Fatalf("expected ctx2 to be canceled after calling cancel2")
	}
	if ctx1.Err() != nil {
		t.Fatalf("expected ctx1 to still be active before stop, got: %s", ctx1.Err())
	}

	s.stop()

	<-ctx1.Done()

	ctx3, cancel3 := s.stoppableContext(context.Background())
	defer cancel3()

	if ctx3.Err() != nil {
		t.Fatalf("expected new context after stop to be active, got: %s", ctx3.Err())
	}
}

// TestServerStoppableContextNoGoroutineLeak verifies that in-flight RPC
// contexts do not each require a dedicated goroutine. The tolerance accounts
// for unrelated runtime and test framework activity.
//
//nolint:paralleltest // Goroutine counts must not race with parallel tests.
func TestServerStoppableContextNoGoroutineLeak(t *testing.T) {
	s, ok := New("registry.terraform.io/hashicorp/test", nil).(*server)
	if !ok {
		t.Fatalf("expected *server")
	}

	parent, stopParent := context.WithCancel(context.Background())
	defer stopParent()

	// Warm up any lazily-created runtime state before taking the baseline.
	_, warmupCleanup := s.stoppableContext(parent)
	warmupCleanup()

	before := runtime.NumGoroutine()

	const count = 500
	const tolerance = 25

	contexts := make([]context.Context, 0, count)
	cleanups := make([]func(), 0, count)

	for i := 0; i < count; i++ {
		ctx, cleanup := s.stoppableContext(parent)
		contexts = append(contexts, ctx)
		cleanups = append(cleanups, cleanup)
	}

	assertGoroutinesAtMost := func() {
		t.Helper()

		deadline := time.Now().Add(5 * time.Second)

		for {
			if current := runtime.NumGoroutine(); current <= before+tolerance {
				return
			}

			if time.Now().After(deadline) {
				t.Fatalf("goroutine count did not return to baseline: before %d, after %d", before, runtime.NumGoroutine())
			}

			runtime.Gosched()
			time.Sleep(10 * time.Millisecond)
		}
	}

	// Creating in-flight RPC contexts must not spawn one goroutine per context.
	assertGoroutinesAtMost()

	for _, cleanup := range cleanups {
		cleanup()
	}

	runtime.KeepAlive(contexts)

	// Cleanup must release the contexts and their stop callbacks.
	assertGoroutinesAtMost()
}
