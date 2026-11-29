package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

)

func TestRealMainExitCodes(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want int
	}{
		{"no command", nil, 2},
		{"help", []string{"help"}, 0},
		{"unknown command", []string{"frobnicate"}, 2},
		{"command help", []string{"render", "-h"}, 0},
		{"unknown flag", []string{"plan", "-nope"}, 2},
		{"per zero", []string{"plan", "-per", "0"}, 2},
		{"per negative", []string{"plan", "-per", "-3"}, 2},
		{"empty keywords", []string{"plan", "-keywords", " , "}, 2},
		{"bad layout", []string{"render", "-layout", "fill"}, 2},
		{"separate without names", []string{"separate"}, 2},
		{"missing plan", []string{"render", "-src", t.TempDir()}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := realMain(context.Background(), tt.args); got != tt.want {
				t.Errorf("exit code = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestWriteAtomic(t *testing.T) {
	final := filepath.Join(t.TempDir(), "out.mp4")
	if got := filepath.Base(partPath(final)); got != "out.part.mp4" {
		t.Errorf("partPath = %q, want the extension kept", got)
	}

	err := writeAtomic(final, func(tmp string) error {
		if werr := os.WriteFile(tmp, []byte("half"), 0o644); werr != nil {
			t.Fatal(werr)
		}
		return errors.New("killed")
	})
	if err == nil {
		t.Fatal("a failed write reported success")
	}
	for _, p := range []string{final, partPath(final)} {
		if ok, _ := exists(p); ok {
			t.Errorf("%s was left behind by a failed write", p)
		}
	}

	if err := writeFileAtomic(final, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(final, []byte("v2"), 0o644); err != nil {
		t.Fatalf("replacing an existing file: %v", err)
	}
	if b, _ := os.ReadFile(final); string(b) != "v2" {
		t.Errorf("content = %q, want v2", b)
	}
}

// A cancelled command must take its children down with it: here cmd.exe's
// child ping holds the output pipe, so if only cmd.exe were killed, output
// would hang until killGrace ran out.
func TestCancelKillsProcessTree(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("uses cmd.exe and ping")
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(500*time.Millisecond, cancel)
	start := time.Now()
	_, err := output(ctx, "cmd", "/c", "ping -n 60 127.0.0.1")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if d := time.Since(start); d > killGrace-time.Second {
		t.Errorf("took %v: the child process outlived the cancel", d)
	}
}
