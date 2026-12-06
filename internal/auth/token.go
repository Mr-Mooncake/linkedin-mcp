// Package auth handles the OAuth flow, the local callback server, and the
// token store.
package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// ErrNotLoggedIn means there is no saved token.
var ErrNotLoggedIn = errors.New("not logged in: run linkedin-mcp login")

// ErrExpired means the saved token is past its expiry. Self-serve LinkedIn
// apps get no refresh token, so the only fix is to log in again.
var ErrExpired = errors.New("LinkedIn login has expired: run linkedin-mcp login")

// Token is what login saves: the access token plus who it belongs to.
type Token struct {
	AccessToken string    `json:"access_token"`
	ExpiresAt   time.Time `json:"expires_at"`
	PersonURN   string    `json:"person_urn"`
	Name        string    `json:"name"`
}

// Expired reports whether the token is no longer valid at the given time.
func (t Token) Expired(now time.Time) bool {
	return !now.Before(t.ExpiresAt)
}

// DaysLeft returns the whole days of validity left, never below zero.
func (t Token) DaysLeft(now time.Time) int {
	left := t.ExpiresAt.Sub(now)
	if left <= 0 {
		return 0
	}
	return int(left / (24 * time.Hour))
}

// Store keeps the token in one JSON file that only the user can read.
type Store struct {
	Path string
}

// Save writes the token with file mode 0600. It writes a temporary file
// first and renames it, so a crash cannot leave a half-written token.
func (s Store) Save(t Token) error {
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, "token-*.tmp") // created with mode 0600
	if err != nil {
		return fmt.Errorf("save token: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("save token: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("save token: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.Path); err != nil {
		return fmt.Errorf("save token: %w", err)
	}
	return nil
}

// Load reads the saved token. It returns ErrNotLoggedIn when there is none.
// It does not check the expiry: use LoadValid for that.
func (s Store) Load() (Token, error) {
	var t Token
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return t, ErrNotLoggedIn
	}
	if err != nil {
		return t, fmt.Errorf("read token: %w", err)
	}
	if err := json.Unmarshal(data, &t); err != nil {
		return t, fmt.Errorf("token file %s is damaged, run linkedin-mcp login: %w", s.Path, err)
	}
	if t.AccessToken == "" {
		return t, ErrNotLoggedIn
	}
	return t, nil
}

// LoadValid reads the saved token and returns ErrExpired if it is out of
// date. Commands that call LinkedIn should use this.
func (s Store) LoadValid(now time.Time) (Token, error) {
	t, err := s.Load()
	if err != nil {
		return t, err
	}
	if t.Expired(now) {
		return t, ErrExpired
	}
	return t, nil
}

// Delete removes the saved token. It reports whether there was one.
func (s Store) Delete() (bool, error) {
	err := os.Remove(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("delete token: %w", err)
	}
	return true, nil
}
