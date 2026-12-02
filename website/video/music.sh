#!/usr/bin/env bash
# Generate the two music cues with Gemini's music model (lyria-3.5) through
# gemini-api: music/stakeout.ogg under the cold open and the board, and
# music/witness.ogg under the feature reel and the end card. DIRECTION.md
# says where each one plays and how it ducks under the voice. Pass a cue
# name to redo only that one, such as `./music.sh witness`.
set -euo pipefail
cd "$(dirname "$0")"

stakeout="Instrumental only, no vocals. Comic film-noir sneaking music for a cartoon detective, 96 BPM, swung eighths, D minor. A solo pizzicato upright bass walking line, soft brushes on a snare, and a muted trumpet with a plunger playing short, sly wah-wah stabs that answer the bass. Sparse and tiptoeing for the first 4 seconds, then the bass walks faster and the trumpet stabs come more often and more anxiously, building comic panic. Dry, close, small-room recording. No strings, no piano, no reverb wash. About 25 seconds long."
witness="Instrumental only, no vocals. Bright, bouncy, confident swing-funk groove for a small big band, 120 BPM, D major. Starts instantly on a full-band hit with no intro: walking upright bass, crisp drum kit with ride cymbal and rimshots, handclaps on 2 and 4, punchy trumpets and saxophones playing a short, catchy, rising riff, a little Hammond organ underneath. Cheerful and triumphant, like a heist crew that just pulled it off. Steady energy with a small lift every 8 bars, never slowing down. Ends on a button: two tight brass hits and a final held major chord that rings out. About 48 seconds long."

for cue in stakeout witness; do
	if (($# > 0)) && [[ " $* " != *" $cue "* ]]; then continue; fi
	# The model answers with MP3. Opus keeps the repository small, and the
	# mix decodes either.
	out="$(gemini-api music "${!cue}" --out "music/$cue" --no-interactive)"
	ffmpeg -v error -y -i "$out" -c:a libopus -b:a 128k "music/$cue.ogg"
	rm -f "$out"
	printf '%s %s\n' "$cue" "$(ffprobe -v error -show_entries format=duration -of csv=p=0 "music/$cue.ogg")"
done
