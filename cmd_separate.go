package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func runSeparate(ctx context.Context, args []string) error {
	fs := newFlagSet("separate")
	d := addDirs(fs, true, true)
	so := addSep(fs)
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	d.resolve()
	if fs.NArg() == 0 {
		return usageError{"give one or more clip file names (or unique parts of them)"}
	}
	return cmdSeparate(ctx, d.src, so.separator(d), d.out, fs.Args())
}

func cmdSeparate(ctx context.Context, src string, sep *separator, outDir string, names []string) error {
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
	if err := sep.ensure(ctx, picked); err != nil {
		return err
	}
	dir := filepath.Join(outDir, "septest")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, c := range picked {
		out, err := sep.preview(ctx, c, dir)
		if err != nil {
			return err
		}
		fmt.Println("preview:", out)
	}
	return nil
}
