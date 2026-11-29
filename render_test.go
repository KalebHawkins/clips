package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseLayout(t *testing.T) {
	for _, ok := range []string{"crop", "zoom", "blur"} {
		if l, err := parseLayout(ok); err != nil || string(l) != ok {
			t.Errorf("parseLayout(%q) = %q, %v", ok, l, err)
		}
	}
	for _, bad := range []string{"", "Crop", "fill"} {
		if _, err := parseLayout(bad); err == nil {
			t.Errorf("parseLayout(%q) succeeded", bad)
		}
	}
}

func TestLayoutFilter(t *testing.T) {
	const bg = "[vc]split[bg][fg];[bg]scale=-2:480,crop=270:480,boxblur=12:2,scale=1080:1920,setsar=1[bgb];"
	const over = "[bgb][fgs]overlay=(W-w)/2:(H-h)/2,format=yuv420p[vout]"
	tests := []struct {
		layout Layout
		want   string
	}{
		{LayoutCrop, "[vc]crop=trunc(ih*9/32)*2:ih,scale=1080:1920,setsar=1,format=yuv420p[vout]"},
		{LayoutZoom, bg + "[fg]crop=trunc(iw/4)*2:ih,scale=1080:-2[fgs];" + over},
		{LayoutBlur, bg + "[fg]scale=1080:-2[fgs];" + over},
	}
	for _, tt := range tests {
		got, err := layoutFilter(tt.layout)
		if err != nil || got != tt.want {
			t.Errorf("layoutFilter(%q) = %q, %v\nwant %q", tt.layout, got, err, tt.want)
		}
	}
	if _, err := layoutFilter("sideways"); err == nil {
		t.Error("unknown layout did not fail")
	}
}

// inputs returns the values of the -i arguments.
func inputs(args []string) []string {
	var in []string
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-i" {
			in = append(in, args[i+1])
		}
	}
	return in
}

func argAfter(t *testing.T, args []string, flag string) string {
	t.Helper()
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	t.Fatalf("no %s in %q", flag, args)
	return ""
}

func TestRenderArgs(t *testing.T) {
	a, b := clipAt("a", 20, 20), clipAt("b", 30, 20)
	// a is used twice (a jump cut), then b.
	short := Short{Name: "2026-11-09_part01", Date: "2026-11-09", Segments: []Segment{
		{Pieces: []Piece{{Clip: a, From: 0, To: 5}, {Clip: a, From: 6, To: 10.25}}},
		{Pieces: []Piece{{Clip: b, From: 1.5, To: 20}}},
	}}

	t.Run("original audio", func(t *testing.T) {
		args, err := renderArgs(short, "out.mp4", LayoutCrop, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := inputs(args); !reflect.DeepEqual(got, []string{"a.mp4", "b.mp4"}) {
			t.Errorf("inputs = %q (a reused clip must be one input)", got)
		}
		crop, _ := layoutFilter(LayoutCrop)
		want := "[0:v]trim=start=0.0000:end=5.0000,setpts=PTS-STARTPTS,fps=60,format=yuv420p[v0];" +
			"[0:a]atrim=start=0.0000:end=5.0000,asetpts=PTS-STARTPTS,aresample=48000,aformat=channel_layouts=stereo[a0];" +
			"[0:v]trim=start=6.0000:end=10.2500,setpts=PTS-STARTPTS,fps=60,format=yuv420p[v1];" +
			"[0:a]atrim=start=6.0000:end=10.2500,asetpts=PTS-STARTPTS,aresample=48000,aformat=channel_layouts=stereo[a1];" +
			"[1:v]trim=start=1.5000:end=20.0000,setpts=PTS-STARTPTS,fps=60,format=yuv420p[v2];" +
			"[1:a]atrim=start=1.5000:end=20.0000,asetpts=PTS-STARTPTS,aresample=48000,aformat=channel_layouts=stereo[a2];" +
			"[v0][a0][v1][a1][v2][a2]concat=n=3:v=1:a=1[vc][ac];" + crop
		if got := argAfter(t, args, "-filter_complex"); got != want {
			t.Errorf("filter graph =\n%s\nwant\n%s", got, want)
		}
		if args[len(args)-1] != "out.mp4" {
			t.Errorf("last arg = %q, want the output path", args[len(args)-1])
		}
		if got := argAfter(t, args, "-c:v"); got != "h264_nvenc" {
			t.Errorf("-c:v = %q", got)
		}
	})

	t.Run("voice-removed audio", func(t *testing.T) {
		sep := &separator{work: "work", model: "htdemucs"}
		args, err := renderArgs(short, "out.mp4", LayoutBlur, sep)
		if err != nil {
			t.Fatal(err)
		}
		stem := func(c string) string { return filepath.Join("work", "sep", "htdemucs", c, "no_vocals.wav") }
		if got := inputs(args); !reflect.DeepEqual(got, []string{"a.mp4", stem("a"), "b.mp4", stem("b")}) {
			t.Errorf("inputs = %q", got)
		}
		g := argAfter(t, args, "-filter_complex")
		// Video still comes from the clips (inputs 0 and 2), audio from the stems (1 and 3).
		for _, want := range []string{"[0:v]trim=start=0.0000", "[1:a]atrim=start=0.0000", "[0:v]trim=start=6.0000", "[1:a]atrim=start=6.0000", "[2:v]trim=start=1.5000", "[3:a]atrim=start=1.5000"} {
			if !strings.Contains(g, want) {
				t.Errorf("filter graph lacks %q:\n%s", want, g)
			}
		}
		blur, _ := layoutFilter(LayoutBlur)
		if !strings.HasSuffix(g, blur) {
			t.Errorf("filter graph doesn't end with the blur layout:\n%s", g)
		}
	})

	t.Run("empty short", func(t *testing.T) {
		if _, err := renderArgs(Short{Name: "x", Segments: []Segment{{}}}, "out.mp4", LayoutCrop, nil); err == nil {
			t.Error("a short with no pieces did not fail")
		}
	})

	t.Run("unknown layout", func(t *testing.T) {
		if _, err := renderArgs(short, "out.mp4", "sideways", nil); err == nil {
			t.Error("unknown layout did not fail")
		}
	})
}
