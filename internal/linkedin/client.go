// Package linkedin is the LinkedIn API client: userinfo, posts, and images.
//
// All calls to LinkedIn live here, so an API change touches one package.
package linkedin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultBaseURL is the host for all LinkedIn API calls.
const DefaultBaseURL = "https://api.linkedin.com"

// ErrUnauthorized means LinkedIn rejected the access token. It has expired
// or was revoked, and the user has to log in again.
var ErrUnauthorized = errors.New("LinkedIn rejected the access token: run linkedin-mcp login")

// Client calls the LinkedIn API on behalf of one member.
type Client struct {
	HTTP    *http.Client
	BaseURL string // no trailing slash; tests point this at a fake server
	Token   string
}

// New returns a Client for the real LinkedIn API.
func New(token string) *Client {
	return &Client{
		HTTP:    &http.Client{Timeout: 30 * time.Second},
		BaseURL: DefaultBaseURL,
		Token:   token,
	}
}

// UserInfo is the response of the OpenID Connect userinfo endpoint.
// LinkedIn also returns a locale object, which this tool does not need.
type UserInfo struct {
	Sub           string `json:"sub"`
	Name          string `json:"name"`
	GivenName     string `json:"given_name"`
	FamilyName    string `json:"family_name"`
	Picture       string `json:"picture"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
}

// PersonURN returns the URN used as the author of this member's posts.
func (u UserInfo) PersonURN() string {
	return "urn:li:person:" + u.Sub
}

// UserInfo fetches the profile of the member who owns the token.
func (c *Client) UserInfo(ctx context.Context) (UserInfo, error) {
	var info UserInfo
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/v2/userinfo", nil)
	if err != nil {
		return info, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return info, fmt.Errorf("call userinfo: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return info, ErrUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return info, fmt.Errorf("userinfo returned %s: %s", resp.Status, snippet(resp.Body))
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return info, fmt.Errorf("parse userinfo response: %w", err)
	}
	if info.Sub == "" {
		return info, errors.New("userinfo response has no sub field")
	}
	return info, nil
}

// snippet returns the start of an error body, enough to show LinkedIn's
// message without dumping a whole page into the terminal.
func snippet(r io.Reader) string {
	b, _ := io.ReadAll(io.LimitReader(r, 300))
	return strings.TrimSpace(string(b))
}
