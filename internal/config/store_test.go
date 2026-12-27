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
	for _, k := range Columns {
		if !s.UI.Columns[k] {
			t.Fatalf("default column %q = false, want true", k)
		}
	}
	if _, err = os.Stat(p); err != nil {
		t.Fatal(err)
	}
	s.Write.Fields["artist"] = false
	s.AppleMusic.MediaUserToken = "fake"
	if err = Save(p, s); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(p); err != nil || !reflect.DeepEqual(s, got) {
		t.Fatal(err)
	}
	if err = os.WriteFile(p, []byte("ui:\n  theme: dark\nlyrics:\n  format: ttml\nwrite:\n  fields:\n    title: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(p); err != nil || got.UI.Theme != ThemeDark || got.Lyrics.Format != LyricsFormatTTML || got.Write.Fields["title"] || !got.Write.Fields["artist"] || !got.Lyrics.Syllable {
		t.Fatal(err)
	}
}

func TestResolveLyricsLocale(t *testing.T) {
	if got := ResolveLyricsLocale("   ", " zh-Hans-CN "); got != "zh-Hans-CN" {
		t.Fatalf("whitespace lyricsLocale = %q, want zh-Hans-CN", got)
	}
	s := Settings{
		AppleMusic: AppleMusicSettings{Locale: "zh-Hans-CN"},
		Lyrics:     LyricsSettings{Locale: " ja-JP "},
	}
	if got := s.EffectiveLyricsLocale(); got != "ja-JP" {
		t.Fatalf("EffectiveLyricsLocale = %q, want ja-JP", got)
	}
}

func TestLoadWithDefaults(t *testing.T) {
	p := t.TempDir() + "/config.yaml"
	firstDefaults := Defaults()
	firstDefaults.UI.Language = LangZH
	got, err := LoadWithDefaults(p, firstDefaults)
	if err != nil || got.UI.Language != LangZH {
		t.Fatalf("first launch language = %q, err = %v, want %q", got.UI.Language, err, LangZH)
	}

	nextDefaults := Defaults()
	nextDefaults.UI.Language = LangEN
	got, err = LoadWithDefaults(p, nextDefaults)
	if err != nil || got.UI.Language != LangZH {
		t.Fatalf("subsequent launch overwrote saved language: got %q, err = %v, want %q", got.UI.Language, err, LangZH)
	}
}
