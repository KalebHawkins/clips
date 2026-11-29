package main

import (
	"fmt"
	"strings"
)

// renderShort builds one vertical 1080x1920 video from a Short using a single
// ffmpeg filter graph: trim each piece, normalise to 60fps CFR, concat, then
// apply the layout (see layoutFilter).
// If sep is non-nil, audio comes from the cached voice-removed stems.
func renderShort(s Short, out, layout string, sep *separator) error {
	var pieces []Piece
	for _, g := range s.Segments {
		pieces = append(pieces, g.Pieces...)
	}

	var args []string
	args = append(args, "-v", "error", "-stats", "-y")
	vIdx, aIdx := map[string]int{}, map[string]int{}
	n := 0
	for _, c := range uniqueClips(clipsOf(pieces)) {
		args = append(args, "-i", c.Path)
		vIdx[c.Path], aIdx[c.Path] = n, n
		n++
		if sep != nil {
			args = append(args, "-i", sep.stemPath(c))
			aIdx[c.Path] = n
			n++
		}
	}

	var f strings.Builder
	var cat strings.Builder
	for i, p := range pieces {
		fmt.Fprintf(&f, "[%d:v]trim=start=%s:end=%s,setpts=PTS-STARTPTS,fps=60,format=yuv420p[v%d];",
			vIdx[p.Clip.Path], ff(p.From), ff(p.To), i)
		fmt.Fprintf(&f, "[%d:a]atrim=start=%s:end=%s,asetpts=PTS-STARTPTS,aresample=48000,aformat=channel_layouts=stereo[a%d];",
			aIdx[p.Clip.Path], ff(p.From), ff(p.To), i)
		fmt.Fprintf(&cat, "[v%d][a%d]", i, i)
	}
	fmt.Fprintf(&f, "%sconcat=n=%d:v=1:a=1[vc][ac];", cat.String(), len(pieces))
	f.WriteString(layoutFilter(layout))

	args = append(args, "-filter_complex", f.String(), "-map", "[vout]", "-map", "[ac]",
		"-c:v", "h264_nvenc", "-preset", "p5", "-rc", "vbr", "-cq", "21", "-b:v", "12M", "-maxrate", "20M",
		"-r", "60", "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", out)
	return run("ffmpeg", args...)
}

// layoutFilter turns the concatenated 16:9 stream [vc] into a 1080x1920 [vout].
//
//	blur: the whole frame scaled to 1080 wide, over a blurred zoomed copy of itself
//	crop: the centre 9:16 slice of the frame, scaled to fill the screen
//	zoom: the centre half of the frame's width at 2x the blur size, over the blurred background
func layoutFilter(layout string) string {
	switch layout {
	case "crop":
		return "[vc]crop=trunc(ih*9/32)*2:ih,scale=1080:1920,setsar=1,format=yuv420p[vout]"
	case "zoom":
		return blurOver("crop=trunc(iw/4)*2:ih,scale=1080:-2")
	default:
		return blurOver("scale=1080:-2")
	}
}

// blurOver applies fg to the frame and centres the result over a blurred,
// zoomed copy of the whole frame.
func blurOver(fg string) string {
	// Blur at low res (fast), then scale up.
	return "[vc]split[bg][fg];" +
		"[bg]scale=-2:480,crop=270:480,boxblur=12:2,scale=1080:1920,setsar=1[bgb];" +
		"[fg]" + fg + "[fgs];" +
		"[bgb][fgs]overlay=(W-w)/2:(H-h)/2,format=yuv420p[vout]"
}

func clipsOf(ps []Piece) []Clip {
	var out []Clip
	for _, p := range ps {
		out = append(out, p.Clip)
	}
	return out
}
