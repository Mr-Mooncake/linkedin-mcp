package linkedin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const testAuthor = "urn:li:person:782bbtaQ"

// checkRestHeaders verifies the headers every /rest call must carry.
func checkRestHeaders(t *testing.T, r *http.Request) {
	t.Helper()
	want := map[string]string{
		"Authorization":             "Bearer test-token",
		"LinkedIn-Version":          DefaultVersion,
		"X-Restli-Protocol-Version": "2.0.0",
	}
	for name, value := range want {
		if got := r.Header.Get(name); got != value {
			t.Errorf("header %s = %q, want %q", name, got, value)
		}
	}
}

func TestCreateTextPost(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/rest/posts" {
			t.Errorf("request = %s %s, want POST /rest/posts", r.Method, r.URL.Path)
		}
		checkRestHeaders(t, r)
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}

		raw, _ := io.ReadAll(r.Body)
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("body is not JSON: %v\n%s", err, raw)
		}
		want := map[string]any{
			"author":         testAuthor,
			"commentary":     `Shipped Lem-In \(Go\) #golang`,
			"visibility":     "PUBLIC",
			"lifecycleState": "PUBLISHED",
			"distribution": map[string]any{
				"feedDistribution":               "MAIN_FEED",
				"targetEntities":                 []any{},
				"thirdPartyDistributionChannels": []any{},
			},
			"isReshareDisabledByAuthor": false,
		}
		gotJSON, _ := json.Marshal(got)
		wantJSON, _ := json.Marshal(want)
		if string(gotJSON) != string(wantJSON) {
			t.Errorf("body\n got %s\nwant %s", gotJSON, wantJSON)
		}

		w.Header().Set("x-restli-id", "urn:li:share:6844785523593134080")
		w.WriteHeader(http.StatusCreated)
	})

	urn, err := c.CreateTextPost(context.Background(), testAuthor, "Shipped Lem-In (Go) #golang")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if urn != "urn:li:share:6844785523593134080" {
		t.Errorf("urn = %q", urn)
	}
}

func TestCreateTextPostRejectsBadInput(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("LinkedIn was called for input that should fail locally")
	})
	tests := []struct {
		name    string
		author  string
		text    string
		wantErr string
	}{
		{"empty text", testAuthor, "", "empty"},
		{"blank text", testAuthor, " \n\t ", "empty"},
		{"too long", testAuthor, strings.Repeat("a", MaxPostLength+1), "3001 characters"},
		{"author is not a person", "urn:li:organization:1", "hi", "not a person URN"},
		{"no author", "", "hi", "not a person URN"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := c.CreateTextPost(context.Background(), tt.author, tt.text)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateTextCountsCharactersNotBytes(t *testing.T) {
	// 3000 three-byte characters are within the limit.
	if err := ValidateText(strings.Repeat("日", MaxPostLength)); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCreateTextPostWithoutID(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	_, err := c.CreateTextPost(context.Background(), testAuthor, "hi")
	if err == nil || !strings.Contains(err.Error(), "did not return its ID") {
		t.Errorf("err = %v", err)
	}
}

func TestDeletePost(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("method = %s, want DELETE", r.Method)
		}
		// RequestURI is the path as sent, before decoding.
		if want := "/rest/posts/urn%3Ali%3Ashare%3A6844785523593134080"; r.RequestURI != want {
			t.Errorf("request URI = %q, want %q", r.RequestURI, want)
		}
		checkRestHeaders(t, r)
		if got := r.Header.Get("X-RestLi-Method"); got != "DELETE" {
			t.Errorf("X-RestLi-Method = %q, want DELETE", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	if err := c.DeletePost(context.Background(), "urn:li:share:6844785523593134080"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestDeletePostRejectsBadURN(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("LinkedIn was called for a URN that should fail locally")
	})
	for _, urn := range []string{"", "12345", "urn:li:person:782bbtaQ", "urn:li:share:", "../userinfo"} {
		if err := c.DeletePost(context.Background(), urn); err == nil || !strings.Contains(err.Error(), "not a post URN") {
			t.Errorf("DeletePost(%q): err = %v", urn, err)
		}
	}
}

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantIs  error
		wantMsg []string
	}{
		{
			name:    "401 means log in again",
			status:  http.StatusUnauthorized,
			body:    `{"status":401,"code":"EXPIRED_ACCESS_TOKEN","message":"The token has expired"}`,
			wantIs:  ErrUnauthorized,
			wantMsg: []string{"linkedin-mcp login", "The token has expired"},
		},
		{
			name:    "403 means a missing permission",
			status:  http.StatusForbidden,
			body:    `{"status":403,"code":"ACCESS_DENIED","message":"Not enough permissions"}`,
			wantIs:  ErrForbidden,
			wantMsg: []string{"missing a permission", "Not enough permissions"},
		},
		{
			name:    "422 means invalid content",
			status:  http.StatusUnprocessableEntity,
			body:    `{"status":422,"code":"UNPROCESSABLE_ENTITY","message":"Duplicate post"}`,
			wantIs:  ErrInvalidContent,
			wantMsg: []string{"rejected the post content", "Duplicate post"},
		},
		{
			name:    "400 means invalid content",
			status:  http.StatusBadRequest,
			body:    `{"status":400,"code":"FIELD_LENGTH_TOO_LONG","message":"commentary length exceeds the allowed maximum"}`,
			wantIs:  ErrInvalidContent,
			wantMsg: []string{"rejected the post content", "exceeds the allowed maximum"},
		},
		{
			name:    "429 means the limit was hit",
			status:  http.StatusTooManyRequests,
			body:    `{"status":429,"code":"TOO_MANY_REQUESTS","message":"Throttled"}`,
			wantIs:  ErrRateLimited,
			wantMsg: []string{"limit was reached"},
		},
		{
			name:    "404 means not found",
			status:  http.StatusNotFound,
			body:    `{"status":404,"code":"NOT_FOUND","message":"No such post"}`,
			wantIs:  ErrNotFound,
			wantMsg: []string{"could not find that post"},
		},
		{
			name:    "other statuses show the code",
			status:  http.StatusServiceUnavailable,
			body:    `<html>down for maintenance</html>`,
			wantMsg: []string{"HTTP 503", "down for maintenance"},
		},
		{
			name:    "empty body",
			status:  http.StatusInternalServerError,
			body:    "",
			wantMsg: []string{"HTTP 500"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				w.Write([]byte(tt.body))
			})

			_, createErr := c.CreateTextPost(context.Background(), testAuthor, "hi")
			deleteErr := c.DeletePost(context.Background(), "urn:li:share:1")
			for _, err := range []error{createErr, deleteErr} {
				if err == nil {
					t.Fatal("want an error")
				}
				if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
					t.Errorf("err = %v, want errors.Is %v", err, tt.wantIs)
				}
				for _, msg := range tt.wantMsg {
					if !strings.Contains(err.Error(), msg) {
						t.Errorf("err = %q, want it to contain %q", err, msg)
					}
				}
				if strings.Contains(err.Error(), "test-token") {
					t.Errorf("error leaks the token: %v", err)
				}
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.Status != tt.status {
					t.Errorf("err is not an APIError with status %d: %#v", tt.status, err)
				}
			}
		})
	}
}

func TestLongErrorBodyIsCut(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		w.Write([]byte(strings.Repeat("x", 5000)))
	})
	err := c.DeletePost(context.Background(), "urn:li:share:1")
	if err == nil || len(err.Error()) > 400 {
		t.Errorf("error is %d bytes long, want it cut short", len(err.Error()))
	}
}

func TestPostURL(t *testing.T) {
	got := PostURL("urn:li:share:6844785523593134080")
	if want := "https://www.linkedin.com/feed/update/urn:li:share:6844785523593134080/"; got != want {
		t.Errorf("PostURL = %q, want %q", got, want)
	}
}

// postBody publishes p against a fake server and returns the JSON body sent.
func postBody(t *testing.T, p Post) map[string]any {
	t.Helper()
	var got map[string]any
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Errorf("body is not JSON: %v\n%s", err, raw)
		}
		w.Header().Set("x-restli-id", "urn:li:share:1")
		w.WriteHeader(http.StatusCreated)
	})
	if _, err := c.CreatePost(context.Background(), testAuthor, p); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return got
}

func TestCreatePostWithImage(t *testing.T) {
	body := postBody(t, Post{
		Text:  "New screenshot",
		Image: &Image{URN: "urn:li:image:C5610AQFj6TdYowm17w", AltText: "A terminal (dark theme)"},
	})
	got, _ := json.Marshal(body["content"])
	// Alt text is plain text: it is not escaped like the post text.
	want := `{"media":{"altText":"A terminal (dark theme)","id":"urn:li:image:C5610AQFj6TdYowm17w"}}`
	if string(got) != want {
		t.Errorf("content\n got %s\nwant %s", got, want)
	}
}

func TestCreatePostWithLink(t *testing.T) {
	body := postBody(t, Post{
		Text:    "My portfolio",
		Article: &Article{URL: "https://example.com/portfolio", Title: "Portfolio (2026)", Description: "Projects"},
	})
	got, _ := json.Marshal(body["content"])
	want := `{"article":{"description":"Projects","source":"https://example.com/portfolio","title":"Portfolio (2026)"}}`
	if string(got) != want {
		t.Errorf("content\n got %s\nwant %s", got, want)
	}

	body = postBody(t, Post{Text: "x", Article: &Article{URL: "https://example.com", Title: "T"}})
	if got, _ := json.Marshal(body["content"]); strings.Contains(string(got), "description") {
		t.Errorf("empty description was sent: %s", got)
	}
}

func TestTextPostHasNoContent(t *testing.T) {
	if body := postBody(t, Post{Text: "just text"}); body["content"] != nil {
		t.Errorf("text post has content: %v", body["content"])
	}
}

func TestCreatePostRejectsBadAttachments(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("LinkedIn was called for a post that should fail locally")
	})
	img := &Image{URN: "urn:li:image:x", AltText: "alt"}
	link := &Article{URL: "https://example.com", Title: "T"}
	tests := []struct {
		name    string
		post    Post
		wantErr string
	}{
		{"image and link", Post{Text: "x", Image: img, Article: link}, "not both"},
		{"image without alt text", Post{Text: "x", Image: &Image{URN: "urn:li:image:x"}}, "needs alt text"},
		{"not an image URN", Post{Text: "x", Image: &Image{URN: "/tmp/a.png", AltText: "alt"}}, "not an image URN"},
		{"link without title", Post{Text: "x", Article: &Article{URL: "https://example.com"}}, "needs a title"},
		{"link without scheme", Post{Text: "x", Article: &Article{URL: "example.com", Title: "T"}}, "not a full web address"},
		{"link with other scheme", Post{Text: "x", Article: &Article{URL: "file:///etc/passwd", Title: "T"}}, "not a full web address"},
		{"attachment but no text", Post{Text: "", Image: img}, "empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := c.CreatePost(context.Background(), testAuthor, tt.post)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}
