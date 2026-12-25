package main

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexmarchi28/tt/internal/history"
)

// testOptions are the options configured in the tests below.
var testOptions = map[string]interface{}{
	"words":       "1000it",
	"n":           json.Number("20"),
	"t":           json.Number("30"),
	"showwpm":     true,
	"nohighlight": true,
	"nosmooth":    true,
	"layout":      "it",
	"pace":        "best",
}

// resolveConfigured resolves command line arguments known to be valid with the
// given options configured.
func resolveConfigured(t *testing.T, configured map[string]interface{}, stdinIsTerminal bool, args ...string) settings {
	t.Helper()

	opts, err := withConfigured(parseFlags(args), args, configured)
	if err != nil {
		t.Fatalf("tt %s: %v", strings.Join(args, " "), err)
	}
	s, err := resolve(opts, stdinIsTerminal)
	if err != nil {
		t.Fatalf("tt %s: %v", strings.Join(args, " "), err)
	}

	return s
}

// The configured word list and time limit only apply to the tests made of
// words, and never request a mode.
func TestConfiguredSource(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		args            []string
		stdinIsTerminal bool
		want            history.Kind
	}{
		{nil, true, history.Kind{Mode: "words", Source: "1000it", Seconds: 30}},
		{[]string{"-words", "200en"}, true, history.Kind{Mode: "words", Source: "200en", Seconds: 30}},
		{[]string{"-adaptive"}, true, history.Kind{Mode: "adaptive", Source: "1000it", Seconds: 30, Focus: 40}},
		{[]string{"-mistakes"}, true, history.Kind{Mode: "mistakes", Seconds: 30}},
		{[]string{"-t", "60"}, true, history.Kind{Mode: "words", Source: "1000it", Seconds: 60}},
		{[]string{"-t", "-1"}, true, history.Kind{Mode: "words", Source: "1000it", Words: 20}},
		{[]string{"-n", "10"}, true, history.Kind{Mode: "words", Source: "1000it", Words: 10}},
		{[]string{"-g", "3"}, true, history.Kind{Mode: "words", Source: "1000it", Words: 60}},
		{[]string{"-n", "10", "-t", "15"}, true, history.Kind{Mode: "words", Source: "1000it", Seconds: 15}},
		{[]string{"-quotes", "en"}, true, history.Kind{Mode: "quotes", Source: "en"}},
		{[]string{"-quotes", "en", "-t", "15"}, true, history.Kind{Mode: "quotes", Source: "en", Seconds: 15}},
		{[]string{"book.txt"}, true, history.Kind{Mode: "file", Source: "book.txt"}},
		{nil, false, history.Kind{Mode: "text"}},
	} {
		s := resolveConfigured(t, testOptions, tc.stdinIsTerminal, tc.args...)
		if s.source.kind != tc.want {
			t.Errorf("tt %s: kind %+v, want %+v", strings.Join(tc.args, " "), s.source.kind, tc.want)
		}

		timeout := time.Duration(tc.want.Seconds) * time.Second
		if timeout == 0 {
			timeout = -1
		}
		if s.rules.timeout != timeout {
			t.Errorf("tt %s: time limit %v, want %v", strings.Join(tc.args, " "), s.rules.timeout, timeout)
		}
	}
}

func TestConfiguredDisplay(t *testing.T) {
	t.Parallel()

	s := resolveConfigured(t, testOptions, true)
	if d := s.display; !d.showWpm || d.highlightCurrent || d.highlightNext || d.smoothCursor || s.layout != "it" || s.rules.paceTarget != "best" || s.rules.paceGiven {
		t.Errorf("settings %+v, want the options configured", s)
	}

	// The command line has the last word.
	s = resolveConfigured(t, testOptions, true, "-showwpm=false", "-highlight1", "-glide", "150", "-layout", "de", "-pace", "70")
	if d := s.display; d.showWpm || !d.highlightCurrent || d.highlightNext || !d.smoothCursor || s.layout != "de" || s.rules.paceTarget != "" || s.rules.pace != 70 {
		t.Errorf("settings %+v, want those of the command line", s)
	}

	s = resolveConfigured(t, map[string]interface{}{"notheme": true}, true, "-theme", "nord")
	if s.display.noTheme || s.display.theme != "nord" {
		t.Errorf("display %+v, want the theme given", s.display)
	}
}

func TestInvalidConfiguredOptions(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		value interface{}
		want  string
	}{
		{"wpm", true, "wpm can't be set, use theme, glide or one of: words, "},
		{"quotes", "en", "quotes can't be set, "},
		{"t", json.Number("0"), "-t must be at least 1"},
		{"t", json.Number("1.5"), `invalid value "1.5" for flag -t: `},
		{"t", nil, "t must be a string, a number, true or false"},
		{"words", []interface{}{"a"}, "words must be a string, a number, true or false"},
		{"showwpm", "maybe", `invalid boolean value "maybe" for -showwpm: `},
		{"layout", "nope", "unknown layout nope"},
	} {
		_, err := withConfigured(parseFlags(nil), nil, map[string]interface{}{tc.name: tc.value})
		if err == nil || !strings.HasPrefix(err.Error(), "invalid config.json: "+tc.want) {
			t.Errorf("%s = %v: %v, want an error starting with %q", tc.name, tc.value, err, tc.want)
		}
	}
}

// The names of the tables of the configuration are those of flags.
func TestConfigurableFlagsExist(t *testing.T) {
	t.Parallel()

	fs := flag.NewFlagSet("tt", flag.ContinueOnError)
	defineFlags(fs, &flagValues{})

	names := append([]string{}, configurableFlags...)
	for given, overruled := range overruledFlags {
		names = append(append(names, given), overruled...)
		for _, name := range overruled {
			if !contains(configurableFlags, name) {
				t.Errorf("-%s overrules %s, which can't be configured", given, name)
			}
		}
	}

	for _, name := range names {
		if fs.Lookup(name) == nil {
			t.Errorf("there is no flag -%s", name)
		}
	}
}

func configPathOf(home string) string {
	return filepath.Join(home, ".config", "tt", "config.json")
}

// Tests are typed with the options configured, which are kept when the theme
// is remembered. The configured pacer needs no saved result.
func TestRunWithConfiguredOptions(t *testing.T) {
	t.Parallel()

	r := newTestRun(t)
	writeFile(t, filepath.Join(r.home, ".tt", "words", "mine"), "ab")
	writeFile(t, configPathOf(r.home), `{"words": "mine", "n": 2, "pace": "best"}`)

	env := r.environment("")
	done := make(chan int, 1)
	args := []string{"-oneshot", "-noreport", "-theme", "nord"}
	go func() { done <- run(args, env) }()
	<-r.initialized

	sendKeys(t, r.sim, "ab ab")
	if code := waitExitCode(t, done); code != 0 {
		t.Fatalf("exit code %d, stderr %q", code, r.stderr.String())
	}

	stored, err := r.store(t).Results()
	if want := (history.Kind{Mode: "words", Source: "mine", Words: 2}); err != nil || len(stored) != 1 || stored[0].Kind != want {
		t.Errorf("saved results = %+v, %v, want one of %+v", stored, err, want)
	}

	b, err := os.ReadFile(configPathOf(r.home))
	if want := "{\n  \"n\": 2,\n  \"pace\": \"best\",\n  \"theme\": \"nord\",\n  \"words\": \"mine\"\n}\n"; err != nil || string(b) != want {
		t.Errorf("configuration %q, %v, want %q", b, err, want)
	}
}

func TestCLIConfiguredLayout(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	writeFile(t, configPathOf(home), `{"layout": "it"}`)
	writeFile(t, filepath.Join(home, ".local", "share", "tt", ".keys"), `{"chars":{"a":{"count":20,"errors":0.1,"timed":10,"latency":200}},"bigrams":{}}`)

	if got := runCLI(t, home, nil, "-keys"); got.code != 0 || !strings.Contains(got.stdout, "è") {
		t.Errorf("tt -keys = %+v, want the Italian keyboard configured", got)
	}
	if got := runCLI(t, home, nil, "-keys", "-layout", "us"); got.code != 0 || strings.Contains(got.stdout, "è") {
		t.Errorf("tt -keys -layout us = %+v, want the keyboard given", got)
	}
}

// An invalid configuration is reported rather than ignored, except by the
// commands which don't need it.
func TestCLIInvalidConfiguration(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	writeFile(t, configPathOf(home), `{"t": 30,}`)

	for _, args := range [][]string{nil, {"-keys"}} {
		if got := runCLI(t, home, nil, args...); got.code != 1 || !strings.HasPrefix(got.stderr, "ERROR: could not read the configuration in "+configPathOf(home)+": ") {
			t.Errorf("tt %s = %+v, want an error", strings.Join(args, " "), got)
		}
	}
	for _, args := range [][]string{{"-v"}, {"-stats"}, {"-list", "words"}, {"-export", "results"}} {
		if got := runCLI(t, home, nil, args...); got.code != 0 {
			t.Errorf("tt %s = %+v, want it to work", strings.Join(args, " "), got)
		}
	}
}
