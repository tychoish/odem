package tgbot

import (
	"cmp"
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	etron "github.com/NicoNex/echotron/v3"
	"github.com/tychoish/fun/dt"
	"github.com/tychoish/fun/strut"
	"github.com/tychoish/grip"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/models"
)

type stateFn func(*etron.Update) stateFn

// bot is a pure state machine for a single chat thread. All routing is handled
// by metabot; bot instances are created and dispatched to exclusively by their
// parent metabot and never route updates themselves.
type bot struct {
	mu           sync.Mutex
	chatID       int64
	threadID     int
	botID        int64   // Telegram user ID of the bot itself (0 if unknown)
	botName      string  // @username without leading @ (empty if unknown)
	stateMachine   stateFn // current state; replaced after every update
	currentStateID StateID // serializable name of stateMachine's current logical state
	etron.API
	ctx     context.Context
	db      *db.Connection
	conf    *odem.Configuration
	off     *atomic.Bool
	metrics struct {
		recv          atomic.Int64
		sent          atomic.Int64
		filesSent     atomic.Int64
		filesSentSize atomic.Int64
		createdAt     time.Time
	}
	lastUpdated time.Time
	queryState  struct {
		has                *dt.Set[dispatch.MinutesAppQueryType]
		entry              *dispatch.MinutesOpRegistration
		op                 *dispatch.MinutesOperation
		inProgress         bool
		pendingRequirement *dispatch.MinutesAppQueryType // requirement currently awaiting user input
		params             models.Params
		selectionAttempts  int
	}
	state struct {
		info             *etron.ChatFullInfo
		trackingKeyboard atomic.Int64
	}
}

func (b *bot) resetState() stateFn {
	b.queryState.entry = nil
	b.queryState.op = nil
	b.queryState.inProgress = false
	b.queryState.pendingRequirement = nil
	b.queryState.has = &dt.Set[dispatch.MinutesAppQueryType]{}
	b.queryState.selectionAttempts = 0
	b.queryState.params = models.Params{Limit: 10}
	b.state.trackingKeyboard.Store(0)
	return b.setState(StateIDIdle, b.handleMessage)
}

func (b *bot) isAwaitingInput() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.queryState.inProgress || b.state.trackingKeyboard.Load() != 0
}

// cleanInput removes a direct @botname mention (if present) and trims
// surrounding whitespace so group-chat mentions don't pollute search terms.
func (b *bot) cleanInput(text string) string {
	if b.botName != "" {
		mention := strut.JOIN.WithConcat().Strings("@", b.botName)
		lower := strings.ToLower(text)
		lowerMention := strings.ToLower(mention)
		for {
			idx := strings.Index(lower, lowerMention)
			if idx < 0 {
				break
			}
			text = strut.JOIN.WithConcat().Strings(text[:idx], text[idx+len(mention):])
			lower = strings.ToLower(text)
		}
	}
	return strings.TrimSpace(text)
}

// Update executes one state-machine step. It is called by metabot on every
// routed update.
func (b *bot) Update(update *etron.Update) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.updateMetrics(update)
	if b.stateMachine != nil {
		b.stateMachine = b.stateMachine(update)
	} else {
		b.stateMachine = b.handleMessage(update)
	}
}

func (b *bot) maxSelectionAttempts() int  { return cmp.Or(b.conf.Telegram.MaxSelectionAttempts, 3) }
func (b *bot) setLastUpdated(t time.Time) { b.lastUpdated = t }
func (b *bot) updateMetrics(u *etron.Update) {
	btwn := time.Since(b.lastUpdated)
	defer b.setLastUpdated(b.lastUpdated.Add(btwn))
	switch {
	case u.Message != nil:
		var from string
		if u.Message.From != nil {
			from = u.Message.From.Username
		}
		grip.Debug(b.grip("got message").
			KV("from", from).
			KV("recv", b.metrics.recv.Add(1)).
			KV("since_last", btwn.String()).
			KV("text", u.Message.Text))
	case u.CallbackQuery != nil:
		var from string
		if u.CallbackQuery.From != nil {
			from = u.CallbackQuery.From.Username
		}
		grip.Debug(b.grip("got query callback").
			KV("from", from).
			KV("recv", b.metrics.recv.Add(1)).
			KV("since_last", btwn.String()).
			KV("data", u.CallbackQuery.Data))
	default:
		mut := toJson(u)
		defer mut.Release()
		grip.Debug(b.grip("recv unknown message").
			KV("recv", b.metrics.recv.Add(1)).
			KV("since_last", btwn.String()).
			KV("body", mut.String()))
	}
}

func (b *bot) handleMessage(u *etron.Update) stateFn {
	b.currentStateID = StateIDIdle
	switch {
	case u.Message != nil:
		return b.dispatchMessage(b.cleanInput(u.Message.Text))
	case u.EditedMessage != nil:
		return b.dispatchMessage(b.cleanInput(u.EditedMessage.Text))
	case u.CallbackQuery != nil:
		switch {
		case b.state.trackingKeyboard.Load() != 0:
			return b.handleKeyboardResponse(u.CallbackQuery.Data)
		case b.setupQuery(u.CallbackQuery.Data):
			return b.discoverNext()
		case u.CallbackQuery.Message != nil:
			b.sendPlain("Sorry, that didn't quite work, let's... try the shapes again")
			return b.dispatchMessage(u.CallbackQuery.Message.Text)
		}

		fallthrough
	default:
		return b.setState(StateIDIdle, b.handleMessage)
	}
}

func (b *bot) sendDocument(filename string, content []byte) {
	grip.Debug(b.grip("sending document").
		KV("outID", b.metrics.sent.Add(1)).
		KV("fileID", b.metrics.filesSent.Add(1)).
		KV("filename", filename).
		KV("size", b.metrics.filesSentSize.Add(int64(len(content)))))
	b.handleSendMessage(b.SendDocument(etron.NewInputFileBytes(filename, content), b.chatID, &etron.DocumentOptions{MessageThreadID: int(b.threadID)}))
}

func (b *bot) sendMarkdown(msg string) {
	grip.Debug(b.grip("sending markdown message").KV("outID", b.metrics.sent.Add(1)))
	b.handleSendMessage(b.SendMessage(msg, b.chatID, &etron.MessageOptions{ParseMode: etron.Markdown, MessageThreadID: int64(b.threadID)}))
}

func (b *bot) sendPlain(msg string) {
	grip.Debug(b.grip("sending plain message").KV("outID", b.metrics.sent.Add(1)))
	b.handleSendMessage(b.SendMessage(msg, b.chatID, &etron.MessageOptions{MessageThreadID: int64(b.threadID)}))
}
