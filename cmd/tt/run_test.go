package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexmarchi28/tt/internal/history"
	"github.com/alexmarchi28/tt/internal/store"
	"github.com/gdamore/tcell"
)

// testRun is a run of tt in the test process.
type testRun struct {
	home           string // The home directory of the user.
	stdout, stderr bytes.Buffer
	sim            tcell.SimulationScreen
	trueColor      bool          // As requested by run.
	initialized    chan struct{} // Closed once run initializes the screen.
	tty            ttyBuffer     // What run writes to the terminal.
}

// ttyBuffer is a terminal recording what is written to it, and whether it is
// closed. It supports graphics if it has cells of some size.
type ttyBuffer struct {
	mu           sync.Mutex
	buf          bytes.Buffer
	closed       bool
	cellW, cellH int
	fixedCursor  bool // Whether the shape of its cursor can't be changed.
}

func (b *ttyBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *ttyBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *ttyBuffer) Close() error {
	b.closed = true
	return nil
}

func (b *ttyBuffer) supportsGraphics() bool { return b.cellW > 0 }

func (b *ttyBuffer) shapesCursor() bool { return !b.fixedCursor }

func (b *ttyBuffer) cellSize() (width, height int, ok bool) {
	return b.cellW, b.cellH, b.cellW > 0
}

// initSignallingScreen tells when it is initialized, before which it can't
// be used by tests.
type initSignallingScreen struct {
	tcell.SimulationScreen
	initialized chan struct{}
}

func (s initSignallingScreen) Init() error {
	defer close(s.initialized)
	return s.SimulationScreen.Init()
}

func newTestRun(t *testing.T) *testRun {
	return &testRun{home: t.TempDir()}
}

// environment returns the environment of a run reading stdin from text, as
// if piped unless text is empty, and typing on a simulation screen.
func (r *testRun) environment(text string) environment {
	r.sim = tcell.NewSimulationScreen("")
	r.initialized = make(chan struct{})

	return environment{
		stdin:           strings.NewReader(text),
		stdout:          &r.stdout,
		stderr:          &r.stderr,
		stdinIsTerminal: text == "",
		getenv:          func(string) string { return "" },
		now:             time.Now,
		homeDir:         func() (string, error) { return r.home, nil },
		newScreen: func(trueColor bool) (tcell.Screen, error) {
			r.trueColor = trueColor
			return initSignallingScreen{r.sim, r.initialized}, nil
		},
		openTTY: func() (terminal, error) { return &r.tty, nil },
	}
}

// store returns the store of the run.
func (r *testRun) store(t *testing.T) *store.JSON {
	t.Helper()

	return store.New(func(string) string { return "" }, r.home)
}

// startRun runs tt in the background with the given stdin text and
// arguments, and waits for its screen.
func startRun(t *testing.T, text string, args ...string) (*testRun, <-chan int) {
	t.Helper()

	r := newTestRun(t)
	return r, r.start(t, text, args...)
}

// start runs tt like startRun.
func (r *testRun) start(t *testing.T, text string, args ...string) <-chan int {
	t.Helper()

	env := r.environment(text)
	done := make(chan int, 1)
	go func() { done <- run(args, env) }()

	select {
	case <-r.initialized:
	case code := <-done:
		t.Fatalf("tt exited with %d before showing a test, stderr %q", code, r.stderr.String())
	case <-time.After(testWait):
		t.Fatal("tt did not initialize the screen")
	}

	return done
}

func TestRunCommands(t *testing.T) {
	t.Parallel()

	tests := []struct {
		args         []string
		code         int
		stdout       string // Prefix of the output.
		stderrSubstr string
	}{
		{[]string{"-v"}, 0, "tt version ", ""},
		{[]string{"-help"}, 0, "usage: tt [options] [file]\n", ""},
		{[]string{"-bogus"}, 2, "usage: tt", "flag provided but not defined: -bogus"},
		{[]string{"-n", "0"}, 1, "", "ERROR: -n must be at least 1\n"},
		{[]string{"-stats"}, 0, "No saved results yet.\n", ""},
		{[]string{"-keys", "-layout", "nope"}, 1, "", "ERROR: unknown layout nope"},
		{[]string{"-list", "quotes"}, 0, "en\nit\n", ""},
	}

	for _, tc := range tests {
		r := newTestRun(t)
		code := run(tc.args, r.environment(""))

		if code != tc.code || !strings.HasPrefix(r.stdout.String(), tc.stdout) || !strings.Contains(r.stderr.String(), tc.stderrSubstr) {
			t.Errorf("tt %s = %d, stdout %q, stderr %q, want %d, stdout starting with %q and stderr containing %q",
				strings.Join(tc.args, " "), code, r.stdout.String(), r.stderr.String(), tc.code, tc.stdout, tc.stderrSubstr)
		}
	}
}

func TestRunTypesTests(t *testing.T) {
	t.Parallel()

	r, done := startRun(t, "hi there", "-oneshot", "-noreport", "-csv")

	waitForScreenText(t, r.sim, "hi there", true)
	sendKeys(t, r.sim, "hi there")

	if code := waitExitCode(t, done); code != 0 {
		t.Fatalf("exit code %d, stderr %q", code, r.stderr.String())
	}
	if out := r.stdout.String(); !strings.HasPrefix(out, "test,") {
		t.Errorf("stdout = %q, want the result as CSV", out)
	}
	if !r.trueColor {
		t.Error("true colour disabled without -notheme")
	}

	stored, err := r.store(t).Results()
	if err != nil || len(stored) != 1 || stored[0].Mode != history.ModeText {
		t.Errorf("saved results = %+v, %v, want the text test", stored, err)
	}
}

func TestRunWithoutTheme(t *testing.T) {
	t.Parallel()

	r, done := startRun(t, "hi", "-oneshot", "-noreport", "-notheme")

	sendKeys(t, r.sim, "hi")
	waitExitCode(t, done)

	if r.trueColor {
		t.Error("true colour enabled with -notheme")
	}
}

// The cursor has the shape of typing while typing, unless -blockcursor is
// given.
func TestRunShapesTheCursor(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-oneshot", "-noreport"}, "\033[5 q\033[2 q"},
		{[]string{"-oneshot", "-noreport", "-blockcursor"}, ""},
	} {
		r, done := startRun(t, "hi", tc.args...)
		sendKeys(t, r.sim, "hi")
		waitExitCode(t, done)

		if got := r.tty.String(); got != tc.want {
			t.Errorf("tt %s: the terminal got %q, want %q", strings.Join(tc.args, " "), got, tc.want)
		}
		if tc.want != "" && !r.tty.closed {
			t.Errorf("tt %s: the terminal was left open", strings.Join(tc.args, " "))
		}
	}
}

// The cursor is left alone if its shape can't be changed, as on windows, but
// can still be a gliding caret.
func TestRunKeepsAFixedCursor(t *testing.T) {
	t.Parallel()

	for _, cellW := range []int{0, 16} {
		r := newTestRun(t)
		r.tty.cellW, r.tty.cellH, r.tty.fixedCursor = cellW, 2*cellW, true
		done := r.start(t, "hi", "-oneshot", "-noreport")
		sendKeys(t, r.sim, "hi")
		waitExitCode(t, done)

		got := r.tty.String()
		if strings.Contains(got, " q") {
			t.Errorf("with cells of %d pixels: the terminal got %q, want its cursor kept", cellW, got)
		}
		if caret := strings.Contains(got, "\033_Ga=p,"); caret != (cellW > 0) {
			t.Errorf("with cells of %d pixels: caret shown = %t", cellW, caret)
		}
	}
}

// On a terminal supporting graphics the cursor is a gliding caret, unless
// disabled by a flag.
func TestRunShowsTheCaret(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		flag  string
		caret bool
		bar   bool
	}{
		{"-oneshot", true, false}, //Given anyway.
		{"-nosmooth", false, true},
		{"-notheme", false, true},
		{"-blockcursor", false, false},
	} {
		r := newTestRun(t)
		r.tty.cellW, r.tty.cellH = 16, 32
		done := r.start(t, "hi", "-oneshot", "-noreport", tc.flag)
		sendKeys(t, r.sim, "hi")
		waitExitCode(t, done)

		got := r.tty.String()
		if caret := strings.Contains(got, "\033_Ga=p,"); caret != tc.caret {
			t.Errorf("tt %s: caret shown = %t, want %t", tc.flag, caret, tc.caret)
		}
		if tc.caret && !strings.HasSuffix(got, "\033_Ga=d,d=I,i=7711,q=2\033\\") {
			t.Errorf("tt %s: the terminal got %q, want the caret removed in the end", tc.flag, got)
		}
		if bar := strings.Contains(got, "\033[5 q"); bar != tc.bar {
			t.Errorf("tt %s: bar cursor = %t, want %t", tc.flag, bar, tc.bar)
		}
	}
}

// The duration given to -glide is remembered by the next runs along with the
// theme, until another one is given.
func TestRunRemembersTheGlide(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	for _, tc := range []struct {
		args []string
		want store.Config
	}{
		{nil, store.Config{Theme: "default"}},
		{[]string{"-glide", "150", "-theme", "nord"}, store.Config{Theme: "nord", Glide: 150}},
		{nil, store.Config{Theme: "nord", Glide: 150}},
		{[]string{"-nosmooth"}, store.Config{Theme: "nord", Glide: 150}},
		{[]string{"-notheme"}, store.Config{Theme: "nord", Glide: 150}},
		{[]string{"-glide", "90"}, store.Config{Theme: "nord"}},
	} {
		r := &testRun{home: home}
		done := r.start(t, "hi", append([]string{"-oneshot", "-noreport"}, tc.args...)...)
		sendKeys(t, r.sim, "hi")
		waitExitCode(t, done)

		if got, err := r.store(t).Config(); err != nil || got != tc.want {
			t.Errorf("after tt %s: configuration %+v, %v, want %+v", strings.Join(tc.args, " "), got, err, tc.want)
		}
	}
}

// An outcome which can't be saved ends the session with an error rather than
// a crash, the results typed so far still being printed.
func TestRunReportsSaveErrors(t *testing.T) {
	t.Parallel()

	r, done := startRun(t, "hi", "-noreport", "-csv")

	// A directory can't be replaced by the file of the key statistics.
	if err := os.MkdirAll(filepath.Join(r.home, ".local", "share", "tt", ".keys"), 0700); err != nil {
		t.Fatal(err)
	}

	sendKeys(t, r.sim, "hi")

	if code := waitExitCode(t, done); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	if !strings.HasPrefix(r.stderr.String(), "ERROR: could not save the key statistics: ") {
		t.Errorf("stderr = %q, want the error", r.stderr.String())
	}
	if !strings.HasPrefix(r.stdout.String(), "test,") {
		t.Errorf("stdout = %q, want the result typed", r.stdout.String())
	}
}

func TestRunWithoutHome(t *testing.T) {
	t.Parallel()

	r := newTestRun(t)
	env := r.environment("")
	env.homeDir = func() (string, error) { return "", errors.New("no home") }

	if code := run([]string{"-v"}, env); code != 1 || r.stderr.String() != "ERROR: could not resolve the home directory\n" {
		t.Errorf("run without a home directory = %d, %q, want the error", code, r.stderr.String())
	}
}

func TestRunReportsScreenErrors(t *testing.T) {
	t.Parallel()

	r := newTestRun(t)
	env := r.environment("hi")
	env.newScreen = func(bool) (tcell.Screen, error) { return nil, errors.New("no terminal") }

	if code := run(nil, env); code != 1 || r.stderr.String() != "ERROR: no terminal\n" {
		t.Errorf("run without a screen = %d, %q, want the error", code, r.stderr.String())
	}
}

func TestNewAppWithInvalidTheme(t *testing.T) {
	t.Parallel()

	res, dir := newTestResources(t)
	writeUserResource(t, dir, "themes", "broken", "fgcol: nope")

	_, err := newApp(newSimScreen(t), resolveFlags([]string{"-theme", "broken"}), appDeps{&memStore{}, res, time.Now, keptCursor{}})
	if err == nil || !strings.HasPrefix(err.Error(), "broken theme is invalid: ") {
		t.Errorf("newApp with an invalid theme: %v, want an error", err)
	}
}

func TestProcessEnvironment(t *testing.T) {
	t.Parallel()

	env := processEnvironment()

	if env.stdin != os.Stdin || env.stdout != os.Stdout || env.stderr != os.Stderr || env.getenv == nil || env.homeDir == nil || env.now == nil || env.newScreen == nil {
		t.Errorf("processEnvironment() = %+v", env)
	}
}
