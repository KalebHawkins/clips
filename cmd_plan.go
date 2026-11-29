package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

const (
	// planGapMin is the shortest freeze, in seconds, that plan cuts out.
	planGapMin = 0.25
	// edgeMax: a freeze this close (seconds) to the start or end of a
	// segment drops that edge instead of leaving a jump cut.
	edgeMax = 2.5
)

func runPlan(ctx context.Context, args []string) error {
	fs := newFlagSet("plan")
	d := addDirs(fs, true, false)
	kw := fs.String("keywords", "double,triple,multi,win", "keep clips whose label contains any of these")
	per := fs.Int("per", 3, "segments per short")
	minScore := fs.Float64("minscore", 0.6, "minimum audio correlation to treat clips as overlapping")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	d.resolve()
	if *per < 1 {
		return usageError{fmt.Sprintf("-per must be at least 1, got %d", *per)}
	}
	keywords := splitKeywords(*kw)
	if keywords == nil {
		return usageError{"-keywords must name at least one word"}
	}
	return cmdPlan(ctx, d.src, d.work, keywords, *per, *minScore)
}

func cmdPlan(ctx context.Context, src, work string, keywords []string, per int, minScore float64) error {
	clips, skipped, err := scanClips(src, keywords)
	if err != nil {
		return err
	}
	for _, s := range skipped {
		fmt.Println("skip:", s)
	}
	fmt.Printf("%d clips kept, %d skipped\n", len(clips), len(skipped))
	for i := range clips {
		if clips[i].Duration, err = probeDuration(ctx, clips[i].Path); err != nil {
			return err
		}
		if clips[i].Gaps, err = findGaps(ctx, clips[i].Path, planGapMin); err != nil {
			return err
		}
	}

	logf := func(f string, a ...any) { fmt.Printf(f+"\n", a...) }
	dates, byDate := groupByDate(clips)
	var shorts []Short
	for _, d := range dates {
		fmt.Printf("\n== %s (%d clips)\n", d, len(byDate[d]))
		segs, err := buildSegments(ctx, byDate[d], minScore, alignClips, logf)
		if err != nil {
			return err
		}
		for _, s := range chunk(d, cutAllFreezes(segs, edgeMax), per) {
			printShort(os.Stdout, s)
			shorts = append(shorts, s)
		}
	}

	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(shorts, "", "  ")
	if err != nil {
		return err
	}
	fmt.Printf("\n%d shorts -> %s\n", len(shorts), planPath(work))
	return writeFileAtomic(planPath(work), b, 0o644)
}

// printShort lists a short, its segments and where each clip is trimmed.
func printShort(w io.Writer, s Short) {
	fmt.Fprintf(w, "  %s  %5.1fs\n", s.Name, s.Length())
	for _, g := range s.Segments {
		fmt.Fprintf(w, "     %-22s %5.1fs  ", g.Labels(), g.Length())
		for i, p := range g.Pieces {
			if i > 0 {
				fmt.Fprint(w, " + ")
			}
			fmt.Fprintf(w, "%s [%.2f-%.2f]", p.Clip.Saved.Format("15:04:05"), p.From, p.To)
		}
		for _, sm := range g.Seams {
			fmt.Fprintf(w, "  (merged, match %.2f)", sm.Score)
		}
		fmt.Fprintln(w)
	}
}
