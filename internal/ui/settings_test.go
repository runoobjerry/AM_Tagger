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
	m.Verify("fiction")
	step()
	if m.Storefront.Peek() != "sg" || m.Checking.Peek() || m.Notice.Peek() != nil {
		t.Fatal("valid verification failed")
	}
	if s, err := config.Load(m.path); err != nil || s.AppleMusic.MediaUserToken != "fiction" {
		t.Fatal("valid token not persisted", err)
	}
	// Reopening settings must keep the verified helper text instead of reverting to default.
	click(m.tr("common.close"))
	if m.Dialog.Peek() != "" || m.Storefront.Peek() != "sg" {
		t.Fatal("verified storefront should persist across dialog close")
	}
	click(m.tr("toolbar.settings"))
	if _, ok := tt.Find(m.trf("settings.verified", map[string]any{"region": "SG"})); !ok {
		t.Fatal("verified helper text not preserved after reopening")
	}
	// Invalid token clears saved token and shows invalid text until dialog closes.
	m.Verify("bad")
	step()
	if m.Storefront.Peek() != "" || m.Checking.Peek() || m.Notice.Peek() != nil {
		t.Fatal("invalid verification failed")
	}
	if s, err := config.Load(m.path); err != nil || s.AppleMusic.MediaUserToken != "" {
		t.Fatal("invalid token should clear persisted token", err)
	}
	click(m.tr("common.close"))
	if m.Dialog.Peek() != "" || m.Storefront.Peek() != "-" {
		t.Fatal("settings dialog did not close or reset invalid token hint")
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
	// Submitting blank token clears saved token without calling validate.
	m.Verify("fiction")
	step()
	validateCalls := 0
	m.validate = func(_ context.Context, _ string) (string, error) {
		validateCalls++
		return "sg", nil
	}
	m.Verify("   ")
	tt.Frame()
	if validateCalls != 0 || m.User.Peek() != "" || m.Storefront.Peek() != "-" {
		t.Fatal("blank verify should clear token locally and restore default hint")
	}
	if s, err := config.Load(m.path); err != nil || s.AppleMusic.MediaUserToken != "" {
		t.Fatal("blank verify did not persist cleared token", err)
	}
}

func TestVerifySaved(t *testing.T) {
	t.Run("empty skips validate", func(t *testing.T) {
		m, _, _ := mounted(t)
		called := false
		m.validate = func(_ context.Context, _ string) (string, error) {
			called = true
			return "sg", nil
		}
		m.VerifySaved()
		if called || m.Storefront.Peek() != "-" {
			t.Fatal("empty token should not trigger startup validation")
		}
	})

	t.Run("valid preserves success text without blocking workspace", func(t *testing.T) {
		m, tt, step := mounted(t)
		m.User.Set("saved")
		m.save()
		release := make(chan struct{})
		m.validate = func(_ context.Context, token string) (string, error) {
			<-release
			if token != "saved" {
				return "", errors.New("unexpected token")
			}
			return "sg", nil
		}
		m.VerifySaved()
		if m.busyPeek() {
			t.Fatal("startup validation must not block main workspace actions")
		}
		close(release)
		step()
		if m.Storefront.Peek() != "sg" || m.User.Peek() != "saved" {
			t.Fatal("startup validation did not record verified storefront")
		}
		m.Dialog.Set(dialogSettings)
		tt.Frame()
		if _, ok := tt.Find(m.trf("settings.verified", map[string]any{"region": "SG"})); !ok {
			t.Fatal("missing verified helper text")
		}
	})

	t.Run("invalid clears persisted token and resets after close", func(t *testing.T) {
		m, tt, step := mounted(t)
		m.User.Set("expired")
		m.save()
		m.validate = func(_ context.Context, _ string) (string, error) { return "", nil }
		m.VerifySaved()
		step()
		if m.User.Peek() != "" || m.Storefront.Peek() != "" {
			t.Fatal("invalid startup token should be cleared")
		}
		if s, err := config.Load(m.path); err != nil || s.AppleMusic.MediaUserToken != "" {
			t.Fatal("invalid startup token not cleared on disk", err)
		}
		m.Dialog.Set(dialogSettings)
		tt.Frame()
		if _, ok := tt.Find(m.tr("settings.invalid")); !ok {
			t.Fatal("missing invalid helper text")
		}
		m.Dialog.Set(dialogNone)
		tt.Frame()
		m.Dialog.Set(dialogSettings)
		tt.Frame()
		if _, ok := tt.Find(m.tr("settings.tokenHint")); !ok {
			t.Fatal("default hint not restored after closing cleared invalid token")
		}
	})

	t.Run("network error keeps token and shows retry text", func(t *testing.T) {
		m, tt, step := mounted(t)
		m.User.Set("saved")
		m.save()
		m.validate = func(_ context.Context, _ string) (string, error) { return "", errors.New("offline") }
		m.VerifySaved()
		step()
		if m.User.Peek() != "saved" || m.Storefront.Peek() != "!" {
			t.Fatal("network error must preserve token and set error state")
		}
		if s, err := config.Load(m.path); err != nil || s.AppleMusic.MediaUserToken != "saved" {
			t.Fatal("network error must not clear persisted token", err)
		}
		m.Dialog.Set(dialogSettings)
		tt.Frame()
		if _, ok := tt.Find(m.tr("settings.validateError")); !ok {
			t.Fatal("missing retry helper text")
		}
		m.Dialog.Set(dialogNone)
		tt.Frame()
		m.Dialog.Set(dialogSettings)
		tt.Frame()
		if _, ok := tt.Find(m.tr("settings.validateError")); !ok {
			t.Fatal("retry helper text should remain until retried")
		}
	})
}

func TestVerifySupersedesStartupCheck(t *testing.T) {
	m, _, step := mounted(t)
	m.User.Set("old")
	m.save()
	releaseOld := make(chan struct{})
	m.validate = func(_ context.Context, token string) (string, error) {
		if token == "old" {
			<-releaseOld
			return "", nil
		}
		return "jp", nil
	}
	m.VerifySaved()
	m.Verify("fresh")
	step()
	if m.User.Peek() != "fresh" || m.Storefront.Peek() != "jp" {
		t.Fatal("manual verify did not succeed")
	}
	close(releaseOld)
	step()
	if m.User.Peek() != "fresh" || m.Storefront.Peek() != "jp" {
		t.Fatal("stale startup check overwrote manual verify result")
	}
	if s, err := config.Load(m.path); err != nil || s.AppleMusic.MediaUserToken != "fresh" {
		t.Fatal("stale startup check cleared persisted fresh token", err)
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
