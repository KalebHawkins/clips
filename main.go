// Command clips turns ShadowPlay Fortnite highlights into vertical Shorts.
//
//	clips plan                       scan, filter, group by date, merge overlaps, chunk -> plan.json
//	clips gaps                       list clips with recording freezes
//	clips separate <clip names...>   run Demucs on a few clips and write preview mp4s to listen to
//	clips render [-date D] [-novoice] [-layout L] render shorts from plan.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	// The uv project for Demucs lives in ./sep next to the binary, or in the
	// current directory when using `go run`.
	exe, _ := os.Executable()
	defSep := filepath.Join(filepath.Dir(exe), "sep")
	if _, err := os.Stat(defSep); err != nil {
		defSep, _ = filepath.Abs("sep")
	}

	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	src := fs.String("src", `D:\GalleryFortnite`, "folder containing the clips")
	work := fs.String("work", "", `cache folder (default <src>\.work)`)
	outDir := fs.String("out", "", `output folder (default <src>\shorts)`)
	model := fs.String("model", "htdemucs_ft", "demucs model (htdemucs_ft, htdemucs, mdx_extra, ...)")
	sepProj := fs.String("sep", defSep, "uv project containing demucs")
	parse := func() {
		fs.Parse(os.Args[2:])
		if *work == "" {
			*work = filepath.Join(*src, ".work")
		}
		if *outDir == "" {
			*outDir = filepath.Join(*src, "shorts")
		}
	}

	var err error
	switch os.Args[1] {
	case "plan":
		kw := fs.String("keywords", "double,triple,multi,win", "keep clips whose label contains any of these")
		per := fs.Int("per", 3, "segments per short")
		minScore := fs.Float64("minscore", 0.6, "minimum audio correlation to treat clips as overlapping")
		parse()
		err = cmdPlan(*src, *work, strings.Split(*kw, ","), *per, *minScore)
	case "gaps":
		min := fs.Float64("min", 0.25, "report freezes longer than this many seconds")
		parse()
		err = cmdGaps(*src, *min)
	case "separate":
		parse()
		err = cmdSeparate(*src, separator{work: *work, sepProj: *sepProj, model: *model}, *outDir, fs.Args())
	case "render":
		date := fs.String("date", "", "only render this date (yyyy-MM-dd)")
		only := fs.String("only", "", "only render this short name, e.g. 2026-11-06_part01")
		novoice := fs.Bool("novoice", true, "replace audio with Demucs voice-removed stem")
		layout := fs.String("layout", "crop", "crop (centre of the frame fills the screen), zoom (centre half at 2x over a blurred background) or blur (whole frame over a blurred background)")
		parse()
		if *layout != "crop" && *layout != "zoom" && *layout != "blur" {
			err = fmt.Errorf("-layout must be crop, zoom or blur, got %q", *layout)
			break
		}
		var sep *separator
		if *novoice {
			sep = &separator{work: *work, sepProj: *sepProj, model: *model}
		}
		err = cmdRender(*work, *outDir, *date, *only, *layout, sep)
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: clips plan|gaps|separate|render [flags]  (use -h after a command for flags)")
	os.Exit(2)
}

func cmdPlan(src, work string, keywords []string, per int, minScore float64) error {
	clips, skipped, err := scanClips(src, keywords)
	if err != nil {
		return err
	}
	for _, s := range skipped {
		fmt.Println("skip:", s)
	}
	fmt.Printf("%d clips kept, %d skipped\n", len(clips), len(skipped))
	for i := range clips {
		if clips[i].Duration, err = probeDuration(clips[i].Path); err != nil {
			return err
		}
		if clips[i].Gaps, err = findGaps(clips[i].Path, 0.25); err != nil {
			return err
		}
	}

	byDate := map[string][]Clip{}
	var dates []string
	for _, c := range clips {
		if _, ok := byDate[c.Date()]; !ok {
			dates = append(dates, c.Date())
		}
		byDate[c.Date()] = append(byDate[c.Date()], c)
	}

	var shorts []Short
	for _, d := range dates {
		fmt.Printf("\n== %s (%d clips)\n", d, len(byDate[d]))
		segs := buildSegments(byDate[d], minScore, func(f string, a ...any) { fmt.Printf(f+"\n", a...) })
		for i := range segs {
			segs[i] = cutFreezes(segs[i], 2.5)
		}
		for _, s := range chunk(d, segs, per) {
			fmt.Printf("  %s  %5.1fs\n", s.Name, s.Length())
			for _, g := range s.Segments {
				fmt.Printf("     %-22s %5.1fs  ", g.Labels(), g.Length())
				for i, p := range g.Pieces {
					if i > 0 {
						fmt.Print(" + ")
					}
					fmt.Printf("%s [%.2f-%.2f]", p.Clip.Saved.Format("15:04:05"), p.From, p.To)
				}
				for _, sm := range g.Seams {
					fmt.Printf("  (merged, match %.2f)", sm.Score)
				}
				fmt.Println()
			}
			shorts = append(shorts, s)
		}
	}

	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(shorts, "", "  ")
	p := filepath.Join(work, "plan.json")
	fmt.Printf("\n%d shorts -> %s\n", len(shorts), p)
	return os.WriteFile(p, b, 0o644)
}

func cmdGaps(src string, min float64) error {
	clips, _, err := scanClips(src, nil)
	if err != nil {
		return err
	}
	bad := 0
	for _, c := range clips {
		gaps, err := findGaps(c.Path, min)
		if err != nil {
			return err
		}
		if len(gaps) > 0 {
			bad++
			fmt.Printf("%s:", c.Base())
			for _, g := range gaps {
				fmt.Printf("  %.2fs freeze @ %.2fs", g.Len, g.At)
			}
			fmt.Println()
		}
	}
	fmt.Printf("%d of %d clips have freezes > %.2fs\n", bad, len(clips), min)
	return nil
}

func cmdSeparate(src string, sep separator, outDir string, names []string) error {
	if len(names) == 0 {
		return fmt.Errorf("give one or more clip file names (or unique parts of them)")
	}
	all, _, err := scanClips(src, nil) // nil = no label filter
	if err != nil {
		return err
	}
	var picked []Clip
	for _, n := range names {
		var hits []Clip
		for _, c := range all {
			if strings.Contains(filepath.Base(c.Path), n) {
				hits = append(hits, c)
			}
		}
		if len(hits) != 1 {
			return fmt.Errorf("%q matches %d clips", n, len(hits))
		}
		picked = append(picked, hits[0])
	}
	if err := sep.ensure(picked); err != nil {
		return err
	}
	dir := filepath.Join(outDir, "septest")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, c := range picked {
		out, err := sep.preview(c, dir)
		if err != nil {
			return err
		}
		fmt.Println("preview:", out)
	}
	return nil
}

func cmdRender(work, outDir, date, only, layout string, sep *separator) error {
	b, err := os.ReadFile(filepath.Join(work, "plan.json"))
	if err != nil {
		return fmt.Errorf("run `clips plan` first: %w", err)
	}
	var shorts []Short
	if err := json.Unmarshal(b, &shorts); err != nil {
		return err
	}
	for _, s := range shorts {
		if (date != "" && s.Date != date) || (only != "" && s.Name != only) {
			continue
		}
		if sep != nil {
			var cs []Clip
			for _, g := range s.Segments {
				cs = append(cs, clipsOf(g.Pieces)...)
			}
			if err := sep.ensure(cs); err != nil {
				return err
			}
		}
		dir := filepath.Join(outDir, s.Date)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		out := filepath.Join(dir, s.Name+".mp4")
		fmt.Printf("render %s (%.1fs)\n", out, s.Length())
		if err := renderShort(s, out, layout, sep); err != nil {
			return err
		}
	}
	return nil
}
