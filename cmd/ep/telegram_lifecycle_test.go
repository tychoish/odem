package ep

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tychoish/fun/fnx"
)

func TestTelegramServicesLifecycle(t *testing.T) {
	t.Run("disabled runs bot alone", func(t *testing.T) {
		want := errors.New("bot failed")
		if err := runTelegramServices(context.Background(), func(context.Context) error { return want }, nil); !errors.Is(err, want) {
			t.Fatalf("got %v", err)
		}
	})
	for _, test := range []struct {
		name     string
		failure  bool
		appFirst bool
	}{
		{"bot clean exit", false, false}, {"app clean exit", false, true},
		{"bot failure", true, false}, {"app failure", true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			started := make(chan struct{})
			stopped := make(chan struct{})
			want := errors.New("startup failure")
			first := fnx.Worker(func(context.Context) error {
				<-started
				if test.failure {
					return want
				}
				return nil
			})
			peer := fnx.Worker(func(ctx context.Context) error { close(started); <-ctx.Done(); close(stopped); return ctx.Err() })
			bot, app := first, peer
			if test.appFirst {
				bot, app = peer, first
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err := runTelegramServices(ctx, bot, app)
			if test.failure && !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
			if !test.failure && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			select {
			case <-stopped:
			default:
				t.Fatal("peer did not stop")
			}
		})
	}
	t.Run("parent cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		started := make(chan struct{}, 2)
		worker := fnx.Worker(func(ctx context.Context) error { started <- struct{}{}; <-ctx.Done(); return ctx.Err() })
		done := make(chan error, 1)
		go func() { done <- runTelegramServices(ctx, worker, worker) }()
		<-started
		<-started
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("services did not stop")
		}
	})
}

// Both workers can fail during shutdown; neither error may be discarded.
func TestTelegramServicesPreservesPeerErrors(t *testing.T) {
	first := errors.New("bot failure")
	second := errors.New("server shutdown failure")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := runTelegramServices(ctx,
		func(context.Context) error { return first },
		func(ctx context.Context) error { <-ctx.Done(); return errors.Join(context.Canceled, second) },
	)
	if !errors.Is(err, first) || !errors.Is(err, second) {
		t.Fatalf("lost worker error: %v", err)
	}
}
