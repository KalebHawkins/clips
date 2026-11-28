package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

const alignRate = 4000 // Hz; plenty for locating an offset to well under one frame

// probeDuration returns a file's duration in seconds via ffprobe.
func probeDuration(path string) (float64, error) {
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration",
		"-of", "csv=p=0", path).Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe %s: %w", path, err)
	}
	return strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
}

// decodeMono decodes [start, start+dur) of a file's audio to mono float32 at alignRate.
func decodeMono(path string, start, dur float64) ([]float32, error) {
	cmd := exec.Command("ffmpeg", "-v", "error", "-ss", ff(start), "-t", ff(dur), "-i", path,
		"-vn", "-ac", "1", "-ar", strconv.Itoa(alignRate), "-f", "f32le", "-")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg decode: %v: %s", err, stderr.String())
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
func alignClips(a, b Clip, approx float64) (offset, score float64, err error) {
	const (
		probeAt = 0.2 // take b's window starting here (skips any encoder priming)
		search  = 2.5 // ± seconds around the expected position (filename times are 1s precision)
	)
	// The probe window must fit inside the shared footage, so shrink it for
	// small overlaps (filename times can be ~1s off either way).
	probeLen := math.Max(1.0, math.Min(5.0, a.Duration-approx-probeAt-1.2))
	win, err := decodeMono(b.Path, probeAt, probeLen)
	if err != nil {
		return 0, 0, err
	}
	from := math.Max(0, approx+probeAt-search)
	hay, err := decodeMono(a.Path, from, probeLen+2*search)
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

	var wEnergy float64
	for _, v := range win {
		wEnergy += float64(v) * float64(v)
	}
	if wEnergy == 0 {
		return 0, 0, fmt.Errorf("silent probe window")
	}
	best, bestLag := -1.0, 0
	n := len(win)
	// running energy of the hay window
	var hEnergy float64
	for i := 0; i < n; i++ {
		hEnergy += float64(hay[i]) * float64(hay[i])
	}
	for lag := 0; lag+n <= len(hay); lag++ {
		if lag > 0 {
			o, in := float64(hay[lag-1]), float64(hay[lag+n-1])
			hEnergy += in*in - o*o
		}
		if hEnergy <= 1e-9 {
			continue
		}
		var dot float64
		h := hay[lag : lag+n]
		for i, v := range win {
			dot += float64(v) * float64(h[i])
		}
		if c := dot / math.Sqrt(wEnergy*hEnergy); c > best {
			best, bestLag = c, lag
		}
	}
	offset = from + float64(bestLag)/alignRate - probeAt
	return offset, best, nil
}

func ff(f float64) string { return strconv.FormatFloat(f, 'f', 4, 64) }
