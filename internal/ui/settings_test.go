package ui

import (
	"context"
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
	click("设置")
	click("深色")
	click("简体中文")
	click("English")
	if _, ok := tt.Find("Appearance"); !ok {
		t.Fatal("language did not change")
	}
	click("00:00.00")
	click("00:00.000")
	got, err := config.Load(m.path)
	if err != nil || got.Theme != "dark" || got.Language != "en-US" || got.Precision != 3 || m.Precision.Peek() != 3 {
		t.Fatal("settings mismatch", err)
	}
	m.validate = func(_ context.Context, token string) (string, error) {
		if token == "fiction" {
			return "sg", nil
		}
		return "", nil
	}
	for token, region := range map[string]string{"fiction": "sg", "bad": ""} {
		m.Verify(token)
		step()
		if m.Storefront.Peek() != region || m.Checking.Peek() {
			t.Fatal("verification")
		}
		s, err := config.Load(m.path)
		if err != nil || s.MediaUserToken != token {
			t.Fatal("persistence", err)
		}
	}
}
