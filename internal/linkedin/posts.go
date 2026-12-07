package linkedin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

// MaxPostLength is LinkedIn's limit on post text, in characters. It is
// checked before sending so the user gets a clear message, not a 400.
const MaxPostLength = 3000

// post is the request body of the Posts API for a public feed post.
type post struct {
	Author         string       `json:"author"`
	Commentary     string       `json:"commentary"`
	Visibility     string       `json:"visibility"`
	Distribution   distribution `json:"distribution"`
	LifecycleState string       `json:"lifecycleState"`
	NoReshare      bool         `json:"isReshareDisabledByAuthor"`
}

type distribution struct {
	FeedDistribution string   `json:"feedDistribution"`
	TargetEntities   []string `json:"targetEntities"`
	ThirdParty       []string `json:"thirdPartyDistributionChannels"`
}

// ValidateText checks post text before it is sent: not blank, and within
// LinkedIn's length limit.
func ValidateText(text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("the post text is empty")
	}
	if n := utf8.RuneCountInString(text); n > MaxPostLength {
		return fmt.Errorf("the post is %d characters long; LinkedIn allows %d", n, MaxPostLength)
	}
	return nil
}

// CreateTextPost publishes a public text post on the member's feed and
// returns the new post's URN, such as urn:li:share:123.
//
// author is the member's person URN (urn:li:person:<sub>). text is plain
// text; it is escaped here, so callers must not escape it themselves.
func (c *Client) CreateTextPost(ctx context.Context, author, text string) (string, error) {
	if !strings.HasPrefix(author, "urn:li:person:") {
		return "", fmt.Errorf("author %q is not a person URN", author)
	}
	if err := ValidateText(text); err != nil {
		return "", err
	}

	body := post{
		Author:     author,
		Commentary: EscapeText(text),
		Visibility: "PUBLIC",
		Distribution: distribution{
			FeedDistribution: "MAIN_FEED",
			TargetEntities:   []string{},
			ThirdParty:       []string{},
		},
		LifecycleState: "PUBLISHED",
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/rest/posts", body)
	if err != nil {
		return "", err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("create post: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		return "", newAPIError(resp)
	}
	urn := resp.Header.Get("x-restli-id")
	if urn == "" {
		return "", errors.New("LinkedIn created the post but did not return its ID")
	}
	return urn, nil
}

// DeletePost deletes one of the member's posts by URN. Deleting a post
// that is already gone succeeds, as it does on LinkedIn's side.
func (c *Client) DeletePost(ctx context.Context, urn string) error {
	if !isPostURN(urn) {
		return fmt.Errorf("%q is not a post URN (want urn:li:share:… or urn:li:ugcPost:…)", urn)
	}
	// The URN goes in the path with its colons encoded as %3A.
	req, err := c.newRequest(ctx, http.MethodDelete, "/rest/posts/"+url.QueryEscape(urn), nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-RestLi-Method", "DELETE")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("delete post: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		return newAPIError(resp)
	}
	return nil
}

// PostURL returns the address where a published post can be viewed.
func PostURL(urn string) string {
	return "https://www.linkedin.com/feed/update/" + urn + "/"
}

func isPostURN(urn string) bool {
	for _, prefix := range []string{"urn:li:share:", "urn:li:ugcPost:"} {
		if id, ok := strings.CutPrefix(urn, prefix); ok && id != "" {
			return true
		}
	}
	return false
}
