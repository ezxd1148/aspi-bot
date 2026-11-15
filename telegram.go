package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const maxMediaPerGroup = 10

var imageMimes = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/gif": true,
	"image/webp": true, "image/bmp": true,
}

type bot struct {
	token string
	long  *http.Client // long-poll requests outlive the default timeout
}

type tgUpdate struct {
	UpdateID int `json:"update_id"`
	Message  *struct {
		Text string `json:"text"`
		Chat struct {
			ID int64 `json:"id"`
		} `json:"chat"`
	} `json:"message"`
	Callback *struct {
		ID      string `json:"id"`
		Data    string `json:"data"`
		Message *struct {
			MessageID int `json:"message_id"`
			Chat      struct {
				ID int64 `json:"id"`
			} `json:"chat"`
		} `json:"message"`
	} `json:"callback_query"`
}

func newBot(token string) *bot {
	return &bot{token: token, long: &http.Client{Timeout: 70 * time.Second}}
}

// call invokes a Bot API method and returns the "result" field.
func (b *bot) call(c *http.Client, method string, params map[string]any) (json.RawMessage, error) {
	body, _ := json.Marshal(params)
	resp, err := c.Post(fmt.Sprintf("https://api.telegram.org/bot%s/%s", b.token, method),
		"application/json", bytes.NewReader(body))
	if err != nil {
		// Strip the URL (it contains the token) from the error.
		return nil, fmt.Errorf("%s: request failed", method)
	}
	defer resp.Body.Close()
	var out struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("%s: bad response (%d)", method, resp.StatusCode)
	}
	if !out.OK {
		return nil, fmt.Errorf("%s: %s", method, out.Description)
	}
	return out.Result, nil
}

func (b *bot) api(method string, params map[string]any) (json.RawMessage, error) {
	return b.call(httpc, method, params)
}

func (b *bot) getUpdates(offset int) ([]tgUpdate, error) {
	raw, err := b.call(b.long, "getUpdates", map[string]any{
		"offset":          offset,
		"timeout":         50,
		"allowed_updates": []string{"message", "callback_query"},
	})
	if err != nil {
		return nil, err
	}
	var ups []tgUpdate
	return ups, json.Unmarshal(raw, &ups)
}

// sendMessage returns the sent message ID.
func (b *bot) sendMessage(chat, text, parseMode string, markup any) (int, error) {
	p := map[string]any{"chat_id": chat, "text": text}
	if parseMode != "" {
		p["parse_mode"] = parseMode
	}
	if markup != nil {
		p["reply_markup"] = markup
	}
	raw, err := b.api("sendMessage", p)
	if err != nil {
		return 0, err
	}
	var m struct {
		MessageID int `json:"message_id"`
	}
	json.Unmarshal(raw, &m)
	return m.MessageID, nil
}

func (b *bot) editMessage(chat int64, msgID int, text, parseMode string, markup any) error {
	p := map[string]any{"chat_id": chat, "message_id": msgID, "text": text}
	if parseMode != "" {
		p["parse_mode"] = parseMode
	}
	if markup != nil {
		p["reply_markup"] = markup
	}
	_, err := b.api("editMessageText", p)
	return err
}

// answerCallback acknowledges a button tap; text, if set, pops up a toast
// (or an alert box when alert is true).
func (b *bot) answerCallback(id, text string, alert bool) {
	p := map[string]any{"callback_query_id": id}
	if text != "" {
		p["text"] = text
		p["show_alert"] = alert
	}
	b.api("answerCallbackQuery", p)
}

func splitFiles(files []file) (images, docs []file) {
	for _, f := range files {
		if imageMimes[f.MimeType] {
			images = append(images, f)
		} else {
			docs = append(docs, f)
		}
	}
	return
}

// sendMedia sends files by URL. A lone file goes out as sendPhoto/sendDocument
// since Telegram media groups need at least two items. caption, if set,
// attaches to the first item.
func (b *bot) sendMedia(chat string, kind string, files []file, caption string, replyTo int) error {
	for i := 0; i < len(files); i += maxMediaPerGroup {
		chunk := files[i:min(i+maxMediaPerGroup, len(files))]
		cap := ""
		if i == 0 {
			cap = caption
		}
		var err error
		if len(chunk) == 1 {
			if cap == "" && kind == "document" {
				cap = chunk[0].Name
			}
			p := map[string]any{"chat_id": chat, kind: chunk[0].URL}
			if cap != "" {
				p["caption"] = cap
			}
			if replyTo != 0 {
				p["reply_to_message_id"] = replyTo
			}
			_, err = b.api("send"+map[string]string{"photo": "Photo", "document": "Document"}[kind], p)
		} else {
			media := make([]map[string]any, len(chunk))
			for j, f := range chunk {
				media[j] = map[string]any{"type": kind, "media": f.URL}
				if j == 0 && cap != "" {
					media[j]["caption"] = cap
				}
			}
			p := map[string]any{"chat_id": chat, "media": media}
			if replyTo != 0 {
				p["reply_to_message_id"] = replyTo
			}
			_, err = b.api("sendMediaGroup", p)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
