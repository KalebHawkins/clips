package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Layout is how the 16:9 gameplay is fitted into the 9:16 frame.
type Layout string

const (
	LayoutCrop Layout = "crop" // the centre 9:16 slice of the frame, scaled to fill the screen
	LayoutZoom Layout = "zoom" // the centre half of the frame's width at 2x the blur size, over the blurred background
	LayoutBlur Layout = "blur" // the whole frame scaled to 1080 wide, over a blurred zoomed copy of itself
)

func parseLayout(s string) (Layout, error) {
	switch l := Layout(s); l {
	case LayoutCrop, LayoutZoom, LayoutBlur:
		return l, nil
	}
	return "", fmt.Errorf("must be crop, zoom or blur, got %q", s)
}

// renderShort builds one vertical 1080x1920 video from a Short using a single
// ffmpeg filter graph (see renderArgs). The file appears at out only once
// ffmpeg has finished it.
// If sep is non-nil, audio comes from the cached voice-removed stems.
func renderShort(ctx context.Context, s Short, out string, layout Layout, sep *separator) error {
	err := writeAtomic(out, func(tmp string) error {
		args, err := renderArgs(s, tmp, layout, sep)
		if err != nil {
			return err
		}
		return run(ctx, "ffmpeg", args...)
	})
	if err != nil {
		return fmt.Errorf("render %s: %w", s.Name, err)
	}
	return nil
}

// renderArgs builds the ffmpeg command line for one short: trim each piece,
// normalise to 60fps CFR, concat, then apply the layout (see layoutFilter).
func renderArgs(s Short, out string, layout Layout, sep *separator) ([]string, error) {
	pieces := s.Pieces()
	if len(pieces) == 0 {
		return nil, errors.New("nothing to render: the short has no pieces (run `clips plan` again)")
	}
	lay, err := layoutFilter(layout)
	if err != nil {
		return nil, err
	}

	args := []string{"-v", "error", "-stats", "-y"}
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
	f.WriteString(lay)

	return append(args, "-filter_complex", f.String(), "-map", "[vout]", "-map", "[ac]",
		"-c:v", "h264_nvenc", "-preset", "p5", "-rc", "vbr", "-cq", "21", "-b:v", "12M", "-maxrate", "20M",
		"-r", "60", "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", out), nil
}

// layoutFilter turns the concatenated 16:9 stream [vc] into a 1080x1920 [vout].
func layoutFilter(layout Layout) (string, error) {
	switch layout {
	case LayoutCrop:
		return "[vc]crop=trunc(ih*9/32)*2:ih,scale=1080:1920,setsar=1,format=yuv420p[vout]", nil
	case LayoutZoom:
		return blurOver("crop=trunc(iw/4)*2:ih,scale=1080:-2"), nil
	case LayoutBlur:
		return blurOver("scale=1080:-2"), nil
	}
	return "", fmt.Errorf("unknown layout %q", layout)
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
