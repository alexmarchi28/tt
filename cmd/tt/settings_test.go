package main

import (
	"strings"
	"testing"
	"time"

	"github.com/alexmarchi28/tt/internal/history"
	"github.com/alexmarchi28/tt/internal/textgen"
)

// resolveFlags resolves command line arguments known to be valid, stdin
// being a terminal.
func resolveFlags(args []string) settings {
	s, err := resolve(parseFlags(args), true)
	if err != nil {
		panic(err)
	}

	return s
}

// The mode of the tests is resolved once, explicit modes taking precedence
// over the text piped to stdin.
func TestResolveMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		args            []string
		stdinIsTerminal bool
		kind            history.Kind
		path            string
	}{
		{"default", nil, true, history.Kind{Mode: "words", Source: "1000en", Words: 50}, "1000en"},
		{"word list", []string{"-words", "dir/200en"}, true, history.Kind{Mode: "words", Source: "200en", Words: 50}, "dir/200en"},
		{"quotes", []string{"-quotes", "en"}, true, history.Kind{Mode: "quotes", Source: "en"}, "en"},
		{"mistakes", []string{"-mistakes"}, true, history.Kind{Mode: "mistakes", Words: 50}, ""},
		{"adaptive", []string{"-adaptive"}, true, history.Kind{Mode: "adaptive", Source: "1000en", Words: 50, Focus: 40}, "1000en"},
		{"adaptive word list", []string{"-adaptive", "-words", "200en"}, true, history.Kind{Mode: "adaptive", Source: "200en", Words: 50, Focus: 40}, "200en"},
		{"file", []string{"dir/book.txt"}, true, history.Kind{Mode: "file", Source: "book.txt"}, "dir/book.txt"},
		{"stdin", nil, false, history.Kind{Mode: "text"}, ""},
		{"file over stdin", []string{"book.txt"}, false, history.Kind{Mode: "file", Source: "book.txt"}, "book.txt"},
		{"quotes over stdin", []string{"-quotes", "en"}, false, history.Kind{Mode: "quotes", Source: "en"}, "en"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, err := resolve(parseFlags(tc.args), tc.stdinIsTerminal)
			if err != nil {
				t.Fatal(err)
			}
			if s.source.kind != tc.kind || s.source.path != tc.path {
				t.Errorf("source = %+v, want kind %+v and path %q", s.source, tc.kind, tc.path)
			}
			if s.command != nil {
				t.Errorf("command -%s, want typing tests", s.command.flag)
			}
		})
	}
}

// Tests have no time limit unless one is given, those made of words having 50
// of them by default.
func TestResolveTimeLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		args            []string
		stdinIsTerminal bool
		timeout         time.Duration
		words           int // Of the kind of test.
	}{
		{nil, true, -1, 50},
		{[]string{"-words", "200en", "-punct", "-numbers"}, true, -1, 50},
		{[]string{"-mistakes"}, true, -1, 50},
		{[]string{"-adaptive", "-focus", "70"}, true, -1, 50},
		{[]string{"-words", "200en"}, false, -1, 50},
		{[]string{"-n", "50"}, true, -1, 50},
		{[]string{"-g", "2"}, true, -1, 100},
		{[]string{"-adaptive", "-n", "20"}, true, -1, 20},
		{[]string{"-t", "-1"}, true, -1, 50},
		{[]string{"-t", "60"}, true, time.Minute, 0},
		{[]string{"-t", "60", "-n", "10"}, true, time.Minute, 0},
		{[]string{"-quotes", "en"}, true, -1, 0},
		{[]string{"-quotes", "en", "-t", "60"}, true, time.Minute, 0},
		{[]string{"book.txt"}, true, -1, 0},
		{nil, false, -1, 0},
	}

	for _, tc := range tests {
		s, err := resolve(parseFlags(tc.args), tc.stdinIsTerminal)
		if err != nil {
			t.Fatal(err)
		}

		seconds, minChars := 0, 0
		if tc.timeout != -1 {
			seconds, minChars = int(tc.timeout/time.Second), int(tc.timeout.Minutes()*fastestCpm)
		}
		if s.rules.timeout != tc.timeout || s.source.kind.Seconds != seconds || s.source.words.MinChars != minChars || s.source.kind.Words != tc.words {
			t.Errorf("tt %s: timeout %v, source %+v, want a time limit of %v and %d words", strings.Join(tc.args, " "), s.rules.timeout, s.source, tc.timeout, tc.words)
		}

		//Only the words lasting until the time limit scroll.
		if scrolls := s.display.maxLines > 0; scrolls != (tc.timeout != -1 && s.source.kind.MadeOfWords()) {
			t.Errorf("tt %s: at most %d lines shown", strings.Join(tc.args, " "), s.display.maxLines)
		}
	}
}

// Options which would be silently ignored are rejected.
func TestResolveRejectsConflicts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		args []string
		want string
	}{
		{[]string{"-adaptive", "-quotes", "en"}, "-adaptive and -quotes can't be used together"},
		{[]string{"-adaptive", "-mistakes"}, "-adaptive and -mistakes can't be used together"},
		{[]string{"-words", "200en", "-quotes", "en"}, "-words and -quotes can't be used together"},
		{[]string{"-words", "200en", "-mistakes"}, "-words and -mistakes can't be used together"},
		{[]string{"-quotes", "en", "-mistakes"}, "-quotes and -mistakes can't be used together"},
		{[]string{"-mistakes", "book.txt"}, "-mistakes and FILE can't be used together"},
		{[]string{"-adaptive", "book.txt"}, "-adaptive and FILE can't be used together"},
		{[]string{"a.txt", "b.txt"}, "only one FILE can be typed at a time"},
		{[]string{"-focus", "70"}, "-focus only applies to -adaptive"},
		{[]string{"-glide", "150", "-nosmooth"}, "-glide and -nosmooth can't be used together"},
		{[]string{"-glide", "150", "-blockcursor"}, "-glide and -blockcursor can't be used together"},
		{[]string{"-glide", "150", "-notheme"}, "-glide and -notheme can't be used together"},
		{[]string{"-stats", "-keys"}, "-stats and -keys can't be used together"},
		{[]string{"-list", "themes", "-export", "results"}, "-list and -export can't be used together"},
		{[]string{"-list", "colours"}, "unknown resource type colours, use one of: quotes, themes, words"},
		{[]string{"-layout", "nope"}, "unknown layout nope, use one of: "},
		{[]string{"-csv", "-json"}, "-csv and -json can't be used together"},
	}

	for _, tc := range tests {
		if _, err := resolve(parseFlags(tc.args), true); err == nil || !strings.HasPrefix(err.Error(), tc.want) {
			t.Errorf("tt %s: error %v, want %q", strings.Join(tc.args, " "), err, tc.want)
		}
	}
}

func TestResolveAcceptsValidOptions(t *testing.T) {
	t.Parallel()

	valid := [][]string{
		nil,
		{"-n", "1", "-g", "1", "-w", "1", "-t", "1", "-pace", "0"},
		{"-t", "-1"},
		{"-pace", "best"},
		{"-pace", "avg"},
		{"-adaptive", "-focus", "0"},
		{"-adaptive", "-focus", "100"},
		{"-glide", "1"},
		{"-glide", "1000"},
		{"-list", "words"},
		{"-keys", "-layout", "it"},
		{"-export", "results", "-json"},
	}

	for _, args := range valid {
		if _, err := resolve(parseFlags(args), true); err != nil {
			t.Errorf("%q: unexpected error %v", args, err)
		}
	}
}

func TestResolveCommand(t *testing.T) {
	t.Parallel()

	tests := map[string][]string{
		"list":       {"-list", "themes"},
		"v":          {"-v"},
		"stats":      {"-stats"},
		"keys":       {"-keys"},
		"export":     {"-export", "results"},
		"completion": {"-completion", "bash"},
	}

	for flag, args := range tests {
		if s := resolveFlags(args); s.command == nil || s.command.flag != flag {
			t.Errorf("tt %s: command %+v, want -%s", strings.Join(args, " "), s.command, flag)
		}
	}
}

// Each component gets the group of settings it concerns.
func TestResolveGroups(t *testing.T) {
	t.Parallel()

	s := resolveFlags([]string{
		"-theme", "nord", "-notransparent", "-bold", "-highlight1", "-blockcursor", "-showwpm", "-showaccuracy", "-w", "60",
		"-t", "30", "-noskip", "-nobackspace", "-blind", "-pace", "best",
		"-noreport", "-oneshot", "-csv",
		"-n", "5", "-g", "2", "-punct", "-numbers",
	})

	wantDisplay := displaySettings{
		theme: "nord", themeExplicit: true, opaqueBg: true, bold: true,
		highlightCurrent: true, blockCursor: true, showWpm: true, showAccuracy: true,
		glide: defaultGlide, maxLineLen: 60, maxLines: scrolledLines, smoothScroll: true, reflow: true,
	}
	if s.display != wantDisplay {
		t.Errorf("display = %+v, want %+v", s.display, wantDisplay)
	}

	wantRules := ruleSettings{timeout: 30 * time.Second, noSkip: true, noBackspace: true, blind: true, paceTarget: "best", paceGiven: true}
	if s.rules != wantRules {
		t.Errorf("rules = %+v, want %+v", s.rules, wantRules)
	}

	if want := (outputSettings{noReport: true, oneShot: true, format: "csv"}); s.output != want {
		t.Errorf("output = %+v, want %+v", s.output, want)
	}

	wantWords := textgen.WordOptions{N: 5, G: 2, Punctuation: true, Numbers: true, MinChars: 30 * fastestCpm / 60}
	if s.source.words != wantWords {
		t.Errorf("words = %+v, want %+v", s.source.words, wantWords)
	}

	if d := resolveFlags(nil).display; d.theme != "default" || d.themeExplicit || !d.highlightCurrent || !d.highlightNext || !d.smoothCursor {
		t.Errorf("default display = %+v, want the implicit default theme, both highlights and the smooth cursor", d)
	}
	if d := resolveFlags([]string{"-nohighlight", "-raw"}).display; d.highlightCurrent || d.highlightNext || d.reflow {
		t.Errorf("display = %+v, want no highlight and no reflow", d)
	}
	for _, flag := range []string{"-nosmooth", "-notheme"} {
		if d := resolveFlags([]string{flag}).display; d.smoothScroll || d.smoothCursor {
			t.Errorf("display with %s = %+v, want nothing smooth", flag, d)
		}
	}
	if d := resolveFlags([]string{"-glide", "150"}).display; d.glide != 150*time.Millisecond || !d.glideExplicit {
		t.Errorf("display = %+v, want an explicit glide of 150 ms", d)
	}
	if r := resolveFlags([]string{"-pace", "70"}).rules; r.pace != 70 || r.paceTarget != "" {
		t.Errorf("rules = %+v, want a pace of 70 wpm", r)
	}
}
