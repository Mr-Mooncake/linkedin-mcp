package linkedin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // register the formats LinkedIn accepts
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"net/url"
	"os"
	"strings"
	"unicode/utf8"
)

const (
	// MaxImageBytes is this tool's own cap on image size. LinkedIn's docs
	// give no byte limit, so this is a safe ceiling, not their number.
	MaxImageBytes = 10 << 20 // 10 MB

	// MaxImagePixels is LinkedIn's limit: width times height must be less.
	MaxImagePixels = 36_152_320

	// MaxAltTextLength is LinkedIn's limit on an image's alt text.
	MaxAltTextLength = 4086
)

// ImageInfo describes an image file that passed ValidateImage.
type ImageInfo struct {
	Format string // "jpeg", "png", or "gif"
	Width  int
	Height int
	Bytes  int64
}

// ValidateImage checks that the file at path is an image LinkedIn accepts:
// a JPG, PNG, or GIF within the size and pixel limits. It reads only the
// file's header.
func ValidateImage(path string) (ImageInfo, error) {
	var info ImageInfo
	f, err := os.Open(path)
	if err != nil {
		return info, fmt.Errorf("open image: %w", err)
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return info, fmt.Errorf("open image: %w", err)
	}
	if st.IsDir() {
		return info, fmt.Errorf("%s is a folder, not an image", path)
	}
	info.Bytes = st.Size()
	if info.Bytes == 0 {
		return info, fmt.Errorf("%s is empty", path)
	}
	if info.Bytes > MaxImageBytes {
		return info, fmt.Errorf("%s is %.1f MB; the limit is %d MB", path, float64(info.Bytes)/(1<<20), MaxImageBytes>>20)
	}

	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return info, fmt.Errorf("%s is not a JPG, PNG, or GIF image", path)
	}
	info.Format, info.Width, info.Height = format, cfg.Width, cfg.Height
	if pixels := int64(cfg.Width) * int64(cfg.Height); pixels >= MaxImagePixels {
		return info, fmt.Errorf("%s is %d x %d pixels; LinkedIn allows fewer than %d pixels in total",
			path, cfg.Width, cfg.Height, MaxImagePixels)
	}
	return info, nil
}

// ValidateAltText checks an image description: required, and within
// LinkedIn's length limit.
func ValidateAltText(alt string) error {
	if strings.TrimSpace(alt) == "" {
		return errors.New("an image needs alt text: a short description for people who cannot see it")
	}
	if n := utf8.RuneCountInString(alt); n > MaxAltTextLength {
		return fmt.Errorf("the alt text is %d characters long; LinkedIn allows %d", n, MaxAltTextLength)
	}
	return nil
}

// UploadImage uploads the image file at path and returns its URN, such as
// urn:li:image:abc, ready to attach to a post. owner is the member's
// person URN.
//
// It takes two calls: one asks LinkedIn for an upload URL, the other sends
// the file's bytes there.
func (c *Client) UploadImage(ctx context.Context, owner, path string) (string, error) {
	info, err := ValidateImage(path)
	if err != nil {
		return "", err
	}

	body := map[string]any{"initializeUploadRequest": map[string]string{"owner": owner}}
	req, err := c.newRequest(ctx, http.MethodPost, "/rest/images?action=initializeUpload", body)
	if err != nil {
		return "", err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("start image upload: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", newAPIError(resp)
	}

	var init struct {
		Value struct {
			UploadURL string `json:"uploadUrl"`
			Image     string `json:"image"`
		} `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&init); err != nil {
		return "", fmt.Errorf("parse image upload response: %w", err)
	}
	if init.Value.UploadURL == "" || init.Value.Image == "" {
		return "", errors.New("LinkedIn's image upload response has no upload URL or image ID")
	}
	// The upload carries the access token, so only send it to LinkedIn.
	if err := c.checkUploadURL(init.Value.UploadURL); err != nil {
		return "", err
	}

	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open image: %w", err)
	}
	defer f.Close()

	put, err := http.NewRequestWithContext(ctx, http.MethodPut, init.Value.UploadURL, f)
	if err != nil {
		return "", err
	}
	put.ContentLength = info.Bytes
	put.Header.Set("Authorization", "Bearer "+c.Token)

	putResp, err := c.HTTP.Do(put)
	if err != nil {
		return "", fmt.Errorf("upload image: %w", err)
	}
	defer putResp.Body.Close()
	if putResp.StatusCode != http.StatusCreated && putResp.StatusCode != http.StatusOK {
		return "", newAPIError(putResp)
	}
	return init.Value.Image, nil
}

// checkUploadURL makes sure the upload URL LinkedIn returned really points
// at LinkedIn (or at the configured API host, which is how tests work).
func (c *Client) checkUploadURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("LinkedIn returned an upload URL that cannot be parsed: %w", err)
	}
	if base, err := url.Parse(c.BaseURL); err == nil && u.Scheme == base.Scheme && u.Host == base.Host {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "https" && (host == "linkedin.com" || strings.HasSuffix(host, ".linkedin.com")) {
		return nil
	}
	return fmt.Errorf("refusing to upload to %q: it is not a LinkedIn address", u.Host)
}
