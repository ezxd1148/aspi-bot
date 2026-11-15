package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestExtract(t *testing.T) {
	var s submission
	json.Unmarshal([]byte(`{"id":"a","responses":[
		{"answer":"hello"},
		{"answer":[{"name":"p.png","url":"http://x/p.png","mimeType":"image/png"}]},
		{"answer":["notanobject"]},{"answer":null}]}`), &s)
	text, files := extract(s)
	if text != "hello" || len(files) != 1 || files[0].MimeType != "image/png" {
		t.Fatalf("got %q %+v", text, files)
	}
	var flat submission
	json.Unmarshal([]byte(`{"id":"b","answer":"flat"}`), &flat)
	if text, _ := extract(flat); text != "flat" {
		t.Fatalf("flat: %q", text)
	}
}

func TestStorePersists(t *testing.T) {
	dir := t.TempDir()
	s := newStore(dir)
	s.markProcessed("x")
	s.savePendingEntry("x", "t", []file{{Name: "n"}})
	s2 := newStore(dir)
	if !s2.isProcessed("x") {
		t.Fatal("processed lost")
	}
	if p, ok := s2.getPending("x"); !ok || p.Text != "t" {
		t.Fatal("pending lost")
	}
	s2.resetAll()
	if !newStore(dir).empty() {
		t.Fatal("reset failed")
	}
}

func TestPrefilter(t *testing.T) {
	cases := map[string][]string{
		"Stress wei chem ni":                {},
		"ok lah":                            {"admin_word"},
		"OKAY":                              {"admin_word"},
		"OKU students need ramps":           {},
		"token broken lokal":                {},
		"RAWRRRRRRRRR":                      {"admin_word"},
		"Aqil   Imut is here":               {"admin_word"},
		"dia indian ke negro":               {"racism"},
		"Woi b0d0oooh la s!al":              {"curse"},
		"Aku nak bunuh diri":                {"self_harm"},
		"Exam kali ni rasa nak mati":        {"self_harm"},
		"ig: john_doe or @john.doe":         {"contact"},
		"call 012-345 6789":                 {"contact"},
		"visit www.foo.com or bar.my":       {"contact"},
		"mail a@b.com":                      {"contact"},
		"cinta itu indah, saya suka kucing": {},
		"bodohnya aku":                      {"curse"},
		"I scored 5 out of 10, 2024-11-15":  {},
		"BÄBI":                              {"curse"},
		"suicidal and ok":                   {"self_harm", "admin_word"},
	}
	for text, want := range cases {
		seen := map[string]bool{}
		var got []string
		for _, h := range prefilter(text) {
			if !seen[h.category] {
				seen[h.category] = true
				got = append(got, h.category)
			}
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%q: got %v, want %v", text, got, want)
		}
	}
}

func TestParseReply(t *testing.T) {
	cases := map[string]string{
		"CLEAN":             verdictClean,
		"clean.":            verdictClean,
		"NOT CLEAN":         verdictFlagged,
		"FLAGGED:SELF_HARM": verdictFlagged,
		"maybe":             verdictFlagged,
	}
	for in, want := range cases {
		if v, _ := parseReply(in); v.status != want {
			t.Errorf("%q: got %s, want %s", in, v.status, want)
		}
	}
	if v, _ := parseReply("flagged hate"); v.label != categoryLabels["HATE"] {
		t.Errorf("category not mapped: %q", v.label)
	}
	if _, known := parseReply("thinking..."); known {
		t.Error("garbage reported as known")
	}
}

func TestImageBodyStreams(t *testing.T) {
	img := &image{mime: "image/png", data: bytes.Repeat([]byte{0, 1, 2, 250, 251}, 3001)}
	content := []map[string]any{{"type": "image_url", "image_url": map[string]string{"url": imagePlaceholder}}}
	r, size := requestBody(modAPIs[1], "sys", content, img)
	body, _ := io.ReadAll(r)
	if int64(len(body)) != size {
		t.Fatalf("content length %d, body %d", size, len(body))
	}
	var p struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	var parts []struct {
		ImageURL struct{ URL string } `json:"image_url"`
	}
	json.Unmarshal(p.Messages[1].Content, &parts)
	want := "data:image/png;base64," + base64.StdEncoding.EncodeToString(img.data)
	if parts[0].ImageURL.URL != want {
		t.Fatal("data URL mismatch")
	}
}

func TestSettingsPersist(t *testing.T) {
	dir := t.TempDir()
	s := newStore(dir)
	if !s.getSettings()["image_filter"] {
		t.Fatal("default should be on")
	}
	if on, ok := s.toggleSetting("image_filter"); !ok || on {
		t.Fatal("toggle failed")
	}
	if _, ok := s.toggleSetting("nope"); ok {
		t.Fatal("unknown key accepted")
	}
	s.resetAll()
	if newStore(dir).getSettings()["image_filter"] {
		t.Fatal("setting lost after reset/reload")
	}
}

func TestReviewRouting(t *testing.T) {
	var calls []string
	moderateTextFn = func(string) verdict { calls = append(calls, "text"); return verdict{status: verdictClean} }
	moderateImageFn = func(_, _ string) verdict { calls = append(calls, "img"); return verdict{status: verdictClean} }
	defer func() { moderateTextFn, moderateImageFn = moderateText, moderateImage }()

	img := []file{{Name: "a.png", MimeType: "image/png"}}
	doc := []file{{Name: "a.pdf", MimeType: "application/pdf"}}
	with := func(key string) map[string]bool { s := defaultSettings(); s[key] = false; return s }
	cases := []struct {
		name      string
		text      string
		files     []file
		settings  map[string]bool
		flagged   bool
		wantCalls string
	}{
		{"clean text", "hello", nil, defaultSettings(), false, "text"},
		{"harmful word skips AI", "dia indian", img, defaultSettings(), true, ""},
		{"clean text+image", "hello", img, defaultSettings(), false, "text,img"},
		{"images only", "", img, defaultSettings(), false, "img"},
		{"doc attached", "hello", doc, defaultSettings(), true, ""},
		{"image filter off", "hello", img, with("image_filter"), true, ""},
		{"ai text off", "hello", nil, with("ai_text"), true, ""},
		{"keyword filter off", "dia indian", nil, with("keyword_filter"), false, "text"},
		{"too many images", "", make([]file, maxAIImages+1), defaultSettings(), true, ""},
	}
	for _, c := range cases {
		calls = nil
		for i := range c.files {
			if c.files[i].MimeType == "" {
				c.files[i].MimeType = "image/png"
			}
		}
		reasons := review(c.text, c.files, c.settings)
		if (len(reasons) > 0) != c.flagged || strings.Join(calls, ",") != c.wantCalls {
			t.Errorf("%s: reasons %v, calls %v", c.name, reasons, calls)
		}
	}
}
