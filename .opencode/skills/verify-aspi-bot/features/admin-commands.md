# Admin commands

The bot answers admin chat commands that expose the admin chat ID, list moderation settings, and reset Tally submissions and stored trackers.

## Sub-features

- `start` returns the current chat ID and setup hint.
- `settings-open` opens the settings message with toggle buttons.
- `reset-admin-only` deletes all Tally submissions and clears tracker and pending reviews for submissions Tally confirms deleted.

## How to get to it (user POV)

- Send `/start` in the admin Telegram chat.
- Send `/settings` in the admin Telegram chat.
- Send `/reset` in the admin Telegram chat.

## Driving it with aspi-control

Preconditions:

- `aspi-control doctor` passes.
- The bot is using the mock Tally form and admin chat `42`.

- **Get chat ID.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control send-message --chat 42 --text "/start"`. Then run `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendMessage --chat 42 --contains "Your chat ID is" --timeout 10`. The returned message contains `42`.
- **Open settings.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control send-message --chat 42 --text "/settings"` then `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendMessage --chat 42 --contains "Settings" --timeout 10`. The message lists Keyword pre-filter, AI text moderation, and Image filtering with toggle buttons.
- **Reset submissions.** First add one with `.opencode/skills/verify-aspi-bot/scripts/aspi-control add-submission --text "reset me" --id sub-reset-1`. Then send `/reset` using `.opencode/skills/verify-aspi-bot/scripts/aspi-control send-message --chat 42 --text "/reset"`. Wait for `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendMessage --chat 42 --contains "All cleared" --timeout 10`. The mock Tally form has received a `DELETE` for `sub-reset-1`, and `processed_ids.json` no longer contains it.
- **Proof.** Save recorded calls and the bot log to `artifacts/verify-aspi-bot/<run-id>/` before teardown.

## Gotchas

- `/start` works from any chat; non-admin chats receive `⛔ Admin only.` for `/settings` and `/reset`; use chat `42` for the successful path.
- `/reset` only forgets submissions that Tally confirms deleted; a delete failure leaves them tracked.
- The daily reset runs on its own schedule. `start` moves `RESET_HOUR` two hours ahead so it should not interfere with a short verification run.
- The reset response is a later `sendMessage` than the initial `Clearing Tally submissions...` message; wait for the `All cleared` text.
- Settings survive `/reset`; only tracker IDs, pending entries, and memory cleared markers for confirmed deletions are forgotten.
