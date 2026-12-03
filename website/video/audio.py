"""Resolve narration boundaries and synthesize the original room and foley track."""
import array
import copy
import json
import math
import random
import subprocess
import tempfile
import wave
from pathlib import Path

RATE = 24000
source = json.loads(Path("cues.json").read_text())
voices = {}
for shot in source["shots"]:
    for line in shot["lines"]:
        file = Path(line["file"])
        pcm = subprocess.check_output(["ffmpeg", "-v", "error", "-i", str(file),
                                      "-ar", str(RATE), "-ac", "1", "-f", "s16le", "-"])
        samples = array.array("h", pcm)
        # Keep a breath on either side of the first and last audible samples.
        audible = [i for i in range(0,len(samples),12) if abs(samples[i]) > 160]
        if not audible:
            raise ValueError(f"silent take: {file}")
        voices[str(file)] = samples[max(0,audible[0]-240):audible[-1]+720]

# Reserve the beat before the lights and the end card, then spend the remaining time on breaths.
speech = sum(len(take)/RATE for take in voices.values())
pause = max(0, min(.4, (60 - speech - .5 - 3.3 - .55) / (2*len(voices))))
shots = copy.deepcopy(source["shots"])
cursor = 0
for shot in shots:
    shot["start"] = cursor
    if shot["shot"] == 1:
        cursor += .55
    for line in shot["lines"]:
        cursor += pause
        line["start"] = cursor
        cursor += len(voices[line["file"]])/RATE
        line["end"] = cursor
        cursor += pause
    if shot["shot"] == 3:
        cursor += .5
    if shot["shot"] == 15:
        cursor = max(60, cursor + 3.3)
    shot["end"] = cursor
if cursor > 61.8:
    raise ValueError(f"{cursor:.2f} seconds exceeds the cut budget; retake the longest line")
total = math.ceil(shots[-1]["end"]*30)/30
shots[-1]["end"] = total
generated = Path("generated")
generated.mkdir(exist_ok=True)

mix = array.array("f", [0])*round(total*RATE)
rng = random.Random(207)
voice_ranges = []
for shot in shots:
    for line in shot["lines"]:
        offset = round(line["start"]*RATE)
        samples = voices.get(line["file"], [])
        if samples:
            peak = max(map(abs,samples))
            for i,value in enumerate(samples):
                mix[offset+i] += value*.73/peak
            voice_ranges.append((offset,offset+len(samples)))
    for cue in shot["sounds"]:
        name = cue["name"]
        start = shot["start"]+cue["position"]*(shot["end"]-shot["start"])
        freq, duration = {"buzz":(73,.16),"chime":(740,.60),"door":(68,.26),
                          "switch":(107,.16),"chain":(1740,.09),"snap":(390+cue["position"]*360,.16),
                          "pin":(196,.09),"key":(340,.07), "slap":(90,.14), "wah":(390,.30),
                          "thunk":(77,.2),"roll":(170,.64),"stamp":(58,.34),
                          "scratch":(1150,.22),"buzzer":(131,.31),"chunk":(80,.24),
                          "lowbuzz":(104,.35),"whoosh":(280,.23),"shutter":(1400,.12),
                          "beep":(830,.23),"tick":(680,.06),"step":(94,.13)}[name]
        if name == "buzz": duration += cue["position"]*.18
        if name == "roll": duration = shot["end"]-start
        loud = .48 if name in ("stamp","chime","buzzer","lowbuzz") else .24
        for i in range(int(duration*RATE)):
            t = i/RATE
            tone = math.sin(2*math.pi*freq*t)+.28*math.sin(4*math.pi*freq*t)
            noise = rng.uniform(-1,1)*(.06 if name in ("chime","buzz") else .9)
            if name in ("chime","beep"):
                tone = math.sin(2*math.pi*freq*(1 if t<duration*.42 else 1.5)*t)
            if name == "wah": tone = math.sin(2*math.pi*freq*(t-t*t))
            if name == "roll": noise = rng.uniform(-1,1)*(t/duration)*abs(math.sin(t*70))*8
            mix[round(start*RATE)+i] += loud*(tone+noise)*math.exp(-4*t/duration)*min(1,t/.005)
rain_end=round(shots[2]["end"]*RATE)
smoothed=0
line_index=0
for i in range(rain_end):
    while line_index<len(voice_ranges) and i>voice_ranges[line_index][1]+2400:
        line_index+=1
    duck=1
    if line_index<len(voice_ranges):
        a,b=voice_ranges[line_index]
        duck=1-.6*max(0,min(1,(i-a+2400)/2400,(b+2400-i)/2400))
    smoothed=.8*smoothed+.2*rng.uniform(-1,1)
    mix[i]+=.085*smoothed*duck*(1-.7*(i/rain_end)**4)
workspace = tempfile.TemporaryDirectory(prefix="mix-", dir=generated)
scratch = Path(workspace.name)
with wave.open(str(scratch/"foley-voice.wav"),"wb") as output:
    output.setparams((1,2,RATE,0,"NONE",""))
    output.writeframes(array.array("h",(round(max(-1,min(1,x))*32767) for x in mix)).tobytes())
print(f"{len(voices)} voice takes, {total:.2f} seconds")

# Keep the music stereo. The envelope anticipates speech by 80 ms and releases over 250 ms.
# The lights come on, and the second cue starts, at shot 4.
turn = reel = shots[3]["start"]
card = shots[-1]["start"]
levels = [f"clip(min((t-{a/RATE-.08})/.08,({b/RATE+.25}-t)/.25),0,1)" for a,b in voice_ranges]
duck = levels[0]
for level in levels[1:]:
    duck = f"max({duck},{level})"
gain = f"0.26*pow(10,(-9*({duck})+3*gte(t,{card}))/20)"
# Witness has its first downbeat at .94 s and its closing hit at 57 s.
# Splice on the fifth bar. Keep full 120 BPM bars on both sides of the edit.
first_hit, last_hit = .94, 57
removed = 2 * round((last_hit-first_hit-(card+.5-reel))/2)
splice = first_hit+8
fx = (f"[1:a]atrim=duration={turn-.4-.6},asetpts=PTS-STARTPTS,adelay=600:all=1[a];"
      f"[2:a]asplit[head][tail];[head]atrim=start={first_hit}:end={splice+.04},asetpts=PTS-STARTPTS[h];"
      f"[tail]atrim=start={splice+removed},asetpts=PTS-STARTPTS[z];"
      f"[h][z]acrossfade=d=0.04,atrim=duration={total-reel},adelay={round(reel*1000)}:all=1[b];"
      f"[a][b]amix=normalize=0,volume='{gain}':eval=frame[music];"
      "[0:a]pan=stereo|c0=c0|c1=c0[voice];[voice][music]amix=normalize=0,alimiter=limit=0.96:latency=1")
subprocess.run(["ffmpeg","-y","-loglevel","error","-i",str(scratch/"foley-voice.wav"),
                "-i",source["music"][0],"-i",source["music"][1],"-filter_complex",fx,
                "-t",str(total),"-ar","48000","-ac","2",str(scratch/"mix.wav")],check=True)
(scratch/"timing.json").write_text(json.dumps(shots))
for filename in ("timing.json", "mix.wav"):
    (scratch/filename).replace(generated/filename)
workspace.cleanup()
