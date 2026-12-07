package linkedin

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeImage creates a small image file in the given format.
func writeImage(t *testing.T, name string) string {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, 4, 3), color.Palette{color.Black, color.White})
	var buf bytes.Buffer
	var err error
	switch filepath.Ext(name) {
	case ".png":
		err = png.Encode(&buf, img)
	case ".jpg":
		err = jpeg.Encode(&buf, img, nil)
	case ".gif":
		err = gif.Encode(&buf, img, nil)
	default:
		t.Fatalf("unknown image type %q", name)
	}
	if err != nil {
		t.Fatal(err)
	}
	return writeBytes(t, name, buf.Bytes())
}

func writeBytes(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestValidateImage(t *testing.T) {
	for name, format := range map[string]string{"a.png": "png", "a.jpg": "jpeg", "a.gif": "gif"} {
		info, err := ValidateImage(writeImage(t, name))
		if err != nil {
			t.Errorf("%s: unexpected error: %v", name, err)
			continue
		}
		if info.Format != format || info.Width != 4 || info.Height != 3 || info.Bytes == 0 {
			t.Errorf("%s: info = %+v", name, info)
		}
	}
}

func TestValidateImageRejects(t *testing.T) {
	// A PNG header that claims 7000 x 6000 pixels: over the pixel limit,
	// while the file itself stays tiny.
	var huge bytes.Buffer
	if err := png.Encode(&huge, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	hugeBytes := huge.Bytes()
	copy(hugeBytes[16:24], []byte{0, 0, 0x1b, 0x58, 0, 0, 0x17, 0x70})
	// The header chunk carries a checksum, which has to match the new size.
	binary.BigEndian.PutUint32(hugeBytes[29:33], crc32.ChecksumIEEE(hugeBytes[12:29]))

	tests := []struct {
		name    string
		path    string
		wantErr string
	}{
		{"missing file", filepath.Join(t.TempDir(), "nope.png"), "open image"},
		{"folder", t.TempDir(), "is a folder"},
		{"empty file", writeBytes(t, "empty.png", nil), "is empty"},
		{"text file named png", writeBytes(t, "notes.png", []byte("just text")), "not a JPG, PNG, or GIF"},
		{"pdf", writeBytes(t, "doc.pdf", []byte("%PDF-1.7 ...")), "not a JPG, PNG, or GIF"},
		{"too many bytes", writeBytes(t, "big.png", make([]byte, MaxImageBytes+1)), "the limit is 10 MB"},
		{"too many pixels", writeBytes(t, "huge.png", hugeBytes), "7000 x 6000 pixels"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ValidateImage(tt.path)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateAltText(t *testing.T) {
	if err := ValidateAltText("A terminal showing passing tests"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if err := ValidateAltText("  "); err == nil || !strings.Contains(err.Error(), "needs alt text") {
		t.Errorf("blank alt text: err = %v", err)
	}
	if err := ValidateAltText(strings.Repeat("a", MaxAltTextLength+1)); err == nil || !strings.Contains(err.Error(), "4087 characters") {
		t.Errorf("long alt text: err = %v", err)
	}
}

func TestUploadImage(t *testing.T) {
	path := writeImage(t, "shot.png")
	want, _ := os.ReadFile(path)
	var uploaded []byte

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("%s %s: Authorization = %q", r.Method, r.URL.Path, got)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/rest/images":
			if r.URL.RawQuery != "action=initializeUpload" {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			checkRestHeaders(t, r)
			var body map[string]map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("body: %v", err)
			}
			if got := body["initializeUploadRequest"]["owner"]; got != testAuthor {
				t.Errorf("owner = %q, want %q", got, testAuthor)
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{
				"uploadUrlExpiresAt": 1650567510704,
				"uploadUrl":          srv.URL + "/dms-uploads/abc/uploaded-image/0?ca=vector&ut=1",
				"image":              "urn:li:image:C4E10AQFoyyAjHPMQuQ",
			}})
		case r.Method == http.MethodPut && r.URL.Path == "/dms-uploads/abc/uploaded-image/0":
			uploaded, _ = io.ReadAll(r.Body)
			if r.ContentLength != int64(len(want)) {
				t.Errorf("Content-Length = %d, want %d", r.ContentLength, len(want))
			}
			w.WriteHeader(http.StatusCreated)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL, Token: "test-token", Version: DefaultVersion}

	urn, err := c.UploadImage(context.Background(), testAuthor, path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if urn != "urn:li:image:C4E10AQFoyyAjHPMQuQ" {
		t.Errorf("urn = %q", urn)
	}
	if !bytes.Equal(uploaded, want) {
		t.Errorf("uploaded %d bytes, want the file's %d bytes", len(uploaded), len(want))
	}
}

func TestUploadImageChecksFileFirst(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("LinkedIn was called for a file that should fail locally")
	})
	_, err := c.UploadImage(context.Background(), testAuthor, writeBytes(t, "notes.png", []byte("text")))
	if err == nil || !strings.Contains(err.Error(), "not a JPG, PNG, or GIF") {
		t.Errorf("err = %v", err)
	}
}

// The upload request carries the access token, so it must only go to
// LinkedIn, whatever the first response says.
func TestUploadImageRefusesForeignUploadURL(t *testing.T) {
	for _, uploadURL := range []string{
		"https://evil.example.com/upload",
		"https://linkedin.com.evil.example.com/upload",
		"http://www.linkedin.com/dms-uploads/x", // not https
		"https://notlinkedin.com/upload",
	} {
		tokenSeen := false
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { tokenSeen = true }))
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{
				"uploadUrl": uploadURL, "image": "urn:li:image:x",
			}})
		})
		_, err := c.UploadImage(context.Background(), testAuthor, writeImage(t, "a.png"))
		other.Close()
		if err == nil || !strings.Contains(err.Error(), "not a LinkedIn address") {
			t.Errorf("%s: err = %v, want a refusal", uploadURL, err)
		}
		if tokenSeen {
			t.Errorf("%s: the upload was sent", uploadURL)
		}
	}
}

func TestUploadURLAllowsLinkedIn(t *testing.T) {
	c := New("tok")
	for _, u := range []string{
		"https://www.linkedin.com/dms-uploads/C4E/uploaded-image/0?ca=vector_ads",
		"https://api.linkedin.com/mediaUpload/x",
		"https://linkedin.com/upload",
	} {
		if err := c.checkUploadURL(u); err != nil {
			t.Errorf("%s: unexpected error: %v", u, err)
		}
	}
}

func TestUploadImageErrors(t *testing.T) {
	path := writeImage(t, "a.png")
	tests := []struct {
		name       string
		initStatus int
		initBody   string
		putStatus  int
		wantIs     error
		wantMsg    string
	}{
		{"init forbidden", http.StatusForbidden, `{"message":"no access"}`, 0, ErrForbidden, "missing a permission"},
		{"init has no upload URL", http.StatusOK, `{"value":{}}`, 0, nil, "no upload URL"},
		{"init not JSON", http.StatusOK, `<html>`, 0, nil, "parse image upload response"},
		{"upload rejected", http.StatusOK, "", http.StatusBadRequest, ErrInvalidContent, "rejected"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					w.WriteHeader(tt.putStatus)
					return
				}
				w.WriteHeader(tt.initStatus)
				if tt.initBody != "" {
					w.Write([]byte(tt.initBody))
					return
				}
				json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{
					"uploadUrl": srv.URL + "/up", "image": "urn:li:image:x",
				}})
			}))
			t.Cleanup(srv.Close)
			c := &Client{HTTP: srv.Client(), BaseURL: srv.URL, Token: "test-token"}

			_, err := c.UploadImage(context.Background(), testAuthor, path)
			if err == nil || !strings.Contains(err.Error(), tt.wantMsg) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantMsg)
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("err = %v, want errors.Is %v", err, tt.wantIs)
			}
		})
	}
}
