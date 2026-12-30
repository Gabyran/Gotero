package app

import (
	"encoding/json"
	"time"
)

const biStatePrefix = "reader.bi."

type biSaved struct {
	Mode  string `json:"mode"`
	Block int    `json:"block"`
	Off   int    `json:"off"`
}

func (m biMode) prefString() string {
	switch m {
	case biModeRead:
		return "read"
	case biModeDual:
		return "dual"
	default:
		return "pdf"
	}
}

func (a *App) biLoadSaved(key string) (biSaved, bool) {
	if a == nil || a.st == nil || key == "" {
		return biSaved{}, false
	}
	raw := a.st.Pref(biStatePrefix+key, "")
	if raw == "" {
		return biSaved{}, false
	}
	var s biSaved
	if json.Unmarshal([]byte(raw), &s) != nil {
		return biSaved{}, false
	}
	switch s.Mode {
	case "pdf", "read", "dual":
	default:
		return biSaved{}, false
	}
	if s.Block < 0 {
		s.Block = 0
	}
	if s.Off < 0 {
		s.Off = 0
	}
	return s, true
}

func (d *biDoc) saveState() {
	if d == nil || d.a == nil || d.a.st == nil || d.tab == nil || d.tab.key == "" {
		return
	}
	s := biSaved{Mode: d.mode.prefString()}
	if d.mode != biModePDF {
		if d.flow != nil {
			if d.flow.jump != nil {
				s.Block = max(0, d.flow.jump.Block)
				s.Off = max(0, d.flow.jump.Offset)
			} else if b, off, ok := d.flow.topBlockOffset(); ok {
				s.Block = max(0, b)
				s.Off = max(0, off)
			}
		} else if d.restorePos != nil {
			s.Block = max(0, d.restorePos.Block)
			s.Off = max(0, d.restorePos.Offset)
		}
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return
	}
	d.savedAt = time.Now()
	if string(raw) == d.savedSig {
		return
	}
	if err := d.a.st.SetPref(biStatePrefix+d.tab.key, string(raw)); err == nil {
		d.savedSig = string(raw)
	}
}

func (a *App) biRestore(tab *readerTab) {
	if a == nil || tab == nil || tab.r == nil || tab.key == "" {
		return
	}
	s, ok := a.biLoadSaved(tab.key)
	if !ok || s.Mode == "pdf" {
		return
	}
	mode := biModeRead
	if s.Mode == "dual" {
		mode = biModeDual
	}
	if mode = a.biAllowedMode(mode); mode == biModePDF {
		return
	}
	d := a.biDocFor(tab)
	d.restorePos = &flowPos{Chapter: 0, Block: s.Block, Offset: s.Off}
	d.setMode(mode)
}
