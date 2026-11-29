package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

func runRender(ctx context.Context, args []string) error {
	fs := newFlagSet("render")
	d := addDirs(fs, true, true)
	so := addSep(fs)
	date := fs.String("date", "", "only render this date (yyyy-MM-dd)")
	only := fs.String("only", "", "only render this short name, e.g. 2026-11-06_part01")
	novoice := fs.Bool("novoice", true, "replace audio with Demucs voice-removed stem")
	layout := LayoutCrop
	fs.Func("layout", "crop (centre of the frame fills the screen), zoom (centre half at 2x over a blurred background) or blur (whole frame over a blurred background) (default crop)",
		func(s string) (err error) {
			layout, err = parseLayout(s)
			return err
		})
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	d.resolve()
	var sep *separator
	if *novoice {
		sep = so.separator(d)
	}
	return cmdRender(ctx, d.work, d.out, *date, *only, layout, sep)
}

func cmdRender(ctx context.Context, work, outDir, date, only string, layout Layout, sep *separator) error {
	shorts, err := readPlan(work)
	if err != nil {
		return err
	}
	for _, s := range shorts {
		if !wanted(s, date, only) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if sep != nil {
			if err := sep.ensure(ctx, clipsOf(s.Pieces())); err != nil {
				return err
			}
		}
		out := shortPath(outDir, s)
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		fmt.Printf("render %s (%.1fs)\n", out, s.Length())
		if err := renderShort(ctx, s, out, layout, sep); err != nil {
			return err
		}
	}
	return nil
}

// shortPath is where a short's rendered video lives.
func shortPath(outDir string, s Short) string {
	return filepath.Join(outDir, s.Date, s.Name+".mp4")
}
