#!/usr/bin/env bash
# Runs on the VPS (piped over ssh by .github/workflows/deploy.yml).
# Swaps in aspi-bot.new, restarts the service, and rolls back to the previous
# binary if the new one doesn't come up healthy.
#
# Needs: DEPLOY_PATH, SERVICE, HEALTH_PORT in the environment, and passwordless
# sudo for "systemctl restart $SERVICE" (see README → Automatic deploy).
set -euo pipefail

cd "$DEPLOY_PATH"
BIN=aspi-bot

test -s "$BIN.new" || { echo "no $BIN.new uploaded"; exit 1; }
chmod 755 "$BIN.new"
if [ -f "$BIN" ]; then
	cp -f "$BIN" "$BIN.prev"
fi
mv -f "$BIN.new" "$BIN" # safe while running: the old process keeps its inode
sudo -n systemctl restart "$SERVICE"

up() {
	systemctl is-active --quiet "$SERVICE" || return 1
	if command -v curl >/dev/null; then
		curl -fsS -m 3 "http://127.0.0.1:$HEALTH_PORT/" >/dev/null || return 1
	fi
}

# The health server starts after the startup Tally fetch (up to 30s), so wait
# up to ~50s for it, then make sure it is still up 10s later (no crash loop).
healthy() {
	for _ in $(seq 1 25); do
		sleep 2
		if up; then
			sleep 10
			up && return 0
			return 1
		fi
	done
	return 1
}

if healthy; then
	echo "deployed: $(sha256sum "$BIN" | cut -c1-12) — previous binary kept as $BIN.prev"
	exit 0
fi

echo "::error::new binary is unhealthy — rolling back"
journalctl -u "$SERVICE" -n 30 --no-pager 2>/dev/null || true
if [ -f "$BIN.prev" ]; then
	cp -f "$BIN.prev" "$BIN"
	sudo -n systemctl restart "$SERVICE"
	sleep 5
	up && echo "rolled back to previous binary" || echo "::error::rollback did not come up either"
else
	echo "::error::no previous binary to roll back to"
fi
exit 1
