package miniapp

import (
	etron "github.com/NicoNex/echotron/v3"
	"testing"
)

func TestWebAppButtonAndMenuButton(t *testing.T) {
	t.Parallel()

	btn := WebAppButton("Open Viewer", "https://odem.example.com/", "viewer", "op/most-led")
	if btn.Text != "Open Viewer" {
		t.Errorf("Text = %q, want Open Viewer", btn.Text)
	}
	if btn.WebApp == nil || btn.WebApp.URL != "https://odem.example.com/app/viewer/op/most-led" {
		t.Fatalf("unexpected WebApp: %+v", btn.WebApp)
	}

	rootBtn := WebAppButton("Viewer", "https://odem.example.com", "viewer", "")
	if rootBtn.WebApp == nil || rootBtn.WebApp.URL != "https://odem.example.com/app/viewer/" {
		t.Fatalf("unexpected root WebApp: %+v", rootBtn.WebApp)
	}

	mb := MenuButtonForApp("Odem Apps", "https://odem.example.com", "viewer", "")
	if mb.Type != etron.MenuButtonTypeWebApp {
		t.Errorf("MenuButton.Type = %q, want %q", mb.Type, etron.MenuButtonTypeWebApp)
	}
	if mb.Text != "Odem Apps" || mb.WebApp == nil || mb.WebApp.URL != "https://odem.example.com/app/viewer/" {
		t.Fatalf("unexpected MenuButton: %+v", mb)
	}
}
