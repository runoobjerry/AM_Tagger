package ui

import (
	"context"
	"errors"
	"testing"
	"time"

	"am-tagger/internal/config"
)

func TestSettings(t *testing.T) {
	m, tt, step := mounted(t)
	click := func(key string) {
		t.Helper()
		if err := tt.Click(key); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	click(m.tr("toolbar.settings"))
	if m.Dialog.Peek() != "settings" {
		t.Fatal("settings dialog did not open")
	}
	click(m.tr("settings.theme.dark"))
	click("English")
	click("简体中文")
	if _, ok := tt.Find("外观"); !ok {
		t.Fatal("language did not switch to zh-CN")
	}
	click("简体中文")
	click("English")
	if _, ok := tt.Find("Appearance"); !ok {
		t.Fatal("language did not switch back to en-US")
	}
	if m.Notice.Peek() != nil {
		t.Fatalf("unexpected toast on general settings change: %+v", m.Notice.Peek())
	}
	m.validate = func(_ context.Context, token string) (string, error) {
		switch token {
		case "fiction":
			return "sg", nil
		case "err":
			return "", errors.New("network")
		default:
			return "", nil
		}
	}
	m.Verify("err")
	step()
	if m.Storefront.Peek() != "!" || m.Notice.Peek() != nil {
		t.Fatal("validate error state mismatch")
	}
	if _, ok := tt.Find(m.tr("settings.validateError")); !ok {
		t.Fatal("missing inline validate error text")
	}
	for token, region := range map[string]string{"fiction": "sg", "bad": ""} {
		m.Verify(token)
		step()
		if m.Storefront.Peek() != region || m.Checking.Peek() || m.Notice.Peek() != nil {
			t.Fatal("verification")
		}
		s, err := config.Load(m.path)
		if err != nil || s.AppleMusic.MediaUserToken != token {
			t.Fatal("persistence", err)
		}
	}
	click(m.tr("common.close"))
	if m.Dialog.Peek() != "" || m.Storefront.Peek() != "-" {
		t.Fatal("settings dialog did not close or reset token hint")
	}
	click(m.tr("toolbar.lyricsSettings"))
	if m.Dialog.Peek() != "lyrics" {
		t.Fatal("lyrics settings dialog did not open")
	}
	click("LRC (.lrc)")
	click("All (LRC + TTML)")
	click("Line-by-line")
	click("Follow metadata language")
	click("ja-JP")
	click("Translation")
	click("Translation & transliteration")
	click(m.tr("lyrics.replace"))
	if m.Notice.Peek() != nil {
		t.Fatalf("unexpected toast on lyrics settings change: %+v", m.Notice.Peek())
	}
	got, err := config.Load(m.path)
	if err != nil || got.UI.Theme != "dark" || got.UI.Language != "en-US" || got.Lyrics.Format != "both" || m.Format.Peek() != "both" || got.Lyrics.Syllable || m.LyricsSyllable.Peek() || got.Lyrics.Locale != "ja-JP" || m.LyricsLocale.Peek() != "ja-JP" || got.Lyrics.Extra != "both" || m.LyricsExtra.Peek() != "both" || got.Lyrics.Replace || m.LyricsReplace.Peek() {
		t.Fatal("settings mismatch", got, err)
	}
	click(m.tr("common.close"))
	click(m.tr("toolbar.settings"))
	if _, ok := tt.Find(m.tr("settings.tokenHint")); !ok {
		t.Fatal("default token hint not restored after reopening")
	}
}

func TestVerifyBlockedWhileWriting(t *testing.T) {
	m, _, _ := mounted(t)
	called := false
	m.validate = func(_ context.Context, _ string) (string, error) {
		called = true
		return "sg", nil
	}
	m.Writing.Set(true)
	m.Verify("fiction")
	if called || m.Checking.Peek() {
		t.Fatal("Verify should be blocked while Writing is active")
	}
}

func TestMatchLanguage(t *testing.T) {
	cases := []struct {
		name      string
		preferred []string
		want      string
	}{
		{name: "empty", preferred: nil, want: config.LangEN},
		{name: "zh-Hans-CN", preferred: []string{"zh-Hans-CN"}, want: config.LangZH},
		{name: "zh-CN", preferred: []string{"zh-CN"}, want: config.LangZH},
		{name: "zh-SG", preferred: []string{"zh-SG"}, want: config.LangZH},
		{name: "zh", preferred: []string{"zh"}, want: config.LangZH},
		{name: "en-GB", preferred: []string{"en-GB"}, want: config.LangEN},
		{name: "unsupported fallback", preferred: []string{"ja-JP", "de-DE"}, want: config.LangEN},
		{name: "zh-Hant fallback", preferred: []string{"zh-Hant-TW"}, want: config.LangEN},
		{name: "second preference matches zh", preferred: []string{"ja-JP", "zh-Hans-CN"}, want: config.LangZH},
		{name: "first preference wins", preferred: []string{"en-GB", "zh-CN"}, want: config.LangEN},
	}
	for _, tc := range cases {
		if got := MatchLanguage(tc.preferred); got != tc.want {
			t.Errorf("%s: MatchLanguage(%v) = %q, want %q", tc.name, tc.preferred, got, tc.want)
		}
	}
}
