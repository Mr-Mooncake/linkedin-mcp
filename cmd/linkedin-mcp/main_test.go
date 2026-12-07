package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Mr-Mooncake/linkedin-mcp/internal/auth"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"no args prints usage", nil, 2, "", "Usage:"},
		{"help", []string{"help"}, 0, "Usage:", ""},
		{"version", []string{"version"}, 0, "linkedin-mcp 0.", ""},
		{"unknown command", []string{"nope"}, 2, "", `unknown command "nope"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := run(tt.args, &stdout, &stderr); got != tt.wantCode {
				t.Errorf("exit code = %d, want %d", got, tt.wantCode)
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout.String(), tt.wantStdout)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

// useTempConfigDir points the user config folder at a temp dir, so tests
// never touch a real token. It skips where that cannot be arranged.
func useTempConfigDir(t *testing.T) auth.Store {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp) // Linux
	t.Setenv("HOME", tmp)            // macOS
	t.Setenv("AppData", tmp)         // Windows
	t.Setenv("LINKEDIN_CLIENT_ID", "")
	t.Setenv("LINKEDIN_CLIENT_SECRET", "")
	t.Setenv("LINKEDIN_REDIRECT_PORT", "")

	store, err := tokenStore()
	if err != nil {
		t.Skipf("no user config dir here: %v", err)
	}
	if !strings.HasPrefix(store.Path, tmp) {
		t.Skipf("config dir %s is outside the temp dir", store.Path)
	}
	return store
}

func TestWhoamiAndLogout(t *testing.T) {
	store := useTempConfigDir(t)
	runCmd := func(cmd string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := run([]string{cmd}, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	if code, _, stderr := runCmd("whoami"); code != 1 || !strings.Contains(stderr, "not logged in") {
		t.Errorf("whoami with no token: code %d, stderr %q", code, stderr)
	}
	if code, stdout, _ := runCmd("logout"); code != 0 || !strings.Contains(stdout, "Already logged out") {
		t.Errorf("logout with no token: code %d, stdout %q", code, stdout)
	}

	tok := auth.Token{
		AccessToken: "tok-123",
		ExpiresAt:   time.Now().Add(30*24*time.Hour + time.Hour),
		PersonURN:   "urn:li:person:782bbtaQ",
		Name:        "Jane Doe",
	}
	if err := store.Save(tok); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCmd("whoami")
	if code != 0 || !strings.Contains(stdout, "Jane Doe") || !strings.Contains(stdout, "30 days") {
		t.Errorf("whoami: code %d, stdout %q", code, stdout)
	}
	if strings.Contains(stdout, "Warning") {
		t.Errorf("whoami warned with 30 days left: %q", stdout)
	}
	if strings.Contains(stdout, "tok-123") {
		t.Errorf("whoami printed the access token: %q", stdout)
	}

	tok.ExpiresAt = time.Now().Add(3*24*time.Hour + time.Hour)
	if err := store.Save(tok); err != nil {
		t.Fatal(err)
	}
	if _, stdout, _ := runCmd("whoami"); !strings.Contains(stdout, "expires soon") {
		t.Errorf("whoami with 3 days left did not warn: %q", stdout)
	}

	tok.ExpiresAt = time.Now().Add(-time.Hour)
	if err := store.Save(tok); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runCmd("whoami"); code != 1 || !strings.Contains(stderr, "linkedin-mcp login") {
		t.Errorf("whoami with expired token: code %d, stderr %q", code, stderr)
	}

	if code, stdout, _ := runCmd("logout"); code != 0 || !strings.Contains(stdout, "Logged out") {
		t.Errorf("logout: code %d, stdout %q", code, stdout)
	}
	if code, _, stderr := runCmd("whoami"); code != 1 || !strings.Contains(stderr, "not logged in") {
		t.Errorf("whoami after logout: code %d, stderr %q", code, stderr)
	}
}

func TestLoginNeedsClientID(t *testing.T) {
	useTempConfigDir(t)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"login"}, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "LINKEDIN_CLIENT_ID is not set") {
		t.Errorf("stderr = %q, want it to name LINKEDIN_CLIENT_ID", stderr.String())
	}
}
