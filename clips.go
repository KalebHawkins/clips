package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Clip is one ShadowPlay highlight file.
type Clip struct {
	Path     string    `json:"path"`
	Label    string    `json:"label"` // e.g. "Double Elimination"
	Saved    time.Time `json:"saved"` // timestamp in the filename (≈ end of the clip)
	Duration float64   `json:"duration"`
	Gaps     []Gap     `json:"gaps,omitempty"` // recording freezes (no video frames)
}

func (c Clip) Date() string     { return c.Saved.Format("2006-01-02") }
func (c Clip) End() time.Time   { return c.Saved }
func (c Clip) Start() time.Time { return c.Saved.Add(-secs(c.Duration)) }
func (c Clip) Base() string     { return strings.TrimSuffix(filepath.Base(c.Path), filepath.Ext(c.Path)) }

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// Fortnite 2026.11.06 - 21.06.55.67.Triple Elimination.DVR.mp4
var nameRE = regexp.MustCompile(`^Fortnite (\d{4})\.(\d{2})\.(\d{2}) - (\d{2})\.(\d{2})\.(\d{2})\.(\d+)\.(.+?)\.DVR\.mp4$`)

// scanClips lists clips in dir whose label contains one of the keywords
// (nil keywords keeps every label). Files that don't match are reported in
// skipped; nothing is deleted.
func scanClips(dir string, keywords []string) (kept []Clip, skipped []string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".mp4") {
			continue
		}
		m := nameRE.FindStringSubmatch(e.Name())
		if m == nil || !hasKeyword(m[8], keywords) {
			skipped = append(skipped, e.Name())
			continue
		}
		n := make([]int, 6)
		for i := range n {
			n[i], _ = strconv.Atoi(m[i+1]) // nameRE only lets digits through
		}
		kept = append(kept, Clip{
			Path:  filepath.Join(dir, e.Name()),
			Label: m[8],
			Saved: time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], n[5], 0, time.Local),
		})
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].Saved.Before(kept[j].Saved) })
	return kept, skipped, nil
}

func hasKeyword(label string, keywords []string) bool {
	if keywords == nil {
		return true
	}
	l := strings.ToLower(label)
	for _, k := range keywords {
		if k != "" && strings.Contains(l, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

// splitKeywords parses a comma-separated keyword list, trimming spaces and
// dropping empty entries. An empty list returns nil, which keeps every clip.
func splitKeywords(s string) []string {
	var out []string
	for _, k := range strings.Split(s, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}

// firstWord returns the first whitespace-separated word of s, or "" if there is none.
func firstWord(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}

// Piece is a span [From, To) of one clip, in seconds of that clip's own timeline.
type Piece struct {
	Clip Clip    `json:"clip"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

// Segment is a run of overlapping clips stitched into one continuous take.
type Segment struct {
	Pieces []Piece `json:"pieces"`
	// Seams records how each overlap was aligned (one per join inside the segment).
	Seams []Seam `json:"seams,omitempty"`
}

type Seam struct {
	Offset float64 `json:"offset"` // where the later clip starts, in the earlier clip's timeline
	Score  float64 `json:"score"`  // audio correlation at that offset (1 = identical)
}

func (s Segment) Length() float64 {
	t := 0.0
	for _, p := range s.Pieces {
		t += p.To - p.From
	}
	return t
}

func (s Segment) Labels() string {
	var l []string
	for _, c := range uniqueClips(clipsOf(s.Pieces)) {
		l = append(l, firstWord(c.Label))
	}
	return strings.Join(l, "+")
}

// Short is one output video.
type Short struct {
	Name     string    `json:"name"`
	Date     string    `json:"date"`
	Segments []Segment `json:"segments"`
}

func (s Short) Length() float64 {
	t := 0.0
	for _, g := range s.Segments {
		t += g.Length()
	}
	return t
}

// Pieces returns every piece of the short in playback order.
func (s Short) Pieces() []Piece {
	var out []Piece
	for _, g := range s.Segments {
		out = append(out, g.Pieces...)
	}
	return out
}

func clipsOf(ps []Piece) []Clip {
	var out []Clip
	for _, p := range ps {
		out = append(out, p.Clip)
	}
	return out
}

func uniqueClips(clips []Clip) []Clip {
	seen := map[string]bool{}
	var out []Clip
	for _, c := range clips {
		if !seen[c.Path] {
			seen[c.Path] = true
			out = append(out, c)
		}
	}
	return out
}

// groupByDate splits clips by day, keeping the order in which days first appear.
func groupByDate(clips []Clip) (dates []string, byDate map[string][]Clip) {
	byDate = map[string][]Clip{}
	for _, c := range clips {
		d := c.Date()
		if _, ok := byDate[d]; !ok {
			dates = append(dates, d)
		}
		byDate[d] = append(byDate[d], c)
	}
	return dates, byDate
}

// alignFunc finds where clip b's footage begins inside clip a. See alignClips.
type alignFunc func(ctx context.Context, a, b Clip, approx float64) (offset, score float64, err error)

// buildSegments walks one day's clips in order and merges neighbours whose
// footage overlaps. The earlier clip is cut where the later one begins.
// A failed alignment is logged and the clips are kept separate; the only
// error returned is ctx being cancelled.
func buildSegments(ctx context.Context, clips []Clip, minScore float64, align alignFunc, logf func(string, ...any)) ([]Segment, error) {
	var segs []Segment
	for i, c := range clips {
		if i > 0 {
			prev := segs[len(segs)-1].Pieces[len(segs[len(segs)-1].Pieces)-1].Clip
			// Filename times are only to the second, so allow a little slack.
			approx := c.Start().Sub(prev.Start()).Seconds()
			if approx < prev.Duration+1.0 {
				off, score, err := align(ctx, prev, c, approx)
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				switch {
				case err != nil:
					logf("  align %s -> %s failed: %v (treating as separate)", prev.Base(), c.Base(), err)
				case score < minScore:
					logf("  %s -> %s: approx overlap %.1fs but audio match only %.2f (treating as separate)",
						shortName(prev), shortName(c), prev.Duration-approx, score)
				case off >= prev.Duration-0.05:
					// no real overlap
				default:
					seg := &segs[len(segs)-1]
					last := &seg.Pieces[len(seg.Pieces)-1]
					if off <= last.From+0.5 {
						// Later clip covers everything we'd keep of the earlier one: drop it.
						seg.Pieces = seg.Pieces[:len(seg.Pieces)-1]
					} else {
						last.To = off
					}
					seg.Pieces = append(seg.Pieces, Piece{Clip: c, From: 0, To: c.Duration})
					seg.Seams = append(seg.Seams, Seam{Offset: off, Score: score})
					continue
				}
			}
		}
		segs = append(segs, Segment{Pieces: []Piece{{Clip: c, From: 0, To: c.Duration}}})
	}
	return segs, nil
}

// cutFreezes removes recording freezes from a segment. A freeze near the
// segment's outer start/end drops that short edge bit; one in the middle is
// cut out of both picture and sound, leaving a small jump cut.
func cutFreezes(seg Segment, edgeMax float64) Segment {
	const frame = 1.0 / 60
	var out []Piece
	for i, p := range seg.Pieces {
		var parts []Piece
		cur := p
		for _, g := range p.Clip.Gaps {
			gEnd := g.At + g.Len
			if gEnd <= cur.From || g.At >= cur.To {
				continue
			}
			parts = append(parts, Piece{Clip: p.Clip, From: cur.From, To: math.Min(cur.To, g.At+frame)})
			cur.From = gEnd
		}
		parts = append(parts, cur)

		// Drop slivers, and short bits at the segment's outer edges.
		for j, q := range parts {
			l := q.To - q.From
			atStart := i == 0 && j == 0 && len(parts) > 1
			atEnd := i == len(seg.Pieces)-1 && j == len(parts)-1 && len(parts) > 1
			if l < 0.5 || ((atStart || atEnd) && l < edgeMax) {
				continue
			}
			out = append(out, q)
		}
	}
	seg.Pieces = out
	return seg
}

// cutAllFreezes applies cutFreezes to every segment and drops segments that
// have nothing left, which would otherwise render as an empty video.
func cutAllFreezes(segs []Segment, edgeMax float64) []Segment {
	var out []Segment
	for _, s := range segs {
		if s = cutFreezes(s, edgeMax); len(s.Pieces) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// chunk groups a day's segments into shorts of per segments each.
// per must be at least 1.
func chunk(date string, segs []Segment, per int) []Short {
	var out []Short
	for i := 0; i < len(segs); i += per {
		j := min(i+per, len(segs))
		out = append(out, Short{
			Name:     fmt.Sprintf("%s_part%02d", date, len(out)+1),
			Date:     date,
			Segments: segs[i:j],
		})
	}
	return out
}

func shortName(c Clip) string {
	return c.Saved.Format("15:04:05") + " " + firstWord(c.Label)
}
