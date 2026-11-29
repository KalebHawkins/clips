// Command clips turns ShadowPlay Fortnite highlights into vertical Shorts.
//
//	clips plan                       scan, filter, group by date, merge overlaps, chunk -> plan.json
//	clips gaps                       list clips with recording freezes
//	clips separate <clip names...>   run Demucs on a few clips and write preview mp4s to listen to
//	clips render [-date D] [-novoice] [-layout L] render shorts from plan.json
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
)

// command is one subcommand. run parses its own flags from args.
type command struct {
	name    string
	args    string // shown after the name in usage
	summary string
	run     func(ctx context.Context, args []string) error
}

func commands() []command {
	return []command{
		{"plan", "[flags]", "scan clips, merge overlaps, cut freezes, write plan.json", runPlan},
		{"render", "[flags]", "render shorts from plan.json", runRender},
		{"separate", "[flags] <clip names...>", "run Demucs on a few clips and write previews", runSeparate},
		{"gaps", "[flags]", "list clips with recording freezes", runGaps},
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := realMain(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

// realMain runs one command and returns the process exit code.
func realMain(ctx context.Context, args []string) int {
	if len(args) == 0 {
		usage(os.Stderr)
		return 2
	}
	switch args[0] {
	case "-h", "-help", "--help", "help":
		usage(os.Stdout)
		return 0
	}
	for _, c := range commands() {
		if c.name != args[0] {
			continue
		}
		err := c.run(ctx, args[1:])
		var ue usageError
		switch {
		case err == nil, errors.Is(err, flag.ErrHelp):
			return 0
		case errors.As(err, &ue):
			if ue.msg != "" {
				fmt.Fprintln(os.Stderr, ue.msg)
			}
			return 2
		case errors.Is(err, context.Canceled):
			fmt.Fprintln(os.Stderr, "interrupted")
			return 130
		default:
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
	}
	fmt.Fprintf(os.Stderr, "unknown command %q\n", args[0])
	usage(os.Stderr)
	return 2
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: clips <command> [flags]")
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-34s %s\n", c.name+" "+c.args, c.summary)
	}
	fmt.Fprintln(w, "use -h after a command for its flags")
}

// usageError is a mistake on the command line (exit code 2). msg is empty
// when the flag package has already printed the problem.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func newFlagSet(name string) *flag.FlagSet {
	return flag.NewFlagSet("clips "+name, flag.ContinueOnError)
}

// parseFlags parses args. The flag package prints any problem itself.
func parseFlags(fs *flag.FlagSet, args []string) error {
	err := fs.Parse(args)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return err
	}
	return usageError{}
}

// dirs are the folders the commands work in.
type dirs struct{ src, work, out string }

// addDirs registers -src, and -work and -out if the command uses them.
// Call resolve after parsing.
func addDirs(fs *flag.FlagSet, work, out bool) *dirs {
	d := &dirs{}
	fs.StringVar(&d.src, "src", `D:\GalleryFortnite`, "folder containing the clips")
	if work {
		fs.StringVar(&d.work, "work", "", `cache folder (default <src>\.work)`)
	}
	if out {
		fs.StringVar(&d.out, "out", "", `output folder (default <src>\shorts)`)
	}
	return d
}

func (d *dirs) resolve() {
	if d.work == "" {
		d.work = filepath.Join(d.src, ".work")
	}
	if d.out == "" {
		d.out = filepath.Join(d.src, "shorts")
	}
}

// sepOpts are the Demucs flags.
type sepOpts struct{ proj, model string }

func addSep(fs *flag.FlagSet) *sepOpts {
	o := &sepOpts{}
	fs.StringVar(&o.model, "model", "htdemucs_ft", "demucs model (htdemucs_ft, htdemucs, mdx_extra, ...)")
	fs.StringVar(&o.proj, "sep", defaultSepProject(), "uv project containing demucs")
	return o
}

func (o *sepOpts) separator(d *dirs) *separator {
	return &separator{work: d.work, sepProj: o.proj, model: o.model}
}

// defaultSepProject finds the uv project for Demucs: ./sep next to the
// binary, or in the current directory when using `go run`.
func defaultSepProject() string {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "sep")
		if ok, _ := exists(p); ok {
			return p
		}
	}
	if p, err := filepath.Abs("sep"); err == nil {
		return p
	}
	return "sep"
}

func planPath(work string) string { return filepath.Join(work, "plan.json") }

func readPlan(work string) ([]Short, error) {
	b, err := os.ReadFile(planPath(work))
	if err != nil {
		return nil, fmt.Errorf("run `clips plan` first: %w", err)
	}
	var shorts []Short
	if err := json.Unmarshal(b, &shorts); err != nil {
		return nil, fmt.Errorf("%s: %w", planPath(work), err)
	}
	return shorts, nil
}

// wanted reports whether a short passes the -date and -only filters.
func wanted(s Short, date, only string) bool {
	return (date == "" || s.Date == date) && (only == "" || s.Name == only)
}
