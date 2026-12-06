package auth

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	testClientID = "client-id"
	testSecret   = "client-secret"
	testToken    = "tok-123"
)

// fakeLinkedIn stands in for LinkedIn's token and userinfo endpoints.
func fakeLinkedIn(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/v2/accessToken", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("token request: %v", err)
		}
		want := map[string]string{
			"grant_type":    "authorization_code",
			"client_id":     testClientID,
			"client_secret": testSecret,
		}
		for k, v := range want {
			if got := r.PostForm.Get(k); got != v {
				t.Errorf("token request %s = %q, want %q", k, got, v)
			}
		}
		if !strings.HasSuffix(r.PostForm.Get("redirect_uri"), "/callback") {
			t.Errorf("token request redirect_uri = %q", r.PostForm.Get("redirect_uri"))
		}
		w.Header().Set("Content-Type", "application/json")
		if r.PostForm.Get("code") != "good-code" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_request","error_description":"bad code"}`))
			return
		}
		w.Write([]byte(`{"access_token":"` + testToken + `","expires_in":5184000}`))
	})
	mux.HandleFunc("/v2/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+testToken {
			t.Errorf("userinfo Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"sub":"782bbtaQ","name":"Jane Doe","locale":{"country":"US","language":"en"}}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// options returns Login options wired to the fake server. browser plays
// the user: it gets the consent URL and decides what to send the callback.
func options(srv *httptest.Server, out *bytes.Buffer, browser func(authURL string)) Options {
	return Options{
		ClientID:     testClientID,
		ClientSecret: testSecret,
		Addr:         "127.0.0.1:0",
		AuthURL:      srv.URL + "/oauth/v2/authorization",
		TokenURL:     srv.URL + "/oauth/v2/accessToken",
		APIBaseURL:   srv.URL,
		Out:          out,
		OpenBrowser: func(authURL string) error {
			go browser(authURL)
			return nil
		},
	}
}

// callback sends the browser's redirect and returns the HTTP status.
func callback(t *testing.T, authURL string, params url.Values) int {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Errorf("parse auth URL: %v", err)
		return 0
	}
	resp, err := http.Get(u.Query().Get("redirect_uri") + "?" + params.Encode())
	if err != nil {
		t.Errorf("callback request: %v", err)
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}

func stateOf(authURL string) string {
	u, _ := url.Parse(authURL)
	return u.Query().Get("state")
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestLogin(t *testing.T) {
	srv := fakeLinkedIn(t)
	var out bytes.Buffer
	var gotAuthURL string

	tok, err := Login(testContext(t), options(srv, &out, func(authURL string) {
		gotAuthURL = authURL
		callback(t, authURL, url.Values{"code": {"good-code"}, "state": {stateOf(authURL)}})
	}))
	if err != nil {
		t.Fatalf("Login: %v", err)
	}

	if tok.AccessToken != testToken || tok.PersonURN != "urn:li:person:782bbtaQ" || tok.Name != "Jane Doe" {
		t.Errorf("token = %+v", tok)
	}
	if days := tok.DaysLeft(time.Now()); days < 59 || days > 60 {
		t.Errorf("DaysLeft = %d, want about 60", days)
	}

	q, _ := url.Parse(gotAuthURL)
	if got := q.Query().Get("scope"); got != "openid profile email w_member_social" {
		t.Errorf("scope = %q", got)
	}
	if got := q.Query().Get("response_type"); got != "code" {
		t.Errorf("response_type = %q", got)
	}
	if len(stateOf(gotAuthURL)) < 20 {
		t.Errorf("state %q is too short to be random", stateOf(gotAuthURL))
	}

	for _, secret := range []string{testToken, testSecret} {
		if strings.Contains(out.String(), secret) {
			t.Errorf("output leaks %q:\n%s", secret, out.String())
		}
	}
}

func TestLoginRejectsWrongState(t *testing.T) {
	srv := fakeLinkedIn(t)
	var out bytes.Buffer
	var forgedStatus int

	tok, err := Login(testContext(t), options(srv, &out, func(authURL string) {
		// A forged callback must be refused and must not end the login.
		forgedStatus = callback(t, authURL, url.Values{"code": {"good-code"}, "state": {"forged"}})
		callback(t, authURL, url.Values{"code": {"good-code"}, "state": {stateOf(authURL)}})
	}))
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if forgedStatus != http.StatusBadRequest {
		t.Errorf("forged callback status = %d, want 400", forgedStatus)
	}
	if tok.AccessToken != testToken {
		t.Errorf("token = %+v", tok)
	}
}

func TestLoginFailures(t *testing.T) {
	tests := []struct {
		name    string
		params  url.Values
		wantErr string
	}{
		{
			name:    "user cancelled",
			params:  url.Values{"error": {"user_cancelled_login"}, "error_description": {"The user cancelled"}},
			wantErr: "user_cancelled_login",
		},
		{
			name:    "no code",
			params:  url.Values{},
			wantErr: "no code",
		},
		{
			name:    "code rejected by LinkedIn",
			params:  url.Values{"code": {"bad-code"}},
			wantErr: "exchange code for token",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeLinkedIn(t)
			var out bytes.Buffer
			_, err := Login(testContext(t), options(srv, &out, func(authURL string) {
				tt.params.Set("state", stateOf(authURL))
				callback(t, authURL, tt.params)
			}))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
			}
			if strings.Contains(err.Error(), testSecret) {
				t.Errorf("error leaks the client secret: %v", err)
			}
		})
	}
}

func TestLoginStopsWhenContextEnds(t *testing.T) {
	srv := fakeLinkedIn(t)
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := Login(ctx, options(srv, &out, func(string) {})) // user never comes back
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestLoginPortInUse(t *testing.T) {
	srv := fakeLinkedIn(t)
	var out bytes.Buffer
	o := options(srv, &out, func(string) {})
	o.Addr = strings.TrimPrefix(srv.URL, "http://") // already taken by the fake server

	_, err := Login(testContext(t), o)
	if err == nil || !strings.Contains(err.Error(), "start callback server") {
		t.Errorf("err = %v, want a callback server error", err)
	}
}
