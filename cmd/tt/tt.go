package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/alexmarchi28/tt/internal/resource"
	"github.com/alexmarchi28/tt/internal/stats"
	"github.com/alexmarchi28/tt/internal/store"
	"github.com/gdamore/tcell"
	"github.com/mattn/go-isatty"
)

// environment is what tt takes from the process it runs in, replaced in
// tests.
type environment struct {
	stdin            io.Reader
	stdout, stderr   io.Writer
	stdinIsTerminal  bool
	stdoutIsTerminal bool
	getenv           func(key string) string
	now              func() time.Time
	homeDir          func() (string, error)

	// newScreen returns the screen tests are typed on, with true colour
	// disabled unless trueColor is set.
	newScreen func(trueColor bool) (tcell.Screen, error)
	// openTTY opens the terminal, nil if it can't be.
	openTTY func() (terminal, error)
}

func processEnvironment() environment {
	return environment{
		stdin:            os.Stdin,
		stdout:           os.Stdout,
		stderr:           os.Stderr,
		stdinIsTerminal:  isatty.IsTerminal(os.Stdin.Fd()),
		stdoutIsTerminal: isatty.IsTerminal(os.Stdout.Fd()),
		getenv:           os.Getenv,
		now:              time.Now,
		homeDir:          os.UserHomeDir, //$HOME on unix, %USERPROFILE% on windows.
		openTTY:          openTTY,
		newScreen: func(trueColor bool) (tcell.Screen, error) {
			if !trueColor {
				if err := os.Setenv("TCELL_TRUECOLOR", "disable"); err != nil {
					return nil, err
				}
			}

			return tcell.NewScreen()
		},
	}
}

func main() {
	os.Exit(run(os.Args[1:], processEnvironment()))
}

// run runs tt with the given command line arguments and returns its exit
// code. It is the only place deciding how tt exits.
func run(args []string, env environment) int {
	opts, err := parseArgs(args, env.stdout, env.stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2 //The flag package reports the error.
	}

	home, err := env.homeDir()
	if err != nil {
		return fail(env.stderr, errors.New("could not resolve the home directory"))
	}
	deps := dependencies{
		store:     store.New(env.getenv, home),
		resources: resource.New(home, env.stdin),
		rng:       rand.New(rand.NewSource(env.now().UnixNano())),
	}

	//The commands which don't depend on the configuration work even if it is invalid.
	if cmd, err := requestedCommand(opts); err == nil && (cmd == nil || cmd.configured) {
		configured, err := deps.store.Options()
		if err != nil {
			return fail(env.stderr, err)
		}
		if opts, err = withConfigured(opts, args, configured); err != nil {
			return fail(env.stderr, err)
		}
	}
	s, err := resolve(opts, env.stdinIsTerminal)
	if err != nil {
		return fail(env.stderr, err)
	}

	if s.command != nil {
		if err := s.command.run(s, env, deps); err != nil {
			return fail(env.stderr, err)
		}

		return 0
	}

	rc, err := runTests(s, env, deps)
	if err != nil {
		return fail(env.stderr, err)
	}

	return rc
}

// fail reports err and returns the exit code of a failure.
func fail(stderr io.Writer, err error) int {
	_, _ = fmt.Fprintf(stderr, "ERROR: %v\n", err)
	return 1
}

// dependencies are what tt works with besides the environment.
type dependencies struct {
	store     dataStore
	resources resourceLister
	rng       *rand.Rand
}

// command is an action of tt other than typing tests.
type command struct {
	flag       string // The flag requesting it.
	configured bool   // Whether it depends on the configuration, see withConfigured.
	given      func(o options) bool
	run        func(s settings, env environment, deps dependencies) error
}

// commands are the actions of tt other than typing tests, at most one of
// which can be requested, see requestedCommand.
var commands = []command{
	{"list", false, func(o options) bool { return o.listType != "" }, listCommand},
	{"v", false, func(o options) bool { return o.version }, versionCommand},
	{"stats", false, func(o options) bool { return o.stats }, statsCommand},
	{"keys", true, func(o options) bool { return o.keys }, keysCommand},
	{"export", false, func(o options) bool { return o.export != "" }, exportCommand},
	{"completion", false, func(o options) bool { return o.shell != "" }, completionCommand},
}

func listCommand(s settings, env environment, deps dependencies) error {
	for _, name := range deps.resources.List(s.list) {
		if _, err := fmt.Fprintln(env.stdout, name); err != nil {
			return err
		}
	}

	return nil
}

func versionCommand(_ settings, env environment, _ dependencies) error {
	_, err := fmt.Fprintln(env.stdout, "tt version "+versionString())
	return err
}

func statsCommand(s settings, env environment, deps dependencies) error {
	now := env.now()
	f := s.filter
	if s.since != "" {
		start, err := stats.ParseSince(s.since, now)
		if err != nil {
			return err
		}
		f.Since = start
	}

	return printStats(env.stdout, deps.store, f, now)
}

func keysCommand(s settings, env environment, deps dependencies) error {
	return printKeys(env.stdout, deps.store, s.layout, env.stdoutIsTerminal && env.getenv("NO_COLOR") == "")
}

func exportCommand(s settings, env environment, deps dependencies) error {
	return exportData(env.stdout, deps.store, s.export, s.output.format == "json")
}

func completionCommand(s settings, env environment, _ dependencies) error {
	write, ok := completions[s.shell]
	if !ok {
		return fmt.Errorf("unknown shell %s, use one of: %s", s.shell, strings.Join(sortedKeys(completions), ", "))
	}

	return write(env.stdout, completedFlags())
}

// runTests types the tests requested on the command line and returns the
// exit code.
func runTests(s settings, env environment, deps dependencies) (int, error) {
	st, res := deps.store, deps.resources

	s.display = withRemembered(s.display, st, res)

	//Checked before typing a test whose result could not be saved.
	stored, err := st.Results()
	if err != nil {
		return 0, err
	}
	if _, err := st.Mistakes(); err != nil {
		return 0, err
	}

	tests, err := newTestSource(s.source, textSources{st, res, deps.rng, env.stdin})
	if err != nil {
		return 0, err
	}

	if s.rules.paceTarget != "" {
		//A configured pacer shows up once there is a result to take its speed from.
		if s.rules.pace, err = stats.Pace(s.rules.paceTarget, stored, s.source.kind); err != nil && s.rules.paceGiven {
			return 0, err
		}
	}

	cursor, closeCursor := openCursor(env, s.display)
	defer closeCursor()

	scr, err := env.newScreen(!s.display.noTheme)
	if err != nil {
		return 0, err
	}
	if err := scr.Init(); err != nil {
		return 0, err
	}

	//The terminal is restored before anything is printed, and even on panics.
	var fini sync.Once
	restore := func() { fini.Do(scr.Fini) }
	defer restore()

	a, err := newApp(scr, s, appDeps{st, res, env.now, cursor})
	if err != nil {
		return 0, err
	}

	rc, runErr := a.run(tests)
	restore()

	if err := a.saveConfig(); err != nil {
		_, _ = fmt.Fprintf(env.stderr, "WARNING: could not save the configuration: %v\n", err)
	}
	if err := writeResults(env.stdout, a.results, s.output.format); err != nil {
		return 0, err
	}

	return rc, runErr
}

// openCursor returns the cursor shown while typing, and a function to call once
// it is no longer used.
func openCursor(env environment, d displaySettings) (c cursorShaper, closeCursor func()) {
	if d.blockCursor || env.openTTY == nil {
		return keptCursor{}, func() {}
	}

	tty, err := env.openTTY()
	if err != nil { //As on windows, where tt is still mostly usable via tcell.
		return keptCursor{}, func() {}
	}

	return typingCursor(tty, d, env.now), func() { _ = tty.Close() }
}
