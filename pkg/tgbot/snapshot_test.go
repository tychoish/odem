package tgbot

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/tychoish/fun/dt"
	"github.com/tychoish/fun/stw"
	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/models"
)

// makeTestBot creates a minimal bot suitable for snapshot testing. It has no
// API, ctx, db, or conf — sufficient for state/queryState round-trips only.
func makeTestBot() *bot {
	b := &bot{
		chatID:   42,
		threadID: 7,
		botID:    99,
		botName:  "testbot",
	}
	_ = b.resetState()
	b.metrics.createdAt = time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	b.setLastUpdated(time.Date(2024, 1, 15, 13, 0, 0, 0, time.UTC))
	return b
}

func roundTrip(t *testing.T, b *bot) *bot {
	t.Helper()
	snap := b.Snapshot()

	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}

	var snap2 BotSnapshot
	if err := json.Unmarshal(data, &snap2); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}

	b2 := makeTestBot()
	b2.Restore(&snap2)
	return b2
}

func TestSnapshot_IdleBot(t *testing.T) {
	b := makeTestBot()
	b.metrics.recv.Store(5)
	b.metrics.sent.Store(3)
	b.metrics.filesSent.Store(1)
	b.metrics.filesSentSize.Store(1024)

	b2 := roundTrip(t, b)

	if b2.currentStateID != StateIDIdle {
		t.Errorf("currentStateID: got %q, want %q", b2.currentStateID, StateIDIdle)
	}
	if b2.stateMachine == nil {
		t.Error("stateMachine should not be nil after restore")
	}
	if b2.queryState.inProgress {
		t.Error("queryState.inProgress should be false")
	}
	if b2.queryState.has == nil {
		t.Error("queryState.has should be initialised")
	}
	if b2.metrics.recv.Load() != 5 {
		t.Errorf("metrics.recv: got %d, want 5", b2.metrics.recv.Load())
	}
	if b2.metrics.sent.Load() != 3 {
		t.Errorf("metrics.sent: got %d, want 3", b2.metrics.sent.Load())
	}
	if b2.metrics.filesSent.Load() != 1 {
		t.Errorf("metrics.filesSent: got %d, want 1", b2.metrics.filesSent.Load())
	}
	if b2.metrics.filesSentSize.Load() != 1024 {
		t.Errorf("metrics.filesSentSize: got %d, want 1024", b2.metrics.filesSentSize.Load())
	}
	if !b2.metrics.createdAt.Equal(b.metrics.createdAt) {
		t.Errorf("metrics.createdAt: got %v, want %v", b2.metrics.createdAt, b.metrics.createdAt)
	}
}

func TestSnapshot_MidCollection(t *testing.T) {
	b := makeTestBot()

	op := dispatch.MinutesAppOpLeaderMostLed
	b.queryState.op = stw.Ptr(op)
	entry := op.Registry()
	b.queryState.entry = &entry
	b.queryState.inProgress = true
	b.queryState.has = &dt.Set[dispatch.MinutesAppQueryType]{}
	b.queryState.has.Add(dispatch.MinutesAppQueryTypeLeader)
	b.queryState.params = models.Params{Name: "Alice Smith", Limit: 20}
	b.queryState.selectionAttempts = 1
	b.currentStateID = StateIDDiscoverNext

	b2 := roundTrip(t, b)

	if b2.currentStateID != StateIDDiscoverNext {
		t.Errorf("currentStateID: got %q, want %q", b2.currentStateID, StateIDDiscoverNext)
	}
	if b2.queryState.op == nil {
		t.Fatal("queryState.op should not be nil")
	}
	if *b2.queryState.op != op {
		t.Errorf("queryState.op: got %v, want %v", *b2.queryState.op, op)
	}
	if b2.queryState.entry == nil {
		t.Error("queryState.entry should be rebuilt from op")
	}
	if !b2.queryState.inProgress {
		t.Error("queryState.inProgress should be true")
	}
	if !b2.queryState.has.Check(dispatch.MinutesAppQueryTypeLeader) {
		t.Error("queryState.has should contain MinutesAppQueryTypeLeader")
	}
	if b2.queryState.params.Name != "Alice Smith" {
		t.Errorf("params.Name: got %q, want %q", b2.queryState.params.Name, "Alice Smith")
	}
	if b2.queryState.params.Limit != 20 {
		t.Errorf("params.Limit: got %d, want 20", b2.queryState.params.Limit)
	}
	if b2.queryState.selectionAttempts != 1 {
		t.Errorf("selectionAttempts: got %d, want 1", b2.queryState.selectionAttempts)
	}
}

func TestSnapshot_AwaitingInput(t *testing.T) {
	b := makeTestBot()

	op := dispatch.MinutesAppOpLeaderMostLed
	b.queryState.op = stw.Ptr(op)
	entry := op.Registry()
	b.queryState.entry = &entry
	b.queryState.inProgress = true
	b.queryState.has = &dt.Set[dispatch.MinutesAppQueryType]{}
	req := dispatch.MinutesAppQueryTypeLeader
	b.queryState.pendingRequirement = &req
	b.currentStateID = StateIDAwaitingInput

	b2 := roundTrip(t, b)

	if b2.currentStateID != StateIDAwaitingInput {
		t.Errorf("currentStateID: got %q, want %q", b2.currentStateID, StateIDAwaitingInput)
	}
	if b2.queryState.pendingRequirement == nil {
		t.Fatal("pendingRequirement should be non-nil")
	}
	if *b2.queryState.pendingRequirement != dispatch.MinutesAppQueryTypeLeader {
		t.Errorf("pendingRequirement: got %v, want Leader", *b2.queryState.pendingRequirement)
	}
}

func TestSnapshot_MetricsFidelity(t *testing.T) {
	b := makeTestBot()
	b.metrics.recv.Store(100)
	b.metrics.sent.Store(200)
	b.metrics.filesSent.Store(10)
	b.metrics.filesSentSize.Store(512000)
	b.metrics.createdAt = time.Date(2023, 6, 1, 0, 0, 0, 0, time.UTC)

	b2 := roundTrip(t, b)

	if b2.metrics.recv.Load() != 100 {
		t.Errorf("recv: got %d want 100", b2.metrics.recv.Load())
	}
	if b2.metrics.sent.Load() != 200 {
		t.Errorf("sent: got %d want 200", b2.metrics.sent.Load())
	}
	if b2.metrics.filesSent.Load() != 10 {
		t.Errorf("filesSent: got %d want 10", b2.metrics.filesSent.Load())
	}
	if b2.metrics.filesSentSize.Load() != 512000 {
		t.Errorf("filesSentSize: got %d want 512000", b2.metrics.filesSentSize.Load())
	}
	if !b2.metrics.createdAt.Equal(b.metrics.createdAt) {
		t.Errorf("createdAt: got %v want %v", b2.metrics.createdAt, b.metrics.createdAt)
	}
}

func TestSnapshot_TrackingKeyboard(t *testing.T) {
	b := makeTestBot()
	b.state.trackingKeyboard.Store(12345)
	b.currentStateID = StateIDKeyboard

	b2 := roundTrip(t, b)

	if b2.state.trackingKeyboard.Load() != 12345 {
		t.Errorf("trackingKeyboard: got %d want 12345", b2.state.trackingKeyboard.Load())
	}
	if b2.currentStateID != StateIDKeyboard {
		t.Errorf("currentStateID: got %q want %q", b2.currentStateID, StateIDKeyboard)
	}
}

func TestSnapshot_SatisfiedSetPreserved(t *testing.T) {
	b := makeTestBot()
	b.queryState.has = &dt.Set[dispatch.MinutesAppQueryType]{}
	b.queryState.has.Add(dispatch.MinutesAppQueryTypeLeader)
	b.queryState.has.Add(dispatch.MinutesAppQueryTypeYear)
	op := dispatch.MinutesAppOpLeaderMostLed
	b.queryState.op = stw.Ptr(op)
	b.queryState.inProgress = true

	b2 := roundTrip(t, b)

	if !b2.queryState.has.Check(dispatch.MinutesAppQueryTypeLeader) {
		t.Error("satisfied set should contain Leader")
	}
	if !b2.queryState.has.Check(dispatch.MinutesAppQueryTypeYear) {
		t.Error("satisfied set should contain Year")
	}
	if b2.queryState.has.Check(dispatch.MinutesAppQueryTypeSong) {
		t.Error("satisfied set should not contain Song")
	}
}

func TestStateFromID_NonNil(t *testing.T) {
	b := makeTestBot()
	ids := []StateID{
		StateIDIdle,
		StateIDDiscoverNext,
		StateIDKeyboard,
		StateIDRenderResults,
		"unknown-state",
	}
	for _, id := range ids {
		fn := b.stateFromID(id)
		if fn == nil {
			t.Errorf("stateFromID(%q) returned nil", id)
		}
	}
}

func TestStateFromID_AwaitingInput_NilRequirement(t *testing.T) {
	b := makeTestBot()
	b.queryState.pendingRequirement = nil
	fn := b.stateFromID(StateIDAwaitingInput)
	if fn == nil {
		t.Error("stateFromID(StateIDAwaitingInput) with nil pendingRequirement returned nil")
	}
}

func TestStateFromID_UnknownID_ReturnsNonNil(t *testing.T) {
	b := makeTestBot()
	fn := b.stateFromID("totally-bogus-state")
	if fn == nil {
		t.Error("stateFromID with unknown ID should return a non-nil fallback stateFn")
	}
}

func TestRestore_NilSnapshot_ResetsToIdle(t *testing.T) {
	b := makeTestBot()
	// Set non-idle state to verify it gets reset.
	op := dispatch.MinutesAppOpLeaderMostLed
	b.queryState.op = stw.Ptr(op)
	b.queryState.inProgress = true
	b.currentStateID = StateIDDiscoverNext

	b.Restore(nil)

	if b.currentStateID != StateIDIdle {
		t.Errorf("currentStateID after nil restore: got %q, want %q", b.currentStateID, StateIDIdle)
	}
	if b.queryState.inProgress {
		t.Error("queryState.inProgress should be false after nil restore")
	}
}
