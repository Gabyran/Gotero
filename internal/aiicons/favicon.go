package aiicons

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	ErrNoBase   = errors.New("no base URL")
	ErrLocal    = errors.New("base URL is on this computer or the local network")
	ErrNotFound = errors.New("site icon not found")
)

const iconUA = "Gotero"

func FaviconFor(ctx context.Context, base string) (string, error) {
	sites, err := faviconSites(base)
	if err != nil {
		return "", err
	}
	return favicon(ctx, guardClient(), sites, iconURL)
}

func faviconSites(base string) ([]string, error) {
	base = strings.TrimSpace(base)
	if base != "" && !strings.Contains(base, "://") {
		base = "https://" + base
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return nil, ErrNoBase
	}
	host := strings.ToLower(u.Hostname())
	if localHost(host) {
		return nil, ErrLocal
	}
	if ip := net.ParseIP(host); ip != nil && !publicIP(ip) {
		return nil, ErrLocal
	}
	sites := []string{"https://" + u.Host}
	if host != u.Host {
		sites = append(sites, "https://"+host)
	}
	if net.ParseIP(host) == nil {
		labels := strings.Split(host, ".")
		for i := 1; len(labels)-i >= 2; i++ {
			sites = append(sites, "https://"+strings.Join(labels[i:], "."))
		}
	}
	return sites, nil
}

func favicon(ctx context.Context, c *http.Client, sites []string, check func(string) (string, error)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var last error
	for _, site := range sites {
		cands := append(pageIcons(ctx, c, site), site+"/favicon.ico")
		for _, cand := range cands {
			if data, ok := strings.CutPrefix(cand, "data:"); ok {
				if b := dataURI(data); b != nil {
					if icon, err := Store(b); err == nil {
						return icon, nil
					}
				}
				continue
			}
			u, err := check(cand)
			if err != nil {
				last = err
				continue
			}
			icon, err := fetchIcon(ctx, c, u)
			if err == nil {
				return icon, nil
			}
			if errors.Is(err, ErrNoDir) {
				return "", err
			}
			last = err
		}
		if ctx.Err() != nil {
			break
		}
	}
	if last == nil {
		return "", ErrNotFound
	}
	return "", fmt.Errorf("%w: %v", ErrNotFound, last)
}

var (
	linkTag  = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	tagAttr  = regexp.MustCompile(`(?is)\b(rel|href|sizes|type)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	headDone = regexp.MustCompile(`(?i)</head>|<body\b`)
)

func pageIcons(ctx context.Context, c *http.Client, site string) []string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, site+"/", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "text/html")
	req.Header.Set("User-Agent", iconUA)
	res, err := c.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 512<<10))
	html := string(b)
	if i := headDone.FindStringIndex(html); i != nil {
		html = html[:i[0]]
	}
	var svg, touch, rest []string
	for _, tag := range linkTag.FindAllString(html, -1) {
		attrs := map[string]string{}
		for _, m := range tagAttr.FindAllStringSubmatch(tag, -1) {
			attrs[strings.ToLower(m[1])] = m[2] + m[3] + m[4]
		}
		href := strings.TrimSpace(attrs["href"])
		if href == "" {
			continue
		}
		isIcon, isTouch := false, false
		for _, r := range strings.Fields(strings.ToLower(attrs["rel"])) {
			switch r {
			case "icon":
				isIcon = true
			case "apple-touch-icon", "apple-touch-icon-precomposed":
				isTouch = true
			}
		}
		if !isIcon && !isTouch {
			continue
		}
		if !strings.HasPrefix(href, "data:") {
			ref, err := url.Parse(href)
			if err != nil {
				continue
			}
			href = res.Request.URL.ResolveReference(ref).String()
		}
		switch {
		case attrs["type"] == "image/svg+xml" || strings.HasSuffix(strings.ToLower(strings.SplitN(href, "?", 2)[0]), ".svg"):
			svg = append(svg, href)
		case isTouch:
			touch = append(touch, href)
		default:
			rest = append(rest, href)
		}
	}
	return append(append(svg, touch...), rest...)
}

func dataURI(s string) []byte {
	meta, data, ok := strings.Cut(s, ",")
	if !ok {
		return nil
	}
	if strings.HasSuffix(strings.ToLower(meta), ";base64") {
		b, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil
		}
		return b
	}
	d, err := url.PathUnescape(data)
	if err != nil {
		return nil
	}
	return []byte(d)
}

func localHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func iconURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("not a picture URL: %q", raw)
	}
	if u.Scheme != "https" {
		return "", fmt.Errorf("icon URL must use https: %q", raw)
	}
	if localHost(strings.ToLower(u.Hostname())) {
		return "", fmt.Errorf("icon URL must be on a public host: %q", raw)
	}
	u.Fragment = ""
	return u.String(), nil
}

func fetchIcon(ctx context.Context, c *http.Client, u string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "image/*")
	req.Header.Set("User-Agent", iconUA)
	res, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s answered %s", u, res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, MaxIcon+1))
	if err != nil {
		return "", err
	}
	return Store(b)
}

func guardClient() *http.Client {
	c := *http.DefaultClient
	t := http.DefaultTransport.(*http.Transport).Clone()
	dial := t.DialContext
	var proxies sync.Map
	if proxy := t.Proxy; proxy != nil {
		t.Proxy = func(req *http.Request) (*url.URL, error) {
			u, err := proxy(req)
			if err != nil || u == nil {
				return u, err
			}
			if err := publicHost(req.Context(), req.URL.Hostname()); err != nil {
				return nil, err
			}
			proxies.Store(proxyAddr(u), true)
			return u, nil
		}
	}
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if _, ok := proxies.Load(addr); ok {
			return dial(ctx, network, addr)
		}
		return publicDial(ctx, dial, network, addr)
	}
	c.Transport = t
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != "https" {
			return errors.New("redirect leaves https")
		}
		return nil
	}
	return &c
}

func publicHost(ctx context.Context, host string) error {
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil
	}
	for _, ip := range ips {
		if !publicIP(ip.IP) {
			return fmt.Errorf("%s resolves to %s, which is not public", host, ip.IP)
		}
	}
	return nil
}

func proxyAddr(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "socks5": "1080", "socks5h": "1080"}[u.Scheme]
		if port == "" {
			port = "80"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}

func publicDial(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("could not resolve %s", host)
	}
	for _, ip := range ips {
		if !publicIP(ip.IP) {
			return nil, fmt.Errorf("%s resolves to %s, which is not public", host, ip.IP)
		}
	}
	var lastErr error
	for _, ip := range ips {
		conn, err := dial(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func publicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		switch {
		case v4[0] == 100 && v4[1]&0xc0 == 64:
			return false
		case v4[0] == 192 && v4[1] == 0 && v4[2] == 0:
			return false
		case v4[0] == 192 && v4[1] == 0 && v4[2] == 2:
			return false
		case v4[0] == 198 && v4[1] == 51 && v4[2] == 100:
			return false
		case v4[0] == 203 && v4[1] == 0 && v4[2] == 113:
			return false
		}
		return true
	}
	if len(ip) == net.IPv6len {
		if ip[0]&0xfe == 0xfc {
			return false
		}
		if ip[0] == 0x20 && ip[1] == 0x02 {
			return false
		}
	}
	return true
}
