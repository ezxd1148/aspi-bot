package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var httpc = &http.Client{Timeout: 30 * time.Second}

type tally struct {
	key, formID string
}

func (t *tally) base() string {
	return "https://api.tally.so/forms/" + t.formID + "/submissions"
}

func (t *tally) do(method, u string) (*http.Response, error) {
	req, err := http.NewRequest(method, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+t.key)
	return httpc.Do(req)
}

type submission struct {
	ID        string `json:"id"`
	Responses []struct {
		Answer any `json:"answer"`
	} `json:"responses"`
	Answer any `json:"answer"` // flat list-endpoint fallback
}

// fetch returns the submissions on the first page of the form, or an error.
func (t *tally) fetch() ([]submission, error) {
	resp, err := t.do("GET", t.base())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("tally status %d: %s", resp.StatusCode, b)
	}
	var data struct {
		Submissions []submission `json:"submissions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	return data.Submissions, nil
}

func filesFrom(list []any) []file {
	var out []file
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		f := file{Name: "unnamed", MimeType: "application/octet-stream"}
		if s, ok := m["name"].(string); ok {
			f.Name = s
		}
		if s, ok := m["url"].(string); ok {
			f.URL = s
		}
		if s, ok := m["mimeType"].(string); ok {
			f.MimeType = s
		}
		out = append(out, f)
	}
	return out
}

// extract pulls the confession text and file attachments out of a submission.
func extract(s submission) (string, []file) {
	var text string
	var files []file
	for _, r := range s.Responses {
		switch a := r.Answer.(type) {
		case []any:
			files = append(files, filesFrom(a)...)
		case string:
			if strings.TrimSpace(a) != "" {
				text = a
			}
		}
	}
	if text == "" && len(files) == 0 {
		switch a := s.Answer.(type) {
		case string:
			text = a
		case []any:
			files = filesFrom(a)
		}
	}
	return text, files
}

// deleteAll removes every submission from the form and returns how many went.
func (t *tally) deleteAll() int {
	var ids []string
	for page := 1; ; page++ {
		resp, err := t.do("GET", fmt.Sprintf("%s?%s", t.base(), url.Values{
			"page": {fmt.Sprint(page)}, "limit": {"100"},
		}.Encode()))
		if err != nil {
			log.Printf("tally fetch during reset: %v", err)
			break
		}
		var data struct {
			Submissions []struct {
				ID string `json:"id"`
			} `json:"submissions"`
			HasMore bool `json:"hasMore"`
		}
		err = json.NewDecoder(resp.Body).Decode(&data)
		resp.Body.Close()
		if resp.StatusCode != 200 || err != nil {
			log.Printf("tally fetch during reset failed: %d %v", resp.StatusCode, err)
			break
		}
		for _, s := range data.Submissions {
			if s.ID != "" {
				ids = append(ids, s.ID)
			}
		}
		if len(data.Submissions) == 0 || !data.HasMore {
			break
		}
	}
	deleted := 0
	for _, id := range ids {
		resp, err := t.do("DELETE", t.base()+"/"+id)
		if err != nil {
			log.Printf("delete %s: %v", id, err)
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == 200 || resp.StatusCode == 204 {
			deleted++
		} else {
			log.Printf("failed to delete %s: %d", id, resp.StatusCode)
		}
	}
	log.Printf("deleted %d/%d submissions from Tally", deleted, len(ids))
	return deleted
}
