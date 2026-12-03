package xpi

import (
	crand "crypto/rand"
	"net/url"
	"strings"
	"time"

	"github.com/dop251/goja"
)

var hostStart = time.Now()

func init() {
	registerHostModule(func(p *Plugin, h *goja.Object) {
		rt := p.rt

		h.Set("urlParse", func(raw string, base string) goja.Value {
			parts := parseURLParts(raw, base)
			if parts == nil {
				return goja.Null()
			}
			return rt.ToValue(parts)
		})

		h.Set("randomBytes", func(n int) goja.Value {
			if n < 0 {
				n = 0
			}
			buf := make([]byte, n)
			if _, err := crand.Read(buf); err != nil {
				for i := range buf {
					buf[i] = byte(time.Now().UnixNano() >> (uint(i%8) * 8))
				}
			}
			return rt.ToValue(rt.NewArrayBuffer(buf))
		})

		h.Set("performanceNow", func() float64 {
			return float64(time.Since(hostStart).Microseconds()) / 1000
		})
	})
}

func parseURLParts(raw, base string) map[string]any {
	ref, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	u := ref
	if base != "" {
		b, err := url.Parse(base)
		if err != nil {
			return nil
		}
		u = b.ResolveReference(ref)
	}
	if u.Scheme == "" {
		return nil
	}
	pathname := u.EscapedPath()
	if pathname == "" && u.Host != "" {
		pathname = "/"
	}
	search := ""
	if u.RawQuery != "" || u.ForceQuery {
		search = "?" + u.RawQuery
	}
	hash := ""
	if u.Fragment != "" {
		hash = "#" + u.EscapedFragment()
	}
	return map[string]any{
		"href":     u.String(),
		"protocol": u.Scheme + ":",
		"username": u.User.Username(),
		"password": passwordOf(u),
		"host":     u.Host,
		"hostname": u.Hostname(),
		"port":     u.Port(),
		"pathname": pathname,
		"search":   search,
		"hash":     hash,
		"origin":   originOf(u),
	}
}

func passwordOf(u *url.URL) string {
	if u.User == nil {
		return ""
	}
	pw, _ := u.User.Password()
	return pw
}

func originOf(u *url.URL) string {
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "ws", "wss", "ftp", "file":
		return u.Scheme + "://" + u.Host
	}
	return "null"
}
