# Signed webhook photo submissions

A signed Tally `FORM_RESPONSE` webhook delivers a text or photo confession to the bot. Clean submissions auto-broadcast to the channel with the photo attached; flagged photos go to the admin with the verdict and photo, and Approve or Reject decides whether the photo reaches the channel. Duplicate deliveries and forged signatures never post.

## Sub-features

- `webhook-photo-broadcast` accepts a signed photo webhook and posts the photo with its caption to the channel.
- `webhook-duplicate` returns `200 duplicate` for a repeated submission ID without a second broadcast.
- `webhook-auth` rejects an invalid `Tally-Signature` with `401` and no queued post.
- `photo-admin-review` sends a keyword-flagged photo to the admin with Approve / Reject and attaches the photo.
- `photo-ai-flag` sends an image-only submission through vision moderation and DMs the admin when the vision reply flags it.
- `photo-approve` broadcasts the pending photo to the channel and removes it from pending state.
- `photo-reject` removes the pending photo without posting it to the channel.

## How to get to it (user POV)

- Submit a confession with a file upload through the Tally form, which signs and forwards a webhook to `/webhook/tally`.
- Watch the Telegram channel for clean photos, or open the admin chat to approve or reject flagged photos.

## Driving it with aspi-control

Preconditions:

- `aspi-control doctor` passes.
- The mocked AI moderation reply is `CLEAN`.
- No webhook IDs listed below have been processed yet.

- **Send a clean photo webhook.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control webhook --id sub-photo-clean-1 --text "gambar cantik sid-photo-clean-1x" --photo https://files.example.com/sub-photo-clean-1.png`. The output is `sub-photo-clean-1 202 queued`.
- **Observe the channel photo.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendPhoto --chat -1001234567890 --contains "sub-photo-clean-1" --timeout 20`. The recorded `sendPhoto` has `chat_id` `-1001234567890`, the `files.example.com` photo URL, and the caption.
- **Confirm processed state.** Read `<run_dir>/data/processed_ids.json`; it contains `sub-photo-clean-1`.
- **Send the duplicate.** Run the same webhook command again. The output is `sub-photo-clean-1 200 duplicate`, and `calls --method sendPhoto` still has only one call for that ID.
- **Forge a signature.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control webhook --id sub-photo-bad-1 --text "should not post" --photo https://files.example.com/sub-photo-bad-1.png --bad-signature`. The output is `sub-photo-bad-1 401 invalid signature`; no channel call mentions `sub-photo-bad-1`.
- **Send a flagged photo.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control webhook --id sub-photo-flag-1 --text "bodohnya aku sid-photo-flag-1x" --photo https://files.example.com/sub-photo-flag-1.png`. The output is `sub-photo-flag-1 202 queued`. The keyword pre-filter flags it without an AI call.
- **Observe the admin DM and photo.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendMessage --chat 42 --contains "sid-photo-flag-1x" --timeout 20`, then `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendPhoto --chat 42 --contains "sub-photo-flag-1" --timeout 20`. The DM has Approve/Reject buttons and the photo reply carries the URL. Read `<run_dir>/data/pending.json`; it contains `sub-photo-flag-1` with the file entry.
- **Approve the photo.** Use the DM message ID from the first recorded admin `sendMessage` (normally `101` in a fresh run) and run `.opencode/skills/verify-aspi-bot/scripts/aspi-control callback --chat 42 --message-id 101 --data ok_sub-photo-flag-1`. Wait with `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendPhoto --chat -1001234567890 --contains "sub-photo-flag-1" --timeout 20` and `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method editMessageText --contains "Approved" --timeout 20`. The channel photo is posted and the admin message is edited; `sub-photo-flag-1` is removed from `pending.json`.
- **Send and reject another photo.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control webhook --id sub-photo-reject-1 --text "sial sid-photo-reject-1x" --photo https://files.example.com/sub-photo-reject-1.png`. Find its admin DM message ID from `calls --method sendMessage`, then run `.opencode/skills/verify-aspi-bot/scripts/aspi-control callback --chat 42 --message-id <id> --data no_sub-photo-reject-1`. Wait with `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method editMessageText --contains "Rejected" --timeout 20`; no channel call mentions `sub-photo-reject-1`.
- **Exercise vision moderation.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control set-ai --reply FLAGGED:SEXUAL`, then `.opencode/skills/verify-aspi-bot/scripts/aspi-control webhook --id sub-photo-ai-flag-1 --photo https://files.example.com/sub-photo-ai-flag-1.png` with no text. Wait for `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendMessage --chat 42 --contains "AI: sexual" --timeout 20` and `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendPhoto --chat 42 --contains "sub-photo-ai-flag-1" --timeout 20`. Use the returned admin DM message ID to run `.opencode/skills/verify-aspi-bot/scripts/aspi-control callback --chat 42 --message-id <id> --data no_sub-photo-ai-flag-1`; the edited message is `❌ <b>Rejected</b>` and no channel call mentions `sub-photo-ai-flag-1`. Restore `.opencode/skills/verify-aspi-bot/scripts/aspi-control set-ai --reply CLEAN`.
- **Proof.** Save `calls --pretty > "$(.opencode/skills/verify-aspi-bot/scripts/aspi-control evidence)/calls-webhook-photo.json"`, copy the bot log, and copy `processed_ids.json`, `pending.json`, and `settings.json` if present into the evidence directory before teardown.

## Gotchas

- The webhook helper signs the exact JSON bytes sent; do not reserialize the payload after signing.
- The mock proxy only serves a PNG for `*.example.com/*.png`; other photo hosts return JSON and trigger the unsupported-image admin path.
- Webhook submissions are not added to the mock Tally form, so the one-second poller does not process them. Use `add-submission` for the polling recipes and `webhook` for this feature.
- Admin `sendMessage` IDs are sequential starting at `101`; use the recorded message ID when an earlier admin DM exists.
- A full 256-job queue returns `503 busy` with `Retry-After: 5`; that is intentional retry behavior, not a lost submission.
- Pending photos store their URLs; approval reuses the URL, so keep the mock proxy alive until approval is driven.
- A files-only admin DM has no text body, so after rejection its edited message is only `❌ <b>Rejected</b>`; match the message ID instead of the submission ID.
- The vision mock returns the same reply for text and images; use an image-only submission (no `--text`) when testing image moderation, because a flagged text reply short-circuits before the image check.
