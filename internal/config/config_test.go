package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestParseFullValidConfig(t *testing.T) {
	contents := `# TranslaTTY configuration
deepl_api_key = abc123ABC
api_tier = pro
default_source = EN
default_target = FR
formality = formal
`
	cfg, err := Parse(contents)
	if err != nil {
		t.Fatalf("Parse returned unexpected error: %v", err)
	}

	if cfg.DeepLAPIKey != "abc123ABC" {
		t.Errorf("DeepLAPIKey = %q, want %q", cfg.DeepLAPIKey, "abc123ABC")
	}
	if cfg.Tier != TierPro {
		t.Errorf("Tier = %v, want %v", cfg.Tier, TierPro)
	}
	if cfg.DefaultSource != "EN" {
		t.Errorf("DefaultSource = %q, want %q", cfg.DefaultSource, "EN")
	}
	if cfg.DefaultTarget != "FR" {
		t.Errorf("DefaultTarget = %q, want %q", cfg.DefaultTarget, "FR")
	}
	if cfg.Formality != FormalityFormal {
		t.Errorf("Formality = %q, want %q", cfg.Formality, FormalityFormal)
	}
}

func TestParseDefaultsWhenOptionalKeysAbsent(t *testing.T) {
	cfg, err := Parse("deepl_api_key = onlykey")
	if err != nil {
		t.Fatalf("Parse returned unexpected error: %v", err)
	}

	if cfg.DeepLAPIKey != "onlykey" {
		t.Errorf("DeepLAPIKey = %q, want %q", cfg.DeepLAPIKey, "onlykey")
	}
	if cfg.Tier != TierFree {
		t.Errorf("Tier = %v, want %v", cfg.Tier, TierFree)
	}
	if cfg.DefaultSource != "auto" {
		t.Errorf("DefaultSource = %q, want %q", cfg.DefaultSource, "auto")
	}
	if cfg.DefaultTarget != "EN" {
		t.Errorf("DefaultTarget = %q, want %q", cfg.DefaultTarget, "EN")
	}
	if cfg.Formality != FormalityDefault {
		t.Errorf("Formality = %q, want %q", cfg.Formality, FormalityDefault)
	}
}

func TestParseRejectsUnknownKeyWithLineNumber(t *testing.T) {
	contents := "# a comment\n" +
		"deepl_api_key = abc123\n" +
		"bogus_key = whatever\n"

	_, err := Parse(contents)
	if err == nil {
		t.Fatal("Parse succeeded, want unknown-key error")
	}

	var uke *UnknownKeyError
	if !errors.As(err, &uke) {
		t.Fatalf("error is %T (%v), want *UnknownKeyError", err, err)
	}
	if uke.Line != 3 {
		t.Errorf("Line = %d, want 3", uke.Line)
	}
	if uke.Key != "bogus_key" {
		t.Errorf("Key = %q, want %q", uke.Key, "bogus_key")
	}
}

func TestParseRejectsDuplicateKey(t *testing.T) {
	contents := "deepl_api_key = first\n" +
		"deepl_api_key = second\n"

	_, err := Parse(contents)
	if err == nil {
		t.Fatal("Parse succeeded, want duplicate-key error")
	}

	var dke *DuplicateKeyError
	if !errors.As(err, &dke) {
		t.Fatalf("error is %T (%v), want *DuplicateKeyError", err, err)
	}
	if dke.Line != 2 {
		t.Errorf("Line = %d, want 2", dke.Line)
	}
	if dke.Key != "deepl_api_key" {
		t.Errorf("Key = %q, want %q", dke.Key, "deepl_api_key")
	}
}

func TestParseRejectsAPIKeyWithWhitespace(t *testing.T) {
	cases := []struct {
		name     string
		contents string
	}{
		{"spaces", "deepl_api_key = my api key\n"},
		{"tab", "deepl_api_key = my\tkey\n"},
		{"empty", "deepl_api_key = \n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.contents)
			if err == nil {
				t.Fatal("Parse succeeded, want invalid-value error")
			}

			var ive *InvalidValueError
			if !errors.As(err, &ive) {
				t.Fatalf("error is %T (%v), want *InvalidValueError", err, err)
			}
			if ive.Key != "deepl_api_key" {
				t.Errorf("Key = %q, want %q", ive.Key, "deepl_api_key")
			}
		})
	}
}

func TestParseRequiresAPIKey(t *testing.T) {
	cases := []struct {
		name     string
		contents string
	}{
		{"missing key entirely", "api_tier = pro\nformality = formal\n"},
		{"empty file", ""},
		{"only comments", "# nothing here\n# really\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.contents)
			if err == nil {
				t.Fatal("Parse succeeded, want missing-key error")
			}

			var mke *MissingKeyError
			if !errors.As(err, &mke) {
				t.Fatalf("error is %T (%v), want *MissingKeyError", err, err)
			}
			if mke.Key != "deepl_api_key" {
				t.Errorf("Key = %q, want %q", mke.Key, "deepl_api_key")
			}
		})
	}
}

func TestParseQuotesAndInlineComments(t *testing.T) {
	contents := `deepl_api_key = "abc123"  # the DeepL key
default_target = 'FR'
formality = informal # prefer informal tone
api_tier = pro  # paid plan
`
	cfg, err := Parse(contents)
	if err != nil {
		t.Fatalf("Parse returned unexpected error: %v", err)
	}

	if cfg.DeepLAPIKey != "abc123" {
		t.Errorf("DeepLAPIKey = %q, want %q", cfg.DeepLAPIKey, "abc123")
	}
	if cfg.DefaultTarget != "FR" {
		t.Errorf("DefaultTarget = %q, want %q", cfg.DefaultTarget, "FR")
	}
	if cfg.Formality != FormalityInformal {
		t.Errorf("Formality = %q, want %q", cfg.Formality, FormalityInformal)
	}
	if cfg.Tier != TierPro {
		t.Errorf("Tier = %v, want %v", cfg.Tier, TierPro)
	}
}

func TestParseRejectsInvalidTierAndFormality(t *testing.T) {
	cases := []struct {
		name     string
		contents string
		key      string
	}{
		{"bad tier", "deepl_api_key = abc\napi_tier = enterprise\n", "api_tier"},
		{"bad formality", "deepl_api_key = abc\nformality = fancy\n", "formality"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.contents)
			if err == nil {
				t.Fatal("Parse succeeded, want invalid-value error")
			}

			var ive *InvalidValueError
			if !errors.As(err, &ive) {
				t.Fatalf("error is %T (%v), want *InvalidValueError", err, err)
			}
			if ive.Key != tc.key {
				t.Errorf("Key = %q, want %q", ive.Key, tc.key)
			}
		})
	}
}

func TestParseUppercasesLanguageCodes(t *testing.T) {
	contents := "deepl_api_key = abc\n" +
		"default_source = en\n" +
		"default_target = pt-br\n"

	cfg, err := Parse(contents)
	if err != nil {
		t.Fatalf("Parse returned unexpected error: %v", err)
	}

	if cfg.DefaultSource != "EN" {
		t.Errorf("DefaultSource = %q, want %q", cfg.DefaultSource, "EN")
	}
	if cfg.DefaultTarget != "PT-BR" {
		t.Errorf("DefaultTarget = %q, want %q", cfg.DefaultTarget, "PT-BR")
	}
}

func TestInsecurePermissions(t *testing.T) {
	dir := t.TempDir()

	loose := filepath.Join(dir, "loose.env")
	if err := os.WriteFile(loose, []byte("deepl_api_key = abc\n"), 0o666); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.Chmod(loose, 0o644); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	insecure, err := InsecurePermissions(loose)
	if err != nil {
		t.Fatalf("InsecurePermissions: %v", err)
	}
	if !insecure {
		t.Error("0644 file reported as secure, want insecure")
	}

	tight := filepath.Join(dir, "tight.env")
	if err := os.WriteFile(tight, []byte("deepl_api_key = abc\n"), 0o666); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.Chmod(tight, 0o600); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	insecure, err = InsecurePermissions(tight)
	if err != nil {
		t.Fatalf("InsecurePermissions: %v", err)
	}
	if insecure {
		t.Error("0600 file reported as insecure, want secure")
	}
}

func TestLoadMissingConfigError(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	_, err := Load()
	if err == nil {
		t.Fatal("Load succeeded on a fresh config dir, want missing-config error")
	}

	var mce *MissingConfigError
	if !errors.As(err, &mce) {
		t.Fatalf("error is %T (%v), want *MissingConfigError", err, err)
	}
	if filepath.Base(mce.Path) != "config.env" {
		t.Errorf("Path = %q, want it to end in config.env", mce.Path)
	}
}
