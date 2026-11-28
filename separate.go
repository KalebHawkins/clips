package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Voice removal runs Demucs (Python, managed by uv in ./sep) on each source clip
// once and caches the "no_vocals" stem as a WAV next to the work dir.

type separator struct {
	work    string // e.g. D:\GalleryFortnite\.work
	sepProj string // the uv project dir holding demucs
	model   string // htdemucs, htdemucs_ft, ...
}

func (s separator) stemPath(c Clip) string {
	return filepath.Join(s.work, "sep", s.model, c.Base(), "no_vocals.wav")
}

// ensure makes sure every clip has a cached no_vocals stem, running Demucs in
// one batch for the ones that are missing (so the model loads once).
func (s separator) ensure(clips []Clip) error {
	var todo []string
	for _, c := range uniqueClips(clips) {
		if _, err := os.Stat(s.stemPath(c)); err == nil {
			continue
		}
		wav := filepath.Join(s.work, "wav", c.Base()+".wav")
		if _, err := os.Stat(wav); err != nil {
			if err := os.MkdirAll(filepath.Dir(wav), 0o755); err != nil {
				return err
			}
			if err := run("ffmpeg", "-v", "error", "-y", "-i", c.Path, "-vn", "-ac", "2", "-ar", "44100", wav); err != nil {
				return fmt.Errorf("extract audio %s: %w", c.Base(), err)
			}
		}
		todo = append(todo, wav)
	}
	if len(todo) == 0 {
		return nil
	}
	fmt.Printf("demucs (%s): separating %d clip(s)...\n", s.model, len(todo))
	args := []string{"run", "--project", s.sepProj, "demucs",
		"-n", s.model, "--two-stems=vocals", "-o", filepath.Join(s.work, "sep")}
	os.Setenv("HF_HUB_DISABLE_SYMLINKS_WARNING", "1")
	return run("uv", append(args, todo...)...)
}

// preview writes the clip's original video with the voice-removed audio, for
// listening tests. No re-encode of the video.
func (s separator) preview(c Clip, outDir string) (string, error) {
	out := filepath.Join(outDir, c.Base()+"."+s.model+".mp4")
	err := run("ffmpeg", "-v", "error", "-y", "-i", c.Path, "-i", s.stemPath(c),
		"-map", "0:v", "-map", "1:a", "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-shortest", out)
	return out, err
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

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
