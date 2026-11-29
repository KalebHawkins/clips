package main

import (
	"context"
	"fmt"
)

func runGaps(ctx context.Context, args []string) error {
	fs := newFlagSet("gaps")
	d := addDirs(fs, false, false)
	minLen := fs.Float64("min", 0.25, "report freezes longer than this many seconds")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	return cmdGaps(ctx, d.src, *minLen)
}

func cmdGaps(ctx context.Context, src string, minLen float64) error {
	clips, _, err := scanClips(src, nil) // nil = no label filter
	if err != nil {
		return err
	}
	bad := 0
	for _, c := range clips {
		gaps, err := findGaps(ctx, c.Path, minLen)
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
	fmt.Printf("%d of %d clips have freezes > %.2fs\n", bad, len(clips), minLen)
	return nil
}
