
https://github.com/user-attachments/assets/f8582968-4dd2-4ee1-930c-8107469b3cfd

# What

A terminal based typing test, to measure and improve your typing speed.

tt was originally written by Aetnaeus ([lemnos/tt](https://github.com/lemnos/tt)).

# Installation

Binaries for Linux, macOS and Windows are attached to the [latest release](https://github.com/alexmarchi28/tt/releases/latest),
along with the man page.

## Linux

```
sudo curl -L https://github.com/alexmarchi28/tt/releases/latest/download/tt-linux-amd64 -o /usr/local/bin/tt && sudo chmod +x /usr/local/bin/tt
sudo curl -L https://github.com/alexmarchi28/tt/releases/latest/download/tt.1.gz -o /usr/share/man/man1/tt.1.gz
```

On ARM machines (e.g. a Raspberry Pi) use `tt-linux-arm64` or `tt-linux-arm`.

## macOS

```
mkdir -p /usr/local/bin /usr/local/share/man/man1 # Usually created by brew

sudo curl -L https://github.com/alexmarchi28/tt/releases/latest/download/tt-darwin-arm64 -o /usr/local/bin/tt && sudo chmod +x /usr/local/bin/tt
sudo curl -L https://github.com/alexmarchi28/tt/releases/latest/download/tt.1.gz -o /usr/local/share/man/man1/tt.1.gz
```

On Intel Macs use `tt-darwin-amd64`.

## Uninstall

```
sudo rm /usr/local/bin/tt /usr/share/man/man1/tt.1.gz
```

The man page is in `/usr/local/share/man/man1` on macOS.

## With Go

```
go install github.com/alexmarchi28/tt/cmd/tt@latest
```

## From source

tt needs Go 1.20 or later.

```
# debian dependencies
sudo apt install golang

# clone and make
git clone https://github.com/alexmarchi28/tt
cd tt
make && sudo make install
```

Best served on a terminal with truecolor and cursor shape support (e.g kitty, iterm).
On the ones supporting the kitty graphics protocol (e.g. Ghostty, kitty) the
cursor glides between the characters, see `-glide` and `-nosmooth`. On Windows
use [noctty](https://github.com/amanthanvi/winghostty), since Windows Terminal
doesn't support it.

# Usage

By default 50 words from the top 1000 words in the English language are used to
constitute the test. Custom text can be supplied by piping arbitrary text to the
program. Each paragraph in the input is shown as a separate segment of the text.
At the end of each test a report shows your speed, accuracy, consistency and
mistakes, a chart of your speed over the test, and whether you set a new
personal best for that kind of test: the same word list, quote file or file,
with the same time limit, number of words, punctuation and numbers.
See `man tt` or `man.md` for a complete description and a comprehensive set of
options.

## Keys

- `?` shows or hides the keyboard shortcuts help.
- Pressing `escape` at any point starts a new test, with new words or another
  quote. Files and piped text are typed again from the start.
- `C-c` exits the test.
- `C-l` redraws the terminal.
- `C-backspace`, `Alt-backspace`, or `C-w` delete the previous word when backspace is enabled.
- `right` moves to the next test.
- `left` moves to the previous test.
- `C-n` switches to the next theme and briefly shows its name.
- `C-p` switches to the previous theme and briefly shows its name.

In the report at the end of a test, `enter` (or `escape`) moves on to the next
test, `r` starts the same test again and `C-c` exits.

## Examples

 - `tt -quotes en` Starts quote mode with the builtin quote list 'en' ('it' for Italian literature).
 - `tt -words 1000it` Draws the words from 1000 common Italian words, see `tt -list words` for the other languages.
 - `tt -mistakes` Practices the words you recently mistyped, the most frequent ones more often.
 - `tt -adaptive` Practices the words containing the pairs of letters you miss or type slowly (`-focus 70 -n 20` for a short drill on them).
 - `tt -n 10 -g 5` produces a test consisting of 50 randomly drawn words in 5 groups of 10 words each.
 - `tt -punct -numbers` adds capital letters, punctuation and numbers to the words.
 - `tt -t 10` starts a timed test lasting 10 seconds.
 - `tt -pace 70` shows a pacer typing at 70 wpm to keep up with.
 - `tt -t 30 -pace best` races a pacer at your personal best on 30 second tests (`-pace avg` for your recent average).
 - `tt -theme gruvbox` Starts tt with the gruvbox theme.
 - `tt -keys -layout it` Shows on an Italian keyboard which keys you miss most and type slowest.
 - `tt -export results > results.csv` Exports all your saved results, e.g. to a spreadsheet (`tt -export mistakes` for the mistakes, `-json` for JSON).
 - `tt -stats` Prints your personal best, average WPM and accuracy over time, weekly trend, a chart of your daily progress, results by kind of test and most mistyped words.
 - `tt -stats -words 1000it -t 30 -since 90` Only shows the tests of 30 seconds with these words of the last 90 days.

`tt` is designed to be easily scriptable and integrate nicely with
other *nix tools. With a little shell scripting most features the user can
conceive of should be possible to implement. Below are some simple examples of
what can be achieved.

 - `shuf -n 40 /usr/share/dict/words|tt`  Produces a test consisting of 40 random words drawn from your system's dictionary.
 - `curl http://api.quotable.io/random|jq '[.text=.content|.attribution=.author]'|tt -quotes -` Produces a test consisting of a random quote.
 - `alias ttd='tt -csv >> ~/wpm.csv'` Creates an alias called ttd which keeps a log of progress in your home directory`.

The default behaviour is equivalent to `tt -n 50`.

See `-help` for an exhaustive list of options.

## Configuration

Custom themes and word lists can be defined in `~/.tt/themes` and `~/.tt/words`
and used in conjunction with the `-theme` and `-words` flags. A list of
preloaded themes and word lists can be found in `words/` and `themes/` and are
accessible by default using the respective flags.

The defaults of most options can be set in `~/.config/tt/config.json`, by the
name of their flag, and are overridden by the command line (e.g.
`-showwpm=false`, or `-t -1` for no time limit):

```json
{
  "words": "1000it",
  "t": 30,
  "showwpm": true,
  "layout": "it"
}
```

The time limit only applies to the tests made of words, not to quotes, files or
piped text. See `man tt` for the options which can be set.

When no `-theme` flag is supplied, tt reuses the last selected theme saved in
the same file. The same goes for `-glide`, e.g. `tt -glide 150` for
a slower cursor from now on.

Completed tests are saved automatically, and `tt -stats` reads the saved
history to show your progress.

## Shell completion

The options, and values such as the names of the themes and word lists, are
completed by bash, zsh and fish once this is added to their configuration:

```
eval "$(tt -completion bash)"  # ~/.bashrc
source <(tt -completion zsh)   # ~/.zshrc, after compinit
tt -completion fish | source   # ~/.config/fish/config.fish
```

# Development

The program lives in `cmd/tt`, while `embed.go` at the root embeds the builtin
themes, word lists and quotes into the binary. The parts independent of the
command live in `internal/`, whose packages never import the screen or the
command (checked by `internal/boundaries_test.go`):

| Package | Contents |
|---|---|
| `internal/typing` | The typing logic: what was typed, keystrokes, mistakes |
| `internal/keystats` | Statistics about each key and pair of keys, weak pairs |
| `internal/resource` | Builtin or user themes, word lists and quotes |
| `internal/textgen` | The texts of the tests: words, quotes, files, stdin, mistakes, `-adaptive` |
| `internal/history` | The kinds of tests and their saved results |
| `internal/store` | The data saved as JSON files: results, mistakes, key statistics, settings |
| `internal/stats` | The statistics of `-stats`, `-keys` and `-pace` |

In `cmd/tt`:

| File | Contents |
|---|---|
| `tt.go` | `main`, `run` and the commands (`-list`, `-stats`, `-keys`, ...) |
| `flags.go`, `options.go`, `settings.go` | The flags and the usage generated from them, the options parsed and the settings resolved from them |
| `app.go`, `history.go` | The sequence of tests: navigation, reports, saving the results |
| `typer.go`, `session.go` | A test on the screen: event loop, keys, timer |
| `view.go` | Drawing a test: text, styles, live statistics, help |
| `caret.go` | The cursor gliding between the characters |
| `terminal.go`, `terminal_*.go` | What the screen can't do with the terminal: graphics support, size of the cells |
| `keymap.go` | The keys and the help generated from them |
| `source.go` | The source of the tests chosen by the settings |
| `config.go` | The options configured and the ones remembered |
| `store.go` | What the app needs of the saved data |
| `stats.go` | Printing `-stats` and `-keys` |
| `export.go` | `-export` |
| `completion.go` | The scripts of `-completion`, generated from the flags |
| `report.go` | The report and the `-json`/`-csv` output |
| `theme.go`, `resources.go` | Themes and resources |
| `util.go` | Text wrapping and drawing helpers |

Run the tests with `go test ./...`. They never touch your own data: the app
works with an injected store, in memory or in a temporary directory,
command line tests call `run` with a temporary home, and screen tests use the
simulation screen of tcell with a clock they control. Every test calls
`t.Parallel()` (checked by `parallel_test.go`), so a test relying on shared
state shows up as a race under `go test -race ./...`.

Pushing a tag such as `v1.1.0` publishes the release of that version with the
binaries of every platform, the man page and their checksums (see `make rel`).
Its notes are taken from the `# 1.1.0:` section of `CHANGELOG.md`, so write it
before tagging. The release of an earlier tag can be published by running the
Release workflow by hand from the Actions tab.
