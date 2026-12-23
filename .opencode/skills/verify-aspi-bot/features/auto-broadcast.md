# Auto-broadcast clean confession

A Tally submission that passes moderation and all non-AI gates is posted directly to the Telegram channel as the bot's own message, then recorded as processed so it is not sent twice. Clean submissions can be text, photos, or documents; long text is split to fit Telegram limits.

## Sub-features

- `broadcast-clean` posts clean text to the configured channel.
- `broadcast-once` records the submission ID as processed.

## How to get to it (user POV)

- Submit a confession through the Tally form.
- Watch the Telegram channel for the auto-broadcast.

## Driving it with aspi-control

Preconditions:

- `aspi-control doctor` passes.
- The mocked AI moderation reply is `CLEAN` (the mock defaults to `CLEAN`; set it if an earlier step changed it).
- No submission with the chosen ID exists yet.

- **Set clean moderation.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control set-ai --reply CLEAN`. The mock API accepts the setting.
- **Add a Tally submission.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control add-submission --text "hello from verification" --id sub-clean-1`. The command prints `sub-clean-1`.
- **Observe the channel broadcast.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendMessage --chat -1001234567890 --contains "hello from verification" --timeout 20`. A recorded `sendMessage` call appears for the channel chat with that text.
- **Confirm the processed record.** Read the disposable data file `<run_dir>/data/processed_ids.json`; it contains `sub-clean-1`.
- **Proof.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control calls --pretty > "$(.opencode/skills/verify-aspi-bot/scripts/aspi-control evidence)/calls-auto-broadcast.json"` and copy the bot log into the evidence directory before teardown.

## Gotchas

- The bot waits about 5 seconds after launch before its first Tally poll; always use `wait-call` rather than a short fixed sleep.
- Keyword hits, non-image attachments, more than 4 images, over 2000 characters, or a disabled `ai_text`/`image_filter` setting route a submission to the admin before AI; use harmless text for this clean recipe.
- If the `CLEAN` mode was not set, moderation may return `FLAGGED` or call another path and the submission will go to the admin instead.
- The bot seeds existing Tally submissions at startup; add the submission after `start` or it will be marked processed without a broadcast.
- Photo and file broadcasts use the same pipeline; see `webhook-photo-submissions.md` for the signed photo path.
- A failed channel broadcast is retried on the next poll without re-running AI; it is not marked processed until a send succeeds.
- Remove scratch state during `aspi-control stop`, but retain the proof files under `artifacts/verify-aspi-bot/<run-id>/`.
