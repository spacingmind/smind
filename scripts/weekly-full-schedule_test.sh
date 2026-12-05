#!/bin/sh
# Weekly_Schedule_IsSunday0300ICT: the weekly full run is scheduled for 03:00
# Sunday Asia/Ho_Chi_Minh (UTC+7), which is 20:00 Saturday UTC: cron "0 20 * * 6".
#
#   scripts/weekly-full-schedule_test.sh
set -eu

here="$(cd "$(dirname "$0")" && pwd)"
wf="$here/../.github/workflows/weekly-full.yml"

crons="$(sed -n 's/^[[:space:]]*- cron: "\(.*\)"[[:space:]]*$/\1/p' "$wf")"
if [ "$crons" != "0 20 * * 6" ]; then
	echo "FAIL: weekly-full.yml cron is '$crons', want exactly '0 20 * * 6' (03:00 Sunday ICT)" >&2
	exit 1
fi
if ! grep -q '^[[:space:]]*workflow_dispatch:' "$wf"; then
	echo "FAIL: weekly-full.yml has no workflow_dispatch trigger" >&2
	exit 1
fi
echo "ok: weekly-full schedule"
