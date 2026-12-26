package config

import (
	"os"
	"reflect"
	"testing"
)

func TestStore(t *testing.T) {
	t.Setenv("AM_TAGGER_HOME", t.TempDir())
	dirs, err := Directories("")
	if err != nil {
		t.Fatal(err)
	}
	p := dirs.Config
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
	if err = os.WriteFile(p, []byte("theme: dark\nformat: ttml\nfields:\n  title: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(p); err != nil || got.Theme != ThemeDark || got.Format != LyricsFormatTTML || got.Fields["title"] || !got.Fields["artist"] || !got.LyricsSyllable {
		t.Fatal(err)
	}
}

func TestResolveLyricsLocale(t *testing.T) {
	if got := ResolveLyricsLocale("   ", " zh-Hans-CN "); got != "zh-Hans-CN" {
		t.Fatalf("whitespace lyricsLocale = %q, want zh-Hans-CN", got)
	}
	s := Settings{Locale: "zh-Hans-CN", LyricsLocale: " ja-JP "}
	if got := s.EffectiveLyricsLocale(); got != "ja-JP" {
		t.Fatalf("EffectiveLyricsLocale = %q, want ja-JP", got)
	}
}
