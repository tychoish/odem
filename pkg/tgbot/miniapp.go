package tgbot

import (
	etron "github.com/NicoNex/echotron/v3"
	"github.com/tychoish/odem/pkg/miniapp"
)

// DefaultMiniapps returns the built-in Mini Apps exposed by odem.
func DefaultMiniapps() []miniapp.Link {
	return []miniapp.Link{
		{ID: "viewer", Title: "Minutes Viewer"},
	}
}

// SetAppMenuButton updates the chat menu button to launch app when
// conf.Miniapp.BaseURL is configured.
func (b *bot) SetAppMenuButton(app miniapp.Link) error {
	if b.conf == nil || b.conf.Miniapp.BaseURL == "" {
		return nil
	}
	_, err := b.SetChatMenuButton(&etron.SetChatMenuButtonOptions{
		ChatID:     b.chatID,
		MenuButton: miniapp.MenuButtonForApp(app.Title, b.conf.Miniapp.BaseURL, app.ID, app.Path),
	})
	return err
}

func (b *bot) sendMiniappsMenu() stateFn {
	if b.conf == nil || !b.conf.Miniapp.Enabled || b.conf.Miniapp.BaseURL == "" {
		b.sendPlain("Mini apps are not configured on this bot.")
		return b.handleMessage
	}

	apps := DefaultMiniapps()
	rows := make([][]etron.InlineKeyboardButton, 0, len(apps))
	for _, app := range apps {
		rows = append(rows, []etron.InlineKeyboardButton{
			miniapp.WebAppButton(app.Title, b.conf.Miniapp.BaseURL, app.ID, app.Path),
		})
	}

	arm, err := b.SendMessage("Open a Mini App:", b.chatID, &etron.MessageOptions{
		MessageThreadID: int64(b.threadID),
		ReplyMarkup: etron.InlineKeyboardMarkup{
			InlineKeyboard: rows,
		},
	})
	if err != nil {
		b.handleAPIResponse(arm.Base(), err)
	}
	return b.handleMessage
}
