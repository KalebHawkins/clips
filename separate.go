package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// Voice removal runs Demucs (Python, managed by uv in ./sep) on each source clip
// once and caches the "no_vocals" stem as a WAV next to the work dir.

// separator runs and caches voice removal. A nil *separator passed to the
// render functions means "keep the original audio".
type separator struct {
	work    string // e.g. D:\GalleryFortnite\.work
	sepProj string // the uv project dir holding demucs
	model   string // htdemucs, htdemucs_ft, ...
}

func (s *separator) stemPath(c Clip) string {
	return filepath.Join(s.work, "sep", s.model, c.Base(), "no_vocals.wav")
}

// ensure makes sure every clip has a cached no_vocals stem, running Demucs in
// one batch for the ones that are missing (so the model loads once).
//
// Demucs writes into a scratch folder and each clip's result is moved into
// the cache only after Demucs exits successfully, so an interrupted run
// can't leave a truncated stem that later runs would trust.
func (s *separator) ensure(ctx context.Context, clips []Clip) error {
	var todo []Clip
	var wavs []string
	for _, c := range uniqueClips(clips) {
		ok, err := exists(s.stemPath(c))
		if err != nil {
			return err
		}
		if ok {
			continue
		}
		wav := filepath.Join(s.work, "wav", c.Base()+".wav")
		if ok, err = exists(wav); err != nil {
			return err
		}
		if !ok {
			if err := os.MkdirAll(filepath.Dir(wav), 0o755); err != nil {
				return err
			}
			err := writeAtomic(wav, func(tmp string) error {
				return run(ctx, "ffmpeg", "-v", "error", "-y", "-i", c.Path, "-vn", "-ac", "2", "-ar", "44100", tmp)
			})
			if err != nil {
				return fmt.Errorf("extract audio of %s: %w", c.Base(), err)
			}
		}
		todo = append(todo, c)
		wavs = append(wavs, wav)
	}
	if len(todo) == 0 {
		return nil
	}

	scratch := filepath.Join(s.work, "sep.part")
	if err := os.RemoveAll(scratch); err != nil {
		return err
	}
	defer os.RemoveAll(scratch)

	fmt.Printf("demucs (%s): separating %d clip(s)...\n", s.model, len(todo))
	args := []string{"run", "--project", s.sepProj, "demucs",
		"-n", s.model, "--two-stems=vocals", "-o", scratch}
	cmd := newCmd(ctx, "uv", append(args, wavs...)...)
	cmd.Env = append(os.Environ(), "HF_HUB_DISABLE_SYMLINKS_WARNING=1")
	if err := runCmd(ctx, cmd); err != nil {
		return fmt.Errorf("demucs: %w", err)
	}

	for _, c := range todo {
		final := filepath.Dir(s.stemPath(c))
		made := filepath.Join(scratch, s.model, c.Base())
		if ok, err := exists(filepath.Join(made, "no_vocals.wav")); err != nil {
			return err
		} else if !ok {
			return fmt.Errorf("demucs wrote no no_vocals.wav for %s", c.Base())
		}
		if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
			return err
		}
		// A leftover folder here has no usable stem (or we wouldn't be separating).
		if err := os.RemoveAll(final); err != nil {
			return err
		}
		if err := os.Rename(made, final); err != nil {
			return err
		}
	}
	return nil
}

// preview writes the clip's original video with the voice-removed audio, for
// listening tests. No re-encode of the video.
func (s *separator) preview(ctx context.Context, c Clip, outDir string) (string, error) {
	out := filepath.Join(outDir, c.Base()+"."+s.model+".mp4")
	err := writeAtomic(out, func(tmp string) error {
		return run(ctx, "ffmpeg", "-v", "error", "-y", "-i", c.Path, "-i", s.stemPath(c),
			"-map", "0:v", "-map", "1:a", "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-shortest", tmp)
	})
	if err != nil {
		return "", fmt.Errorf("preview of %s: %w", c.Base(), err)
	}
	return out, nil
}
