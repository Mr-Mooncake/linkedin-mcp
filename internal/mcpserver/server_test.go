package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Mr-Mooncake/linkedin-mcp/internal/auth"
	"github.com/Mr-Mooncake/linkedin-mcp/internal/drafts"
	"github.com/Mr-Mooncake/linkedin-mcp/internal/linkedin"
	"github.com/Mr-Mooncake/linkedin-mcp/internal/profile"
)

var testNow = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

const (
	testToken  = "tok-123"
	testAuthor = "urn:li:person:782bbtaQ"
)

// fakeAPI records what the tools ask LinkedIn to do.
type fakeAPI struct {
	token     string
	posted    []string // text of each post created
	posts     []linkedin.Post
	authors   []string
	uploaded  []string // path of each image uploaded
	deleted   []string
	createErr error
	uploadErr error
	deleteErr error
}

func (f *fakeAPI) UserInfo(context.Context) (linkedin.UserInfo, error) {
	return linkedin.UserInfo{Sub: "782bbtaQ", Name: "Jane Doe"}, nil
}

func (f *fakeAPI) UploadImage(_ context.Context, owner, path string) (string, error) {
	if f.uploadErr != nil {
		return "", f.uploadErr
	}
	f.uploaded = append(f.uploaded, path)
	return "urn:li:image:IMG1", nil
}

func (f *fakeAPI) CreatePost(_ context.Context, author string, p linkedin.Post) (string, error) {
	if f.createErr != nil {
		return "", f.createErr
	}
	f.authors = append(f.authors, author)
	f.posted = append(f.posted, p.Text)
	f.posts = append(f.posts, p)
	return "urn:li:share:1000", nil
}

func (f *fakeAPI) DeletePost(_ context.Context, urn string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, urn)
	return nil
}

// env is a server wired to a fake LinkedIn, with a connected MCP client.
type env struct {
	t      *testing.T
	api    *fakeAPI
	drafts *drafts.Store
	tokens auth.Store
	client *mcp.ClientSession
}

// newEnv starts the server. loggedIn says whether a valid token is saved.
func newEnv(t *testing.T, loggedIn bool) *env {
	t.Helper()
	dir := t.TempDir()
	e := &env{
		t:      t,
		api:    &fakeAPI{},
		drafts: drafts.New(filepath.Join(dir, "drafts.json")),
		tokens: auth.Store{Path: filepath.Join(dir, "token.json")},
	}
	if loggedIn {
		e.saveToken(testNow.Add(30*24*time.Hour + time.Hour))
	}

	srv := New(Deps{
		Drafts: e.drafts,
		Tokens: e.tokens,
		NewAPI: func(token string) API {
			e.api.token = token
			return e.api
		},
		Now: func() time.Time { return testNow },
	})

	ctx := context.Background()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, serverSide, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { ss.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	e.client, err = client.Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { e.client.Close() })
	return e
}

func (e *env) saveToken(expires time.Time) {
	e.t.Helper()
	err := e.tokens.Save(auth.Token{AccessToken: testToken, ExpiresAt: expires, PersonURN: testAuthor, Name: "Jane Doe"})
	if err != nil {
		e.t.Fatal(err)
	}
}

// call runs a tool and decodes its structured output into out (if not nil).
// It fails the test if the tool reports an error.
func (e *env) call(name string, args map[string]any, out any) {
	e.t.Helper()
	res := e.rawCall(name, args)
	if res.IsError {
		e.t.Fatalf("%s failed: %s", name, text(res))
	}
	if out == nil {
		return
	}
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		e.t.Fatalf("%s output %s: %v", name, data, err)
	}
}

// callErr runs a tool that should fail and returns its error message.
func (e *env) callErr(name string, args map[string]any) string {
	e.t.Helper()
	res := e.rawCall(name, args)
	if !res.IsError {
		e.t.Fatalf("%s succeeded, want an error; result: %s", name, text(res))
	}
	return text(res)
}

func (e *env) rawCall(name string, args map[string]any) *mcp.CallToolResult {
	e.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res, err := e.client.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		e.t.Fatalf("%s: protocol error: %v", name, err)
	}
	return res
}

func text(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func (e *env) draftCount() int {
	e.t.Helper()
	list, err := e.drafts.List()
	if err != nil {
		e.t.Fatal(err)
	}
	return len(list)
}

func TestToolList(t *testing.T) {
	e := newEnv(t, true)
	res, err := e.client.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Description == "" {
			t.Errorf("tool %s has no description", tool.Name)
		}
	}
	slices.Sort(names)
	want := []string{"create_draft", "delete_post", "discard_draft", "list_drafts", "publish_draft", "read_profile_export", "whoami"}
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}
}

// The safety rule: publish_draft must not be able to carry post text.
func TestPublishDraftTakesOnlyAnID(t *testing.T) {
	e := newEnv(t, true)
	res, err := e.client.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "publish_draft" {
			continue
		}
		data, _ := json.Marshal(tool.InputSchema)
		var schema struct {
			Properties           map[string]any `json:"properties"`
			AdditionalProperties any            `json:"additionalProperties"`
		}
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Fatal(err)
		}
		if len(schema.Properties) != 1 || schema.Properties["id"] == nil {
			t.Errorf("publish_draft input schema = %s, want only an id", data)
		}
		if schema.AdditionalProperties != false {
			t.Errorf("publish_draft allows extra properties: %s", data)
		}
	}

	// Sending text anyway is refused, and nothing is posted.
	msg := e.callErr("publish_draft", map[string]any{"id": "x", "text": "sneaky"})
	if len(e.api.posted) != 0 {
		t.Errorf("a post went out: %v (error was %q)", e.api.posted, msg)
	}
}

func TestDraftPublishDeleteFlow(t *testing.T) {
	e := newEnv(t, true)
	const postText = "Shipped Lem-In (Go) #golang"

	var draft draftOut
	e.call("create_draft", map[string]any{"text": postText}, &draft)
	if draft.ID == "" || draft.Text != postText || draft.Characters != len(postText) {
		t.Errorf("create_draft = %+v", draft)
	}
	if len(e.api.posted) != 0 {
		t.Fatal("create_draft published something")
	}

	var list listDraftsOut
	e.call("list_drafts", nil, &list)
	if len(list.Drafts) != 1 || list.Drafts[0].ID != draft.ID {
		t.Errorf("list_drafts = %+v", list)
	}

	var published publishOut
	e.call("publish_draft", map[string]any{"id": draft.ID}, &published)
	if published.PostURN != "urn:li:share:1000" || published.Text != postText || published.Warning != "" {
		t.Errorf("publish_draft = %+v", published)
	}
	if want := "https://www.linkedin.com/feed/update/urn:li:share:1000/"; published.URL != want {
		t.Errorf("url = %q, want %q", published.URL, want)
	}
	// The client gets the plain text; escaping is the client's job.
	if !slices.Equal(e.api.posted, []string{postText}) || !slices.Equal(e.api.authors, []string{testAuthor}) {
		t.Errorf("posted %v as %v", e.api.posted, e.api.authors)
	}
	if e.api.token != testToken {
		t.Errorf("API client built with token %q", e.api.token)
	}
	if e.draftCount() != 0 {
		t.Error("draft still saved after publishing")
	}

	// Publishing the same draft twice must not post twice.
	e.callErr("publish_draft", map[string]any{"id": draft.ID})
	if len(e.api.posted) != 1 {
		t.Errorf("posted %d times, want 1", len(e.api.posted))
	}

	var deleted deletePostOut
	e.call("delete_post", map[string]any{"post_urn": published.PostURN}, &deleted)
	if !slices.Equal(e.api.deleted, []string{"urn:li:share:1000"}) {
		t.Errorf("deleted = %v", e.api.deleted)
	}
	// It is no longer on record, so a second delete is refused.
	e.callErr("delete_post", map[string]any{"post_urn": published.PostURN})
}

func TestDeletePostOnlyDeletesOwnPosts(t *testing.T) {
	e := newEnv(t, true)
	msg := e.callErr("delete_post", map[string]any{"post_urn": "urn:li:share:999"})
	if !strings.Contains(msg, "not published with this tool") {
		t.Errorf("error = %q", msg)
	}
	if len(e.api.deleted) != 0 {
		t.Errorf("LinkedIn was asked to delete %v", e.api.deleted)
	}
}

func TestDeletePostAlreadyGoneOnLinkedIn(t *testing.T) {
	e := newEnv(t, true)
	d, _ := e.drafts.Create("text", testNow)
	if err := e.drafts.MarkPublished(d.ID, "urn:li:share:5", testNow); err != nil {
		t.Fatal(err)
	}
	e.api.deleteErr = fmt.Errorf("delete: %w", linkedin.ErrNotFound)

	e.call("delete_post", map[string]any{"post_urn": "urn:li:share:5"}, nil)
	if has, _ := e.drafts.HasPost("urn:li:share:5"); has {
		t.Error("post is still on record")
	}
}

func TestDeletePostKeepsRecordWhenLinkedInFails(t *testing.T) {
	e := newEnv(t, true)
	d, _ := e.drafts.Create("text", testNow)
	if err := e.drafts.MarkPublished(d.ID, "urn:li:share:5", testNow); err != nil {
		t.Fatal(err)
	}
	e.api.deleteErr = linkedin.ErrRateLimited

	e.callErr("delete_post", map[string]any{"post_urn": "urn:li:share:5"})
	if has, _ := e.drafts.HasPost("urn:li:share:5"); !has {
		t.Error("record was removed although the post is still live")
	}
}

func TestCreateDraftRejectsBadText(t *testing.T) {
	e := newEnv(t, true)
	tests := []struct {
		name    string
		text    string
		wantErr string
	}{
		{"empty", "", "empty"},
		{"blank", "  \n ", "empty"},
		{"too long", strings.Repeat("a", linkedin.MaxPostLength+1), "3001 characters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := e.callErr("create_draft", map[string]any{"text": tt.text})
			if !strings.Contains(msg, tt.wantErr) {
				t.Errorf("error = %q, want it to contain %q", msg, tt.wantErr)
			}
		})
	}
	if e.draftCount() != 0 {
		t.Error("a rejected draft was saved")
	}
}

func TestDraftsWorkWithoutLogin(t *testing.T) {
	e := newEnv(t, false)
	var draft draftOut
	e.call("create_draft", map[string]any{"text": "offline draft"}, &draft)
	e.call("list_drafts", nil, nil)
	e.call("discard_draft", map[string]any{"id": draft.ID}, nil)
	if e.draftCount() != 0 {
		t.Error("draft was not discarded")
	}
}

func TestUnknownDraftID(t *testing.T) {
	e := newEnv(t, true)
	for _, tool := range []string{"publish_draft", "discard_draft"} {
		msg := e.callErr(tool, map[string]any{"id": "nope"})
		if !strings.Contains(msg, "no draft with ID") || !strings.Contains(msg, "list_drafts") {
			t.Errorf("%s error = %q", tool, msg)
		}
	}
	if len(e.api.posted) != 0 {
		t.Error("something was posted")
	}
}

func TestToolsNeedAValidLogin(t *testing.T) {
	tests := []struct {
		name  string
		setup func(e *env)
		want  string
	}{
		{"not logged in", func(e *env) {}, "not logged in"},
		{"expired", func(e *env) { e.saveToken(testNow.Add(-time.Hour)) }, "expired"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, false)
			tt.setup(e)
			d, _ := e.drafts.Create("text", testNow)

			for tool, args := range map[string]map[string]any{
				"whoami":        nil,
				"publish_draft": {"id": d.ID},
			} {
				msg := e.callErr(tool, args)
				if !strings.Contains(msg, tt.want) || !strings.Contains(msg, "linkedin-mcp login") {
					t.Errorf("%s error = %q, want %q and the login command", tool, msg, tt.want)
				}
			}
			if len(e.api.posted) != 0 {
				t.Error("something was posted without a valid login")
			}
			if e.draftCount() != 1 {
				t.Error("the draft was lost")
			}
		})
	}
}

func TestPublishFailureKeepsDraft(t *testing.T) {
	e := newEnv(t, true)
	e.api.createErr = linkedin.ErrForbidden
	d, _ := e.drafts.Create("text", testNow)

	msg := e.callErr("publish_draft", map[string]any{"id": d.ID})
	if !strings.Contains(msg, "missing a permission") {
		t.Errorf("error = %q", msg)
	}
	if strings.Contains(msg, testToken) {
		t.Errorf("error leaks the token: %q", msg)
	}
	if e.draftCount() != 1 {
		t.Error("the draft was lost after a failed publish")
	}
}

func TestWhoami(t *testing.T) {
	e := newEnv(t, true)
	var out whoamiOut
	e.call("whoami", nil, &out)
	want := whoamiOut{Name: "Jane Doe", PersonURN: testAuthor, DaysLeft: 30, ExpiresOn: "2027-01-06"}
	if out != want {
		t.Errorf("whoami = %+v, want %+v", out, want)
	}

	e.saveToken(testNow.Add(3*24*time.Hour + time.Hour))
	e.call("whoami", nil, &out)
	if out.DaysLeft != 3 || !strings.Contains(out.Warning, "linkedin-mcp login") {
		t.Errorf("whoami with 3 days left = %+v, want a warning", out)
	}
}

// writePNG creates a small valid PNG and returns its full path.
func writePNG(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImageDraftFlow(t *testing.T) {
	e := newEnv(t, true)
	path := writePNG(t)

	var draft draftOut
	e.call("create_draft", map[string]any{
		"text": "New screenshot", "image_path": path, "image_alt_text": "  A terminal  ",
	}, &draft)
	if draft.ImagePath != path || draft.ImageAltText != "A terminal" {
		t.Errorf("create_draft = %+v", draft)
	}
	if len(e.api.uploaded) != 0 {
		t.Fatal("the image was uploaded before publishing")
	}

	var published publishOut
	e.call("publish_draft", map[string]any{"id": draft.ID}, &published)
	if !slices.Equal(e.api.uploaded, []string{path}) {
		t.Errorf("uploaded = %v, want %v", e.api.uploaded, path)
	}
	if len(e.api.posts) != 1 {
		t.Fatalf("posted %d times, want 1", len(e.api.posts))
	}
	got := e.api.posts[0]
	if got.Image == nil || got.Image.URN != "urn:li:image:IMG1" || got.Image.AltText != "A terminal" || got.Article != nil {
		t.Errorf("post = %+v, image = %+v", got, got.Image)
	}
}

func TestLinkDraftFlow(t *testing.T) {
	e := newEnv(t, true)
	var draft draftOut
	e.call("create_draft", map[string]any{
		"text": "My portfolio", "link_url": "https://example.com/me", "link_title": "Portfolio", "link_description": "Projects",
	}, &draft)
	if draft.LinkURL != "https://example.com/me" || draft.LinkTitle != "Portfolio" || draft.LinkDescription != "Projects" {
		t.Errorf("create_draft = %+v", draft)
	}

	e.call("publish_draft", map[string]any{"id": draft.ID}, nil)
	if len(e.api.posts) != 1 {
		t.Fatalf("posted %d times, want 1", len(e.api.posts))
	}
	got := e.api.posts[0]
	want := linkedin.Article{URL: "https://example.com/me", Title: "Portfolio", Description: "Projects"}
	if got.Article == nil || *got.Article != want || got.Image != nil {
		t.Errorf("article = %+v, want %+v", got.Article, want)
	}
	if len(e.api.uploaded) != 0 {
		t.Errorf("uploaded = %v for a link post", e.api.uploaded)
	}
}

func TestCreateDraftRejectsBadAttachments(t *testing.T) {
	e := newEnv(t, true)
	png := writePNG(t)
	notImage := filepath.Join(t.TempDir(), "notes.png")
	os.WriteFile(notImage, []byte("just text"), 0o600)

	tests := []struct {
		name    string
		args    map[string]any
		wantErr string
	}{
		{"image without alt text", map[string]any{"image_path": png}, "needs alt text"},
		{"alt text without image", map[string]any{"image_alt_text": "alt"}, "without image_path"},
		{"relative image path", map[string]any{"image_path": "shot.png", "image_alt_text": "alt"}, "must be a full path"},
		{"missing image", map[string]any{"image_path": filepath.Join(t.TempDir(), "nope.png"), "image_alt_text": "alt"}, "open image"},
		{"not an image", map[string]any{"image_path": notImage, "image_alt_text": "alt"}, "not a JPG, PNG, or GIF"},
		{"link without title", map[string]any{"link_url": "https://example.com"}, "needs a title"},
		{"title without link", map[string]any{"link_title": "T"}, "not a full web address"},
		{"bad link", map[string]any{"link_url": "example.com", "link_title": "T"}, "not a full web address"},
		{"image and link", map[string]any{"image_path": png, "image_alt_text": "alt", "link_url": "https://example.com", "link_title": "T"}, "not both"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.args["text"] = "some text"
			msg := e.callErr("create_draft", tt.args)
			if !strings.Contains(msg, tt.wantErr) {
				t.Errorf("error = %q, want it to contain %q", msg, tt.wantErr)
			}
		})
	}
	if e.draftCount() != 0 {
		t.Error("a rejected draft was saved")
	}
}

func TestImageUploadFailurePublishesNothing(t *testing.T) {
	e := newEnv(t, true)
	e.api.uploadErr = linkedin.ErrForbidden
	var draft draftOut
	e.call("create_draft", map[string]any{"text": "x", "image_path": writePNG(t), "image_alt_text": "alt"}, &draft)

	msg := e.callErr("publish_draft", map[string]any{"id": draft.ID})
	if !strings.Contains(msg, "nothing was published") {
		t.Errorf("error = %q", msg)
	}
	if len(e.api.posts) != 0 {
		t.Error("a post went out without its image")
	}
	if e.draftCount() != 1 {
		t.Error("the draft was lost")
	}
}

// An image deleted between drafting and publishing must stop the publish.
func TestImageGoneAtPublishTime(t *testing.T) {
	e := newEnv(t, true)
	path := writePNG(t)
	var draft draftOut
	e.call("create_draft", map[string]any{"text": "x", "image_path": path, "image_alt_text": "alt"}, &draft)
	os.Remove(path)
	e.api.uploadErr = fmt.Errorf("open image: %w", os.ErrNotExist)

	e.callErr("publish_draft", map[string]any{"id": draft.ID})
	if len(e.api.posts) != 0 {
		t.Error("a post went out without its image")
	}
}

func TestReadProfileExport(t *testing.T) {
	e := newEnv(t, false) // works without a login
	sample, err := filepath.Abs("../../testdata/export")
	if err != nil {
		t.Fatal(err)
	}

	var p profile.Profile
	e.call("read_profile_export", map[string]any{"path": sample}, &p)
	if p.Headline != "Junior Go developer" || len(p.Positions) != 2 || len(p.Skills) != 3 {
		t.Errorf("profile = %+v", p)
	}

	if msg := e.callErr("read_profile_export", map[string]any{"path": "testdata/export"}); !strings.Contains(msg, "must be a full path") {
		t.Errorf("relative path error = %q", msg)
	}
	if msg := e.callErr("read_profile_export", map[string]any{"path": t.TempDir()}); !strings.Contains(msg, "no LinkedIn export files") {
		t.Errorf("empty folder error = %q", msg)
	}
}

func TestReviewProfilePrompt(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()

	list, err := e.client.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Prompts) != 1 || list.Prompts[0].Name != "review_profile" {
		t.Fatalf("prompts = %+v", list.Prompts)
	}

	res, err := e.client.GetPrompt(ctx, &mcp.GetPromptParams{
		Name:      "review_profile",
		Arguments: map[string]string{"export_path": "/home/jane/export"},
	})
	if err != nil {
		t.Fatalf("GetPrompt: %v", err)
	}
	if len(res.Messages) != 1 {
		t.Fatalf("got %d messages, want 1", len(res.Messages))
	}
	msg, ok := res.Messages[0].Content.(*mcp.TextContent)
	if !ok {
		t.Fatalf("content is %T, want text", res.Messages[0].Content)
	}
	for _, want := range []string{"read_profile_export", `"/home/jane/export"`, "headline", "About", "paste"} {
		if !strings.Contains(msg.Text, want) {
			t.Errorf("prompt does not mention %q:\n%s", want, msg.Text)
		}
	}

	if _, err := e.client.GetPrompt(ctx, &mcp.GetPromptParams{Name: "review_profile"}); err == nil {
		t.Error("GetPrompt without export_path: want an error")
	}
}
