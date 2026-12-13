package gateway

import (
	"context"
	"net"
	"testing"
	"time"
)

// A port held by something else must fail fast with the bind error, not hang.
// Start used to defer the bind to ListenAndServe — after every background
// worker had started — and then wait forever on a shutdown context nobody
// cancelled, so the process hung instead of reporting the conflict.
func TestStartFailsFastWhenThePortIsTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- Start(ctx, "127.0.0.1", port, "", false) }()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Start returned nil with the port held by another listener")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Start hung with the port taken instead of returning the bind error")
	}
}
