package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestStore(t *testing.T) {
	t.Setenv("AM_TAGGER_HOME", t.TempDir())
	dirs, err := Directories("")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dirs.Config, "config.yaml")
	s, err := Load(p)
	if err != nil || !reflect.DeepEqual(s, Defaults()) {
		t.Fatal(err)
	}
	if _, err = os.Stat(p); err != nil {
		t.Fatal(err)
	}
	s.Fields["artist"] = false
	s.MediaUserToken = "fake"
	if err = Save(p, s); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(p); err != nil || !reflect.DeepEqual(s, got) {
		t.Fatal(err)
	}
	if err = os.WriteFile(p, []byte("theme: dark\nformat: txt\nfields:\n  title: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(p); err != nil || got.Theme != "dark" || got.Format != "lrc" || got.Fields["title"] || !got.Fields["artist"] || !got.LyricsSyllable {
		t.Fatal(err)
	}
}
