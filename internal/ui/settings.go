package ui

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/kit"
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

func (m *Model) settings(closeDialog func()) {
	kit.ModalHeader(lucide.Settings(), m.tr("settings"), m.tr("close"), closeDialog, nil)
	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(520), s.Gap(24)).Children(func() {
		kit.FormSection(lucide.Settings2(), m.tr("general"), func() {
			kit.FormRow(m.tr("theme"), m.tr("themeDesc"), func() {
				kit.Segmented(m.Theme, false, []string{"system", "light", "dark"}, m.tr).OnChange(m.save)
			})
			kit.FormRow(m.tr("language"), m.tr("languageDesc"), func() {
				kit.Select(m.Language, []string{"zh-CN", "en-US"}, func(v string) string {
					if v == "zh-CN" {
						return "简体中文"
					}
					return "English"
				}).Style(s.Width(160)).OnChange(m.save)
			})
			kit.FormRow(m.tr("precision"), m.tr("precisionDesc"), func() {
				kit.Select(m.Precision, []int{2, 3}, func(v int) string {
					if v == 3 {
						return "00:00.000"
					}
					return "00:00.00"
				}).Style(s.Width(160)).OnChange(m.save)
			})
		})
		kit.FormSection(lucide.KeyRound(), m.tr("token"), func() {
			token := ui.NewSignal(m.User.Peek())
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text("mediaUserToken").Style(kit.TextBody, kit.TextMedium)
				ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
					kit.Input(token, kit.InputProps{
						Password: true,
						Disabled: m.Checking.Get,
					}).Style(kit.Grow)
					kit.PrimaryButton(func() string {
						if m.Checking.Get() {
							return m.tr("checking")
						}
						return m.tr("verify")
					}, func() { m.Verify(token.Peek()) }).Disabled(func() bool { return m.Checking.Get() || m.Fetching.Get() })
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
					kit.TextCaption,
					kit.ToneSecondary,
					s.When(func() bool {
						sf := m.Storefront.Get()
						return sf != "-" && sf != "!" && sf != ""
					}, kit.ToneSuccess),
					s.When(func() bool {
						sf := m.Storefront.Get()
						return sf == "!" || sf == ""
					}, kit.ToneDanger),
				)
			})
		})
		kit.FormSection(lucide.Info(), m.tr("about"), func() {
			ui.Row().Style(kit.Row, s.Gap(12), s.Width(s.Fill)).Children(func() {
				appMark()
				ui.Column().Style(kit.Grow, s.Gap(2)).Children(func() {
					ui.Text("AM Tagger").Style(kit.TextBody, kit.TextMedium)
					ui.Text(m.tr("stack")).Style(kit.TextCaption, kit.ToneSecondary)
				})
				kit.IconButton("GitHub", lucide.Github(), func() { _ = mygo.Shell.OpenExternal(repoURL) })
				ui.Text(m.Version).Style(kit.TextCaption, kit.TextStrong, kit.ToneSecondary, s.Background(kit.FillTertiary), s.Radius(99), s.Padding(5, 10))
			})
		})
	})
}
