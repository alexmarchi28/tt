package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// completionScript returns the script of tt -completion shell.
func completionScript(t *testing.T, shell string) string {
	t.Helper()

	got := runCLI(t, t.TempDir(), nil, "-completion", shell)
	if got.code != 0 || got.stderr != "" {
		t.Fatalf("tt -completion %s = %+v", shell, got)
	}

	return got.stdout
}

func TestCompletedFlags(t *testing.T) {
	t.Parallel()

	flags := map[string]completedFlag{}
	for _, f := range completedFlags() {
		if f.description == "" || strings.Contains(f.description, "\n") {
			t.Errorf("-%s described as %q, want a line", f.name, f.description)
		}
		if f.arg == "" && (len(f.values) > 0 || f.resources != "") {
			t.Errorf("-%s has values but no argument", f.name)
		}
		flags[f.name] = f
	}

	for _, want := range []completedFlag{
		{name: "punct", description: "Turn the words into sentences with capital letters and punctuation"},
		{name: "n", description: "Sets the number of words which constitute a group", arg: "GROUPSZ"},
		{name: "w", description: "The maximum line length in characters", arg: "VALUE"},
		{name: "theme", description: "The theme to use", arg: "THEMEFILE", resources: "themes"},
		{name: "export", description: "Print the saved results or mistakes as CSV, or as JSON with -json", arg: "DATA", values: []string{"mistakes", "results"}},
	} {
		if got := flags[want.name]; !reflect.DeepEqual(got, want) {
			t.Errorf("-%s = %+v, want %+v", want.name, got, want)
		}
	}
}

// Every flag is completed by every shell.
func TestCompletionScripts(t *testing.T) {
	t.Parallel()

	before := map[string][]string{"bash": {"\n-", "'-"}, "fish": {"complete -c tt -o "}, "zsh": {"\n        '-"}}
	after := map[string]string{"bash": "\n", "fish": " -d '", "zsh": "["}

	for shell := range completions {
		script := completionScript(t, shell)
		for _, f := range completedFlags() {
			end := after[shell]
			if shell == "zsh" && f.arg != "" {
				end = "=["
			}

			found := false
			for _, start := range before[shell] {
				found = found || strings.Contains(script, start+f.name+end)
			}
			if !found {
				t.Errorf("%s does not complete -%s", shell, f.name)
			}
		}
	}
}

func TestCLICompletionOfUnknownShell(t *testing.T) {
	t.Parallel()

	want := cliResult{"", "ERROR: unknown shell csh, use one of: bash, fish, zsh\n", 1}
	if got := runCLI(t, t.TempDir(), nil, "-completion", "csh"); got != want {
		t.Errorf("tt -completion csh = %+v, want %+v", got, want)
	}
}

// The shells installed accept their script.
func TestCompletionSyntax(t *testing.T) {
	t.Parallel()

	for shell := range completions {
		path, err := exec.LookPath(shell)
		if err != nil || runtime.GOOS == "windows" {
			t.Logf("%s is not tested", shell)
			continue
		}

		script := filepath.Join(t.TempDir(), "script")
		writeFile(t, script, completionScript(t, shell))
		if out, err := exec.Command(path, "-n", script).CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", shell, err, out)
		}
	}
}

// bash proposes the flags, and the values of the one before the cursor.
func TestBashCompletion(t *testing.T) {
	t.Parallel()

	bash, err := exec.LookPath("bash")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("bash is not installed")
	}

	// tt lists odd names, which must be neither expanded nor run.
	dir := t.TempDir()
	stub := filepath.Join(dir, "tt")
	writeFile(t, stub, "#!/bin/sh\n[ \"$1\" = -list ] && printf '%s\\n' \"$2-one\" \"$2-two\" 'my theme' '$(touch run)' '*'\n")
	if err := os.Chmod(stub, 0700); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "script")
	writeFile(t, script, completionScript(t, "bash"))

	for _, tc := range []struct {
		words []string // The last one is being completed.
		want  []string
	}{
		{[]string{"tt", "-show"}, []string{"-showwpm", "-showaccuracy"}},
		{[]string{"tt", "-punct", "-high"}, []string{"-highlight1", "-highlight2"}},
		{[]string{"tt", "-theme", "themes"}, []string{"themes-one", "themes-two"}},
		{[]string{"tt", "-words", "words-t"}, []string{"words-two"}},
		{[]string{"tt", "-theme", ""}, []string{"themes-one", "themes-two", `my\ theme`, `\$\(touch\ run\)`, `\*`}},
		{[]string{"tt", "-theme", "=", "themes-o"}, []string{"themes-one"}},
		{[]string{"tt", "-theme=themes-o"}, []string{"themes-one"}},
		{[]string{"tt", "-layout", "="}, []string{"colemak", "colemak-dh", "de", "dvorak", "es", "fr", "it", "uk", "us", "workman"}},
		{[]string{"tt", "-export", "r"}, []string{"results"}},
		{[]string{"tt", "-n", "1"}, nil},
		{[]string{"tt", "book"}, nil},
	} {
		cmd := exec.Command(bash, append([]string{"--norc", "-c",
			`source "$1"; shift; COMP_WORDS=("$@"); COMP_CWORD=$(($# - 1)); _tt; for r in "${COMPREPLY[@]}"; do printf '%s\n' "$r"; done`,
			"bash", script}, tc.words...)...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")}

		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil || stderr.Len() > 0 {
			t.Fatalf("%q: %v\n%s", tc.words, err, stderr.String())
		}

		var got []string
		if len(out) > 0 {
			got = strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: %q proposed, want %q", tc.words, got, tc.want)
		}
	}

	if _, err := os.Stat(filepath.Join(dir, "run")); err == nil {
		t.Error("the name of a theme was run")
	}
}
