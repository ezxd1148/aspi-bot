package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

//go:embed prompt/SYSTEM_PROMPT.md
var systemPrompt string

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

const (
	verdictClean   = "clean"
	verdictFlagged = "flagged"
	verdictError   = "error" // every API failed; treated as flagged by the caller
)

// moderate classifies text, rotating through the APIs on failure.
func moderate(text string) string {
	for _, api := range modAPIs {
		key := os.Getenv(api.keyEnv)
		if key == "" {
			continue
		}
		payload := map[string]any{
			"model": api.model,
			"messages": []map[string]string{
				{"role": "system", "content": systemPrompt},
				{"role": "user", "content": "Classify as CLEAN or FLAGGED. Reply with only that word:\n\n" + text},
			},
			"max_tokens":  500,
			"temperature": 0.1,
		}
		for k, v := range api.extraBody {
			payload[k] = v
		}
		body, _ := json.Marshal(payload)
		req, err := http.NewRequest("POST", api.url, bytes.NewReader(body))
		if err != nil {
			continue
		}
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		for k, v := range api.extraHeaders {
			req.Header.Set(k, v)
		}
		resp, err := (&http.Client{Timeout: api.timeout}).Do(req)
		if err != nil {
			log.Printf("AI (%s) connection error: %v, rotating...", api.name, err)
			continue
		}
		switch {
		case resp.StatusCode == 429 || resp.StatusCode == 402:
			resp.Body.Close()
			log.Printf("AI (%s): rate-limited / no credits, rotating...", api.name)
			continue
		case resp.StatusCode != 200:
			resp.Body.Close()
			log.Printf("AI (%s) error %d, rotating...", api.name, resp.StatusCode)
			continue
		}
		var data struct {
			Choices []struct {
				Message struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"message"`
			} `json:"choices"`
		}
		err = json.NewDecoder(resp.Body).Decode(&data)
		resp.Body.Close()
		if err != nil || len(data.Choices) == 0 {
			log.Printf("AI (%s) unparseable response, flagging", api.name)
			return verdictFlagged
		}
		reply := strings.ToUpper(strings.TrimSpace(data.Choices[0].Message.Content))
		// DeepSeek reasoning models may put the answer in reasoning_content.
		if reply == "" {
			lines := strings.Split(strings.TrimSpace(data.Choices[0].Message.ReasoningContent), "\n")
			reply = strings.ToUpper(strings.TrimSpace(lines[len(lines)-1]))
		}
		switch {
		case strings.Contains(reply, "CLEAN"):
			log.Printf("AI (%s): CLEAN", api.name)
			return verdictClean
		case strings.Contains(reply, "FLAGGED"):
			log.Printf("AI (%s): FLAGGED -> manual review", api.name)
		default:
			log.Printf("AI (%s) unexpected reply: %q", api.name, reply)
		}
		return verdictFlagged
	}
	log.Print("all AI APIs exhausted, flagging for manual review")
	return verdictError
}
