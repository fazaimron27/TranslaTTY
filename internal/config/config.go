// Package config parses and validates TranslaTTY's config.env file.
//
// The parser mirrors FluenTUI's FluenTUI.Config module: an env-style file of
// key = value lines that may carry quotes and inline comments, a required
// DeepL API key, and validated tier, language, and formality settings.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"unicode"

	"github.com/fazaimron27/TranslaTTY/internal/languages"
	"github.com/fazaimron27/TranslaTTY/internal/paths"
)

// Tier is the DeepL API plan a configuration selects.
type Tier int

const (
	// TierFree is the free DeepL API plan.
	TierFree Tier = iota
	// TierPro is the Pro DeepL API plan.
	TierPro
)

// Accepted formality values for translations.
const (
	// FormalityDefault lets DeepL choose the formality.
	FormalityDefault = "default"
	// FormalityFormal requests formal phrasing.
	FormalityFormal = "formal"
	// FormalityInformal requests informal phrasing.
	FormalityInformal = "informal"
)

// Config is a validated TranslaTTY configuration.
type Config struct {
	// DeepLAPIKey is the required DeepL API key.
	DeepLAPIKey string
	// Tier is the DeepL API plan.
	Tier Tier
	// DefaultSource is the default source language code, either "auto" or a
	// catalog language.
	DefaultSource string
	// DefaultTarget is the default target language code.
	DefaultTarget string
	// Formality is one of the Formality* constants.
	Formality string
}

// MissingConfigError reports that the config file does not exist.
type MissingConfigError struct {
	// Path is the config file that could not be found.
	Path string
}

func (e *MissingConfigError) Error() string {
	return formatMissingConfig(e.Path)
}

// ReadError reports that the config file exists but could not be read.
type ReadError struct {
	// Path is the config file that could not be read.
	Path string
	// Err is the underlying filesystem error.
	Err error
}

func (e *ReadError) Error() string { return formatReadError(e.Path, e.Err) }

// Unwrap exposes the underlying filesystem error to errors.Is/As.
func (e *ReadError) Unwrap() error { return e.Err }

// ConfigDirError reports that the config directory could not be created.
type ConfigDirError struct {
	// Path is the config directory that could not be created.
	Path string
	// Err is the underlying error from creating the directory.
	Err error
}

func (e *ConfigDirError) Error() string { return formatConfigDirError(e.Path, e.Err) }

// Unwrap exposes the underlying error to errors.Is/As.
func (e *ConfigDirError) Unwrap() error { return e.Err }

// UnknownKeyError reports a config key the parser does not recognise.
type UnknownKeyError struct {
	// Line is the 1-based line number of the offending entry.
	Line int
	// Key is the unknown key.
	Key string
}

func (e *UnknownKeyError) Error() string { return formatUnknownKey(e.Line, e.Key) }

// DuplicateKeyError reports a config key that appears more than once.
type DuplicateKeyError struct {
	// Line is the 1-based line number of the duplicate entry.
	Line int
	// Key is the duplicated key.
	Key string
}

func (e *DuplicateKeyError) Error() string { return formatDuplicateKey(e.Line, e.Key) }

// InvalidLineError reports a line that is not a key = value entry.
type InvalidLineError struct {
	// Line is the 1-based line number of the offending line.
	Line int
	// Reason describes what is wrong with the line.
	Reason string
}

func (e *InvalidLineError) Error() string { return formatInvalidLine(e.Line, e.Reason) }

// MissingKeyError reports a required key that the config never sets.
type MissingKeyError struct {
	// Key is the missing required key.
	Key string
}

func (e *MissingKeyError) Error() string { return formatMissingKey(e.Key) }

// InvalidValueError reports a value that the key does not accept.
type InvalidValueError struct {
	// Line is the 1-based line number of the entry, or 0 when the value is
	// rejected after the whole file has been parsed.
	Line int
	// Key is the key whose value is invalid.
	Key string
	// Value is the rejected value.
	Value string
}

func (e *InvalidValueError) Error() string { return formatInvalidValue(e.Line, e.Key, e.Value) }

// Load reads and validates the config file from the XDG-aware location.
//
// It ensures the config directory exists first, then parses paths.ConfigFile.
// The returned error is one of *MissingConfigError, *ReadError,
// *ConfigDirError, or whatever Parse reports.
func Load() (*Config, error) {
	if err := paths.EnsureConfigDir(); err != nil {
		dir, dirErr := paths.ConfigDir()
		if dirErr != nil {
			dir = ""
		}
		return nil, &ConfigDirError{Path: dir, Err: err}
	}

	path, err := paths.ConfigFile()
	if err != nil {
		return nil, err
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, &MissingConfigError{Path: path}
		}
		return nil, &ReadError{Path: path, Err: err}
	}

	return Parse(string(contents))
}

// Parse validates the contents of a config.env file.
//
// Blank lines and #-comment lines are skipped. Every other line must be a
// key = value entry; values may be quoted with " or ' and may carry an inline
// # comment. Unknown keys, duplicate keys, and invalid values are rejected
// with errors that carry the offending line number.
func Parse(contents string) (*Config, error) {
	cfg := &Config{
		Tier:          TierFree,
		DefaultSource: "auto",
		DefaultTarget: "EN",
		Formality:     FormalityDefault,
	}

	seen := make(map[string]bool)
	for i, line := range strings.Split(contents, "\n") {
		lineNo := i + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		key, rawValue, ok := strings.Cut(trimmed, "=")
		if !ok {
			return nil, &InvalidLineError{Line: lineNo, Reason: "expected key = value"}
		}
		key = strings.TrimSpace(key)

		value, err := parseValue(strings.TrimSpace(rawValue))
		if err != nil {
			return nil, &InvalidLineError{Line: lineNo, Reason: err.Error()}
		}

		if !supportedKey(key) {
			return nil, &UnknownKeyError{Line: lineNo, Key: key}
		}
		if seen[key] {
			return nil, &DuplicateKeyError{Line: lineNo, Key: key}
		}
		if err := cfg.apply(key, value, lineNo); err != nil {
			return nil, err
		}
		seen[key] = true
	}

	return cfg, validate(cfg)
}

// InsecurePermissions reports whether path grants group or other permissions,
// which matters because the config file holds the DeepL API key.
func InsecurePermissions(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return info.Mode().Perm()&0o077 != 0, nil
}

// FormatError converts typed config errors into friendly, single-line
// messages suitable for a TUI status area. Unknown errors fall back to their
// Error string.
func FormatError(err error) string {
	if err == nil {
		return ""
	}

	var (
		mce *MissingConfigError
		re  *ReadError
		cde *ConfigDirError
		uke *UnknownKeyError
		dke *DuplicateKeyError
		ile *InvalidLineError
		mke *MissingKeyError
		ive *InvalidValueError
	)
	switch {
	case errors.As(err, &mce):
		return formatMissingConfig(mce.Path)
	case errors.As(err, &re):
		return formatReadError(re.Path, re.Err)
	case errors.As(err, &cde):
		return formatConfigDirError(cde.Path, cde.Err)
	case errors.As(err, &uke):
		return formatUnknownKey(uke.Line, uke.Key)
	case errors.As(err, &dke):
		return formatDuplicateKey(dke.Line, dke.Key)
	case errors.As(err, &ile):
		return formatInvalidLine(ile.Line, ile.Reason)
	case errors.As(err, &mke):
		return formatMissingKey(mke.Key)
	case errors.As(err, &ive):
		return formatInvalidValue(ive.Line, ive.Key, ive.Value)
	}
	return err.Error()
}

// apply stores a validated entry onto the config.
func (c *Config) apply(key, value string, line int) error {
	switch key {
	case "deepl_api_key":
		if value == "" || strings.IndexFunc(value, unicode.IsSpace) >= 0 {
			return &InvalidValueError{Line: line, Key: key, Value: value}
		}
		c.DeepLAPIKey = value
	case "api_tier":
		switch value {
		case "free":
			c.Tier = TierFree
		case "pro":
			c.Tier = TierPro
		default:
			return &InvalidValueError{Line: line, Key: key, Value: value}
		}
	case "default_source":
		if value == "" {
			return &InvalidValueError{Line: line, Key: key, Value: value}
		}
		if value == "auto" {
			c.DefaultSource = "auto"
		} else {
			c.DefaultSource = strings.ToUpper(value)
		}
	case "default_target":
		if value == "" {
			return &InvalidValueError{Line: line, Key: key, Value: value}
		}
		c.DefaultTarget = strings.ToUpper(value)
	case "formality":
		switch value {
		case FormalityDefault, FormalityFormal, FormalityInformal:
			c.Formality = value
		default:
			return &InvalidValueError{Line: line, Key: key, Value: value}
		}
	}
	return nil
}

// validate checks the required key and the language codes once the whole
// file has been parsed.
func validate(cfg *Config) error {
	if cfg.DeepLAPIKey == "" {
		return &MissingKeyError{Key: "deepl_api_key"}
	}
	if !languages.ValidSource(cfg.DefaultSource) {
		return &InvalidValueError{Key: "default_source", Value: cfg.DefaultSource}
	}
	if !languages.ValidTarget(cfg.DefaultTarget) {
		return &InvalidValueError{Key: "default_target", Value: cfg.DefaultTarget}
	}
	return nil
}

// supportedKey reports whether key is one of the recognised config keys.
func supportedKey(key string) bool {
	switch key {
	case "deepl_api_key", "api_tier", "default_source", "default_target", "formality":
		return true
	}
	return false
}

// parseValue strips surrounding quotes or an inline # comment from a raw
// value and returns the trimmed result.
func parseValue(raw string) (string, error) {
	if raw != "" && (raw[0] == '"' || raw[0] == '\'') {
		quote := raw[0]
		end := strings.IndexByte(raw[1:], quote)
		if end < 0 {
			return "", errors.New("unterminated quoted value")
		}
		value := raw[1 : 1+end]
		trailing := strings.TrimSpace(raw[2+end:])
		if trailing != "" && !strings.HasPrefix(trailing, "#") {
			return "", errors.New("unexpected content after quoted value")
		}
		return value, nil
	}

	// Unquoted: drop a trailing " # comment" (whitespace required before #,
	// mirroring FluenTUI's /\s+#.*$/ replacement) and trim.
	if i := strings.IndexByte(raw, '#'); i > 0 && isSpaceByte(raw[i-1]) {
		raw = strings.TrimRight(raw[:i], " \t")
	}
	return strings.TrimSpace(raw), nil
}

// isSpaceByte reports whether b is horizontal whitespace.
func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\t'
}

// Friendly message builders shared by the error types and FormatError.
func formatMissingConfig(path string) string {
	return fmt.Sprintf("missing config file: %s", path)
}

func formatReadError(path string, err error) string {
	return fmt.Sprintf("unable to read config file %s: %v", path, err)
}

func formatConfigDirError(path string, err error) string {
	return fmt.Sprintf("unable to create config directory %s: %v", path, err)
}

func formatUnknownKey(line int, key string) string {
	return fmt.Sprintf("unknown config key on line %d: %s", line, key)
}

func formatDuplicateKey(line int, key string) string {
	return fmt.Sprintf("duplicate config key on line %d: %s", line, key)
}

func formatInvalidLine(line int, reason string) string {
	return fmt.Sprintf("invalid config line %d: %s", line, reason)
}

func formatMissingKey(key string) string {
	return fmt.Sprintf("missing required config key: %s", key)
}

func formatInvalidValue(line int, key, value string) string {
	if line > 0 {
		return fmt.Sprintf("invalid config line %d: invalid value for %s: %s", line, key, value)
	}
	return fmt.Sprintf("invalid value for %s: %s", key, value)
}
