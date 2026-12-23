---
name: verify-aspi-bot
description: Drive the aspi-bot service (Tally/Telegram moderation bot with an HTTP health endpoint and signed Tally webhook) against local mock Tally, Telegram and AI APIs. Use when proving user-visible bot behavior such as auto-broadcasting a clean confession or photo, keyword or photo admin review, webhook rejection, or admin commands.
---

# Verify aspi-bot

The primary user surface is the Telegram bot, driven through the Bot API, backed by the Tally form and a small HTTP health endpoint. All three external API hosts are hardcoded in the Go source, so this skill starts the real compiled binary behind a local TLS-intercepting proxy that answers as Tally, Telegram and the AI providers. The proxy never forwards to the real network.

Run every command below from the repository root. The helper is executable at `.opencode/skills/verify-aspi-bot/scripts/aspi-control`.

## Launch

```bash
.opencode/skills/verify-aspi-bot/scripts/aspi-control start
```

`start` builds the checkout fresh (`CGO_ENABLED=0 go build`), creates certificates, starts the mock API server and launches the bot with:

- a new disposable data directory at `$TMPDIR/aspi-verify-<run-id>/data` (`DATA_DIR`)
- `POLL_INTERVAL_SECONDS=1` and `RESET_HOUR` two hours away
- mock Telegram admin chat `42`, channel `-1001234567890`, form `aspi-verify-form`
- `HTTPS_PROXY` pointing at the local mock proxy and `SSL_CERT_FILE` pointing at its CA

The command prints the run state as JSON and becomes the current run. `aspi-control state` prints the same paths and ports later. The bot is usable when `doctor` passes and its log contains `bot running.`; the health server returning `OK` alone is not enough.

Teardown is `.opencode/skills/verify-aspi-bot/scripts/aspi-control stop`.

## Doctor

```bash
.opencode/skills/verify-aspi-bot/scripts/aspi-control doctor
```

Run this first whenever anything looks off. It is read-only and checks that both processes are alive, the mock control API responds, the bot health endpoint returns `OK`, and the disposable data and evidence directories exist. Any `FAIL` line means the instance is not worth driving.

## Drive

Use only the current instance started by this verification run. Conversations are captured from recorded Telegram API calls and the bot's JSON state files.

- Recorded calls: `.opencode/skills/verify-aspi-bot/scripts/aspi-control calls --method sendMessage --pretty`
- Wait for a call: `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendMessage --chat 42 --contains "CURSE WORD" --timeout 20`
- Add a Tally submission with text: `.opencode/skills/verify-aspi-bot/scripts/aspi-control add-submission --text "b0d0oh kau" --id sub-curse-1`
- Post a signed Tally webhook: `.opencode/skills/verify-aspi-bot/scripts/aspi-control webhook --id sub-photo-1 --text "gambar cantik" --photo https://files.example.com/sub-photo-1.png`. Add `--bad-signature` to prove rejection. The helper signs the raw JSON with `aspi-verify-signing-secret`, uses `formId` `aspi-verify-form`, and prints `<sid> <status> <body>`. Photo URLs on `*.example.com/*.png` are served as a small PNG by the mock proxy.
- Enqueue a Telegram admin command: `.opencode/skills/verify-aspi-bot/scripts/aspi-control send-message --chat 42 --text "/settings"`
- Enqueue a Telegram review button tap: `.opencode/skills/verify-aspi-bot/scripts/aspi-control callback --chat 42 --message-id 101 --data ok_sub-curse-1`
- Set what the mocked AI moderation replies: `.opencode/skills/verify-aspi-bot/scripts/aspi-control set-ai --reply CLEAN` (or `FLAGGED:HATE`)
- Read the full mock state: `.opencode/skills/verify-aspi-bot/scripts/aspi-control calls --pretty`
- Locate the evidence directory: `.opencode/skills/verify-aspi-bot/scripts/aspi-control evidence`

The bot polls Tally immediately after the initial 5-second startup delay and every second afterwards. Wait for the resulting `sendMessage` call instead of sleeping a fixed amount.

## Evidence

Proof artifacts live in `artifacts/verify-aspi-bot/<run-id>/`, not in the scratch directory. Capture:

- the action and the resulting Telegram API calls (`aspi-control calls --pretty > <evidence>/calls-<feature>.json`)
- the bot log before teardown (`cp <run_dir>/aspi-bot.log <evidence>/aspi-bot-<feature>.log`, using the path from `aspi-control state`)
- side effects from the disposable data directory before teardown: `pending.json`, `processed_ids.json`, `settings.json`

Proof standards: exercise the real bot path through Tally submissions, signed webhook requests and Telegram updates, not internal Go setters. Capture both the incoming submission/command and the resulting channel broadcast, admin DM, or edited message. Verify stored side effects alongside visible messages. Mocks are allowed only at the production API boundary, which the TLS proxy isolates; do not point the bot at live credentials or the real network.

## Cleanup

```bash
.opencode/skills/verify-aspi-bot/scripts/aspi-control stop
```

`stop` kills only the PIDs recorded in the run state, removes the scratch instance and certificates, and leaves `artifacts/verify-aspi-bot/<run-id>/` untouched. Run it after failed iterations too. After stopping, confirm the named evidence artifacts still exist.

## Helpers

- `.opencode/skills/verify-aspi-bot/scripts/aspi-control` — start, doctor, stop, state, evidence, calls, wait-call, add-submission, webhook, send-message, callback, set-ai.
- `.opencode/skills/verify-aspi-bot/scripts/mock_apis.py` — started by `aspi-control`; serves the local CONNECT proxy and control API.
