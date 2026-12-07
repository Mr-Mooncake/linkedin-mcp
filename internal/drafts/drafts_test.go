package drafts

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func newStore(t *testing.T) *Store {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "nested", "drafts.json"))
}

func TestEmptyStore(t *testing.T) {
	s := newStore(t)
	drafts, err := s.List()
	if err != nil || drafts == nil || len(drafts) != 0 {
		t.Errorf("List = %v, %v, want an empty non-nil list", drafts, err)
	}
	if _, err := s.Get("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get: err = %v, want ErrNotFound", err)
	}
	if err := s.Delete("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete: err = %v, want ErrNotFound", err)
	}
}

func TestCreateGetListDelete(t *testing.T) {
	s := newStore(t)
	first, err := s.Create("first post", now)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	second, err := s.Create("second post", now.Add(time.Minute))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if first.ID == "" || first.ID == second.ID {
		t.Errorf("IDs %q and %q must be set and different", first.ID, second.ID)
	}

	got, err := s.Get(first.ID)
	if err != nil || got.Text != "first post" || !got.CreatedAt.Equal(now) {
		t.Errorf("Get = %+v, %v", got, err)
	}

	// A second Store on the same file sees the same drafts.
	list, err := New(s.path).List()
	if err != nil || len(list) != 2 || list[0].ID != first.ID || list[1].ID != second.ID {
		t.Errorf("List = %+v, %v, want both drafts oldest first", list, err)
	}

	if err := s.Delete(first.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := s.Delete(first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Delete: err = %v, want ErrNotFound", err)
	}
	list, _ = s.List()
	if len(list) != 1 || list[0].ID != second.ID {
		t.Errorf("after Delete, List = %+v", list)
	}
}

func TestFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not meaningful on Windows")
	}
	s := newStore(t)
	if _, err := s.Create("private", now); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("drafts file mode = %o, want 600", mode)
	}
	entries, _ := os.ReadDir(filepath.Dir(s.path))
	if len(entries) != 1 {
		t.Errorf("config dir has %d files, want only drafts.json", len(entries))
	}
}

func TestPublishedPosts(t *testing.T) {
	s := newStore(t)
	d, _ := s.Create("going out", now)
	const urn = "urn:li:share:123"

	if err := s.MarkPublished("nope", urn, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("MarkPublished unknown draft: err = %v, want ErrNotFound", err)
	}
	if has, _ := s.HasPost(urn); has {
		t.Error("HasPost is true before publishing")
	}

	if err := s.MarkPublished(d.ID, urn, now.Add(time.Hour)); err != nil {
		t.Fatalf("MarkPublished: %v", err)
	}
	if _, err := s.Get(d.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("draft still exists after publishing: err = %v", err)
	}
	posts, err := s.Posts()
	if err != nil || len(posts) != 1 || posts[0].URN != urn || posts[0].Text != "going out" {
		t.Errorf("Posts = %+v, %v", posts, err)
	}
	if has, _ := s.HasPost(urn); !has {
		t.Error("HasPost is false after publishing")
	}

	if err := s.ForgetPost(urn); err != nil {
		t.Fatalf("ForgetPost: %v", err)
	}
	if err := s.ForgetPost(urn); !errors.Is(err, ErrNotFound) {
		t.Errorf("second ForgetPost: err = %v, want ErrNotFound", err)
	}
	if has, _ := s.HasPost(urn); has {
		t.Error("HasPost is true after ForgetPost")
	}
}

func TestDamagedFile(t *testing.T) {
	s := newStore(t)
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.List(); err == nil {
		t.Error("List on a damaged file: want an error")
	}
	// A damaged file must not be silently replaced.
	if _, err := s.Create("x", now); err == nil {
		t.Error("Create on a damaged file: want an error")
	}
	if data, _ := os.ReadFile(s.path); string(data) != "{not json" {
		t.Errorf("damaged file was overwritten: %q", data)
	}
}

func TestConcurrentCreate(t *testing.T) {
	s := newStore(t)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := s.Create("text", now); err != nil {
				t.Errorf("Create: %v", err)
			}
		})
	}
	wg.Wait()

	list, _ := s.List()
	if len(list) != 20 {
		t.Fatalf("got %d drafts, want 20", len(list))
	}
	seen := map[string]bool{}
	for _, d := range list {
		if seen[d.ID] {
			t.Errorf("duplicate ID %q", d.ID)
		}
		seen[d.ID] = true
	}
}

func TestCreateDraftKeepsAttachments(t *testing.T) {
	s := newStore(t)
	in := Draft{
		ID:           "ignored",
		Text:         "with image",
		ImagePath:    "/tmp/shot.png",
		ImageAltText: "A screenshot",
	}
	d, err := s.CreateDraft(in, now)
	if err != nil {
		t.Fatalf("CreateDraft: %v", err)
	}
	if d.ID == "ignored" || d.ID == "" || !d.CreatedAt.Equal(now) {
		t.Errorf("ID and time must be set by the store: %+v", d)
	}
	got, _ := New(s.path).Get(d.ID)
	if got.ImagePath != "/tmp/shot.png" || got.ImageAltText != "A screenshot" {
		t.Errorf("attachment lost: %+v", got)
	}

	link, _ := s.CreateDraft(Draft{Text: "with link", LinkURL: "https://example.com", LinkTitle: "T", LinkDescription: "D"}, now)
	got, _ = s.Get(link.ID)
	if got.LinkURL != "https://example.com" || got.LinkTitle != "T" || got.LinkDescription != "D" {
		t.Errorf("link lost: %+v", got)
	}
}
