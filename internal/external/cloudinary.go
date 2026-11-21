package external

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CloudinaryClient performs signed uploads to Cloudinary using the stdlib only.
// It mirrors the transformation the Next.js web app applies (500x500 fill, face
// gravity) so avatars look identical across web and mobile.
type CloudinaryClient struct {
	cloudName  string
	apiKey     string
	apiSecret  string
	httpClient *http.Client
}

// NewCloudinaryClient returns a client, or nil if credentials are missing — the
// caller treats a nil client as "uploads disabled" and returns a 503.
func NewCloudinaryClient(cloudName, apiKey, apiSecret string) *CloudinaryClient {
	if cloudName == "" || apiKey == "" || apiSecret == "" {
		return nil
	}
	return &CloudinaryClient{
		cloudName: cloudName,
		apiKey:    apiKey,
		apiSecret: apiSecret,
		// Videos up to 50 MB go through here.
		httpClient: &http.Client{Timeout: 120 * time.Second},
	}
}

type cloudinaryUploadResponse struct {
	SecureURL    string  `json:"secure_url"`
	PublicID     string  `json:"public_id"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	Duration     float64 `json:"duration"` // seconds; videos only
	ResourceType string  `json:"resource_type"`
	Error        *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// avatarTransform matches lib/cloudinary.ts: square fill, face-aware crop, auto
// quality + format. Applied as an eager-style incoming transformation so the
// stored asset is already normalised.
const avatarTransform = "c_fill,g_face,h_500,w_500,q_auto:good,f_auto"

// UploadAvatar uploads raw image bytes and returns the secure delivery URL.
// publicID is set to a stable per-user value with overwrite so re-uploads
// replace the previous avatar instead of accumulating orphans.
func (c *CloudinaryClient) UploadAvatar(ctx context.Context, userID string, image []byte, contentType string) (string, error) {
	res, err := c.upload(ctx, "image", "avatar", image, map[string]string{
		"folder":         "paperboxd/avatars",
		"overwrite":      "true",
		"public_id":      "user_" + userID,
		"transformation": avatarTransform,
	})
	return res.SecureURL, err
}

// bannerTransform: wide 3:1 cover crop for the profile banner.
const bannerTransform = "c_fill,h_500,w_1500,q_auto:good,f_auto"

// UploadBanner uploads a profile banner image to Cloudinary and returns the
// secure URL. Mirrors UploadAvatar but uses a wide cover transform and a
// separate folder/public_id namespace.
func (c *CloudinaryClient) UploadBanner(ctx context.Context, userID string, image []byte, contentType string) (string, error) {
	res, err := c.upload(ctx, "image", "banner", image, map[string]string{
		"folder":         "paperboxd/banners",
		"overwrite":      "true",
		"public_id":      "banner_" + userID,
		"transformation": bannerTransform,
	})
	return res.SecureURL, err
}

// MessageMedia is a photo or video uploaded for a DM.
type MessageMedia struct {
	URL        string
	PosterURL  string // videos: a still of the first frame
	Width      int
	Height     int
	DurationMs int
}

// photoTransform caps DM photos at 2048px on the long side.
const photoTransform = "c_limit,h_2048,w_2048,q_auto:good"

// UploadMessageMedia stores a DM photo or video under the sender's folder.
// resourceType is "image" or "video"; Cloudinary rejects files that are not.
func (c *CloudinaryClient) UploadMessageMedia(ctx context.Context, userID, resourceType string, file []byte) (MessageMedia, error) {
	params := map[string]string{"folder": "paperboxd/messages/" + userID}
	if resourceType == "image" {
		params["transformation"] = photoTransform
	}
	res, err := c.upload(ctx, resourceType, "media", file, params)
	if err != nil {
		return MessageMedia{}, err
	}
	out := MessageMedia{URL: res.SecureURL, Width: res.Width, Height: res.Height, DurationMs: int(res.Duration * 1000)}
	if resourceType == "video" {
		// Cloudinary serves a frame of any video as an image by extension.
		if i := strings.LastIndex(res.SecureURL, "."); i > strings.LastIndex(res.SecureURL, "/") {
			out.PosterURL = res.SecureURL[:i] + ".jpg"
		}
	}
	return out, nil
}

// upload is one signed upload. params are the signed fields (timestamp is
// added here); everything Cloudinary returns is passed back.
func (c *CloudinaryClient) upload(ctx context.Context, resourceType, filename string, file []byte, params map[string]string) (cloudinaryUploadResponse, error) {
	var parsed cloudinaryUploadResponse
	params["timestamp"] = strconv.FormatInt(time.Now().Unix(), 10)
	signature := c.sign(params)

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for k, v := range params {
		if err := writer.WriteField(k, v); err != nil {
			return parsed, fmt.Errorf("write field %s: %w", k, err)
		}
	}
	if err := writer.WriteField("api_key", c.apiKey); err != nil {
		return parsed, fmt.Errorf("write api_key: %w", err)
	}
	if err := writer.WriteField("signature", signature); err != nil {
		return parsed, fmt.Errorf("write signature: %w", err)
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return parsed, fmt.Errorf("create file part: %w", err)
	}
	if _, err := part.Write(file); err != nil {
		return parsed, fmt.Errorf("write file: %w", err)
	}
	if err := writer.Close(); err != nil {
		return parsed, fmt.Errorf("close writer: %w", err)
	}

	endpoint := fmt.Sprintf("https://api.cloudinary.com/v1_1/%s/%s/upload", c.cloudName, resourceType)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return parsed, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return parsed, fmt.Errorf("call cloudinary: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)

	if err := json.Unmarshal(raw, &parsed); err != nil {
		return parsed, fmt.Errorf("decode cloudinary response (status %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode >= 400 || parsed.SecureURL == "" {
		msg := "unknown error"
		if parsed.Error != nil {
			msg = parsed.Error.Message
		}
		return parsed, fmt.Errorf("cloudinary upload failed (status %d): %s", resp.StatusCode, msg)
	}
	return parsed, nil
}

// sign builds the Cloudinary upload signature: SHA1 of "k=v&k=v"+apiSecret with
// keys sorted alphabetically.
func (c *CloudinaryClient) sign(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, k+"="+params[k])
	}
	toSign := strings.Join(pairs, "&") + c.apiSecret

	sum := sha1.Sum([]byte(toSign))
	return hex.EncodeToString(sum[:])
}
