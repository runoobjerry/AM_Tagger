package ui

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/config"
	"am-tagger/internal/ui/kit"
	"am-tagger/internal/ui/lucide"
)

const repoURL = "https://github.com/runoobjerry/AM_Tagger"

func (m *Model) VerifySaved() {
	token := strings.TrimSpace(m.User.Peek())
	if token == "" {
		return
	}
	m.runVerify(token, true)
}

func (m *Model) Verify(token string) {
	if m.Checking.Peek() || m.busyPeek() {
		return
	}
	token = strings.TrimSpace(token)
	if token == "" {
		m.verifyGen.Add(1)
		m.Storefront.Set(storefrontIdle)
		if m.User.Peek() != "" {
			m.release()
			m.User.Set("")
			m.save()
		}
		return
	}
	m.Checking.Set(true)
	m.runVerify(token, false)
}

func (m *Model) runVerify(token string, background bool) {
	gen := m.verifyGen.Add(1)
	if background {
		m.Storefront.Set(storefrontChecking)
	}
	timeout := 20 * time.Second
	if background {
		timeout = 10 * time.Second
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		sf, err := m.validate(ctx, token)
		m.update(func() {
			if m.verifyGen.Load() != gen {
				return
			}
			if !background {
				m.Checking.Set(false)
			}
			if err != nil {
				m.Storefront.Set(storefrontErr)
				return
			}
			if sf == "" {
				m.Storefront.Set(storefrontInvalid)
				if m.User.Peek() != "" {
					m.release()
					m.User.Set("")
					m.save()
				}
				return
			}
			m.Storefront.Set(sf)
			if token != m.User.Peek() {
				m.release()
				m.User.Set(token)
				m.save()
			}
		})
	}()
}

func (m *Model) settings(closeDialog func()) {
	kit.ModalHeader(lucide.Settings(), m.tr("settings.title"), m.tr("common.close"), closeDialog, nil)
	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(520), s.Gap(24)).Children(func() {
		kit.FormSection(lucide.SlidersHorizontal(), m.tr("settings.general"), func() {
			kit.FormRow(m.tr("settings.theme"), m.tr("settings.themeDesc"), func() {
				kit.Segmented(m.Theme, false, config.Themes, func(v string) string {
					return m.tr("settings.theme." + v)
				}).OnChange(m.save)
			})
			kit.FormRow(m.tr("settings.language"), m.tr("settings.languageDesc"), func() {
				kit.Select(m.Language, []string{config.LangZH, config.LangEN}, func(v string) string {
					if v == config.LangZH {
						return "简体中文"
					}
					return "English"
				}).Style(s.Width(160)).OnChange(m.save)
			})
		})
		kit.FormSection(lucide.KeyRound(), m.tr("settings.token"), func() {
			token := ui.NewSignal(m.User.Peek())
			ui.Watch(m.User.Get, func(v, prev string) {
				if token.Peek() == prev {
					token.Set(v)
				}
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text("mediaUserToken").Style(kit.TextBody, kit.TextMedium)
				ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
					kit.Input(token, kit.InputProps{
						Password: true,
						Disabled: m.Checking.Get,
					}).Style(kit.Grow)
					kit.PrimaryButton(func() string {
						if m.Checking.Get() {
							return m.tr("settings.checking")
						}
						return m.tr("settings.verify")
					}, func() { m.Verify(token.Peek()) }).Disabled(func() bool {
						return m.Checking.Get() || m.busy()
					})
				})
				ui.Text(func() string {
					switch sf := m.Storefront.Get(); sf {
					case storefrontIdle:
						return m.tr("settings.tokenHint")
					case storefrontChecking:
						return m.tr("settings.checking")
					case storefrontErr:
						return m.tr("settings.validateError")
					case storefrontInvalid:
						return m.tr("settings.invalid")
					default:
						return m.trf("settings.verified", map[string]any{"region": strings.ToUpper(sf)})
					}
				}).Style(
					kit.TextCaption,
					kit.ToneSecondary,
					s.When(func() bool {
						sf := m.Storefront.Get()
						return sf != storefrontIdle && sf != storefrontChecking && sf != storefrontErr && sf != storefrontInvalid
					}, kit.ToneSuccess),
					s.When(func() bool {
						sf := m.Storefront.Get()
						return sf == storefrontErr || sf == storefrontInvalid
					}, kit.ToneDanger),
				)
			})
		})
		kit.FormSection(lucide.Info(), m.tr("settings.about"), func() {
			ui.Row().Style(kit.Row, s.Gap(12), s.Width(s.Fill)).Children(func() {
				appMark()
				ui.Column().Style(kit.Grow, s.Gap(2)).Children(func() {
					ui.Text("AM Tagger").Style(kit.TextBody, kit.TextMedium)
					ui.Text(m.tr("settings.stack")).Style(kit.TextCaption, kit.ToneSecondary)
				})
				kit.IconButton("GitHub", lucide.Github(), func() { _ = mygo.Shell.OpenExternal(repoURL) })
				ui.Text(m.Version).Style(kit.TextCaption, kit.TextStrong, kit.ToneSecondary, s.Background(kit.FillTertiary), s.Radius(99), s.Padding(5, 10))
			})
		})
	})
}
