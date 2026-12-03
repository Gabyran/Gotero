package xpi

import (
	"context"
	"encoding/json"
	"time"
)

var notifyTimeout = 2 * time.Second
var dispatchTimeout = 2 * time.Second

func marshalIDs(ids []int64) string {
	if ids == nil {
		ids = []int64{}
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func (m *Manager) Notify(ctx context.Context, event, objectType string, ids []int64, extra map[string]any) {
	if extra == nil {
		extra = map[string]any{}
	}
	raw, err := json.Marshal(extra)
	if err != nil {
		raw = []byte("{}")
	}
	idsJSON := marshalIDs(ids)
	extraJSON := string(raw)
	for _, p := range m.running() {
		p := p
		go func() {
			cctx, cancel := context.WithTimeout(ctx, notifyTimeout)
			defer cancel()
			_, err := p.postValue(cctx, func() (any, error) {
				return p.callXPI("notify", event, objectType, idsJSON, extraJSON)
			})
			if err != nil {
				p.logError("notify " + objectType + " 失败：" + err.Error())
			}
		}()
	}
}

func (m *Manager) SetSelection(ctx context.Context, sel Selection) {
	raw, err := json.Marshal(sel)
	if err != nil {
		return
	}
	payload := string(raw)
	for _, p := range m.running() {
		p := p
		go func() {
			cctx, cancel := context.WithTimeout(ctx, dispatchTimeout)
			defer cancel()
			_, err := p.postValue(cctx, func() (any, error) {
				return p.callXPI("setSelection", payload)
			})
			if err != nil {
				p.logError("setSelection 失败：" + err.Error())
			}
		}()
	}
}

func (m *Manager) NotifyReader(ctx context.Context, itemID int64, event string) {
	for _, p := range m.running() {
		p := p
		go func() {
			cctx, cancel := context.WithTimeout(ctx, dispatchTimeout)
			defer cancel()
			_, err := p.postValue(cctx, func() (any, error) {
				return p.callXPI("notifyReader", itemID, event)
			})
			if err != nil {
				p.logError("notifyReader 失败：" + err.Error())
			}
		}()
	}
}
