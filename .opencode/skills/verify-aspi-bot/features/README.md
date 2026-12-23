# aspi-bot verification map

This directory is the maintained source for verifying the user-facing behavior of aspi-bot. Read the index before driving the bot, then use the matching feature file as the recipe.

## Baseline preconditions

- Build and launch an isolated instance with `.opencode/skills/verify-aspi-bot/scripts/aspi-control start` from the repository root.
- The instance uses a disposable `DATA_DIR` at `$TMPDIR/aspi-verify-<run-id>/data`, mock Telegram chat `42`, mock channel `-1001234567890`, and a mock Tally form `aspi-verify-form`.
- The mocked external APIs are reached through the local proxy set by `start`; no real Tally, Telegram, or AI credentials are used. The bot also accepts signed webhooks on its local HTTP port using the test signing secret `aspi-verify-signing-secret`.
- Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control doctor` and require every check to pass before driving.
- Never drive an instance that was not started by this verification run.

## Driving conventions

- Start every recipe from the baseline state unless its preconditions say otherwise.
- Treat every command as literal. Keep quoted text and IDs unchanged.
- Wait for recorded calls with `aspi-control wait-call`; do not sleep for the poll interval.
- Inspect state only through recorded API calls and the disposable `DATA_DIR` files.
- Preserve proof artifacts during cleanup; they live under `artifacts/verify-aspi-bot/<run-id>/`.

## Proof and skip reporting

- Capture the user action and the resulting state, not only the final screen.
- Telegram proof includes the request that triggered the bot and the recorded Bot API calls.
- Mutation proof includes a read-only second view of the stored value in the disposable `DATA_DIR`.
- Record the feature ID and entry point used with every artifact.
- Report an unreachable path with the attempted command and the unmet precondition.
- Do not report a skipped entry point as verified through a different path.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph describing the user-visible behavior. It then uses exactly four H2 sections in this order.

1. `Sub-features` lists short IDs with one line for each behavior.
2. `How to get to it (user POV)` lists every user entry point.
3. `Driving it with aspi-control` starts with `Preconditions:` and uses labeled bullets that pair each user action with an exact command and observable result.
4. `Gotchas` lists traps that can waste or invalidate a verification run.

## Features

- [Auto-broadcast clean confession](./auto-broadcast.md) covers a clean Tally submission passing moderation and posting to the channel.
- [Keyword pre-filter review](./keyword-review.md) covers a flagged keyword going to the admin with Approve/Reject buttons.
- [Admin commands](./admin-commands.md) covers `/start`, `/settings`, and `/reset`.
- [Moderation settings](./settings.md) covers toggling keyword, AI text, and image filtering from the admin chat.
- [Signed webhook photo submissions](./webhook-photo-submissions.md) covers signed photo webhooks, duplicate and signature rejection, and photo admin approval or rejection.
