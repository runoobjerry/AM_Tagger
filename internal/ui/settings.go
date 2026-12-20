package ui

import (
	"context"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/lucide"
)

func (m *Model) Verify(token string) {
	if m.Checking.Peek() || m.Fetching.Peek() {
		return
	}
	m.Checking.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		sf, err := m.validate(ctx, token)
		m.update(func() {
			m.Checking.Set(false)
			if err != nil {
				m.Notice.Set(&Toast{Key: "validateError"})
				return
			}
			m.Storefront.Set(sf)
			if token != m.User.Peek() {
				m.release()
			}
			m.User.Set(token)
			key := "verified"
			if sf == "" {
				key = "invalid"
			}
			m.Notice.Set(&Toast{key, sf})
			m.save()
		})
	}()
}

func (m *Model) settings() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(16), s.Padding(16)).Children(func() {
		section := s.Of(card, s.Width(660), s.Gap(14), s.Padding(20))
		ui.Text(m.tr("settings")).Style(s.Width(660), s.FontSize(30), s.FontWeight(700), s.LetterSpacing(-0.6))
		ui.Column().Style(section).Children(func() {

			option := func(icon *ui.SVG, label string, control func()) {
				ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
					ui.Icon(icon).Style(s.Size(17), s.TextColor(s.Palette.TextMuted))
					ui.Text(m.tr(label)).Style(grow, s.FontSize(13.5), s.FontWeight(500))
					control()
				})
			}
			themes := []string{"system", "light", "dark"}
			theme := ui.NewSignal(max(0, slices.Index(themes, m.Theme.Peek())))
			option(lucide.Palette(), "theme", func() {
				segmented(theme, false, m.tr("system"), m.tr("light"), m.tr("dark")).OnChange(func() { m.Theme.Set(themes[theme.Peek()]); m.Notice.Set(&Toast{Key: "saved"}); m.save() })
			})
			option(lucide.Languages(), "language", func() {
				selectField(m.Language, []string{"zh-CN", "en-US"}, func(v string) string {
					if v == "zh-CN" {
						return "简体中文"
					}
					return "English"
				}).Style(s.Width(155)).OnChange(func() { m.Notice.Set(&Toast{Key: "saved"}); m.save() })
			})
			option(lucide.Clock3(), "precision", func() {
				p := ui.NewSignal("00:00.00")
				if m.Precision.Peek() == 3 {
					p.Set("00:00.000")
				}
				selectField(p, []string{"00:00.00", "00:00.000"}, nil).Style(s.Width(155)).OnChange(func() {
					precision := 2
					if p.Peek() == "00:00.000" {
						precision = 3
					}
					m.Precision.Set(precision)
					m.save()
				})
			})
		})
		ui.Column().Style(section).Children(func() {
			sectionTitle(lucide.KeyRound(), m.tr("subscription"))
			token := ui.NewSignal(m.User.Peek())
			ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
				ui.TextInput(token).Password(true).Placeholder("mediaUserToken").Style(field, grow).Disabled(m.Checking)
				ui.PrimaryButton(func() string {
					if m.Checking.Get() {
						return m.tr("checking")
					}
					return m.tr("verify")
				}).Style(primary).Disabled(func() bool { return m.Checking.Get() || m.Fetching.Get() }).OnClick(func() { m.Verify(token.Peek()) })
			})
			ui.Show(func() bool { return m.Storefront.Get() != "-" }, func() {
				ui.Text(func() string {
					if sf := m.Storefront.Get(); sf != "" {
						return m.tr("verified") + " · " + sf
					}
					return m.tr("invalid")
				}).Style(muted, s.When(func() bool { return m.Storefront.Get() != "" }, s.TextColor(s.Palette.Success)))
			})
			ui.Text(m.tr("tokenHint")).Style(muted)
			ui.Text(m.tr("folder")+" · "+m.path).Style(muted, ellipsis, s.Width(s.Fill), s.MinWidth(0)).Tooltip(m.path)
		})
		ui.Column().Style(section).Children(func() {
			ui.Row().Style(row, s.Gap(12), s.Width(s.Fill)).Children(func() {
				appMark()
				ui.Column().Style(grow, s.Gap(3)).Children(func() {
					ui.Text(m.tr("about") + " AM Tagger").Style(heading)
					ui.Text(m.tr("stack")).Style(muted)
				})
				tool(m.tr("licenses"), lucide.Info(), func() { m.Dialog.Set("licenses") })
				ui.Text(m.Version).Style(caption, s.Background(s.Palette.Background), s.Radius(99), s.Padding(5, 10))
			})
		})
	})
}
