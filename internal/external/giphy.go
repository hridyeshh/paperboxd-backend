package external

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

// GiphyClient searches GIPHY for DM GIFs and stickers and looks one up by id
// at send time, so the server (not the client) decides what a card shows.
// The key stays server side.
type GiphyClient struct {
	apiKey     string
	httpClient *http.Client
}

// NewGiphyClient returns nil when the key is missing; callers treat that as
// "GIFs disabled".
func NewGiphyClient(apiKey string) *GiphyClient {
	if apiKey == "" {
		return nil
	}
	return &GiphyClient{apiKey: apiKey, httpClient: &http.Client{Timeout: 8 * time.Second}}
}

// GiphyItem is one GIF or sticker. URL is what a chat shows; PreviewURL is the
// lighter rendition for the picker grid.
type GiphyItem struct {
	ID         string `json:"id"`
	URL        string `json:"url"`
	PreviewURL string `json:"preview_url"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
}

var ErrGiphyNotFound = errors.New("giphy: not found")

var giphyIDRe = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

// ValidGiphyID reports whether id looks like a GIPHY id.
func ValidGiphyID(id string) bool { return giphyIDRe.MatchString(id) }

type giphyRendition struct {
	URL    string `json:"url"`
	Width  string `json:"width"`
	Height string `json:"height"`
}

type giphyGIF struct {
	ID     string `json:"id"`
	Images struct {
		FixedWidth giphyRendition `json:"fixed_width"`
		Downsized  giphyRendition `json:"downsized"`
	} `json:"images"`
}

func (g giphyGIF) item() GiphyItem {
	full := g.Images.Downsized
	if full.URL == "" {
		full = g.Images.FixedWidth
	}
	w, _ := strconv.Atoi(full.Width)
	h, _ := strconv.Atoi(full.Height)
	return GiphyItem{ID: g.ID, URL: full.URL, PreviewURL: g.Images.FixedWidth.URL, Width: w, Height: h}
}

// Search returns GIFs (kind "gifs") or stickers (kind "stickers") for q, or
// what's trending when q is empty.
func (c *GiphyClient) Search(ctx context.Context, kind, q string, offset int) ([]GiphyItem, error) {
	if kind != "stickers" {
		kind = "gifs"
	}
	v := url.Values{"api_key": {c.apiKey}, "limit": {"24"}, "offset": {strconv.Itoa(offset)}, "rating": {"pg-13"}}
	endpoint := "trending"
	if q != "" {
		endpoint = "search"
		v.Set("q", q)
	}
	var resp struct {
		Data []giphyGIF `json:"data"`
	}
	if err := c.get(ctx, "https://api.giphy.com/v1/"+kind+"/"+endpoint+"?"+v.Encode(), &resp); err != nil {
		return nil, err
	}
	out := make([]GiphyItem, 0, len(resp.Data))
	for _, g := range resp.Data {
		if it := g.item(); it.URL != "" {
			out = append(out, it)
		}
	}
	return out, nil
}

// Get looks up one GIF or sticker by id (GIPHY serves both from /gifs).
func (c *GiphyClient) Get(ctx context.Context, id string) (GiphyItem, error) {
	if !ValidGiphyID(id) {
		return GiphyItem{}, ErrGiphyNotFound
	}
	var resp struct {
		Data giphyGIF `json:"data"`
	}
	if err := c.get(ctx, "https://api.giphy.com/v1/gifs/"+id+"?api_key="+url.QueryEscape(c.apiKey), &resp); err != nil {
		return GiphyItem{}, err
	}
	it := resp.Data.item()
	if it.URL == "" {
		return GiphyItem{}, ErrGiphyNotFound
	}
	return it, nil
}

func (c *GiphyClient) get(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("giphy: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ErrGiphyNotFound
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("giphy: status %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out)
}
