package miniapp

import (
	"fmt"
	"strings"

	etron "github.com/NicoNex/echotron/v3"
)

// Link describes a launchable Telegram Mini App served by a server.
type Link struct {
	ID    string
	Title string
	Path  string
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
