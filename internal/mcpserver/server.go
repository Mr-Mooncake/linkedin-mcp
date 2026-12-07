// Package mcpserver defines the MCP tools and wires them to the other
// internal packages.
//
// The safety rule lives here: publish_draft takes a draft ID and nothing
// else, so the only text that can be posted is text saved by create_draft
// and shown to the user first.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Mr-Mooncake/linkedin-mcp/internal/auth"
	"github.com/Mr-Mooncake/linkedin-mcp/internal/drafts"
	"github.com/Mr-Mooncake/linkedin-mcp/internal/linkedin"
	"github.com/Mr-Mooncake/linkedin-mcp/internal/profile"
)

// Version is reported to MCP clients.
const Version = "0.1.0"

// warnDays is when whoami starts warning that the login is about to expire.
const warnDays = 7

// API is the part of the LinkedIn client the tools use. Tests supply a fake.
type API interface {
	UserInfo(ctx context.Context) (linkedin.UserInfo, error)
	UploadImage(ctx context.Context, owner, path string) (string, error)
	CreatePost(ctx context.Context, author string, p linkedin.Post) (string, error)
	DeletePost(ctx context.Context, urn string) error
}

// Deps is everything the tools need from outside this package.
type Deps struct {
	Drafts *drafts.Store
	Tokens auth.Store

	// NewAPI builds a LinkedIn client for an access token. Nil means the
	// real client.
	NewAPI func(accessToken string) API

	// Now returns the current time. Nil means time.Now.
	Now func() time.Time
}

func (d *Deps) setDefaults() {
	if d.NewAPI == nil {
		d.NewAPI = func(token string) API { return linkedin.New(token) }
	}
	if d.Now == nil {
		d.Now = time.Now
	}
}

// Run serves MCP over stdin and stdout until the client disconnects or ctx
// is done. While it runs, nothing else may write to stdout.
func Run(ctx context.Context, d Deps) error {
	return New(d).Run(ctx, &mcp.StdioTransport{})
}

// New builds the MCP server with all tools registered.
func New(d Deps) *mcp.Server {
	d.setDefaults()
	t := &tools{Deps: d}

	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "linkedin-mcp",
		Title:   "LinkedIn",
		Version: Version,
	}, &mcp.ServerOptions{
		Instructions: "Posts to the user's own LinkedIn profile. Always follow this order: " +
			"call create_draft, show the user the returned text in full, wait for them to approve it, " +
			"and only then call publish_draft with the draft ID. Never publish a draft the user has not seen and approved.",
	})

	no := false
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "whoami",
		Description: "Show which LinkedIn account is connected and how many days the login has left. Use it to check the connection works.",
		Annotations: &mcp.ToolAnnotations{Title: "Show connected account", ReadOnlyHint: true},
	}, t.whoami)

	mcp.AddTool(srv, &mcp.Tool{
		Name: "create_draft",
		Description: "Save a LinkedIn post as a local draft. Nothing is published. " +
			"A draft is text, plus optionally one image (image_path with image_alt_text) or one link (link_url with link_title), not both. " +
			"Returns a draft ID and the post exactly as it will appear. Show that to the user and get their approval before publishing.",
		Annotations: &mcp.ToolAnnotations{Title: "Save a draft post", DestructiveHint: &no, OpenWorldHint: &no},
	}, t.createDraft)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_drafts",
		Description: "List the saved drafts that have not been published, oldest first.",
		Annotations: &mcp.ToolAnnotations{Title: "List drafts", ReadOnlyHint: true, OpenWorldHint: &no},
	}, t.listDrafts)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "discard_draft",
		Description: "Delete a saved draft without publishing it.",
		Annotations: &mcp.ToolAnnotations{Title: "Discard a draft", OpenWorldHint: &no},
	}, t.discardDraft)

	mcp.AddTool(srv, &mcp.Tool{
		Name: "publish_draft",
		Description: "Publish one saved draft to the user's LinkedIn feed as a public post, and return the post's URL. " +
			"This is visible to everyone. Only call it after the user has read the draft's exact text and said to publish it. " +
			"To change the text, discard the draft and create a new one.",
		Annotations: &mcp.ToolAnnotations{Title: "Publish a draft to LinkedIn"},
	}, t.publishDraft)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "delete_post",
		Description: "Delete a LinkedIn post that was published with publish_draft. Takes the post URN that publish_draft returned. This cannot be undone.",
		Annotations: &mcp.ToolAnnotations{Title: "Delete a published post", IdempotentHint: true},
	}, t.deletePost)

	mcp.AddTool(srv, &mcp.Tool{
		Name: "read_profile_export",
		Description: "Read the user's LinkedIn profile (headline, About, experience, education, skills) from their LinkedIn data export, " +
			"so you can suggest rewrites. LinkedIn has no API for reading or changing a profile: the user applies any changes by hand. " +
			"Takes the folder made by unzipping the export from LinkedIn's Settings > Data privacy > Get a copy of your data.",
		Annotations: &mcp.ToolAnnotations{Title: "Read profile from data export", ReadOnlyHint: true, OpenWorldHint: &no},
	}, t.readProfileExport)

	srv.AddPrompt(&mcp.Prompt{
		Name:        "review_profile",
		Title:       "Review my LinkedIn profile",
		Description: "Read the profile from a LinkedIn data export and suggest a new headline, About section, and bullet points for each role.",
		Arguments: []*mcp.PromptArgument{{
			Name:        "export_path",
			Description: "Full path of the unzipped LinkedIn data export folder",
			Required:    true,
		}},
	}, reviewProfilePrompt)

	return srv
}

// tools holds the handlers. Each returns a typed output; the SDK turns it
// into the tool result, and turns a returned error into a tool error.
type tools struct {
	Deps
}

// api returns a LinkedIn client for the saved login, or an error that tells
// the user to log in.
func (t *tools) api() (API, auth.Token, error) {
	tok, err := t.Tokens.LoadValid(t.Now())
	if err != nil {
		return nil, auth.Token{}, err
	}
	return t.NewAPI(tok.AccessToken), tok, nil
}

type empty struct{}

type whoamiOut struct {
	Name      string `json:"name" jsonschema:"the member's name"`
	PersonURN string `json:"person_urn" jsonschema:"the URN posts are published under"`
	DaysLeft  int    `json:"days_left" jsonschema:"whole days until the login expires"`
	ExpiresOn string `json:"expires_on" jsonschema:"the date the login expires, YYYY-MM-DD"`
	Warning   string `json:"warning,omitempty" jsonschema:"set when the login expires soon"`
}

func (t *tools) whoami(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, whoamiOut, error) {
	api, tok, err := t.api()
	if err != nil {
		return nil, whoamiOut{}, err
	}
	info, err := api.UserInfo(ctx)
	if err != nil {
		return nil, whoamiOut{}, err
	}

	out := whoamiOut{
		Name:      info.Name,
		PersonURN: info.PersonURN(),
		DaysLeft:  tok.DaysLeft(t.Now()),
		ExpiresOn: tok.ExpiresAt.Format(time.DateOnly),
	}
	if out.DaysLeft < warnDays {
		out.Warning = "The login expires soon. Ask the user to run: linkedin-mcp login"
	}
	return nil, out, nil
}

type createDraftIn struct {
	Text string `json:"text" jsonschema:"the post text, as plain text. Up to 3000 characters. Hashtags like #golang work; @mentions do not."`

	ImagePath    string `json:"image_path,omitempty" jsonschema:"optional. Full path of a JPG, PNG, or GIF file on this computer to attach"`
	ImageAltText string `json:"image_alt_text,omitempty" jsonschema:"required with image_path. Describes the image for people who cannot see it"`

	LinkURL         string `json:"link_url,omitempty" jsonschema:"optional. A web address to show as a link card under the text"`
	LinkTitle       string `json:"link_title,omitempty" jsonschema:"required with link_url. The card's title; LinkedIn does not read it from the page"`
	LinkDescription string `json:"link_description,omitempty" jsonschema:"optional. A line of text under the card's title"`
}

type draftOut struct {
	ID         string `json:"id" jsonschema:"the draft ID to pass to publish_draft or discard_draft"`
	Text       string `json:"text" jsonschema:"the post text exactly as it will appear on LinkedIn"`
	Characters int    `json:"characters" jsonschema:"length of the text; LinkedIn allows 3000"`
	CreatedAt  string `json:"created_at" jsonschema:"when the draft was saved, RFC 3339"`

	ImagePath       string `json:"image_path,omitempty" jsonschema:"the image that will be attached"`
	ImageAltText    string `json:"image_alt_text,omitempty"`
	LinkURL         string `json:"link_url,omitempty" jsonschema:"the link that will be shown as a card"`
	LinkTitle       string `json:"link_title,omitempty"`
	LinkDescription string `json:"link_description,omitempty"`
}

func toDraftOut(d drafts.Draft) draftOut {
	return draftOut{
		ID:              d.ID,
		Text:            d.Text,
		Characters:      utf8.RuneCountInString(d.Text),
		CreatedAt:       d.CreatedAt.Format(time.RFC3339),
		ImagePath:       d.ImagePath,
		ImageAltText:    d.ImageAltText,
		LinkURL:         d.LinkURL,
		LinkTitle:       d.LinkTitle,
		LinkDescription: d.LinkDescription,
	}
}

func (t *tools) createDraft(_ context.Context, _ *mcp.CallToolRequest, in createDraftIn) (*mcp.CallToolResult, draftOut, error) {
	if err := linkedin.ValidateText(in.Text); err != nil {
		return nil, draftOut{}, err
	}
	d := drafts.Draft{Text: in.Text}

	hasImage := in.ImagePath != "" || in.ImageAltText != ""
	hasLink := in.LinkURL != "" || in.LinkTitle != "" || in.LinkDescription != ""
	switch {
	case hasImage && hasLink:
		return nil, draftOut{}, errors.New("a post can have an image or a link, not both")
	case hasImage:
		// Check the file now, so problems show up before the user approves.
		if in.ImagePath == "" {
			return nil, draftOut{}, errors.New("image_alt_text was given without image_path")
		}
		if !filepath.IsAbs(in.ImagePath) {
			return nil, draftOut{}, fmt.Errorf("image_path %q must be a full path, starting from the root folder", in.ImagePath)
		}
		if _, err := linkedin.ValidateImage(in.ImagePath); err != nil {
			return nil, draftOut{}, err
		}
		if err := linkedin.ValidateAltText(in.ImageAltText); err != nil {
			return nil, draftOut{}, err
		}
		d.ImagePath, d.ImageAltText = filepath.Clean(in.ImagePath), strings.TrimSpace(in.ImageAltText)
	case hasLink:
		link := linkedin.Article{URL: in.LinkURL, Title: strings.TrimSpace(in.LinkTitle), Description: strings.TrimSpace(in.LinkDescription)}
		if err := linkedin.ValidateArticle(link); err != nil {
			return nil, draftOut{}, err
		}
		d.LinkURL, d.LinkTitle, d.LinkDescription = link.URL, link.Title, link.Description
	}

	d, err := t.Drafts.CreateDraft(d, t.Now())
	if err != nil {
		return nil, draftOut{}, err
	}
	return nil, toDraftOut(d), nil
}

type listDraftsOut struct {
	Drafts []draftOut `json:"drafts"`
}

func (t *tools) listDrafts(_ context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, listDraftsOut, error) {
	list, err := t.Drafts.List()
	if err != nil {
		return nil, listDraftsOut{}, err
	}
	out := listDraftsOut{Drafts: make([]draftOut, 0, len(list))}
	for _, d := range list {
		out.Drafts = append(out.Drafts, toDraftOut(d))
	}
	return nil, out, nil
}

type draftIDIn struct {
	ID string `json:"id" jsonschema:"the draft ID returned by create_draft"`
}

type discardOut struct {
	Discarded string `json:"discarded" jsonschema:"the ID of the draft that was deleted"`
}

func (t *tools) discardDraft(_ context.Context, _ *mcp.CallToolRequest, in draftIDIn) (*mcp.CallToolResult, discardOut, error) {
	if err := t.Drafts.Delete(in.ID); err != nil {
		return nil, discardOut{}, draftError(in.ID, err)
	}
	return nil, discardOut{Discarded: in.ID}, nil
}

type publishOut struct {
	PostURN string `json:"post_urn" jsonschema:"the new post's URN; pass it to delete_post to remove the post"`
	URL     string `json:"url" jsonschema:"where the post can be viewed"`
	Text    string `json:"text" jsonschema:"the text that was published"`
	Warning string `json:"warning,omitempty" jsonschema:"set if the post went out but local bookkeeping failed"`
}

func (t *tools) publishDraft(ctx context.Context, _ *mcp.CallToolRequest, in draftIDIn) (*mcp.CallToolResult, publishOut, error) {
	d, err := t.Drafts.Get(in.ID)
	if err != nil {
		return nil, publishOut{}, draftError(in.ID, err)
	}
	api, tok, err := t.api()
	if err != nil {
		return nil, publishOut{}, err
	}

	post := linkedin.Post{Text: d.Text}
	switch {
	case d.ImagePath != "":
		imageURN, err := api.UploadImage(ctx, tok.PersonURN, d.ImagePath)
		if err != nil {
			return nil, publishOut{}, fmt.Errorf("the image could not be uploaded, so nothing was published: %w", err)
		}
		post.Image = &linkedin.Image{URN: imageURN, AltText: d.ImageAltText}
	case d.LinkURL != "":
		post.Article = &linkedin.Article{URL: d.LinkURL, Title: d.LinkTitle, Description: d.LinkDescription}
	}

	urn, err := api.CreatePost(ctx, tok.PersonURN, post)
	if err != nil {
		// The draft is kept, so the user can try again.
		return nil, publishOut{}, err
	}

	out := publishOut{PostURN: urn, URL: linkedin.PostURL(urn), Text: d.Text}
	if err := t.Drafts.MarkPublished(d.ID, urn, t.Now()); err != nil {
		// The post is live. Say so, and warn that the draft is still saved
		// so it is not published a second time.
		out.Warning = fmt.Sprintf("The post was published, but the draft could not be removed (%v). "+
			"Do not publish draft %s again; discard it.", err, d.ID)
	}
	return nil, out, nil
}

type deletePostIn struct {
	PostURN string `json:"post_urn" jsonschema:"the post URN returned by publish_draft, such as urn:li:share:123"`
}

type deletePostOut struct {
	Deleted string `json:"deleted" jsonschema:"the URN of the post that was deleted"`
}

func (t *tools) deletePost(ctx context.Context, _ *mcp.CallToolRequest, in deletePostIn) (*mcp.CallToolResult, deletePostOut, error) {
	known, err := t.Drafts.HasPost(in.PostURN)
	if err != nil {
		return nil, deletePostOut{}, err
	}
	if !known {
		return nil, deletePostOut{}, fmt.Errorf("post %q was not published with this tool, so it will not be deleted here", in.PostURN)
	}
	api, _, err := t.api()
	if err != nil {
		return nil, deletePostOut{}, err
	}
	// A post already deleted on LinkedIn is fine: clear the record anyway.
	if err := api.DeletePost(ctx, in.PostURN); err != nil && !errors.Is(err, linkedin.ErrNotFound) {
		return nil, deletePostOut{}, err
	}
	if err := t.Drafts.ForgetPost(in.PostURN); err != nil && !errors.Is(err, drafts.ErrNotFound) {
		return nil, deletePostOut{}, err
	}
	return nil, deletePostOut{Deleted: in.PostURN}, nil
}

// draftError gives an unknown draft ID a message that says what to do.
func draftError(id string, err error) error {
	if errors.Is(err, drafts.ErrNotFound) {
		return fmt.Errorf("there is no draft with ID %q; call list_drafts to see the saved drafts", id)
	}
	return err
}

type readProfileIn struct {
	Path string `json:"path" jsonschema:"full path of the unzipped LinkedIn data export folder, the one that holds Profile.csv"`
}

func (t *tools) readProfileExport(_ context.Context, _ *mcp.CallToolRequest, in readProfileIn) (*mcp.CallToolResult, profile.Profile, error) {
	if !filepath.IsAbs(in.Path) {
		return nil, profile.Profile{}, fmt.Errorf("path %q must be a full path, starting from the root folder", in.Path)
	}
	p, err := profile.Load(in.Path)
	if err != nil {
		return nil, profile.Profile{}, err
	}
	return nil, p, nil
}

// reviewProfilePrompt returns the instructions for a profile review. The
// user starts it from Claude Code's prompt menu.
func reviewProfilePrompt(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	path := strings.TrimSpace(req.Params.Arguments["export_path"])
	if path == "" {
		return nil, errors.New("export_path is required: the unzipped LinkedIn data export folder")
	}
	text := fmt.Sprintf(`Review my LinkedIn profile and suggest improvements.

1. Call the read_profile_export tool with path %q to read my current profile.
2. Then give me, each in its own block that I can copy and paste straight into LinkedIn:
   - A new headline (at most 220 characters).
   - A new About section (at most 2,600 characters), in first person.
   - For each role in my experience: 3 to 5 bullet points. Start each with a verb, and keep the numbers and facts that are in my export.
   - Up to 10 skills to add or reorder, most relevant first.
3. Use only facts from the export. Where a result or number would make a point stronger but is missing, ask me for it instead of inventing one.
4. After each block, say in one line what you changed and why.

LinkedIn has no API for editing a profile, so I will paste the changes in myself. Do not try to apply them.`, path)

	return &mcp.GetPromptResult{
		Description: "Review a LinkedIn profile from its data export",
		Messages: []*mcp.PromptMessage{{
			Role:    "user",
			Content: &mcp.TextContent{Text: text},
		}},
	}, nil
}
