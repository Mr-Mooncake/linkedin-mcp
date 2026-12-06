package auth

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestStoreRoundTrip(t *testing.T) {
	store := Store{Path: filepath.Join(t.TempDir(), "nested", "token.json")}
	want := Token{
		AccessToken: "tok-123",
		ExpiresAt:   time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC),
		PersonURN:   "urn:li:person:782bbtaQ",
		Name:        "Jane Doe",
	}

	if _, err := store.Load(); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("Load before Save: err = %v, want ErrNotLoggedIn", err)
	}
	if err := store.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.AccessToken != want.AccessToken || got.PersonURN != want.PersonURN ||
		got.Name != want.Name || !got.ExpiresAt.Equal(want.ExpiresAt) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(store.Path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("token file mode = %o, want 600", mode)
		}
	}

	// Saving again replaces the old token and leaves no temp files behind.
	want.AccessToken = "tok-456"
	if err := store.Save(want); err != nil {
		t.Fatalf("second Save: %v", err)
	}
	if got, _ := store.Load(); got.AccessToken != "tok-456" {
		t.Errorf("after second Save, token = %q", got.AccessToken)
	}
	entries, _ := os.ReadDir(filepath.Dir(store.Path))
	if len(entries) != 1 {
		t.Errorf("config dir has %d files, want only token.json", len(entries))
	}

	if removed, err := store.Delete(); err != nil || !removed {
		t.Errorf("Delete = %v, %v, want true, nil", removed, err)
	}
	if removed, err := store.Delete(); err != nil || removed {
		t.Errorf("second Delete = %v, %v, want false, nil", removed, err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrNotLoggedIn) {
		t.Errorf("Load after Delete: err = %v, want ErrNotLoggedIn", err)
	}
}

func TestLoadDamagedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Store{Path: path}.Load()
	if err == nil || errors.Is(err, ErrNotLoggedIn) {
		t.Errorf("err = %v, want a damaged-file error", err)
	}
}

func TestLoadValid(t *testing.T) {
	store := Store{Path: filepath.Join(t.TempDir(), "token.json")}
	expires := time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC)
	if err := store.Save(Token{AccessToken: "tok", ExpiresAt: expires}); err != nil {
		t.Fatal(err)
	}

	if _, err := store.LoadValid(expires.Add(-time.Hour)); err != nil {
		t.Errorf("before expiry: err = %v, want nil", err)
	}
	if _, err := store.LoadValid(expires); !errors.Is(err, ErrExpired) {
		t.Errorf("at expiry: err = %v, want ErrExpired", err)
	}
	if _, err := store.LoadValid(expires.Add(time.Hour)); !errors.Is(err, ErrExpired) {
		t.Errorf("after expiry: err = %v, want ErrExpired", err)
	}
}

func TestDaysLeft(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		left time.Duration
		want int
	}{
		{"sixty days", 60 * 24 * time.Hour, 60},
		{"rounds down", 6*24*time.Hour + 23*time.Hour, 6},
		{"under a day", 5 * time.Hour, 0},
		{"expired", -48 * time.Hour, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tok := Token{ExpiresAt: now.Add(tt.left)}
			if got := tok.DaysLeft(now); got != tt.want {
				t.Errorf("DaysLeft = %d, want %d", got, tt.want)
			}
		})
	}
}
