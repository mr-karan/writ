#!/usr/bin/env bash
# Generate the voiceover, one Opus file per line of vo/lines.tsv, with Gemini TTS
# through gemini-api (it reads its API key from the keyring that
# `gemini-api auth login` fills). Each row names its voice: Puck narrates as
# alice, Charon speaks for bob. Pass line ids to redo only those, such as
# `./vo.sh VO05 VO10`. DIRECTION.md holds the script and the reasons behind
# it. A rate limit is retried after 20 s, up to three times.
set -euo pipefail
cd "$(dirname "$0")"

base_for() {
	case "$1" in
	Puck) echo "An infra engineer telling a hilarious war story to friends at a bar. Expressive, animated, big swings in energy, real comic timing, smiling through the words. A natural person, not an announcer. Quick and punchy: keep pauses short and never drag a word out." ;;
	Charon) echo "A calm senior engineer who has seen everything. Deep, dry, unbothered, with a hint of a smile. Not an announcer." ;;
	*) echo "vo.sh: no base style for voice $1" >&2; exit 1 ;;
	esac
}

while IFS=$'\t' read -r id text style voice; do
	[[ "$id" == \#* ]] && continue
	if (($# > 0)) && [[ " $* " != *" $id "* ]]; then continue; fi
	base="$(base_for "$voice")"
	for try in 1 2 3 4; do
		if err="$(gemini-api tts "$text" --voice "$voice" --style "$base $style" --out "vo/$id.wav" --no-interactive 2>&1 >/dev/null)"; then
			# TTS writes WAV. Opus keeps the repository small.
			ffmpeg -v error -y -i "vo/$id.wav" -c:a libopus -b:a 64k "vo/$id.ogg"
			rm -f "vo/$id.wav"
			break
		fi
		if [[ "$err" == *rate_limit* && $try -lt 4 ]]; then
			sleep 20
			continue
		fi
		echo "vo.sh: $id: $err" >&2
		exit 1
	done
	printf '%s %s %s\n' "$id" "$voice" "$(ffprobe -v error -show_entries format=duration -of csv=p=0 "vo/$id.ogg")"
done <vo/lines.tsv
