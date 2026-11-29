# clips

Turns NVIDIA ShadowPlay Fortnite highlight clips into vertical 1080x1920 videos for YouTube Shorts and TikTok.

It reads the highlight folder, keeps the elimination clips, groups them by day, and joins every three into one video with a blurred background behind the 16:9 gameplay. Clips that ShadowPlay saved with overlapping footage are merged into one continuous take, and short freezes in the recording are cut out. Voice chat mixed into the game audio can be removed with [Demucs](https://github.com/adefossez/demucs).

The pipeline is Go. It calls `ffmpeg` and `ffprobe` for all video work and runs Demucs through `uv` only for voice removal.

## Requirements

- Windows with an NVIDIA GPU. Encoding uses `h264_nvenc` and Demucs runs on CUDA.
- [Go](https://go.dev/) 1.27 or newer
- [ffmpeg](https://ffmpeg.org/) with `ffprobe`
- [uv](https://docs.astral.sh/uv/), only if you want voice removal
- NVIDIA App highlights saved as `Fortnite yyyy.MM.dd - HH.mm.ss.NN.<Label>.DVR.mp4`, which is the default naming

## Installation

Install the tools:

```powershell
winget install GoLang.Go Gyan.FFmpeg astral-sh.uv
```

Open a new terminal so the updated `PATH` is picked up, then clone and build:

```powershell
git clone https://github.com/KalebHawkins/clips.git D:\src\clips
cd D:\src\clips
go build -o clips.exe .
```

Set up Demucs. The first sync downloads Python 3.12, PyTorch with CUDA and Demucs (about 3 GB):

```powershell
cd sep
uv sync
cd ..
```

The Demucs model weights download on first use.

`clips.exe` looks for the `sep` folder next to itself. If you move the binary, pass `-sep D:\src\clips\sep`.

## Usage

The default clip folder is `D:\GalleryFortnite`. Pass `-src <folder>` to any command to use a different one.

After a game session:

```powershell
cd D:\src\clips
.\clips.exe plan
.\clips.exe render -date 2026-11-28
```

`plan` scans the clip folder and writes `<src>\.work\plan.json`. It prints every video it will make, which clips go into it, and where each clip is trimmed:

```
== 2026-11-09 (36 clips)
  2026-11-09_part03   83.9s
     Double                  20.3s  17:38:30 [0.00-20.30]
     Triple                  23.4s  17:39:49 [0.00-23.40]
     Triple+Double           40.2s  17:44:54 [0.00-20.00] + 17:45:03 [0.00-20.18]  (merged, match 1.00)
```

`render` turns the plan into videos at `<src>\shorts\yyyy-MM-dd\yyyy-MM-dd_partNN.mp4`. Without `-date` it renders every day in the plan. To render a single video, use `-only 2026-11-09_part03`. Existing files with the same name are overwritten.

By default `render` removes voice with Demucs. If your mic was off while recording, skip that step:

```powershell
.\clips.exe render -date 2026-11-28 -novoice=false
```

Demucs results are cached per clip in `<src>\.work\sep`, so each clip is only separated once.

### Commands

| Command | What it does |
|---|---|
| `plan` | Scan, filter, group by date, merge overlaps, cut freezes, write `plan.json` |
| `render` | Render videos from `plan.json` |
| `separate <names...>` | Run Demucs on a few clips and write previews to `<src>\shorts\septest` for listening |
| `gaps` | List clips that have recording freezes |

`separate` takes any unique part of a file name, for example `.\clips.exe separate "2026.11.09 - 17.44.54"`. Each preview is the original video with the voice-removed audio.

### Flags

Every command takes `-src`. Commands that use the cache take `-work` (default `<src>\.work`): `plan`, `render`, `separate`. Commands that read or write videos take `-out` (default `<src>\shorts`): `render`, `separate`. `render` and `separate` take `-sep` and `-model`. A command rejects flags it does not use, and `-h` after any command lists its flags.

| Flag | Command | Default | Meaning |
|---|---|---|---|
| `-keywords` | plan | `double,triple,multi,win` | Keep clips whose label contains any of these words. Other clips are ignored, not deleted. |
| `-per` | plan | `3` | Kills per video, at least 1. A merged overlap counts as one. |
| `-minscore` | plan | `0.6` | Audio match needed before two clips are merged |
| `-date` | render | all | Only render this day (`yyyy-MM-dd`) |
| `-only` | render | | Only render this one video |
| `-novoice` | render | `true` | Replace the audio with the Demucs voice-removed version |
| `-layout` | render | `crop` | `crop` fills the screen with the centre of the frame and cuts off the HUD at the edges. `zoom` shows the centre half of the frame at twice the `blur` size over a blurred background. `blur` shows the whole frame over a blurred background. |
| `-model` | render, separate | `htdemucs_ft` | Demucs model. `htdemucs` is faster. |
| `-min` | gaps | `0.25` | Report freezes longer than this many seconds |

Press Ctrl+C to stop any command. It stops ffmpeg and Demucs as well. Videos, cached audio and `plan.json` are written under a temporary `.part` name and renamed when complete, so a stopped run leaves no half-written file under a real name.

## How it works

### Overlapping clips

ShadowPlay names each file after the time it was saved, to the second. When two kills happen close together, the second clip often repeats footage from the end of the first. `plan` decodes the audio of both clips at 4 kHz and slides the start of the later clip across the earlier one to find where they match. If the normalized correlation is at least `-minscore`, the earlier clip is cut where the later one starts, and the two play as one take. Matches between identical footage score 0.87 to 1.00. Unrelated audio scores under 0.3.

### Recording freezes

ShadowPlay sometimes records no video frames for up to a couple of seconds while the audio keeps going, so the picture freezes. `plan` finds these from the frame timestamps. A freeze within 2.5 seconds of the start or end of a kill drops that short edge. A freeze in the middle is cut out of both video and audio, which leaves a small jump cut. Run `gaps` to see which clips are affected.

### Rendering

Each video is one ffmpeg filter graph. Every piece is trimmed and converted to 60 fps constant frame rate (ShadowPlay records variable frame rate), the pieces are joined, and the result is placed over a blurred, zoomed copy of itself. Output is H.264 (NVENC, constant quality 21, capped at 20 Mbps) with 192 kbps AAC audio. A one-minute video is about 150 MB and renders at about 3.5x real time on an RTX 3060.

## Files

```
main.go                   command table, shared flags
cmd_*.go                  one file per command: its flags and what it does
clips.go                  file name parsing, filtering, overlap merging, freeze cuts, chunking
align.go                  audio decoding and cross-correlation
gaps.go                   freeze detection
render.go                 ffmpeg filter graph
separate.go               Demucs calls through uv
exec.go                   running ffmpeg and uv, cancelling them, atomic file writes
sep/                      uv project for Demucs
```

Run the tests with `go test ./...`. They need no clips or GPU.

## License

MIT. See [LICENSE](LICENSE).
