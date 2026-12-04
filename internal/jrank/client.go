package jrank

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gotero/internal/netlimit"
)

const (
	endpoint       = "https://www.easyscholar.cc/open/getPublicationRank"
	minInterval    = 600 * time.Millisecond
	requestTimeout = 15 * time.Second
	maxBody        = 1 << 20
	codeOK         = 200
	codeBadKey     = 40002
	verifyJournal  = "Nature"
)

var ErrBadKey = errors.New("easyScholar 密钥不对")

type Rank struct {
	Official map[string]string `json:"o,omitempty"`
	Selected []string          `json:"s,omitempty"`
	Custom   []Custom          `json:"c,omitempty"`
}

type Custom struct {
	Name  string `json:"n"`
	Level string `json:"l"`
}

func (r Rank) Empty() bool {
	return len(r.Official) == 0 && len(r.Custom) == 0
}

type Client struct {
	endpoint string
	http     *http.Client
	interval time.Duration

	mu   sync.Mutex
	next time.Time
}

func NewClient() *Client {
	return &Client{
		endpoint: endpoint,
		http:     &http.Client{Timeout: requestTimeout},
		interval: minInterval,
	}
}

func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	at := c.next
	if at.Before(now) {
		at = now
	}
	c.next = at.Add(c.interval)
	c.mu.Unlock()
	d := at.Sub(now)
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) Lookup(ctx context.Context, key, name string) (Rank, bool, error) {
	for _, candidate := range candidates(name) {
		r, err := c.fetch(ctx, key, candidate)
		if err != nil {
			return Rank{}, false, err
		}
		if !r.Empty() {
			return r, true, nil
		}
	}
	return Rank{}, false, nil
}

func (c *Client) Verify(ctx context.Context, key string) error {
	_, err := c.fetch(ctx, key, verifyJournal)
	return err
}

type response struct {
	Code int `json:"code"`
	Data *struct {
		Official json.RawMessage `json:"officialRank"`
		Custom   json.RawMessage `json:"customRank"`
	} `json:"data"`
}

func (c *Client) fetch(ctx context.Context, key, name string) (Rank, error) {
	if err := c.wait(ctx); err != nil {
		return Rank{}, err
	}
	u := c.endpoint + "?secretKey=" + url.QueryEscape(key) + "&publicationName=" + url.QueryEscape(name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Rank{}, errors.New("easyScholar 请求没发出去")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return Rank{}, fmt.Errorf("连不上 easyScholar: %w", err)
	}
	defer resp.Body.Close()
	if err := netlimit.Check(resp, "easyScholar", time.Now()); err != nil {
		return Rank{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Rank{}, fmt.Errorf("easyScholar 返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return Rank{}, fmt.Errorf("easyScholar 响应读取失败: %w", err)
	}
	return parse(body)
}

func parse(body []byte) (Rank, error) {
	var res response
	if err := json.Unmarshal(body, &res); err != nil {
		return Rank{}, errors.New("easyScholar 响应看不懂")
	}
	switch res.Code {
	case codeOK:
	case codeBadKey:
		return Rank{}, ErrBadKey
	default:
		return Rank{}, fmt.Errorf("easyScholar 返回错误码 %d", res.Code)
	}
	if res.Data == nil {
		return Rank{}, nil
	}
	return Rank{}.withOfficial(res.Data.Official).withCustom(res.Data.Custom), nil
}

func (r Rank) withOfficial(raw json.RawMessage) Rank {
	var o struct {
		All    json.RawMessage `json:"all"`
		Select json.RawMessage `json:"select"`
	}
	if json.Unmarshal(raw, &o) != nil {
		return r
	}
	r.Official = stringMap(o.All)
	for k := range stringMap(o.Select) {
		r.Selected = append(r.Selected, k)
	}
	sort.Strings(r.Selected)
	return r
}

func stringMap(raw json.RawMessage) map[string]string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		switch x := v.(type) {
		case string:
			if s := strings.TrimSpace(x); s != "" {
				out[k] = s
			}
		case float64:
			out[k] = strconv.FormatFloat(x, 'f', -1, 64)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

type customInfo struct {
	UUID  string `json:"uuid"`
	Name  string `json:"abbName"`
	One   string `json:"oneRankText"`
	Two   string `json:"twoRankText"`
	Three string `json:"threeRankText"`
	Four  string `json:"fourRankText"`
	Five  string `json:"fiveRankText"`
}

func (r Rank) withCustom(raw json.RawMessage) Rank {
	var c struct {
		Info []customInfo `json:"rankInfo"`
		Rank []string     `json:"rank"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return r
	}
	info := make(map[string]customInfo, len(c.Info))
	for _, in := range c.Info {
		info[in.UUID] = in
	}
	for _, entry := range c.Rank {
		uuid, level, ok := strings.Cut(entry, "&&&")
		if !ok {
			continue
		}
		in, ok := info[uuid]
		if !ok {
			continue
		}
		text := in.level(level)
		if in.Name == "" || text == "" {
			continue
		}
		r.Custom = append(r.Custom, Custom{Name: in.Name, Level: text})
	}
	return r
}

func (c customInfo) level(n string) string {
	switch strings.TrimSpace(n) {
	case "1":
		return c.One
	case "2":
		return c.Two
	case "3":
		return c.Three
	case "4":
		return c.Four
	case "5":
		return c.Five
	}
	return ""
}

var leadingThe = regexp.MustCompile(`(?i)^the\s+`)
var wordAnd = regexp.MustCompile(`(?i)\s+and\s+`)

func candidates(name string) []string {
	name = strings.Join(strings.Fields(name), " ")
	name = strings.TrimRight(name, " .")
	if name == "" {
		return nil
	}
	out := []string{name}
	add := func(s string) {
		for _, v := range out {
			if v == s {
				return
			}
		}
		out = append(out, s)
	}
	if strings.Contains(name, " & ") {
		add(strings.ReplaceAll(name, " & ", " and "))
	} else if wordAnd.MatchString(name) {
		add(wordAnd.ReplaceAllString(name, " & "))
	}
	if s := leadingThe.ReplaceAllString(name, ""); s != "" {
		add(s)
	}
	if s := strings.TrimSpace(dropSubtitle(name)); s != "" && s != name {
		add(s)
		if t := leadingThe.ReplaceAllString(s, ""); t != "" {
			add(t)
		}
	}
	return out
}
