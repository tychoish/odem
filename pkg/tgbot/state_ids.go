package tgbot

import (
	etron "github.com/NicoNex/echotron/v3"
	"github.com/tychoish/grip"
)

// StateID names the logical state a bot's state machine is in. Values are
// stable strings safe to serialize and persist.
type StateID string

const (
	// StateIDIdle is the default state: bot is waiting for a new command.
	StateIDIdle StateID = "idle"

	// StateIDDiscoverNext means an operation is selected and the bot is
	// iterating through unsatisfied requirements.
	StateIDDiscoverNext StateID = "discover"

	// StateIDAwaitingInput means the bot sent a prompt and is waiting for
	// the user's reply for the requirement named in queryState.pendingRequirement.
	StateIDAwaitingInput StateID = "awaiting"

	// StateIDKeyboard means the bot sent an inline keyboard and is waiting
	// for the user to pick an operation.
	StateIDKeyboard StateID = "keyboard"

	// StateIDRenderResults is a transient state that runs synchronously
	// inside Update; it never persists across restarts.
	StateIDRenderResults StateID = "rendering"
)

// stateFromID reconstructs the live stateFn for the given StateID. All
// parameters needed by parameterized states are read from b.queryState, so no
// additional arguments are required.
//
// States that produce side effects (sending Telegram messages) are wrapped in
// a lazy closure so that restore itself is passive; the effect happens on the
// next incoming update.
func (b *bot) stateFromID(id StateID) stateFn {
	switch id {
	case StateIDIdle:
		return b.handleMessage
	case StateIDDiscoverNext:
		// discoverNext is func() stateFn, not stateFn; wrap it so that the
		// next update triggers re-discovery (and re-prompting) rather than
		// running discovery eagerly at restore time.
		return func(u *etron.Update) stateFn { return b.discoverNext() }
	case StateIDKeyboard:
		return func(u *etron.Update) stateFn { return b.keyboardMinutesAppQueries() }
	case StateIDAwaitingInput:
		return func(u *etron.Update) stateFn {
			if b.queryState.pendingRequirement == nil || b.queryState.has == nil {
				grip.Warning(b.grip("awaiting-input restore: missing pending requirement or has-set; resetting"))
				b.sendPlain("Sorry, I lost track of what I was waiting for — let's start over.")
				return b.resetState()
			}
			req := *b.queryState.pendingRequirement
			// Remove from has so selectFor re-asks the question.
			b.queryState.has.Delete(req)
			return b.selectFor(req)
		}
	case StateIDRenderResults:
		// Render is transient; on restore the user will re-trigger.
		return b.handleMessage
	default:
		// Unknown or empty StateID: log and return a one-shot stateFn that
		// apologises to the user and resets to idle on the next update.
		grip.Warning(b.grip("unknown state ID on restore; will reset on next update").KV("state_id", id))
		return func(u *etron.Update) stateFn {
			b.sendPlain("Sorry, I couldn't restore our previous conversation — let's start fresh.")
			return b.resetState()
		}
	}
}

// setState records id as the current logical state for serialization and
// returns fn unchanged, so callers can write: return b.setState(id, fn).
func (b *bot) setState(id StateID, fn stateFn) stateFn {
	b.currentStateID = id
	return fn
}
