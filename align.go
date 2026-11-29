package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const alignRate = 4000 // Hz; plenty for locating an offset to well under one frame

// probeDuration returns a file's duration in seconds via ffprobe.
func probeDuration(ctx context.Context, path string) (float64, error) {
	out, err := output(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration",
		"-of", "csv=p=0", path)
	if err != nil {
		return 0, fmt.Errorf("duration of %s: %w", path, err)
	}
	d, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0, fmt.Errorf("duration of %s: %w", path, err)
	}
	return d, nil
}

// decodeMono decodes [start, start+dur) of a file's audio to mono float32 at alignRate.
func decodeMono(ctx context.Context, path string, start, dur float64) ([]float32, error) {
	raw, err := output(ctx, "ffmpeg", "-v", "error", "-ss", ff(start), "-t", ff(dur), "-i", path,
		"-vn", "-ac", "1", "-ar", strconv.Itoa(alignRate), "-f", "f32le", "-")
	if err != nil {
		return nil, fmt.Errorf("decode audio of %s: %w", path, err)
	}
	s := make([]float32, len(raw)/4)
	if err := binary.Read(bytes.NewReader(raw[:len(s)*4]), binary.LittleEndian, s); err != nil {
		return nil, err
	}
	return s, nil
}

// alignClips finds where clip b's footage begins inside clip a, by sliding a
// window of b's audio across a's audio near the expected offset.
// It returns the offset in seconds of a's timeline and the normalized correlation.
func alignClips(ctx context.Context, a, b Clip, approx float64) (offset, score float64, err error) {
	const (
		probeAt = 0.2 // take b's window starting here (skips any encoder priming)
		search  = 2.5 // ± seconds around the expected position (filename times are 1s precision)
	)
	// The probe window must fit inside the shared footage, so shrink it for
	// small overlaps (filename times can be ~1s off either way).
	probeLen := math.Max(1.0, math.Min(5.0, a.Duration-approx-probeAt-1.2))
	win, err := decodeMono(ctx, b.Path, probeAt, probeLen)
	if err != nil {
		return 0, 0, err
	}
	from := math.Max(0, approx+probeAt-search)
	hay, err := decodeMono(ctx, a.Path, from, probeLen+2*search)
	if err != nil {
		return 0, 0, err
	}
	if len(hay) < len(win) {
		// Overlap is shorter than our probe window; use what we have of b.
		if len(hay) < alignRate { // under 1s of shared audio: not worth merging
			return 0, 0, nil
		}
		win = win[:len(hay)/2]
	}
	lag, score, err := bestLag(win, hay)
	if err != nil {
		return 0, 0, err
	}
	return from + float64(lag)/alignRate - probeAt, score, nil
}

// bestLag slides win across hay and returns the sample offset into hay where
// the normalized cross-correlation is highest, and that correlation
// (1 = identical). win must not be longer than hay.
func bestLag(win, hay []float32) (lag int, score float64, err error) {
	n := len(win)
	if n == 0 || n > len(hay) {
		return 0, 0, errors.New("probe window does not fit in the search range")
	}
	var wEnergy float64
	for _, v := range win {
		wEnergy += float64(v) * float64(v)
	}
	if wEnergy == 0 {
		return 0, 0, errors.New("silent probe window")
	}
	best, bestAt := -1.0, 0
	// running energy of the hay window
	var hEnergy float64
	for i := 0; i < n; i++ {
		hEnergy += float64(hay[i]) * float64(hay[i])
	}
	for l := 0; l+n <= len(hay); l++ {
		if l > 0 {
			o, in := float64(hay[l-1]), float64(hay[l+n-1])
			hEnergy += in*in - o*o
		}
		if hEnergy <= 1e-9 {
			continue
		}
		var dot float64
		h := hay[l : l+n]
		for i, v := range win {
			dot += float64(v) * float64(h[i])
		}
		if c := dot / math.Sqrt(wEnergy*hEnergy); c > best {
			best, bestAt = c, l
		}
	}
	return bestAt, best, nil
}
