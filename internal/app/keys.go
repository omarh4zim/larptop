package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

func (m *Model) onKey(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	if key == "ctrl+c" {
		return m.quit()
	}
	if key == "ctrl+l" {
		m.repaints = append(m.repaints, time.Now())
		return nil
	}
	if m.intro != nil {
		m.intro.skip(m)
		return nil
	}
	if m.chill != nil {
		switch key {
		case "space", " ", "m", "tab":
			m.chill.next()
		case "q":
			return m.quit()
		default:
			m.chill = nil
		}
		return nil
	}
	if m.modal != nil {
		closeIt, cmd := m.modal.key(m, k)
		if closeIt {
			m.modal = nil
		}
		return cmd
	}
	if m.page == PageProcs {
		if handled, cmd := m.procsKey(k); handled {
			return cmd
		}
	}
	if m.page == Page24h {
		switch key {
		case "left":
			m.h24.move(m, -1)
			return nil
		case "right":
			m.h24.move(m, 1)
			return nil
		case "home":
			m.h24.cursor = 0
			return nil
		case "end", "esc":
			m.h24.cursor = -1
			return nil
		}
	}
	if handled, cmd := m.fixKey(key); handled {
		return cmd
	}
	switch key {
	case "q":
		return m.quit()
	case "1", "2", "3", "4", "5":
		m.setPage(Page(key[0] - '1'))
	case "tab", "right":
		m.setPage((m.page + 1) % pageCount)
	case "shift+tab", "left":
		m.setPage((m.page + pageCount - 1) % pageCount)
	case "t":
		return m.setTheme(m.themeIx + 1)
	case "T":
		return m.setTheme(m.themeIx - 1)
	case "z":
		m.chill = newChill(m, false)
	case "a":
		m.calm = !m.calm
		m.cfg.Calm = m.calm
		_ = m.cfg.Save()
		if m.calm {
			m.flash("animations off")
		} else {
			m.flash("animations on")
		}
	case "h":
		m.openModal(&healthModal{})
	case "?", "f1":
		m.openModal(&helpModal{})
	case "x":
		m.dismissToasts()
	}
	return nil
}
