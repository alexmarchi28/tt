package main

import (
	"strings"
	"time"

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
