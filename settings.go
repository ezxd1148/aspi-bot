package main

import (
	"fmt"
	"strings"
)

// Admin-toggleable features, persisted by the store to settings.json.
var features = []struct {
	key, name, offEffect string
}{
	{"keyword_filter", "Keyword pre-filter", "no word/link checks; everything goes to AI"},
	{"ai_text", "AI text moderation", "every text confession goes to the admin group"},
	{"image_filter", "Image filtering", "every image goes straight to the admin group"},
}

func defaultSettings() map[string]bool {
	m := make(map[string]bool, len(features))
	for _, f := range features {
		m[f.key] = true
	}
	return m
}

func featureName(key string) string {
	for _, f := range features {
		if f.key == key {
			return f.name
		}
	}
	return key
}

// settingsView renders the /settings message and its toggle buttons.
func settingsView(cur map[string]bool) (string, map[string]any) {
	lines := []string{"⚙️ <b>Settings</b> — tap to toggle\n"}
	var rows [][]map[string]string
	for _, f := range features {
		icon, line := "✅", fmt.Sprintf("✅ <b>%s</b>", f.name)
		if !cur[f.key] {
			icon, line = "⛔", fmt.Sprintf("⛔ <b>%s</b> — OFF: %s", f.name, f.offEffect)
		}
		lines = append(lines, line)
		rows = append(rows, []map[string]string{{"text": icon + " " + f.name, "callback_data": "set:" + f.key}})
	}
	return strings.Join(lines, "\n"), map[string]any{"inline_keyboard": rows}
}
