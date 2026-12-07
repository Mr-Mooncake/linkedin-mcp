// Package drafts is the local draft store, kept in a JSON file.
//
// A post starts as a draft here. Publishing moves it to the list of
// published posts, which is how the tool knows which posts it may delete.
package drafts

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ErrNotFound means no draft, or no published post, matches the ID given.
var ErrNotFound = errors.New("not found")

// Draft is a post saved locally and not yet published: text, plus at most
// one of an image or a link.
type Draft struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`

	// Optional image. The file is read again when the draft is published.
	ImagePath    string `json:"image_path,omitempty"`
	ImageAltText string `json:"image_alt_text,omitempty"`

	// Optional link, shown as a card under the text.
	LinkURL         string `json:"link_url,omitempty"`
	LinkTitle       string `json:"link_title,omitempty"`
	LinkDescription string `json:"link_description,omitempty"`
}

// Post records a draft that was published, so it can be deleted later.
type Post struct {
	URN         string    `json:"urn"`
	Text        string    `json:"text"`
	PublishedAt time.Time `json:"published_at"`
}

// contents is the layout of the JSON file.
type contents struct {
	Drafts []Draft `json:"drafts"`
	Posts  []Post  `json:"posts"`
}

// Store reads and writes the drafts file. It is safe for concurrent use
// within one process.
type Store struct {
	path string
	mu   sync.Mutex
}

// New returns a store backed by the file at path. The file is created on
// the first write.
func New(path string) *Store {
	return &Store{path: path}
}

// Create saves text as a new text-only draft and returns it with its ID.
func (s *Store) Create(text string, now time.Time) (Draft, error) {
	return s.CreateDraft(Draft{Text: text}, now)
}

// CreateDraft saves d as a new draft and returns it with its ID. The ID and
// creation time of d are ignored and set here.
func (s *Store) CreateDraft(d Draft, now time.Time) (Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.read()
	if err != nil {
		return Draft{}, err
	}
	d.ID, d.CreatedAt = newID(c.Drafts), now.UTC()
	c.Drafts = append(c.Drafts, d)
	if err := s.write(c); err != nil {
		return Draft{}, err
	}
	return d, nil
}

// List returns all drafts, oldest first.
func (s *Store) List() ([]Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.read()
	if err != nil {
		return nil, err
	}
	return c.Drafts, nil
}

// Get returns the draft with the given ID, or ErrNotFound.
func (s *Store) Get(id string) (Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.read()
	if err != nil {
		return Draft{}, err
	}
	if i := indexOfDraft(c.Drafts, id); i >= 0 {
		return c.Drafts[i], nil
	}
	return Draft{}, fmt.Errorf("draft %q: %w", id, ErrNotFound)
}

// Delete removes the draft with the given ID, or returns ErrNotFound.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.read()
	if err != nil {
		return err
	}
	i := indexOfDraft(c.Drafts, id)
	if i < 0 {
		return fmt.Errorf("draft %q: %w", id, ErrNotFound)
	}
	c.Drafts = append(c.Drafts[:i], c.Drafts[i+1:]...)
	return s.write(c)
}

// MarkPublished removes a draft and records it as a published post with
// the URN LinkedIn gave it. Call it after the post went out.
func (s *Store) MarkPublished(id, urn string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.read()
	if err != nil {
		return err
	}
	i := indexOfDraft(c.Drafts, id)
	if i < 0 {
		return fmt.Errorf("draft %q: %w", id, ErrNotFound)
	}
	c.Posts = append(c.Posts, Post{URN: urn, Text: c.Drafts[i].Text, PublishedAt: now.UTC()})
	c.Drafts = append(c.Drafts[:i], c.Drafts[i+1:]...)
	return s.write(c)
}

// Posts returns the posts published through this store, oldest first.
func (s *Store) Posts() ([]Post, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.read()
	if err != nil {
		return nil, err
	}
	return c.Posts, nil
}

// HasPost reports whether a post with this URN was published from here.
func (s *Store) HasPost(urn string) (bool, error) {
	posts, err := s.Posts()
	if err != nil {
		return false, err
	}
	return indexOfPost(posts, urn) >= 0, nil
}

// ForgetPost removes a published post from the record, after it was
// deleted on LinkedIn. It returns ErrNotFound for an unknown URN.
func (s *Store) ForgetPost(urn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.read()
	if err != nil {
		return err
	}
	i := indexOfPost(c.Posts, urn)
	if i < 0 {
		return fmt.Errorf("post %q: %w", urn, ErrNotFound)
	}
	c.Posts = append(c.Posts[:i], c.Posts[i+1:]...)
	return s.write(c)
}

// read loads the file. A file that does not exist yet is an empty store.
func (s *Store) read() (contents, error) {
	c := contents{Drafts: []Draft{}, Posts: []Post{}}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("read drafts: %w", err)
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("drafts file %s is damaged: %w", s.path, err)
	}
	if c.Drafts == nil {
		c.Drafts = []Draft{}
	}
	if c.Posts == nil {
		c.Posts = []Post{}
	}
	return c, nil
}

// write saves the file through a temporary file and a rename, so a crash
// cannot leave it half written. Drafts are private, so the mode is 0600.
func (s *Store) write(c contents) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, "drafts-*.tmp") // created with mode 0600
	if err != nil {
		return fmt.Errorf("save drafts: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("save drafts: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("save drafts: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("save drafts: %w", err)
	}
	return nil
}

// newID returns a short random ID that no existing draft uses.
func newID(existing []Draft) string {
	for {
		id := strings.ToLower(rand.Text()[:8])
		if indexOfDraft(existing, id) < 0 {
			return id
		}
	}
}

func indexOfDraft(drafts []Draft, id string) int {
	for i, d := range drafts {
		if d.ID == id {
			return i
		}
	}
	return -1
}

func indexOfPost(posts []Post, urn string) int {
	for i, p := range posts {
		if p.URN == urn {
			return i
		}
	}
	return -1
}
