package paths

import (
	"os"
	"path/filepath"
	"testing"
)

// TestConfigDirUsesXDGConfigHomeWhenAbsolute covers the documented XDG
// behaviour: an absolute $XDG_CONFIG_HOME wins over the home directory.
func TestConfigDirUsesXDGConfigHomeWhenAbsolute(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)

	got, err := ConfigDir()
	if err != nil {
		t.Fatalf("ConfigDir() returned error %v, want nil", err)
	}

	if want := filepath.Join(root, "TranslaTTY"); got != want {
		t.Errorf("ConfigDir() = %q, want %q", got, want)
	}
}

// TestConfigDirFallsBackWhenRelativeOrUnset covers the two ways an XDG
// variable can fail to be honoured: a relative value and no value at all.
func TestConfigDirFallsBackWhenRelativeOrUnset(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("os.UserHomeDir() returned error %v, want nil", err)
	}
	want := filepath.Join(home, ".config", "TranslaTTY")

	cases := []struct {
		name  string
		value string
		unset bool
	}{
		{name: "relative value", value: "relative/config"},
		{name: "unset", value: "", unset: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Set it first so the test framework restores the environment
			// afterwards, then remove it when the case wants it unset.
			t.Setenv("XDG_CONFIG_HOME", c.value)
			if c.unset {
				if err := os.Unsetenv("XDG_CONFIG_HOME"); err != nil {
					t.Fatalf("os.Unsetenv returned error %v, want nil", err)
				}
			}

			got, err := ConfigDir()
			if err != nil {
				t.Fatalf("ConfigDir() returned error %v, want nil", err)
			}
			if got != want {
				t.Errorf("ConfigDir() = %q, want %q", got, want)
			}
		})
	}
}

// TestFileNames pins the file names the config and database layers expect,
// and that both live inside the config directory.
func TestFileNames(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)

	dir, err := ConfigDir()
	if err != nil {
		t.Fatalf("ConfigDir() returned error %v, want nil", err)
	}

	configFile, err := ConfigFile()
	if err != nil {
		t.Fatalf("ConfigFile() returned error %v, want nil", err)
	}
	if got, want := filepath.Base(configFile), "config.env"; got != want {
		t.Errorf("ConfigFile() base = %q, want %q", got, want)
	}
	if got, want := filepath.Dir(configFile), dir; got != want {
		t.Errorf("ConfigFile() dir = %q, want %q", got, want)
	}

	dbFile, err := DBFile()
	if err != nil {
		t.Fatalf("DBFile() returned error %v, want nil", err)
	}
	if got, want := filepath.Base(dbFile), "translattey.db"; got != want {
		t.Errorf("DBFile() base = %q, want %q", got, want)
	}
	if got, want := filepath.Dir(dbFile), dir; got != want {
		t.Errorf("DBFile() dir = %q, want %q", got, want)
	}
}

// TestEnsureConfigDirCreates checks the directory actually appears on disk.
func TestEnsureConfigDirCreates(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)

	dir, err := ConfigDir()
	if err != nil {
		t.Fatalf("ConfigDir() returned error %v, want nil", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("config dir %q already exists before EnsureConfigDir (stat error: %v)", dir, err)
	}

	if err := EnsureConfigDir(); err != nil {
		t.Fatalf("EnsureConfigDir() returned error %v, want nil", err)
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("EnsureConfigDir() did not create %q: %v", dir, err)
	}
	if !info.IsDir() {
		t.Errorf("%q is not a directory after EnsureConfigDir", dir)
	}
}
