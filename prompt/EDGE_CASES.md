# Moderation edge-case log

Notes for the admin, not embedded into the binary. When a case teaches
something, add it as a rule or example in `prompt/SYSTEM_PROMPT.md` (AI) or a
word in `prefilter.go` (deterministic), rebuild, then log it here.

- 2026-07-13 — People replying to a submission compared whether the anonymous
  author is "indian"/"negro". Now: example under HATE in `SYSTEM_PROMPT.md`, and
  race words in `racismWords` in `prefilter.go`.
- 2026-07-14 — Students repeated "Okay"/"Ok" to mock a lecturer who uses it as a
  filler word. Now: `adminWords` in `prefilter.go` (whole-word match, so "oku"
  and "token" are not hit).
