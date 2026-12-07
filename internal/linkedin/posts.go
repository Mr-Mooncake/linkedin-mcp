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

// Post is what to publish: text, plus at most one of an image or a link.
type Post struct {
	Text    string
	Image   *Image   // optional
	Article *Article // optional; shown as a link card
}

// Image is an uploaded image to attach to a post.
type Image struct {
	URN     string // from UploadImage
	AltText string
}

// Article is a link shown as a card under the post text. LinkedIn does not
// read the page for API posts, so the title has to be given here.
type Article struct {
	URL         string
	Title       string
	Description string // optional
}

// payload is the request body of the Posts API for a public feed post.
type payload struct {
	Author         string       `json:"author"`
	Commentary     string       `json:"commentary"`
	Visibility     string       `json:"visibility"`
	Distribution   distribution `json:"distribution"`
	Content        *content     `json:"content,omitempty"`
	LifecycleState string       `json:"lifecycleState"`
	NoReshare      bool         `json:"isReshareDisabledByAuthor"`
}

type distribution struct {
	FeedDistribution string   `json:"feedDistribution"`
	TargetEntities   []string `json:"targetEntities"`
	ThirdParty       []string `json:"thirdPartyDistributionChannels"`
}

type content struct {
	Media   *media   `json:"media,omitempty"`
	Article *article `json:"article,omitempty"`
}

type media struct {
	ID      string `json:"id"`
	AltText string `json:"altText"`
}

type article struct {
	Source      string `json:"source"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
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

// ValidateArticle checks a link: a full http or https URL, and a title.
func ValidateArticle(a Article) error {
	u, err := url.Parse(a.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%q is not a full web address (it should start with https://)", a.URL)
	}
	if strings.TrimSpace(a.Title) == "" {
		return errors.New("a link needs a title: LinkedIn does not read the page to find one")
	}
	return nil
}

// Validate checks the whole post before it is sent.
func (p Post) Validate() error {
	if err := ValidateText(p.Text); err != nil {
		return err
	}
	if p.Image != nil && p.Article != nil {
		return errors.New("a post can have an image or a link, not both")
	}
	if p.Image != nil {
		if !strings.HasPrefix(p.Image.URN, "urn:li:image:") {
			return fmt.Errorf("%q is not an image URN", p.Image.URN)
		}
		if err := ValidateAltText(p.Image.AltText); err != nil {
			return err
		}
	}
	if p.Article != nil {
		if err := ValidateArticle(*p.Article); err != nil {
			return err
		}
	}
	return nil
}

// CreateTextPost publishes a public text-only post. See CreatePost.
func (c *Client) CreateTextPost(ctx context.Context, author, text string) (string, error) {
	return c.CreatePost(ctx, author, Post{Text: text})
}

// CreatePost publishes a public post on the member's feed and returns the
// new post's URN, such as urn:li:share:123.
//
// author is the member's person URN (urn:li:person:<sub>). The post text
// is plain text; it is escaped here, so callers must not escape it
// themselves.
func (c *Client) CreatePost(ctx context.Context, author string, p Post) (string, error) {
	if !strings.HasPrefix(author, "urn:li:person:") {
		return "", fmt.Errorf("author %q is not a person URN", author)
	}
	if err := p.Validate(); err != nil {
		return "", err
	}

	body := payload{
		Author:     author,
		Commentary: EscapeText(p.Text),
		Visibility: "PUBLIC",
		Distribution: distribution{
			FeedDistribution: "MAIN_FEED",
			TargetEntities:   []string{},
			ThirdParty:       []string{},
		},
		LifecycleState: "PUBLISHED",
	}
	switch {
	case p.Image != nil:
		body.Content = &content{Media: &media{ID: p.Image.URN, AltText: p.Image.AltText}}
	case p.Article != nil:
		body.Content = &content{Article: &article{
			Source:      p.Article.URL,
			Title:       p.Article.Title,
			Description: p.Article.Description,
		}}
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
