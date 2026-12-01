package userauth

import (
	"os"
	"strings"
)

// DefaultApp selects the server-managed device app, with the existing browser app as fallback.
// An incomplete device configuration fails closed rather than switching the user's app.
func (s *Service) DefaultApp() (App, bool) {
	if s == nil || !s.Enabled() {
		return App{}, false
	}
	if s.sharedConfigured {
		if !s.sharedApp.valid() {
			return App{}, false
		}
		return s.sharedApp, true
	}
	return s.PlatformApp()
}

// UsesBrowserConsent distinguishes browser consent from the existing device QR flow.
func (app App) UsesBrowserConsent() bool { return app.browser }

func (s *Service) configureSharedApp() {
	id := strings.TrimSpace(os.Getenv("FEISHU_WIKI_APP_ID"))
	secret := strings.TrimSpace(os.Getenv("FEISHU_WIKI_APP_SECRET"))
	secretFile := strings.TrimSpace(os.Getenv("FEISHU_WIKI_APP_SECRET_FILE"))
	s.sharedConfigured = id != "" || secret != "" || secretFile != ""
	if secretFile != "" {
		secret = ""
		if data, err := os.ReadFile(secretFile); err == nil && len(data) <= 1024 {
			secret = strings.TrimSpace(string(data))
		}
	}
	s.sharedApp = App{ID: id, Secret: secret}
}
