package connector

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

type proxyScheme struct {
	re     *regexp.Regexp
	params []string
	secure bool
}

var proxyParams = []string{"%d", "%f", "%p", "%h"}

func parseProxyScheme(scheme string) (*proxyScheme, error) {
	if !strings.Contains(scheme, "%h") {
		return nil, fmt.Errorf("connector: proxy scheme %q is not multi-host", scheme)
	}
	p := &proxyScheme{secure: strings.HasPrefix(scheme, "https")}

	type occurrence struct {
		param string
		index int
	}
	var occs []occurrence
	for _, param := range proxyParams {
		if idx := strings.Index(scheme, param); idx >= 0 {
			occs = append(occs, occurrence{param: param, index: idx})
		}
	}
	sort.Slice(occs, func(i, j int) bool { return occs[i].index < occs[j].index })
	for _, occ := range occs {
		p.params = append(p.params, occ.param)
	}

	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(scheme); {
		param := ""
		for _, candidate := range proxyParams {
			if strings.HasPrefix(scheme[i:], candidate) {
				param = candidate
				break
			}
		}
		if param != "" {
			switch param {
			case "%h":
				b.WriteString("([^/]+)")
			case "%p", "%d":
				b.WriteString("(.*)")
			case "%f":
				b.WriteString("([^/]*)")
			}
			i += 2
			continue
		}
		b.WriteString(regexp.QuoteMeta(string(scheme[i])))
		i++
	}
	b.WriteString("$")

	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil, err
	}
	p.re = re
	return p, nil
}

func Deproxify(rawURL string, proxy map[string]any) string {
	if proxy == nil {
		return rawURL
	}
	scheme, _ := proxy["scheme"].(string)
	if scheme == "" {
		return rawURL
	}
	p, err := parseProxyScheme(scheme)
	if err != nil {
		return rawURL
	}
	normalized := rawURL
	if u, err := url.Parse(rawURL); err == nil {
		normalized = u.String()
	}
	match := p.re.FindStringSubmatch(normalized)
	if match == nil {
		return rawURL
	}
	values := map[string]string{}
	for i, param := range p.params {
		if i+1 < len(match) {
			values[param] = match[i+1]
		}
	}
	protocol := "http://"
	if p.secure {
		protocol = "https://"
	}
	host := values["%h"]
	if p.secure {
		host = strings.ReplaceAll(host, "-", ".")
	}
	var b strings.Builder
	b.WriteString(protocol)
	b.WriteString(host)
	b.WriteString("/")
	if path, ok := values["%p"]; ok {
		b.WriteString(path)
	} else {
		if dir := values["%d"]; dir != "" {
			b.WriteString(strings.TrimPrefix(dir, "/"))
			b.WriteString("/")
		}
		b.WriteString(values["%f"])
	}
	return b.String()
}
