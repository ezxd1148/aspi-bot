package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type config struct {
	tallyKey  string
	formID    string
	botToken  string
	channelID string
	adminID   string
	poll      int
	resetHour int
	port      string
	dataDir   string
}

// loadDotEnv reads KEY=VALUE lines into the environment without overriding
// variables that are already set.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
}

func envInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return n
	}
	return def
}

func envStr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func loadConfig() (*config, error) {
	loadDotEnv(".env")
	c := &config{
		tallyKey:  os.Getenv("TALLY_API_KEY"),
		formID:    os.Getenv("FORM_ID"),
		botToken:  os.Getenv("TELEGRAM_BOT_TOKEN"),
		channelID: os.Getenv("TELEGRAM_CHANNEL_ID"),
		adminID:   os.Getenv("ADMIN_CHAT_ID"),
		poll:      envInt("POLL_INTERVAL_SECONDS", 300),
		resetHour: envInt("RESET_HOUR", 3),
		port:      envStr("PORT", "8080"),
		dataDir:   envStr("DATA_DIR", "data"),
	}
	var missing []string
	for name, val := range map[string]string{
		"TALLY_API_KEY":       c.tallyKey,
		"FORM_ID":             c.formID,
		"TELEGRAM_BOT_TOKEN":  c.botToken,
		"TELEGRAM_CHANNEL_ID": c.channelID,
		"ADMIN_CHAT_ID":       c.adminID,
	} {
		if val == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing environment variables: %s", strings.Join(missing, ", "))
	}
	return c, nil
}
