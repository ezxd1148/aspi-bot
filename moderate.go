package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed prompt/SYSTEM_PROMPT.md
var systemPrompt string

//go:embed prompt/IMAGE_PROMPT.md
var imagePrompt string

type modAPI struct {
	name, url, keyEnv, model string
	timeout                  time.Duration
	extraBody                map[string]any
	extraHeaders             map[string]string
}

// Priority order: free APIs first, paid last.
var modAPIs = []modAPI{
	{
		name: "openrouter", url: "https://openrouter.ai/api/v1/chat/completions",
		keyEnv: "OPENROUTER_API_KEY", model: "poolside/laguna-xs-2.1:free",
		timeout:      15 * time.Second,
		extraBody:    map[string]any{"reasoning_effort": "none"},
		extraHeaders: map[string]string{"HTTP-Referer": "https://github.com/aspi-bot", "X-Title": "aspi-bot"},
	},
	{
		name: "nvidia", url: "https://integrate.api.nvidia.com/v1/chat/completions",
		keyEnv: "NVIDIA_API_KEY", model: "mistralai/mistral-medium-3.5-128b",
		timeout:   60 * time.Second, // cold starts on large models can take 20-30s
		extraBody: map[string]any{"reasoning_effort": "none"},
	},
	{
		name: "deepseek", url: "https://api.deepseek.com/v1/chat/completions",
		keyEnv: "DEEPSEEK_API_KEY", model: "deepseek-v4-flash",
		timeout:   30 * time.Second,
		extraBody: map[string]any{"thinking": map[string]any{"type": "disabled"}, "reasoning_effort": "low"},
	},
}

// visionAPIs is the image-capable subset. Models are overridable from .env
// because not every model above accepts images; OpenRouter is skipped unless
// OPENROUTER_VISION_MODEL is set. Read lazily: .env is loaded in main.
func visionAPIs() []modAPI {
	or, nv := modAPIs[0], modAPIs[1]
	or.model = os.Getenv("OPENROUTER_VISION_MODEL")
	nv.model = envStr("NVIDIA_VISION_MODEL", nv.model)
	return []modAPI{or, nv}
}

const (
	maxTextRunes     = 2000
	maxImageBytes    = 5 << 20
	imagePlaceholder = "__ASPI_IMAGE__"

	verdictClean   = "clean"
	verdictFlagged = "flagged"
	verdictError   = "error" // every API failed; treated as flagged by the caller
)

var visionMimes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true, "image/gif": true}

var categoryLabels = map[string]string{
	"HARASSMENT": "🎯 AI: targets a person",
	"HATE":       "⚠️ AI: hate / racism",
	"CURSE":      "🤬 AI: heavy cursing",
	"SEXUAL":     "🔞 AI: sexual content",
	"SELF_HARM":  "🚨 AI: SELF-HARM / CRISIS",
	"VIOLENCE":   "🩸 AI: violence / gore",
	"PRIVACY":    "🪪 AI: identifiable person / private info",
	"OTHER":      "❓ AI: unsure",
}

type verdict struct {
	status string // verdictClean | verdictFlagged | verdictError
	label  string // shown to the admin when not clean
}

var (
	aiClient = &http.Client{} // per-request timeouts via context

	flaggedRe      = regexp.MustCompile(`FLAGGED\W*([A-Z_]+)?`)
	cleanRe        = regexp.MustCompile(`^CLEAN\W*$`)
	confessionTag  = regexp.MustCompile(`(?i)</?\s*confession\s*>`)
	imageSemaphore = make(chan struct{}, 1) // one image in memory at a time
)

// parseReply is strict: FLAGGED anywhere wins, CLEAN only if it is the whole
// reply. known is false when the reply is neither.
func parseReply(reply string) (v verdict, known bool) {
	reply = strings.ToUpper(strings.TrimSpace(reply))
	if m := flaggedRe.FindStringSubmatch(reply); m != nil {
		label, ok := categoryLabels[m[1]]
		if !ok {
			label = categoryLabels["OTHER"]
		}
		return verdict{verdictFlagged, label}, true
	}
	if cleanRe.MatchString(reply) {
		return verdict{status: verdictClean}, true
	}
	if utf8.RuneCountInString(reply) > 40 {
		reply = string([]rune(reply)[:40])
	}
	return verdict{verdictFlagged, fmt.Sprintf("❓ AI: unexpected reply %q", reply)}, false
}

// b64Reader base64-encodes src on the fly, so an image is never held in
// memory twice (raw + encoded) while being uploaded.
type b64Reader struct {
	src  []byte
	out  [4096]byte
	pend []byte
}

func (r *b64Reader) Read(p []byte) (int, error) {
	if len(r.pend) == 0 {
		if len(r.src) == 0 {
			return 0, io.EOF
		}
		n := min(len(r.src), 3072) // multiple of 3: no padding mid-stream
		base64.StdEncoding.Encode(r.out[:], r.src[:n])
		r.pend, r.src = r.out[:base64.StdEncoding.EncodedLen(n)], r.src[n:]
	}
	n := copy(p, r.pend)
	r.pend = r.pend[n:]
	return n, nil
}

type image struct {
	mime string
	data []byte
}

// requestBody builds the JSON payload. With an image, the placeholder in user
// content is swapped for a streamed data URL.
func requestBody(api modAPI, system string, user any, img *image) (io.Reader, int64) {
	payload := map[string]any{
		"model": api.model,
		"messages": []map[string]any{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"max_tokens":  100,
		"temperature": 0,
	}
	for k, v := range api.extraBody {
		payload[k] = v
	}
	body, _ := json.Marshal(payload)
	if img == nil {
		return bytes.NewReader(body), int64(len(body))
	}
	pre, post, _ := bytes.Cut(body, []byte(imagePlaceholder))
	scheme := "data:" + img.mime + ";base64,"
	size := len(pre) + len(scheme) + base64.StdEncoding.EncodedLen(len(img.data)) + len(post)
	return io.MultiReader(bytes.NewReader(pre), strings.NewReader(scheme),
		&b64Reader{src: img.data}, bytes.NewReader(post)), int64(size)
}

// ask tries each API in order until one answers.
func ask(apis []modAPI, system string, user any, img *image) verdict {
	for _, api := range apis {
		key := os.Getenv(api.keyEnv)
		if key == "" || api.model == "" {
			continue
		}
		v, ok := askOne(api, key, system, user, img)
		if ok {
			log.Printf("AI (%s): %s %s", api.name, strings.ToUpper(v.status), v.label)
			return v
		}
	}
	log.Print("all AI APIs exhausted, sending to admin")
	return verdict{verdictError, "⚠️ AI unavailable"}
}

// askOne returns ok=false when the caller should rotate to the next API.
func askOne(api modAPI, key, system string, user any, img *image) (verdict, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), api.timeout)
	defer cancel()
	body, size := requestBody(api, system, user, img)
	req, err := http.NewRequestWithContext(ctx, "POST", api.url, body)
	if err != nil {
		return verdict{}, false
	}
	req.ContentLength = size
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range api.extraHeaders {
		req.Header.Set(k, v)
	}
	resp, err := aiClient.Do(req)
	if err != nil {
		log.Printf("AI (%s) connection error: %v, rotating...", api.name, err)
		return verdict{}, false
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 429 || resp.StatusCode == 402:
		log.Printf("AI (%s): rate-limited / no credits, rotating...", api.name)
		return verdict{}, false
	case resp.StatusCode != 200:
		log.Printf("AI (%s) error %d, rotating...", api.name, resp.StatusCode)
		return verdict{}, false
	}
	var data struct {
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data); err != nil || len(data.Choices) == 0 {
		log.Printf("AI (%s) unparseable response, rotating...", api.name)
		return verdict{}, false
	}
	msg := data.Choices[0].Message
	if strings.TrimSpace(msg.Content) != "" {
		v, _ := parseReply(msg.Content)
		return v, true
	}
	// Reasoning models may put the answer on the last line of reasoning_content.
	// Only trust it if that line is a well-formed answer.
	lines := strings.Split(strings.TrimSpace(msg.ReasoningContent), "\n")
	if v, known := parseReply(lines[len(lines)-1]); known {
		return v, true
	}
	log.Printf("AI (%s) empty reply, rotating...", api.name)
	return verdict{}, false
}

// moderateText classifies confession text.
func moderateText(text string) verdict {
	if utf8.RuneCountInString(text) > maxTextRunes {
		text = string([]rune(text)[:maxTextRunes])
	}
	// The text is untrusted: strip the tags so it cannot break out of them.
	text = confessionTag.ReplaceAllString(text, "")
	return ask(modAPIs, systemPrompt, "<confession>\n"+text+"\n</confession>", nil)
}

// moderateImage downloads an image and classifies it with a vision model.
func moderateImage(url, mime string) verdict {
	if !visionMimes[mime] {
		return verdict{verdictFlagged, "🖼 unsupported image type " + mime}
	}
	imageSemaphore <- struct{}{}
	defer func() { <-imageSemaphore }()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return verdict{verdictError, "🖼 image could not be downloaded"}
	}
	resp, err := aiClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		if err == nil {
			resp.Body.Close()
		}
		log.Printf("image download failed: %v", err)
		return verdict{verdictError, "🖼 image could not be downloaded"}
	}
	defer resp.Body.Close()
	if resp.ContentLength > maxImageBytes {
		return verdict{verdictFlagged, "🖼 image larger than 5 MB"}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return verdict{verdictError, "🖼 image could not be downloaded"}
	}
	if len(data) > maxImageBytes {
		return verdict{verdictFlagged, "🖼 image larger than 5 MB"}
	}
	// Trust the bytes, not the declared type.
	detected := http.DetectContentType(data)
	if !visionMimes[detected] {
		return verdict{verdictFlagged, "🖼 unsupported image type " + detected}
	}
	content := []map[string]any{
		{"type": "text", "text": "Classify this image."},
		{"type": "image_url", "image_url": map[string]string{"url": imagePlaceholder}},
	}
	return ask(visionAPIs(), imagePrompt, content, &image{mime: detected, data: data})
}
