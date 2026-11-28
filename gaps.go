package main

import (
	"bufio"
	"bytes"
	"os/exec"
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

// findGaps lists video gaps longer than min seconds, from packet timestamps.
func findGaps(path string, min float64) ([]Gap, error) {
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "packet=pts_time", "-of", "csv=p=0", path).Output()
	if err != nil {
		return nil, err
	}
	var ts []float64
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(sc.Text(), ",")), 64); err == nil {
			ts = append(ts, v)
		}
	}
	sort.Float64s(ts)
	var gaps []Gap
	for i := 1; i < len(ts); i++ {
		if d := ts[i] - ts[i-1]; d > min {
			gaps = append(gaps, Gap{At: ts[i-1], Len: d})
		}
	}
	return gaps, nil
}
