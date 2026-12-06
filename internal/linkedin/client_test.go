package linkedin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Client{HTTP: srv.Client(), BaseURL: srv.URL, Token: "test-token"}
}

func TestUserInfo(t *testing.T) {
	sample, err := os.ReadFile("../../testdata/userinfo.sample.json")
	if err != nil {
		t.Fatal(err)
	}
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/userinfo" {
			t.Errorf("path = %q, want /v2/userinfo", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q, want Bearer test-token", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(sample)
	})

	info, err := c.UserInfo(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.Sub != "782bbtaQ" || info.Name != "Jane Doe" || info.Email != "jane@example.com" {
		t.Errorf("got %+v", info)
	}
	if got, want := info.PersonURN(), "urn:li:person:782bbtaQ"; got != want {
		t.Errorf("PersonURN() = %q, want %q", got, want)
	}
}

func TestUserInfoErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantIs  error
		wantMsg string
	}{
		{"expired token", http.StatusUnauthorized, `{"message":"expired"}`, ErrUnauthorized, "linkedin-mcp login"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, nil, "boom"},
		{"not json", http.StatusOK, `<html>`, nil, "parse userinfo"},
		{"no sub", http.StatusOK, `{"name":"Jane"}`, nil, "no sub"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				w.Write([]byte(tt.body))
			})
			_, err := c.UserInfo(context.Background())
			if err == nil {
				t.Fatal("want an error")
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("err = %v, want errors.Is %v", err, tt.wantIs)
			}
			if !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("err = %v, want it to contain %q", err, tt.wantMsg)
			}
			if strings.Contains(err.Error(), "test-token") {
				t.Errorf("error leaks the token: %v", err)
			}
		})
	}
}
