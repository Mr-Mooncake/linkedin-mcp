// Package linkedin is the LinkedIn API client: userinfo, posts, and images.
//
// All calls to LinkedIn live here, so an API change touches one package.
package linkedin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the host for all LinkedIn API calls.
	DefaultBaseURL = "https://api.linkedin.com"

	// DefaultVersion is the API version sent to the versioned /rest
	// endpoints, in YYYYMM form. LinkedIn supports each version for at
	// least a year, so this needs a bump about once a year.
	DefaultVersion = "202611"
)

// Client calls the LinkedIn API on behalf of one member.
type Client struct {
	HTTP    *http.Client
	BaseURL string // no trailing slash; tests point this at a fake server
	Token   string
	Version string // LinkedIn-Version header value, YYYYMM
}

// New returns a Client for the real LinkedIn API.
func New(token string) *Client {
	return &Client{
		HTTP:    &http.Client{Timeout: 30 * time.Second},
		BaseURL: DefaultBaseURL,
		Token:   token,
		Version: DefaultVersion,
	}
}

// newRequest builds a request with the headers LinkedIn needs. A non-nil
// body is sent as JSON. path must start with a slash and already be
// URL-encoded.
func (c *Client) newRequest(ctx context.Context, method, path string, body any) (*http.Request, error) {
	var payload *bytes.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request body: %w", err)
		}
		payload = bytes.NewReader(data)
	}

	var req *http.Request
	var err error
	if payload != nil {
		req, err = http.NewRequestWithContext(ctx, method, c.BaseURL+path, payload)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, c.BaseURL+path, nil)
	}
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// The versioned /rest endpoints need these two. The older /v2
	// endpoints, like userinfo, do not take a version.
	if strings.HasPrefix(path, "/rest/") {
		version := c.Version
		if version == "" {
			version = DefaultVersion
		}
		req.Header.Set("LinkedIn-Version", version)
		req.Header.Set("X-Restli-Protocol-Version", "2.0.0")
	}
	return req, nil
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
	req, err := c.newRequest(ctx, http.MethodGet, "/v2/userinfo", nil)
	if err != nil {
		return info, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return info, fmt.Errorf("call userinfo: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return info, newAPIError(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return info, fmt.Errorf("parse userinfo response: %w", err)
	}
	if info.Sub == "" {
		return info, errors.New("userinfo response has no sub field")
	}
	return info, nil
}
