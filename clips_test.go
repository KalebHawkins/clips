package main

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// clipAt makes a clip that ends at the given second of a fixed day.
func clipAt(name string, endSec int, dur float64, gaps ...Gap) Clip {
	return Clip{
		Path:     name + ".mp4",
		Label:    name + " Elimination",
		Saved:    time.Date(2026, 11, 9, 17, 0, 0, 0, time.UTC).Add(time.Duration(endSec) * time.Second),
		Duration: dur,
		Gaps:     gaps,
	}
}

type span struct {
	clip     string
	from, to float64
}

func spans(ps []Piece) []span {
	var out []span
	for _, p := range ps {
		out = append(out, span{p.Clip.Path, round2(p.From), round2(p.To)})
	}
	return out
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func TestScanClips(t *testing.T) {
	dir := t.TempDir()
	files := []string{
		"Fortnite 2026.11.06 - 21.06.55.67.Triple Elimination.DVR.mp4",
		"Fortnite 2026.11.06 - 20.01.02.03.Double Elimination.DVR.mp4",
		"Fortnite 2026.11.06 - 22.00.00.01.Single Elimination.DVR.mp4",
		"Fortnite 2026.11.07 - 09.00.00.01.Victory Royale Win.DVR.MP4", // extension case differs: not a match
		"holiday.mp4",
		"notes.txt",
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "shorts.mp4"), 0o755); err != nil {
		t.Fatal(err)
	}

	kept, skipped, err := scanClips(dir, []string{"double", "triple"})
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 2 {
		t.Fatalf("kept %d clips, want 2: %+v", len(kept), kept)
	}
	// Sorted by time, not by name.
	if kept[0].Label != "Double Elimination" || kept[1].Label != "Triple Elimination" {
		t.Errorf("labels = %q, %q", kept[0].Label, kept[1].Label)
	}
	want := time.Date(2026, 11, 6, 21, 6, 55, 0, time.Local)
	if !kept[1].Saved.Equal(want) {
		t.Errorf("Saved = %v, want %v", kept[1].Saved, want)
	}
	if kept[1].Date() != "2026-11-06" {
		t.Errorf("Date = %q", kept[1].Date())
	}
	if got := kept[1].Base(); got != "Fortnite 2026.11.06 - 21.06.55.67.Triple Elimination.DVR" {
		t.Errorf("Base = %q", got)
	}
	if len(skipped) != 3 {
		t.Errorf("skipped = %q, want the Single clip, the .MP4 one and holiday.mp4", skipped)
	}

	all, _, err := scanClips(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Errorf("nil keywords kept %d clips, want 3", len(all))
	}
}

func TestHasKeyword(t *testing.T) {
	tests := []struct {
		label    string
		keywords []string
		want     bool
	}{
		{"Triple Elimination", []string{"double", "triple"}, true},
		{"Triple Elimination", []string{"TRIPLE"}, true},
		{"Single Elimination", []string{"double", "triple"}, false},
		{"Single Elimination", nil, true},
		{"Single Elimination", []string{}, false},
		{"Single Elimination", []string{""}, false},
	}
	for _, tt := range tests {
		if got := hasKeyword(tt.label, tt.keywords); got != tt.want {
			t.Errorf("hasKeyword(%q, %q) = %v, want %v", tt.label, tt.keywords, got, tt.want)
		}
	}
}

func TestSplitKeywords(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"double,triple", []string{"double", "triple"}},
		{"double, triple ,,win", []string{"double", "triple", "win"}},
		{"", nil},
		{" , ", nil},
	}
	for _, tt := range tests {
		if got := splitKeywords(tt.in); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("splitKeywords(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestFirstWord(t *testing.T) {
	for in, want := range map[string]string{"Triple Elimination": "Triple", "  x": "x", "": "", "   ": ""} {
		if got := firstWord(in); got != want {
			t.Errorf("firstWord(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGroupByDate(t *testing.T) {
	a, b, c := clipAt("a", 0, 20), clipAt("b", 60, 20), clipAt("c", 0, 20)
	c.Saved = c.Saved.AddDate(0, 0, 1)
	dates, byDate := groupByDate([]Clip{a, c, b})
	if !reflect.DeepEqual(dates, []string{"2026-11-09", "2026-11-10"}) {
		t.Errorf("dates = %q", dates)
	}
	if len(byDate["2026-11-09"]) != 2 || len(byDate["2026-11-10"]) != 1 {
		t.Errorf("byDate = %+v", byDate)
	}
}

func TestBuildSegments(t *testing.T) {
	// a ends at 0:20 and is 20s long; b ends 10s later, so by filename time
	// it starts 10s into a.
	a, b := clipAt("a", 20, 20), clipAt("b", 30, 20)
	far := clipAt("far", 300, 20)

	fixed := func(off, score float64, err error) alignFunc {
		return func(context.Context, Clip, Clip, float64) (float64, float64, error) { return off, score, err }
	}
	tests := []struct {
		name      string
		clips     []Clip
		align     alignFunc
		want      [][]span // pieces per segment
		wantSeams int
	}{
		{
			name:  "far apart clips are never aligned",
			clips: []Clip{a, far},
			align: func(context.Context, Clip, Clip, float64) (float64, float64, error) {
				t.Error("align called for clips that can't overlap")
				return 0, 0, nil
			},
			want: [][]span{{{"a.mp4", 0, 20}}, {{"far.mp4", 0, 20}}},
		},
		{
			name:      "overlap cuts the earlier clip where the later begins",
			clips:     []Clip{a, b},
			align:     fixed(10.3, 0.95, nil),
			want:      [][]span{{{"a.mp4", 0, 10.3}, {"b.mp4", 0, 20}}},
			wantSeams: 1,
		},
		{
			name:  "low score keeps them separate",
			clips: []Clip{a, b},
			align: fixed(10.3, 0.2, nil),
			want:  [][]span{{{"a.mp4", 0, 20}}, {{"b.mp4", 0, 20}}},
		},
		{
			name:  "align error keeps them separate",
			clips: []Clip{a, b},
			align: fixed(0, 0, errors.New("ffmpeg broke")),
			want:  [][]span{{{"a.mp4", 0, 20}}, {{"b.mp4", 0, 20}}},
		},
		{
			name:  "match at the very end is not an overlap",
			clips: []Clip{a, b},
			align: fixed(19.97, 0.95, nil),
			want:  [][]span{{{"a.mp4", 0, 20}}, {{"b.mp4", 0, 20}}},
		},
		{
			name:      "later clip covering the earlier one replaces it",
			clips:     []Clip{a, b},
			align:     fixed(0.2, 0.95, nil),
			want:      [][]span{{{"b.mp4", 0, 20}}},
			wantSeams: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs int
			segs, err := buildSegments(context.Background(), tt.clips, 0.6, tt.align, func(string, ...any) { logs++ })
			if err != nil {
				t.Fatal(err)
			}
			var got [][]span
			seams := 0
			for _, s := range segs {
				got = append(got, spans(s.Pieces))
				seams += len(s.Seams)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("segments = %v, want %v", got, tt.want)
			}
			if seams != tt.wantSeams {
				t.Errorf("seams = %d, want %d", seams, tt.wantSeams)
			}
		})
	}
}

func TestBuildSegmentsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	align := func(context.Context, Clip, Clip, float64) (float64, float64, error) {
		cancel()
		return 0, 0, context.Canceled
	}
	_, err := buildSegments(ctx, []Clip{clipAt("a", 20, 20), clipAt("b", 30, 20)}, 0.6, align, func(string, ...any) {
		t.Error("a cancelled alignment was logged as a failure")
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestCutFreezes(t *testing.T) {
	seg := func(cs ...Clip) Segment {
		var s Segment
		for _, c := range cs {
			s.Pieces = append(s.Pieces, Piece{Clip: c, From: 0, To: c.Duration})
		}
		return s
	}
	const frame = 1.0 / 60
	tests := []struct {
		name string
		seg  Segment
		want []span
	}{
		{
			name: "no gaps",
			seg:  seg(clipAt("a", 20, 20)),
			want: []span{{"a.mp4", 0, 20}},
		},
		{
			name: "freeze in the middle leaves a jump cut",
			seg:  seg(clipAt("a", 20, 20, Gap{At: 10, Len: 1})),
			want: []span{{"a.mp4", 0, round2(10 + frame)}, {"a.mp4", 11, 20}},
		},
		{
			name: "freeze near the start drops the leading edge",
			seg:  seg(clipAt("a", 20, 20, Gap{At: 1, Len: 0.5})),
			want: []span{{"a.mp4", 1.5, 20}},
		},
		{
			name: "freeze near the end drops the trailing edge",
			seg:  seg(clipAt("a", 20, 20, Gap{At: 18, Len: 0.5})),
			want: []span{{"a.mp4", 0, round2(18 + frame)}},
		},
		{
			name: "edges inside a merged segment are kept",
			// The freeze is 1s from the end of a, but a isn't the last piece.
			seg:  seg(clipAt("a", 20, 20, Gap{At: 18.5, Len: 0.5}), clipAt("b", 40, 20)),
			want: []span{{"a.mp4", 0, round2(18.5 + frame)}, {"a.mp4", 19, 20}, {"b.mp4", 0, 20}},
		},
		{
			name: "slivers are dropped",
			seg:  seg(clipAt("a", 20, 20, Gap{At: 10, Len: 1}, Gap{At: 11.2, Len: 1})),
			want: []span{{"a.mp4", 0, round2(10 + frame)}, {"a.mp4", 12.2, 20}},
		},
		{
			name: "gap outside the piece is ignored",
			seg: Segment{Pieces: []Piece{{
				Clip: clipAt("a", 20, 20, Gap{At: 15, Len: 1}), From: 0, To: 10,
			}}},
			want: []span{{"a.mp4", 0, 10}},
		},
		{
			name: "a clip that is all freeze leaves nothing",
			seg:  seg(clipAt("a", 2, 2, Gap{At: 0.1, Len: 1.8})),
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := spans(cutFreezes(tt.seg, 2.5).Pieces); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("pieces = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCutAllFreezesDropsEmptySegments(t *testing.T) {
	good := Segment{Pieces: []Piece{{Clip: clipAt("a", 20, 20), To: 20}}}
	dead := Segment{Pieces: []Piece{{Clip: clipAt("b", 2, 2, Gap{At: 0.1, Len: 1.8}), To: 2}}}
	got := cutAllFreezes([]Segment{dead, good, dead}, 2.5)
	if len(got) != 1 || got[0].Pieces[0].Clip.Path != "a.mp4" {
		t.Errorf("got %d segments: %+v", len(got), got)
	}
}

func TestChunk(t *testing.T) {
	segs := make([]Segment, 7)
	tests := []struct {
		per       int
		wantSizes []int
	}{
		{3, []int{3, 3, 1}},
		{7, []int{7}},
		{10, []int{7}},
		{1, []int{1, 1, 1, 1, 1, 1, 1}},
	}
	for _, tt := range tests {
		shorts := chunk("2026-11-09", segs, tt.per)
		var sizes []int
		for _, s := range shorts {
			sizes = append(sizes, len(s.Segments))
			if s.Date != "2026-11-09" {
				t.Errorf("Date = %q", s.Date)
			}
		}
		if !reflect.DeepEqual(sizes, tt.wantSizes) {
			t.Errorf("per %d: sizes = %v, want %v", tt.per, sizes, tt.wantSizes)
		}
	}
	shorts := chunk("2026-11-09", segs, 3)
	if shorts[0].Name != "2026-11-09_part01" || shorts[2].Name != "2026-11-09_part03" {
		t.Errorf("names = %q, %q", shorts[0].Name, shorts[2].Name)
	}
	if got := chunk("2026-11-09", nil, 3); got != nil {
		t.Errorf("no segments gave %v", got)
	}
}

func TestSegmentLabels(t *testing.T) {
	a, b := clipAt("Triple", 20, 20), clipAt("Double", 30, 20)
	s := Segment{Pieces: []Piece{{Clip: a, To: 5}, {Clip: a, From: 6, To: 10}, {Clip: b, To: 20}}}
	if got := s.Labels(); got != "Triple+Double" {
		t.Errorf("Labels = %q", got)
	}
	if got := round2(s.Length()); got != 29 {
		t.Errorf("Length = %v", got)
	}
}
