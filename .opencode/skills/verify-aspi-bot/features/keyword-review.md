# Keyword pre-filter review

A Tally submission that trips the keyword or contact pre-filter is not deleted or broadcast automatically. The admin receives a DM with the reason label and matched term, the confession text, attachment names (or `(files only)`), and Approve/Reject buttons; attachments are sent as replies to the DM. Approving posts the confession and its files to the channel; rejecting edits the admin message and posts nothing.

## Sub-features

- `review-dm` sends the admin the matched label and confession.
- `review-approve` posts the pending confession to the channel and updates the admin message.
- `review-reject` removes the pending review without posting to the channel.

## How to get to it (user POV)

- Submit a confession containing a filtered word or link through the Tally form.
- Open the admin Telegram chat and tap `✅ Approve` or `❌ Reject`.

## Driving it with aspi-control

Preconditions:

- `aspi-control doctor` passes.
- No submission with ID `sub-curse-1` has been processed yet.

- **Submit filtered text.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control add-submission --text "b0d0oh kau" --id sub-curse-1`. The command prints `sub-curse-1`.
- **Observe the admin DM.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendMessage --chat 42 --contains "CURSE WORD" --timeout 20`. The recorded call has `chat_id` `42`, an Approve button with `callback_data` `ok_sub-curse-1`, and the original text; the response message ID is `101` for the first admin DM in a fresh run.
- **Confirm pending storage.** Read `<run_dir>/data/pending.json`; it contains `sub-curse-1` with the text.
- **Approve as admin.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control callback --chat 42 --message-id 101 --data ok_sub-curse-1`. The mock accepts the update.
- **Observe the broadcast.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendMessage --chat -1001234567890 --contains "b0d0oh kau" --timeout 20`. A `sendMessage` call for the channel contains the confession.
- **Observe the admin edit.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method editMessageText --contains "Approved" --timeout 20`. The edited admin message reports `Approved & sent`.
- **Submit a second flagged confession to reject.** Run `.opencode/skills/verify-aspi-bot/scripts/aspi-control add-submission --text "sial sid-reject-1x" --id sub-reject-1`, then `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method sendMessage --chat 42 --contains "sid-reject-1x" --timeout 20`. Take the returned `message_id` from that call and run `.opencode/skills/verify-aspi-bot/scripts/aspi-control callback --chat 42 --message-id <id> --data no_sub-reject-1`. Wait with `.opencode/skills/verify-aspi-bot/scripts/aspi-control wait-call --method editMessageText --contains "Rejected" --timeout 20`; no channel call contains `sid-reject-1x`, and `pending.json` no longer contains `sub-reject-1`.
- **Proof.** Save `.opencode/skills/verify-aspi-bot/scripts/aspi-control calls --pretty > "$(.opencode/skills/verify-aspi-bot/scripts/aspi-control evidence)/calls-keyword-review.json"` and copy `<run_dir>/aspi-bot.log` before teardown.

## Gotchas

- The first admin DM in a fresh run is message ID `101`; if another admin message was sent first, use the actual returned message ID from the recorded call instead.
- The bot marks the submission processed when it DMs the admin, but keeps it in `pending.json` until the button is handled.
- Only the admin chat (`42`) may act on review buttons; a callback from another chat is ignored.
- The pre-filter catches leetspeak and stretched letters (`b0d0oh` matches `bodoh`); do not assume exact spelling is required.
- Pending state is removed after approval or rejection, but the proof calls and log must be copied before `stop` deletes the scratch directory.
- Turning off `keyword_filter` in `/settings` bypasses this pre-filter; non-keyword reasons (attachments, length, disabled AI settings, AI verdicts) also use the same admin review buttons.
