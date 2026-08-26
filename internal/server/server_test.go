package server

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestDefaultOptions(t *testing.T) {
	o := DefaultOptions("127.0.0.1:0")
	if o.Addr != "127.0.0.1:0" || o.ReadHeaderTimeout <= 0 || o.IdleTimeout <= 0 || o.ShutdownTimeout <= 0 {
		t.Errorf("defaults: %+v", o)
	}
}

func TestServeGracefulShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	opts := DefaultOptions("127.0.0.1:0")
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, opts, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("ok"))
		}))
	}()

	// wait for the listener to come up before cancelling
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("graceful shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after cancel")
	}
}

func TestServeListenError(t *testing.T) {
	// an unresolvable address makes net.Listen fail fast
	opts := DefaultOptions("256.0.0.1:99999")
	if err := Serve(context.Background(), opts, http.NotFoundHandler()); err == nil {
		t.Error("bad addr must error")
	}
}

func TestServeZeroTimeouts(t *testing.T) {
	// zero timeouts must not panic (Serve still works with defaults zeroed)
	ctx, cancel := context.WithCancel(context.Background())
	opts := Options{Addr: "127.0.0.1:0"}
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, opts, http.NotFoundHandler()) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-done:
		// fine
	case <-time.After(5 * time.Second):
		t.Fatal("Serve with zero timeouts did not shut down")
	}
}
