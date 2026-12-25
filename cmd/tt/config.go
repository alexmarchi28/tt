package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/alexmarchi28/tt/internal/stats"
	"github.com/alexmarchi28/tt/internal/store"
)

// withRemembered returns d with the theme and the glide of the cursor
// remembered from the last run, unless they were given.
func withRemembered(d displaySettings, st configStore, res resourceReader) displaySettings {
	if !d.noTheme && !d.themeExplicit {
		if theme := loadRememberedTheme(st, res, d.opaqueBg); theme != "" {
			d.theme = theme
		}
	}
	if !d.glideExplicit {
		d.glide = loadRememberedGlide(st)
	}

	return d
}

// loadRememberedTheme returns the theme selected last, if it is still valid.
func loadRememberedTheme(st configStore, res resourceReader, opaqueBg bool) string {
	cfg, err := st.Config()
	if err != nil {
		return ""
	}

	themeName := strings.TrimSpace(cfg.Theme)
	if themeName == "" {
		return ""
	}

	if _, err := loadTheme(res, themeName, opaqueBg); err != nil {
		return ""
	}

	return themeName
}

// loadRememberedGlide returns the duration given last to -glide, or the default
// one if there is none or it isn't valid.
func loadRememberedGlide(st configStore) time.Duration {
	cfg, err := st.Config()
	if err != nil {
		return defaultGlide
	}

	glide := time.Duration(cfg.Glide) * time.Millisecond
	if !validGlide(glide) {
		return defaultGlide
	}

	return glide
}

// newConfig returns the configuration remembering the given theme and glide of
// the cursor.
func newConfig(theme string, glide time.Duration) store.Config {
	cfg := store.Config{Theme: theme}
	if glide != defaultGlide {
		cfg.Glide = int(glide / time.Millisecond)
	}

	return cfg
}

// configurableFlags are the flags whose default can be set in the
// configuration, by the same name. The others choose what to do in a single
// run, besides -theme and -glide which are remembered, see withRemembered.
var configurableFlags = []string{
	"words", "n", "g", "punct", "numbers", "focus",
	"showwpm", "showaccuracy", "w", "notheme", "notransparent", "blockcursor", "nosmooth", "bold",
	"t", "noskip", "nobackspace", "blind", "pace", "nohighlight", "highlight1", "highlight2",
	"layout",
}

// overruledFlags are the flags whose configured default is dropped when a
// flag they would hinder is given.
var overruledFlags = map[string][]string{
	"n":          {"t"}, //Timed tests have as many words as it takes.
	"g":          {"t"},
	"theme":      {"notheme"},
	"glide":      {"notheme", "blockcursor", "nosmooth"},
	"highlight1": {"nohighlight", "highlight2"},
	"highlight2": {"nohighlight", "highlight1"},
}

// withConfigured returns the options given by args, parsed as opts, with the
// defaults of the configuration: they are taken as flags coming before args.
func withConfigured(opts options, args []string, configured map[string]interface{}) (options, error) {
	defaults, err := configuredFlags(configured)
	if err != nil {
		return options{}, fmt.Errorf("invalid config.json: %v", err)
	}

	for given := range opts.given {
		for _, name := range overruledFlags[given] {
			delete(defaults, name)
		}
	}

	merged, err := parseArgs(append(flagArgs(defaults), args...), io.Discard, io.Discard)
	if err != nil {
		return options{}, err
	}
	merged.given = opts.given

	//The word list of word tests by default, rather than a request for them.
	if !opts.given["words"] {
		merged.defaultWords, merged.wordFile = merged.wordFile, ""
	}

	return merged, nil
}

// configuredFlags returns the values of the flags set in the configuration,
// once checked.
func configuredFlags(configured map[string]interface{}) (map[string]string, error) {
	values := map[string]string{}
	for _, name := range sortedKeys(configured) {
		if !contains(configurableFlags, name) {
			return nil, fmt.Errorf("%s can't be set, use theme, glide or one of: %s", name, strings.Join(configurableFlags, ", "))
		}

		switch v := configured[name].(type) {
		case string:
			values[name] = v
		case bool:
			values[name] = strconv.FormatBool(v)
		case json.Number:
			values[name] = v.String()
		default:
			return nil, fmt.Errorf("%s must be a string, a number, true or false", name)
		}
	}

	o, err := parseArgs(flagArgs(values), io.Discard, io.Discard)
	if err != nil {
		return nil, err
	}
	if err := o.validate(); err != nil {
		return nil, err
	}
	if _, err := stats.KeyboardLayout(o.layout); err != nil {
		return nil, err
	}

	return values, nil
}

// flagArgs returns the command line arguments giving values to flags.
func flagArgs(values map[string]string) []string {
	var args []string
	for _, name := range sortedKeys(values) {
		args = append(args, "-"+name+"="+values[name])
	}

	return args
}
