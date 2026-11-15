// aspi-bot — polls Tally, DMs admin for manual review, then broadcasts.
package main

import (
	"fmt"
	"html"
	"log"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const captionLimit = 1024

type app struct {
	cfg   *config
	bot   *bot
	tally *tally
	st    *store
}

func preview(s string) string {
	if s == "" {
		return "(files only)"
	}
	if utf8.RuneCountInString(s) > 60 {
		return string([]rune(s)[:60]) + "..."
	}
	return s
}

// broadcast sends a confession to the channel, combining text and files.
func (a *app) broadcast(text string, files []file) error {
	ch := a.cfg.channelID
	images, docs := splitFiles(files)
	sent := false

	if len(images) > 0 {
		caption := text
		if utf8.RuneCountInString(caption) > captionLimit {
			if _, err := a.bot.sendMessage(ch, text, "", nil); err != nil {
				return err
			}
			sent, caption = true, ""
		}
		if err := a.bot.sendMedia(ch, "photo", images, caption, 0); err != nil {
			log.Printf("failed to broadcast images: %v", err)
		} else {
			sent = true
		}
	}
	if len(docs) > 0 {
		if text != "" && !sent {
			if _, err := a.bot.sendMessage(ch, text, "", nil); err != nil {
				return err
			}
			sent = true
		}
		if err := a.bot.sendMedia(ch, "document", docs, "", 0); err != nil {
			log.Printf("failed to broadcast docs: %v", err)
		}
	}
	if text != "" && !sent {
		_, err := a.bot.sendMessage(ch, text, "", nil)
		return err
	}
	return nil
}

func (a *app) checkTally() {
	subs, err := a.tally.fetch()
	if err != nil {
		log.Printf("tally fetch failed: %v", err)
		return
	}
	var wg sync.WaitGroup
	for _, s := range subs {
		if s.ID == "" || a.st.isProcessed(s.ID) {
			continue
		}
		text, files := extract(s)
		if text == "" && len(files) == 0 {
			a.st.markProcessed(s.ID)
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.handleSubmission(s.ID, text, files)
		}()
	}
	wg.Wait()
}

// handleSubmission auto-broadcasts a clean submission, or DMs the admin with
// the reasons it needs review.
func (a *app) handleSubmission(sid, text string, files []file) {
	reasons := review(text, files, a.st.getSettings())
	if len(reasons) == 0 {
		if err := a.broadcast(text, files); err != nil {
			log.Printf("auto-broadcast failed, will retry: %v", err)
			return
		}
		a.st.markProcessed(sid)
		log.Printf("auto-approved: %s", preview(text))
		return
	}

	flags := make([]string, len(reasons))
	for i, r := range reasons {
		flags[i] = "<b>" + html.EscapeString(r) + "</b>"
	}
	dm := strings.Join(flags, "\n") + "\n\n📩 <b>Confession:</b>"
	if text != "" {
		dm += "\n\n" + html.EscapeString(text)
	} else {
		dm += " (files only)"
	}
	if len(files) > 0 {
		var names []string
		for _, f := range files {
			names = append(names, "📎 "+html.EscapeString(f.Name))
		}
		dm += "\n\n<b>Attachments:</b>\n" + strings.Join(names, "\n")
	}
	kb := map[string]any{"inline_keyboard": [][]map[string]string{{
		{"text": "✅ Approve", "callback_data": "ok_" + sid},
		{"text": "❌ Reject", "callback_data": "no_" + sid},
	}}}
	msgID, err := a.bot.sendMessage(a.cfg.adminID, dm, "HTML", kb)
	if err != nil {
		log.Printf("failed to DM admin: %v", err)
		return
	}
	images, docs := splitFiles(files)
	if err := a.bot.sendMedia(a.cfg.adminID, "photo", images, "", msgID); err != nil {
		log.Printf("failed to send images: %v", err)
	}
	if err := a.bot.sendMedia(a.cfg.adminID, "document", docs, "", msgID); err != nil {
		log.Printf("failed to send docs: %v", err)
	}
	a.st.markProcessed(sid)
	a.st.savePendingEntry(sid, text, files)
	log.Printf("notified admin (%s): %s", strings.Join(reasons, "; "), preview(text))
}

func (a *app) handleUpdate(u tgUpdate) {
	switch {
	case u.Callback != nil:
		a.handleButton(u)
	case u.Message != nil:
		chat := fmt.Sprint(u.Message.Chat.ID)
		cmd, _, _ := strings.Cut(u.Message.Text, " ")
		cmd, _, _ = strings.Cut(cmd, "@")
		switch cmd {
		case "/start":
			a.bot.sendMessage(chat, fmt.Sprintf("👋 Your chat ID is: <code>%s</code>\n\n"+
				"Set <code>ADMIN_CHAT_ID</code> to this value in your <b>.env</b> file.", chat), "HTML", nil)
		case "/reset":
			if chat != a.cfg.adminID {
				a.bot.sendMessage(chat, "⛔ Admin only.", "", nil)
				return
			}
			a.bot.sendMessage(chat, "🔄 Clearing Tally submissions...", "", nil)
			a.tally.deleteAll()
			a.st.resetAll()
			a.bot.sendMessage(chat, "✅ All cleared — tracker, pending, and Tally.", "", nil)
		case "/settings":
			if chat != a.cfg.adminID {
				a.bot.sendMessage(chat, "⛔ Admin only.", "", nil)
				return
			}
			text, kb := settingsView(a.st.getSettings())
			a.bot.sendMessage(chat, text, "HTML", kb)
		}
	}
}

func (a *app) handleButton(u tgUpdate) {
	cb := u.Callback
	if strings.HasPrefix(cb.Data, "set:") {
		a.handleSettingsButton(u)
		return
	}
	a.bot.answerCallback(cb.ID, "", false)
	if cb.Message == nil {
		return
	}
	// Only the admin may act on review buttons.
	if fmt.Sprint(cb.Message.Chat.ID) != a.cfg.adminID {
		return
	}
	chat, msgID := cb.Message.Chat.ID, cb.Message.MessageID
	action, sid, _ := strings.Cut(cb.Data, "_")

	p, ok := a.st.getPending(sid)
	if !ok {
		a.bot.editMessage(chat, msgID, "⚠️ Submission no longer available.", "", nil)
		return
	}
	label := "❌ <b>Rejected</b>"
	if action == "ok" {
		if err := a.broadcast(p.Text, p.Files); err != nil {
			a.bot.editMessage(chat, msgID, "❌ Failed to send to channel: "+err.Error(), "", nil)
			return
		}
		label = "✅ <b>Approved &amp; sent</b>"
		log.Printf("approved: %s", preview(p.Text))
	} else {
		log.Printf("rejected: %s", preview(p.Text))
	}
	if p.Text != "" {
		label += ":\n\n" + html.EscapeString(p.Text)
	}
	a.bot.editMessage(chat, msgID, label, "HTML", nil)
	a.st.removePending(sid)
}

// handleSettingsButton toggles a feature from the /settings message.
func (a *app) handleSettingsButton(u tgUpdate) {
	cb := u.Callback
	if cb.Message == nil || fmt.Sprint(cb.Message.Chat.ID) != a.cfg.adminID {
		a.bot.answerCallback(cb.ID, "⛔ Admin only.", true)
		return
	}
	key := strings.TrimPrefix(cb.Data, "set:")
	on, ok := a.st.toggleSetting(key)
	if !ok {
		a.bot.answerCallback(cb.ID, "Unknown setting.", false)
		return
	}
	state := "OFF"
	if on {
		state = "ON"
	}
	a.bot.answerCallback(cb.ID, featureName(key)+": "+state, false)
	log.Printf("setting %s -> %s", key, state)
	text, kb := settingsView(a.st.getSettings())
	a.bot.editMessage(cb.Message.Chat.ID, cb.Message.MessageID, text, "HTML", kb)
}

func (a *app) dailyReset() {
	log.Print("=== daily reset starting ===")
	a.tally.deleteAll()
	a.st.resetAll()
	log.Print("=== daily reset complete ===")
}

// seedTracker pre-populates an empty tracker with existing Tally IDs so a
// wiped data dir doesn't cause old confessions to be re-sent.
func (a *app) seedTracker() {
	if !a.st.empty() {
		return
	}
	log.Print("tracker is empty — seeding with existing Tally submissions...")
	subs, err := a.tally.fetch()
	if err != nil {
		log.Print("could not fetch Tally data, will try again on first poll")
		return
	}
	for _, s := range subs {
		if s.ID != "" {
			a.st.markProcessed(s.ID)
		}
	}
	log.Printf("seeded %d existing submissions — nothing will re-send", len(subs))
}

func (a *app) pollTelegram() {
	offset := 0
	for {
		ups, err := a.bot.getUpdates(offset)
		if err != nil {
			log.Printf("non-critical error: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}
		for _, u := range ups {
			offset = u.UpdateID + 1
			go a.handleUpdate(u)
		}
	}
}

func main() {
	// Keep the heap small: this runs on a 512 MB VPS.
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(64 << 20)

	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	a := &app{
		cfg:   cfg,
		bot:   newBot(cfg.botToken),
		tally: &tally{key: cfg.tallyKey, formID: cfg.formID},
		st:    newStore(cfg.dataDir),
	}
	a.seedTracker()

	go func() {
		http.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("OK")) })
		log.Printf("health server listening on port %s", cfg.port)
		log.Print(http.ListenAndServe(":"+cfg.port, nil))
	}()

	go func() {
		time.Sleep(5 * time.Second)
		for {
			a.checkTally()
			time.Sleep(time.Duration(cfg.poll) * time.Second)
		}
	}()

	go func() {
		for {
			now := time.Now()
			next := time.Date(now.Year(), now.Month(), now.Day(), cfg.resetHour, 0, 0, 0, now.Location())
			if !next.After(now) {
				next = next.AddDate(0, 0, 1)
			}
			log.Printf("daily reset scheduled at %02d:00 (in %.1fh)", cfg.resetHour, next.Sub(now).Hours())
			time.Sleep(time.Until(next))
			a.dailyReset()
		}
	}()

	log.Printf("bot running. polling Tally every %ds", cfg.poll)
	a.pollTelegram()
}
