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

## Automatic deploy (GitHub Actions)

Every push to `go-rewrite` that touches Go code, `prompt/` or `deploy/` runs `.github/workflows/deploy.yml`:

1. `gofmt` check, `go vet`, `go test` — a failure stops here, nothing is deployed.
2. Builds the static binary for the VPS (also kept as a downloadable artifact for 14 days).
3. Uploads it to the VPS as `aspi-bot.new` and runs `deploy/remote.sh` there, which swaps it in, restarts the service and waits for the health check.
4. If the new binary doesn't come up (or crashes within ~10 s), it **automatically rolls back** to the previous binary and the workflow goes red.

So to change a prompt: edit `prompt/SYSTEM_PROMPT.md` on github.com (pencil icon), commit to `go-rewrite`, and watch the **Actions** tab. No ssh, no local build. README-only or `EDGE_CASES.md` changes don't trigger a deploy. You can also redeploy by hand from **Actions → Build & deploy → Run workflow**.

### One-time setup

The VPS must already run the bot once the manual way (binary, `.env` and `aspi-bot.service` in place — see **Deploying** above). Its SSH port must be reachable from the internet, since GitHub's runners don't have fixed IPs.

**1. Create a deploy key** (on your PC, used only by GitHub):

```bash
ssh-keygen -t ed25519 -f ~/.ssh/aspi-deploy -N "" -C "aspi-bot github deploy"
ssh-copy-id -i ~/.ssh/aspi-deploy.pub ubuntu@YOUR_VPS_IP
```

**2. Let that user restart the service without a password** — and nothing else (on the VPS):

```bash
command -v systemctl   # use this path below if it isn't /usr/bin/systemctl
echo 'ubuntu ALL=(root) NOPASSWD: /usr/bin/systemctl restart aspi-bot' | sudo tee /etc/sudoers.d/aspi-bot-deploy
sudo chmod 440 /etc/sudoers.d/aspi-bot-deploy
sudo visudo -cf /etc/sudoers.d/aspi-bot-deploy   # must print "parsed OK"
```

Install `curl` on the VPS if it isn't there (`sudo apt install curl`); without it the deploy only checks that the service is running, not the health endpoint.

**3. Add the repository secrets** (GitHub → Settings → Secrets and variables → Actions, or with `gh`):

```bash
gh secret set VPS_HOST --body "YOUR_VPS_IP"
gh secret set VPS_SSH_KEY < ~/.ssh/aspi-deploy
ssh-keyscan -p 22 YOUR_VPS_IP 2>/dev/null | gh secret set VPS_KNOWN_HOSTS
```

`VPS_KNOWN_HOSTS` pins the server's identity so the workflow can't be tricked into deploying somewhere else. Check that the fingerprint matches what the VPS reports (`ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` on the VPS vs. `ssh-keyscan YOUR_VPS_IP | ssh-keygen -lf -` locally).

Optional secrets: `VPS_USER` (default `ubuntu`), `VPS_PORT` (default `22`).

Optional variables (same page, **Variables** tab, or `gh variable set NAME --body VALUE`):

| Variable | Default | When to change |
| --- | --- | --- |
| `VPS_ARCH` | `amd64` | `arm64` if `uname -m` on the VPS says `aarch64` |
| `DEPLOY_PATH` | `/home/ubuntu/aspi-bot` | Bot lives elsewhere |
| `SERVICE_NAME` | `aspi-bot` | Different systemd unit name (update the sudoers line too) |
| `HEALTH_PORT` | `8080` | You set `PORT` in `.env` |

Until the three required secrets exist, pushes still build and test but skip the deploy step (with a warning).

### Manual rollback

`deploy/remote.sh` keeps the previous binary as `aspi-bot.prev`:

```bash
cd /home/ubuntu/aspi-bot && cp aspi-bot.prev aspi-bot && sudo systemctl restart aspi-bot
```

Or download an older build from the run's artifacts in the Actions tab.
