package lazy

import (
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

func TestConcurrentFailureThenRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var init Initializer
		var calls atomic.Int32
		release := make(chan struct{})
		failure := errors.New("offline")
		results := make(chan error, 10)
		for range cap(results) {
			go func() {
				results <- init.Do(func() error {
					calls.Add(1)
					<-release
					return failure
				})
			}()
		}
		synctest.Wait()
		close(release)
		for range cap(results) {
			if err := <-results; err != failure {
				t.Fatalf("expected shared failure, got %v", err)
			}
		}
		if calls.Load() != 1 {
			t.Fatalf("got %d attempts, want 1", calls.Load())
		}
		for range 2 {
			if err := init.Do(func() error { calls.Add(1); return nil }); err != nil {
				t.Fatal(err)
			}
		}
		if calls.Load() != 2 {
			t.Fatal("expected one successful retry")
		}
		init.Stop()
		if err := init.Do(nil); !errors.Is(err, net.ErrClosed) {
			t.Fatalf("expected closed, got %v", err)
		}
	})
}
