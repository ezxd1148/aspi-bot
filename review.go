package main

// review decides whether a submission can be auto-broadcast or needs the
// admin. Cheapest checks run first and short-circuit, so AI credits are only
// spent on submissions that survived everything before them.

import "fmt"

const maxAIImages = 4 // more than this goes to the admin instead of burning credits

// Swappable in tests.
var (
	moderateTextFn  = moderateText
	moderateImageFn = moderateImage
)

// review returns the reasons the admin must look at this, or nil to
// auto-broadcast. Blocking (HTTP calls).
func review(text string, files []file, settings map[string]bool) []string {
	// 1. Deterministic keyword/link check — free, and a hit skips the AI entirely.
	if text != "" && settings["keyword_filter"] {
		if hits := prefilter(text); len(hits) > 0 {
			reasons := make([]string, len(hits))
			for i, h := range hits {
				reasons[i] = h.String()
			}
			return reasons
		}
	}

	// 2. Attachment rules that need no AI.
	images, docs := splitFiles(files)
	var reasons []string
	if len(docs) > 0 {
		reasons = append(reasons, "📎 Non-image attachment")
	}
	if len(images) > 0 && !settings["image_filter"] {
		reasons = append(reasons, "🖼 Image filter is OFF")
	}
	if len(images) > maxAIImages {
		reasons = append(reasons, fmt.Sprintf("🖼 More than %d images", maxAIImages))
	}
	if text != "" && !settings["ai_text"] {
		reasons = append(reasons, "🤖 AI text check is OFF")
	}
	if len(reasons) > 0 {
		return reasons
	}

	// 3. AI text check.
	if text != "" {
		if v := moderateTextFn(text); v.status != verdictClean {
			return []string{v.label}
		}
	}

	// 4. AI image check — first bad image is enough.
	for _, f := range images {
		if v := moderateImageFn(f.URL, f.MimeType); v.status != verdictClean {
			return []string{fmt.Sprintf("%s (%s)", v.label, f.Name)}
		}
	}
	return nil
}
