package tgbot

import (
	"fmt"
	"strings"

	etron "github.com/NicoNex/echotron/v3"
)

// MiniappLink describes a launchable Telegram Mini App served by odem.
type MiniappLink struct {
	ID    string
	Title string
	Path  string
}

// DefaultMiniapps returns the built-in Mini Apps exposed by odem.
func DefaultMiniapps() []MiniappLink {
	return []MiniappLink{
		{ID: "viewer", Title: "Minutes Viewer"},
	}
}

func miniappURL(baseURL, appID, appPath string) string {
	base := strings.TrimRight(baseURL, "/")
	id := strings.Trim(appID, "/")
	p := strings.TrimLeft(appPath, "/")
	if p == "" {
		return fmt.Sprintf("%s/app/%s/", base, id)
	}
	return fmt.Sprintf("%s/app/%s/%s", base, id, p)
}

// WebAppButton constructs an inline keyboard button that opens a registered
// Telegram Mini App at <baseURL>/app/<appID>/<appPath>.
func WebAppButton(label, baseURL, appID, appPath string) etron.InlineKeyboardButton {
	return etron.InlineKeyboardButton{
		Text: label,
		WebApp: &etron.WebAppInfo{
			URL: miniappURL(baseURL, appID, appPath),
		},
	}
}

// MenuButtonForApp constructs a Telegram chat menu button of type
// MenuButtonTypeWebApp targeting <baseURL>/app/<appID>/<appPath>.
func MenuButtonForApp(label, baseURL, appID, appPath string) etron.MenuButton {
	return etron.MenuButton{
		Type: etron.MenuButtonTypeWebApp,
		Text: label,
		WebApp: &etron.WebAppInfo{
			URL: miniappURL(baseURL, appID, appPath),
		},
	}
}

// SetAppMenuButton updates the chat menu button to launch app when
// conf.Miniapp.BaseURL is configured.
func (b *bot) SetAppMenuButton(app MiniappLink) error {
	if b.conf == nil || b.conf.Miniapp.BaseURL == "" {
		return nil
	}
	_, err := b.SetChatMenuButton(&etron.SetChatMenuButtonOptions{
		ChatID:     b.chatID,
		MenuButton: MenuButtonForApp(app.Title, b.conf.Miniapp.BaseURL, app.ID, app.Path),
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
			WebAppButton(app.Title, b.conf.Miniapp.BaseURL, app.ID, app.Path),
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
