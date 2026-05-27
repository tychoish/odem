package tgbot

import (
	"time"

	"github.com/tychoish/fun/dt"
	"github.com/tychoish/grip"
	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/models"
)

// BotSnapshot is the complete serializable form of a single thread's bot state.
// It is designed for JSON persistence and is deliberately not a mirror of the
// internal bot struct; the conversion methods handle the mismatch.
type BotSnapshot struct {
	ChatID           int64              `json:"chat_id"`
	ThreadID         int                `json:"thread_id"`
	BotID            int64              `json:"bot_id"`
	BotName          string             `json:"bot_name"`
	StateID          StateID            `json:"state_id"`
	QueryState       QueryStateSnapshot `json:"query_state"`
	TrackingKeyboard int64              `json:"tracking_keyboard"`
	LastUpdated      time.Time          `json:"last_updated"`
	Metrics          MetricsSnapshot    `json:"metrics"`
}

// QueryStateSnapshot serializes the bot's query state. Satisfied stores the
// set of already-processed requirements as a slice of their underlying int
// values to avoid copying dt.Set's internal sync primitives.
type QueryStateSnapshot struct {
	Satisfied          []dispatch.MinutesAppQueryType `json:"satisfied"`
	Operation          *dispatch.MinutesOperation     `json:"operation,omitempty"`
	InProgress         bool                           `json:"in_progress"`
	PendingRequirement *dispatch.MinutesAppQueryType  `json:"pending_requirement,omitempty"`
	Params             models.Params                  `json:"params"`
	SelectionAttempts  int                            `json:"selection_attempts"`
}

// MetricsSnapshot captures point-in-time metric values from the bot's atomic
// fields. Atomics cannot be marshaled; this struct holds plain int64s instead.
type MetricsSnapshot struct {
	Recv          int64     `json:"recv"`
	Sent          int64     `json:"sent"`
	FilesSent     int64     `json:"files_sent"`
	FilesSentSize int64     `json:"files_sent_size"`
	CreatedAt     time.Time `json:"created_at"`
}

// MetaBotSnapshot groups all per-thread bot snapshots for a single chat.
type MetaBotSnapshot struct {
	ChatID  int64         `json:"chat_id"`
	Threads []BotSnapshot `json:"threads"`
}

// Snapshot captures the bot's current mutable state into a serializable form.
func (b *bot) Snapshot() *BotSnapshot {
	snap := &BotSnapshot{
		ChatID:           b.chatID,
		ThreadID:         b.threadID,
		BotID:            b.botID,
		BotName:          b.botName,
		StateID:          b.currentStateID,
		TrackingKeyboard: b.state.trackingKeyboard.Load(),
		LastUpdated:      b.lastUpdated,
		Metrics: MetricsSnapshot{
			Recv:          b.metrics.recv.Load(),
			Sent:          b.metrics.sent.Load(),
			FilesSent:     b.metrics.filesSent.Load(),
			FilesSentSize: b.metrics.filesSentSize.Load(),
			CreatedAt:     b.metrics.createdAt,
		},
		QueryState: QueryStateSnapshot{
			Operation:          b.queryState.op,
			InProgress:         b.queryState.inProgress,
			PendingRequirement: b.queryState.pendingRequirement,
			Params:             b.queryState.params,
			SelectionAttempts:  b.queryState.selectionAttempts,
		},
	}
	if b.queryState.has != nil {
		for req := range b.queryState.has.Iterator() {
			snap.QueryState.Satisfied = append(snap.QueryState.Satisfied, req)
		}
	}
	return snap
}

// Restore applies snap to b, rebuilding all live runtime types from the
// serialized values. The caller is responsible for ensuring b has a valid API,
// ctx, db, and conf before calling Restore. If snap is nil the bot is reset to
// idle and an error is logged.
func (b *bot) Restore(snap *BotSnapshot) {
	if snap == nil {
		grip.Error(b.grip("Restore called with nil snapshot; resetting to idle"))
		_ = b.resetState()
		return
	}
	b.lastUpdated = snap.LastUpdated
	b.state.trackingKeyboard.Store(snap.TrackingKeyboard)

	b.metrics.recv.Store(snap.Metrics.Recv)
	b.metrics.sent.Store(snap.Metrics.Sent)
	b.metrics.filesSent.Store(snap.Metrics.FilesSent)
	b.metrics.filesSentSize.Store(snap.Metrics.FilesSentSize)
	b.metrics.createdAt = snap.Metrics.CreatedAt

	b.queryState.op = snap.QueryState.Operation
	b.queryState.inProgress = snap.QueryState.InProgress
	b.queryState.pendingRequirement = snap.QueryState.PendingRequirement
	b.queryState.params = snap.QueryState.Params
	b.queryState.selectionAttempts = snap.QueryState.SelectionAttempts

	has := &dt.Set[dispatch.MinutesAppQueryType]{}
	for _, req := range snap.QueryState.Satisfied {
		has.Add(req)
	}
	b.queryState.has = has

	if b.queryState.op != nil {
		entry := b.queryState.op.Registry()
		b.queryState.entry = &entry
	}

	b.currentStateID = snap.StateID
	b.stateMachine = b.stateFromID(snap.StateID)
}

// Snapshot captures all per-thread bot states for the metabot.
func (m *metabot) Snapshot() *MetaBotSnapshot {
	snap := &MetaBotSnapshot{ChatID: m.chatID}
	for _, b := range m.bots.Iterator() {
		snap.Threads = append(snap.Threads, *b.Snapshot())
	}
	return snap
}

// Restore applies a MetaBotSnapshot to m, reconstructing each thread bot.
// Threads not present in snap are unaffected; new bots are created as needed.
func (m *metabot) Restore(snap *MetaBotSnapshot) {
	for i := range snap.Threads {
		thread := &snap.Threads[i]
		b := m.newBot(thread.ThreadID)
		b.Restore(thread)
		m.bots.Store(thread.ThreadID, b)
	}
}
