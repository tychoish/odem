package tgbot

import (
	"slices"
	"strings"

	etron "github.com/NicoNex/echotron/v3"
	"github.com/tychoish/fun/dt"
	"github.com/tychoish/fun/irt"
	"github.com/tychoish/fun/strut"
	"github.com/tychoish/grip"
	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/models"
)

func (b *bot) keyboardMinutesAppQueries() stateFn {
	btn := irt.Collect(
		irt.Convert(dispatch.AllMinutesAppMessengerOps(),
			func(mao dispatch.MinutesOperation) etron.InlineKeyboardButton {
				reg := mao.Registry().Info()
				return etron.InlineKeyboardButton{Text: reg.Key, CallbackData: reg.Key}
			},
		),
	)
	var message string
	switch {
	case b.metrics.sent.Load() == 0:
		message = "Hello! Select a query to get started:"
	case b.state.trackingKeyboard.Load() != 0:
		message = "Let's select a new query:"
	case b.queryState.selectionAttempts >= b.maxSelectionAttempts():
		message = "Let's start over and select a new query:"
	default:
		message = "Minutes App Queries:"
	}

	cols := max(len(btn)/8, 1)
	arm, err := b.SendMessage(message, b.chatID, &etron.MessageOptions{
		MessageThreadID: int64(b.threadID),
		ReplyMarkup: etron.InlineKeyboardMarkup{
			InlineKeyboard: irt.Collect(slices.Chunk(btn, cols)),
		},
	})

	if err != nil {
		b.handleAPIResponse(arm.Base(), err)
	}
	if arm.Result == nil {
		grip.Error("no result from setting the keyboard")
		return b.handleMessage
	}

	if prev := b.state.trackingKeyboard.Swap(int64(arm.Result.ID)); prev != 0 {
		b.handleAPIResponse(b.DeleteMessage(b.chatID, int(prev)))
	}

	b.queryState.pendingRequirement = nil
	return b.setState(StateIDKeyboard, b.wrapInputAsHandler(b.handleKeyboardResponse, b.keyboardMinutesAppQueries))
}

func (b *bot) handleKeyboardResponse(kbdValue string) stateFn {
	if kbdID := b.state.trackingKeyboard.Swap(0); kbdID != 0 {
		grip.Info(b.grip("deleting keyboard").KV("kbd", kbdID))
		b.handleAPIResponse(b.DeleteMessage(b.chatID, int(kbdID)))
	}

	grip.Debug(grip.KV("type", "callback").KV("body", kbdValue))
	if b.setupQuery(kbdValue) {
		return b.discoverNext()
	}
	return b.dispatchMessage(kbdValue)
}

func normalizeOpInput(opName string) string {
	opName = strings.TrimSpace(strings.ToLower(opName))
	if strings.HasPrefix(opName, "/") {
		opName = strings.TrimPrefix(opName, "/")
		if cmd, _, ok := strings.Cut(opName, "@"); ok {
			opName = cmd
		}
	}
	return opName
}

func (b *bot) setupQuery(opName string) bool {
	op := dispatch.NewMinutesAppOperation(normalizeOpInput(opName))
	if !op.Ok() {
		return false
	}
	reg := op.Registry()
	if !reg.HasMessenger() && !reg.IsDocumentOp() {
		return false
	}
	b.queryState.op = &op
	b.queryState.entry = &reg
	b.queryState.has = &dt.Set[dispatch.MinutesAppQueryType]{}
	b.queryState.params = models.Params{Limit: 10}
	b.queryState.selectionAttempts = 0
	b.queryState.inProgress = true
	b.sendMarkdown(strut.JOIN.WithConcat().Strings("🎶 ok, lets find **", b.queryState.entry.Command, "** ... 🎶"))
	return true
}
