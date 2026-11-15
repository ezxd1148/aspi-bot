you are not supposed to look at this repo

# aspi-bot

Polls Tally for anonymous confessions, moderates them, auto-broadcasts clean ones to the Telegram channel and sends everything else to the admin chat with Approve / Reject buttons. Single static Go binary, standard library only, ~12 MB RSS idle.

## Moderation flow

Cheapest checks run first; a hit stops the pipeline so no AI credits are spent.

1. **Keyword pre-filter** (`prefilter.go`) — self-harm phrases, race words, curse words, links / phone numbers / handles / emails, and admin keywords. Catches leetspeak, accents and stretched letters (`b0d0oooh`, `RAWRRRR`). A hit is **never deleted**: it goes to the admin chat with a label (🚨 SELF-HARM, ⚠️ RACE / HATE WORD, 🤬 CURSE WORD, 🔗 LINK / PHONE / HANDLE, 📌 ADMIN KEYWORD) and the matched word.
2. **Attachment rules** — non-image files, more than 4 images, or images while image filtering is off go straight to the admin.
3. **AI text check** — `prompt/SYSTEM_PROMPT.md`, rotating OpenRouter → NVIDIA → DeepSeek. Replies `CLEAN` or `FLAGGED:<CATEGORY>`; the category is shown to the admin.
4. **AI image check** — `prompt/IMAGE_PROMPT.md`, one image at a time (≤ 5 MB).

If every AI API fails, the submission goes to the admin.

## Admin commands

| Command | What it does |
| --- | --- |
| `/start` | Shows the chat ID (for `ADMIN_CHAT_ID`) |
| `/settings` | Toggle keyword pre-filter, AI text moderation, image filtering |
| `/reset` | Clear Tally submissions, tracker and pending reviews (settings are kept) |

## Configuration (`.env`)

| Variable | Required | Default |
| --- | --- | --- |
| `TALLY_API_KEY`, `FORM_ID` | yes | |
| `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHANNEL_ID`, `ADMIN_CHAT_ID` | yes | |
| `OPENROUTER_API_KEY`, `NVIDIA_API_KEY`, `DEEPSEEK_API_KEY` | at least one | |
| `NVIDIA_VISION_MODEL` | no | `mistralai/mistral-medium-3.5-128b` |
| `OPENROUTER_VISION_MODEL` | no | unset (OpenRouter not used for images) |
| `POLL_INTERVAL_SECONDS` | no | `300` |
| `RESET_HOUR` | no | `3` |
| `PORT` (health check) | no | `8080` |
| `DATA_DIR` | no | `data` (relative to the working directory) |

`DATA_DIR` holds `processed_ids.json`, `pending.json` and `settings.json`.

## Building the binary

Needs Go 1.22+. Prompts are embedded with `go:embed`, so the binary is self-contained.

```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o aspi-bot .
```

- `CGO_ENABLED=0` gives a fully static binary (no glibc dependency, runs on any Linux distro).
- `-ldflags="-s -w"` strips debug info (~7.5 MB instead of ~11 MB). `-trimpath` removes local paths.

**Cross-compiling** — Go builds for the VPS from any machine. Check the VPS architecture with `uname -m` (`x86_64` → `amd64`, `aarch64` → `arm64`):

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o aspi-bot .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o aspi-bot .
```

Don't compress it with UPX: it saves disk but the binary is unpacked into RAM on start, which is the scarcer resource on a small VPS.

Rebuild after editing word lists in `prefilter.go` or anything in `prompt/`.

Run tests before deploying:

```bash
go test ./...
```

## Deploying

```bash
scp aspi-bot .env user@vps:/home/ubuntu/aspi-bot/
sudo cp aspi-bot.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now aspi-bot
journalctl -u aspi-bot -f
```

The service runs from `WorkingDirectory`, so `.env` and `data/` live next to the binary. Memory is capped at 96 MB by `MemoryMax` in `aspi-bot.service`; the bot also sets a 64 MB Go heap limit itself.
