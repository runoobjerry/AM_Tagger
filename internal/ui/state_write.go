package ui

import (
	"context"
	"errors"
	"runtime/debug"

	"am-tagger/internal/media"
	"am-tagger/internal/ui/kit"
)

func (m *Model) batch() media.Batch {
	s := m.snapshot()
	s.Lyrics.Locale = s.EffectiveLyricsLocale()
	return media.Batch{
		Files:   m.Files.Peek(),
		Album:   m.Album.Peek(),
		Options: s.Write,
		Lyrics:  s.Lyrics,
	}
}

func (m *Model) RequestWrite() {
	if m.busyPeek() || m.Importing.Peek() || m.Count() == 0 {
		return
	}
	if m.SkipConfirm.Peek() {
		m.Confirm(false)
		return
	}
	gen := m.preflightGen.Add(1)
	m.PreflightIssues.Set(nil)
	b := m.batch()
	m.Dialog.Set(dialogConfirm)
	go func() {
		issues := b.Preflight()
		if m.preflightGen.Load() != gen {
			return
		}
		m.update(func() {
			if m.preflightGen.Load() != gen || m.Dialog.Peek() != dialogConfirm {
				return
			}
			m.PreflightIssues.Set(issues)
		})
	}()
}

func (m *Model) Confirm(skip bool) {
	if m.Writing.Peek() || m.Count() == 0 {
		return
	}
	if skip {
		m.SkipConfirm.Set(true)
		m.save()
	}
	m.preflightGen.Add(1)
	m.PreflightIssues.Set(nil)
	b := m.batch()
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	needsCover := b.NeedsCover()
	m.Progress.Set(media.Progress{Total: len(b.Files)})
	m.Report.Set(nil)
	m.FetchingCover.Set(needsCover)
	m.Writing.Set(true)
	m.Dialog.Set(dialogWrite)
	go func() {
		defer cancel()
		if needsCover {
			cover, err := m.cover(ctx, b.Album.Artwork, 0)
			if err != nil {
				m.update(func() {
					m.cancel = nil
					m.FetchingCover.Set(false)
					m.Writing.Set(false)
					m.Dialog.Set(dialogNone)
					if !errors.Is(err, context.Canceled) {
						m.Notice.Set(&Toast{Type: kit.ToastError, Key: "toast.writeCoverError"})
					}
				})
				return
			}
			b.Cover = cover
			m.update(func() { m.FetchingCover.Set(false) })
		}
		r := b.Write(ctx, func(p media.Progress) { m.update(func() { m.Progress.Set(p) }) })
		b.Cover = nil
		files := b.Refresh(r)
		m.update(func() {
			for i, f := range b.Files {
				if m.Selected.Peek() == f.Path {
					m.Selected.Set(files[i].Path)
					break
				}
			}
			m.Files.Set(files)
			m.release()
			if m.clearCache != nil {
				m.clearCache()
			}
			m.cancel = nil
			m.Report.Set(&r)
			m.Writing.Set(false)
			if r.Failed == 0 {
				m.Dialog.Set(dialogNone)
				key := "toast.writeDone"
				kind := kit.ToastSuccess
				if r.Skipped > 0 {
					key = "toast.writeDoneSkipped"
					kind = kit.ToastInfo
				}
				m.Notice.Set(&Toast{
					Type: kind,
					Key:  key,
					Args: map[string]any{
						"success": r.Success,
						"skipped": r.Skipped,
					},
				})
			}
		})
		debug.FreeOSMemory()
	}()
}

func (m *Model) Cancel() {
	if m.cancel != nil {
		m.cancel()
	}
}
