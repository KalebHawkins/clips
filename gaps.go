package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Gap is a stretch of a clip where ShadowPlay recorded no video frames
// (the picture freezes while the audio keeps going).
type Gap struct {
	At  float64 `json:"at"`  // time of the last frame before the gap
	Len float64 `json:"len"` // seconds without a new frame
}

// findGaps lists video gaps longer than minLen seconds, from packet timestamps.
func findGaps(ctx context.Context, path string, minLen float64) ([]Gap, error) {
	out, err := output(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "packet=pts_time", "-of", "csv=p=0", path)
	if err != nil {
		return nil, fmt.Errorf("frame times of %s: %w", path, err)
	}
	return gapsFromTimestamps(parseTimestamps(out), minLen), nil
}

// parseTimestamps reads ffprobe's one-pts-per-line CSV. Lines that aren't a
// number (blank lines, "N/A" for packets without a pts) are skipped.
func parseTimestamps(out []byte) []float64 {
	var ts []float64
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(sc.Text(), ",")), 64); err == nil {
			ts = append(ts, v)
		}
	}
	return ts
}

// gapsFromTimestamps returns the spaces longer than minLen between
// consecutive frame times. ts may be in any order (packets are in decode order).
func gapsFromTimestamps(ts []float64, minLen float64) []Gap {
	ts = append([]float64(nil), ts...)
	sort.Float64s(ts)
	var gaps []Gap
	for i := 1; i < len(ts); i++ {
		if d := ts[i] - ts[i-1]; d > minLen {
			gaps = append(gaps, Gap{At: ts[i-1], Len: d})
		}
	}
	return gaps
}
