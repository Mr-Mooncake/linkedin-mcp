package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"golang.org/x/oauth2"

	"github.com/Mr-Mooncake/linkedin-mcp/internal/linkedin"
)

const (
	// DefaultAddr is where the callback server listens. It is bound to the
	// loopback interface only, so other machines cannot reach it.
	DefaultAddr = "127.0.0.1:8765"

	defaultAuthURL  = "https://www.linkedin.com/oauth/v2/authorization"
	defaultTokenURL = "https://www.linkedin.com/oauth/v2/accessToken"

	// LinkedIn access tokens last 60 days. Used only if the token response
	// does not say when it expires.
	defaultLifetime = 60 * 24 * time.Hour
)

// Scopes are what the app asks the member to allow: sign in, and post.
var Scopes = []string{"openid", "profile", "email", "w_member_social"}

// Options configures Login. Only ClientID and ClientSecret are required;
// the rest have defaults and exist so tests can use fake servers.
type Options struct {
	ClientID     string
	ClientSecret string

	Addr       string // callback listen address, default DefaultAddr
	AuthURL    string
	TokenURL   string
	APIBaseURL string

	Out         io.Writer          // where instructions are printed
	OpenBrowser func(string) error // default tries the system browser
}

func (o *Options) setDefaults() {
	if o.Addr == "" {
		o.Addr = DefaultAddr
	}
	if o.AuthURL == "" {
		o.AuthURL = defaultAuthURL
	}
	if o.TokenURL == "" {
		o.TokenURL = defaultTokenURL
	}
	if o.APIBaseURL == "" {
		o.APIBaseURL = linkedin.DefaultBaseURL
	}
	if o.Out == nil {
		o.Out = io.Discard
	}
	if o.OpenBrowser == nil {
		o.OpenBrowser = openBrowser
	}
}

// Login runs the OAuth authorization code flow: it sends the user to
// LinkedIn's consent screen, waits for the redirect on a local server,
// swaps the code for an access token, and looks up who the token belongs
// to. It returns when the login finishes, fails, or ctx is done.
//
// The access token is never written to o.Out.
func Login(ctx context.Context, o Options) (Token, error) {
	o.setDefaults()

	ln, err := net.Listen("tcp", o.Addr)
	if err != nil {
		return Token{}, fmt.Errorf("start callback server on %s: %w", o.Addr, err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	conf := &oauth2.Config{
		ClientID:     o.ClientID,
		ClientSecret: o.ClientSecret,
		RedirectURL:  fmt.Sprintf("http://localhost:%d/callback", port),
		Scopes:       Scopes,
		Endpoint: oauth2.Endpoint{
			AuthURL:  o.AuthURL,
			TokenURL: o.TokenURL,
			// LinkedIn wants the client ID and secret in the form body.
			AuthStyle: oauth2.AuthStyleInParams,
		},
	}

	// The state value ties the callback to this login attempt. Without it,
	// another site could send the browser to our callback with its own code.
	state := rand.Text()

	type result struct {
		tok *oauth2.Token
		err error
	}
	done := make(chan result, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			// Not our login attempt. Refuse it and keep waiting for the
			// real one, so a stray request cannot cancel the login.
			http.Error(w, "State mismatch. This request did not come from your login.", http.StatusBadRequest)
			return
		}

		var res result
		switch {
		case q.Get("error") != "":
			res.err = fmt.Errorf("LinkedIn refused the login: %s: %s", q.Get("error"), q.Get("error_description"))
		case q.Get("code") == "":
			res.err = errors.New("LinkedIn's redirect had no code")
		default:
			res.tok, res.err = conf.Exchange(ctx, q.Get("code"))
			if res.err != nil {
				res.err = fmt.Errorf("exchange code for token: %w", res.err)
			}
		}

		if res.err != nil {
			http.Error(w, "Login failed. Check the terminal for the reason.", http.StatusBadRequest)
		} else {
			fmt.Fprintln(w, "Logged in. You can close this tab.")
		}
		select {
		case done <- res:
		default: // a result was already delivered
		}
	})

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()

	authURL := conf.AuthCodeURL(state)
	fmt.Fprintf(o.Out, "Open this URL in your browser to log in to LinkedIn:\n\n  %s\n\n", authURL)
	if err := o.OpenBrowser(authURL); err == nil {
		fmt.Fprintln(o.Out, "(Tried to open it for you.)")
	}
	fmt.Fprintf(o.Out, "Waiting for LinkedIn to redirect back to %s ...\n", conf.RedirectURL)

	var tok *oauth2.Token
	select {
	case res := <-done:
		if res.err != nil {
			return Token{}, res.err
		}
		tok = res.tok
	case <-ctx.Done():
		return Token{}, fmt.Errorf("login was not completed: %w", ctx.Err())
	}

	api := linkedin.New(tok.AccessToken)
	api.BaseURL = o.APIBaseURL
	info, err := api.UserInfo(ctx)
	if err != nil {
		return Token{}, fmt.Errorf("look up the logged-in member: %w", err)
	}

	expires := tok.Expiry
	if expires.IsZero() {
		expires = time.Now().Add(defaultLifetime)
	}
	return Token{
		AccessToken: tok.AccessToken,
		ExpiresAt:   expires,
		PersonURN:   info.PersonURN(),
		Name:        info.Name,
	}, nil
}
