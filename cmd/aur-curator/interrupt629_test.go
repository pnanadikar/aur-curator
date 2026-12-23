package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// TestInterruptible629: the first Ctrl-C or SIGTERM ends the context rather
// than the program.
func TestInterruptible629(t *testing.T) {
	// Without a handler of its own the test would be ended by a signal that
	// interruptible does not catch, and name no failing test.
	caught := make(chan os.Signal, 2)
	signal.Notify(caught, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(caught)
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			ctx, stop := interruptible(context.Background())
			defer stop()
			if err := ctx.Err(); err != nil {
				t.Fatalf("ended before the signal: %v", err)
			}
			if err := syscall.Kill(os.Getpid(), sig); err != nil {
				t.Fatal(err)
			}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
				t.Fatal("the context did not end")
			}
		})
	}
}
