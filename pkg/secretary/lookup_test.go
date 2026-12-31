package secretary

import (
	"context"
	"os"
	"testing"

	"github.com/tychoish/fun/srv"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/db"
)

func TestLookupNilConnectionFallback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	l := NewLookup(nil)

	if _, ok, err := l.ResolveSong(ctx, "Denson 1991", "47b"); err != nil || ok {
		t.Errorf("ResolveSong(nil) = (%v, %v), want (false, nil)", ok, err)
	}
	if got, err := l.SearchSongs(ctx, "idumea", 5); err != nil || len(got) != 0 {
		t.Errorf("SearchSongs(nil) = (%v, %v), want empty/nil", got, err)
	}
	if _, ok, err := l.ResolveLeader(ctx, "Bud Oliver"); err != nil || ok {
		t.Errorf("ResolveLeader(nil) = (%v, %v), want (false, nil)", ok, err)
	}
	if got, err := l.SearchLeaders(ctx, "oliver", 5); err != nil || len(got) != 0 {
		t.Errorf("SearchLeaders(nil) = (%v, %v), want empty/nil", got, err)
	}
}

func TestLookupWithMinutesDB(t *testing.T) {
	if _, err := os.Stat("/tmp/minutes.db"); err != nil {
		t.Skip("/tmp/minutes.db not available")
	}

	ctx, cancel := context.WithCancel(srv.WithCleanup(context.Background()))
	t.Cleanup(cancel)
	conf := &odem.Configuration{}
	conf.Settings.ManualReloadDB = true
	ctx = odem.WithConfiguration(ctx, conf)

	conn, err := db.Connect(ctx)
	if err != nil {
		t.Fatalf("db.Connect: %v", err)
	}
	l := NewLookup(conn)

	// Known song in 1991 edition.
	song, ok, err := l.ResolveSong(ctx, "Denson 1991", "47b")
	if err != nil {
		t.Fatalf("ResolveSong(47b): %v", err)
	}
	if !ok || song.Title == "" || song.BookYear != 1991 {
		t.Errorf("unexpected song match for 47b: ok=%v match=%+v", ok, song)
	}

	// Unknown book/page returns ok=false without error.
	if _, ok, err := l.ResolveSong(ctx, "Cooper 2012", "9999z"); err != nil || ok {
		t.Errorf("expected not-found for unknown song, got ok=%v err=%v", ok, err)
	}

	// Search songs.
	songs, err := l.SearchSongs(ctx, "Idumea", 5)
	if err != nil {
		t.Fatalf("SearchSongs(Idumea): %v", err)
	}
	if len(songs) == 0 {
		t.Error("expected at least one match for Idumea")
	}

	// Exact leader.
	leader, ok, err := l.ResolveLeader(ctx, "Bud Oliver")
	if err != nil {
		t.Fatalf("ResolveLeader(Bud Oliver): %v", err)
	}
	if !ok || leader.CanonicalName != "Bud Oliver" {
		t.Errorf("unexpected leader match: ok=%v match=%+v", ok, leader)
	}

	// Alias resolution.
	alias, ok, err := l.ResolveLeader(ctx, "B. M. Smith")
	if err != nil {
		t.Fatalf("ResolveLeader(B. M. Smith): %v", err)
	}
	if !ok || alias.CanonicalName != "B.M. Smith" || alias.MatchedAlias == "" {
		t.Errorf("unexpected alias match: ok=%v match=%+v", ok, alias)
	}

	// Search leaders.
	leaders, err := l.SearchLeaders(ctx, "Bud Oliver", 5)
	if err != nil {
		t.Fatalf("SearchLeaders: %v", err)
	}
	if len(leaders) == 0 {
		t.Error("expected at least one leader match")
	}
}
