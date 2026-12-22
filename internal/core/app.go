package core

import (
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"time"
)

// UserAgent is sent on outbound HTTP requests that do not override it.
const UserAgent = "mimao/0.1.0 (MyGo; +https://github.com/rinnki-L/mimao)"

// AppDataDir returns the per-user application support directory.
// On Windows this resolves to %APPDATA%\com.rinnki.mimao\mimao, matching the
// Flutter build's path_provider location.
func AppDataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "com.rinnki.mimao", "mimao")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// NewHTTPClient returns a client with an in-memory cookie jar and a sane timeout.
func NewHTTPClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{
		Jar:     jar,
		Timeout: 30 * time.Second,
	}
}
