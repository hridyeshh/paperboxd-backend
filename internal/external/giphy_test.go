package external

import (
	"encoding/json"
	"testing"
)

func TestGiphyItem(t *testing.T) {
	var g giphyGIF
	raw := `{"id":"abc123","images":{"fixed_width":{"url":"https://media.giphy.com/s.gif","width":"200","height":"150"},
		"downsized":{"url":"https://media.giphy.com/d.gif","width":"480","height":"360"}}}`
	if err := json.Unmarshal([]byte(raw), &g); err != nil {
		t.Fatal(err)
	}
	it := g.item()
	if it.URL != "https://media.giphy.com/d.gif" || it.PreviewURL != "https://media.giphy.com/s.gif" || it.Width != 480 || it.Height != 360 {
		t.Errorf("unexpected item %+v", it)
	}

	g.Images.Downsized = giphyRendition{}
	if it := g.item(); it.URL != "https://media.giphy.com/s.gif" || it.Width != 200 {
		t.Errorf("missing downsized should fall back to fixed_width, got %+v", it)
	}

	for id, ok := range map[string]bool{"xT9IgzoKnwFNmISR8I": true, "../gifs": false, "": false, "a b": false} {
		if ValidGiphyID(id) != ok {
			t.Errorf("ValidGiphyID(%q) != %v", id, ok)
		}
	}
}
