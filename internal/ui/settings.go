package ui

import (
	"context"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/lucide"
)

const repoURL = "https://github.com/runoobjerry/AM_Tagger"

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
				m.Storefront.Set("!")
				return
			}
			m.Storefront.Set(sf)
			if token != m.User.Peek() {
				m.release()
			}
			m.User.Set(token)
			m.save()
		})
	}()
}

func (m *Model) settings(close func()) {
	ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
		sectionTitle(lucide.Settings(), m.tr("settings"))
		ui.Box().Style(grow)
		tool(m.tr("close"), lucide.X(), close)
	})
	group := func(icon *ui.SVG, title string, body func()) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
					ui.Icon(icon).Style(s.Size(16), toneSecondary)
					ui.Text(title).Style(textSubtitle)
				})
				ui.Divider().Style(s.Background(borderSubtle))
			})
			body()
		})
	}
	item := func(label, desc string, control func()) {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(16)).Children(func() {
			ui.Column().Style(grow, s.Gap(2)).Children(func() {
				ui.Text(label).Style(textBody, textMedium)
				ui.Text(desc).Style(textCaption, toneSecondary)
			})
			control()
		})
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(520), s.Gap(24)).Children(func() {
		group(lucide.Settings2(), m.tr("general"), func() {
			themes := []string{"system", "light", "dark"}
			theme := ui.NewSignal(max(0, slices.Index(themes, m.Theme.Peek())))
			item(m.tr("theme"), m.tr("themeDesc"), func() {
				segmented(theme, false, m.tr("system"), m.tr("light"), m.tr("dark")).OnChange(func() { m.Theme.Set(themes[theme.Peek()]); m.save() })
			})
			item(m.tr("language"), m.tr("languageDesc"), func() {
				selectField(m.Language, []string{"zh-CN", "en-US"}, func(v string) string {
					if v == "zh-CN" {
						return "简体中文"
					}
					return "English"
				}).Style(s.Width(160)).OnChange(m.save)
			})
			item(m.tr("precision"), m.tr("precisionDesc"), func() {
				initial := "00:00.00"
				if m.Precision.Peek() == 3 {
					initial = "00:00.000"
				}
				p := ui.NewSignal(initial)
				selectField(p, []string{"00:00.00", "00:00.000"}, nil).Style(s.Width(160)).OnChange(func() {
					precision := 2
					if p.Peek() == "00:00.000" {
						precision = 3
					}
					m.Precision.Set(precision)
					m.save()
				})
			})
		})
		group(lucide.KeyRound(), m.tr("token"), func() {
			token := ui.NewSignal(m.User.Peek())
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text("mediaUserToken").Style(textBody, textMedium)
				ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
					ui.TextInput(token).Password(true).Style(field, grow).Disabled(m.Checking)
					ui.PrimaryButton(func() string {
						if m.Checking.Get() {
							return m.tr("checking")
						}
						return m.tr("verify")
					}).Style(primary).Disabled(func() bool { return m.Checking.Get() || m.Fetching.Get() }).OnClick(func() { m.Verify(token.Peek()) })
				})
				ui.Text(func() string {
					switch sf := m.Storefront.Get(); sf {
					case "-":
						return m.tr("tokenHint")
					case "!":
						return m.tr("validateError")
					case "":
						return m.tr("invalid")
					default:
						return m.tr("verified") + " · " + sf
					}
				}).Style(
					textCaption,
					toneSecondary,
					s.When(func() bool {
						sf := m.Storefront.Get()
						return sf != "-" && sf != "!" && sf != ""
					}, toneSuccess),
					s.When(func() bool {
						sf := m.Storefront.Get()
						return sf == "!" || sf == ""
					}, toneDanger),
				)
			})
		})
		group(lucide.Info(), m.tr("about"), func() {
			ui.Row().Style(row, s.Gap(12), s.Width(s.Fill)).Children(func() {
				appMark()
				ui.Column().Style(grow, s.Gap(2)).Children(func() {
					ui.Text("AM Tagger").Style(textBody, textMedium)
					ui.Text(m.tr("stack")).Style(textCaption, toneSecondary)
				})
				tool("GitHub", lucide.Github(), func() { _ = mygo.Shell.OpenExternal(repoURL) })
				ui.Text(m.Version).Style(textCaption, textStrong, toneSecondary, s.Background(fillTertiary), s.Radius(99), s.Padding(5, 10))
			})
		})
	})
}
