package main

import (
	"encoding/json"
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
