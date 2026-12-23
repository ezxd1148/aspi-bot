# Moderation settings

Admins can toggle keyword pre-filtering, AI text moderation, and image filtering from the `/settings` message. Toggles are stored in `settings.json` and change which submissions go straight to the admin.

## Sub-features

- `settings-view` shows each feature's ON/OFF state and, when OFF, its effect.
- `settings-toggle` flips one feature, updates the message, and persists the choice.
- `settings-persist` writes the choice to `settings.json` immediately so it survives resets and restarts.

## How to get to it (user POV)

- Send `/settings` in the admin Telegram chat.
- Tap one of the feature buttons in the settings message.

## Driving it with aspi-control

Preconditions:

- `aspi-control doctor` passes.
- The instance started with default settings (all features ON).

- **Open settings.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control send-message --chat 42 --text "/settings"` and `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendMessage --chat 42 --contains "Settings" --timeout 10`.
- **Toggle keyword filter off.** Send the matching button tap with `.opencode/skills/verify-aspi-bot/scripts/aspi-control callback --chat 42 --message-id 101 --data set:keyword_filter` (use the actual settings message ID from the recorded call if it is not `101`). Wait for `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method answerCallbackQuery --contains "OFF" --timeout 10`.
- **Observe the updated view.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method editMessageText --contains "Keyword pre-filter" --timeout 10`. The edited message shows `⛔` and the OFF effect for Keyword pre-filter.
- **Check persistence.** Read `<run_dir>/data/settings.json`; `keyword_filter` is `false`.
- **Proof.** Save recorded calls and the settings file into `artifacts/verify-aspi-bot/<run-id>/` before teardown.

## Gotchas

- Use the settings message ID returned by the recorded `sendMessage` call; the mock assigns sequential IDs starting at `101` in a fresh run.
- Callback data uses the exact keys `set:keyword_filter`, `set:ai_text`, and `set:image_filter`.
- Toggling settings persists immediately, but a later restart loads only known keys and keeps defaults for missing ones.
- The settings message is edited in place; capture both the original `sendMessage` and the resulting `editMessageText`.
- Non-admin `/settings` gets `⛔ Admin only.`; non-admin setting callbacks get an alert toast and do not toggle. Unknown `set:` keys answer `Unknown setting.` without an edit.
- With `keyword_filter` OFF, text skips only the word/link pre-filter and still faces length and other gates before AI; with `image_filter` OFF, images go straight to the admin.
