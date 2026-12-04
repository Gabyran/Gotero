package jrank

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"gotero/internal/netlimit"
)

const (
	freeEndpoint   = "https://api.openalex.org/sources"
	freeInterval   = 1200 * time.Millisecond
	freeSelect     = "id,display_name,issn_l,issn,summary_stats,is_in_doaj,is_oa,is_in_scielo,works_count"
	FreeSourceName = "OpenAlex"
)

type Free struct {
	Name   string  `json:"n,omitempty"`
	ISSN   string  `json:"i,omitempty"`
	Cited  float64 `json:"c,omitempty"`
	H      int     `json:"h,omitempty"`
	Works  int     `json:"w,omitempty"`
	DOAJ   bool    `json:"d,omitempty"`
	OA     bool    `json:"o,omitempty"`
	Scielo bool    `json:"s,omitempty"`
}

func (f Free) Empty() bool {
	return f.Cited == 0 && f.H == 0 && !f.DOAJ && !f.Scielo && f.Name == ""
}

type FreeClient struct {
	endpoint string
	http     *http.Client
	interval time.Duration

	mu   sync.Mutex
	next time.Time
}

func NewFreeClient() *FreeClient {
	return &FreeClient{
		endpoint: freeEndpoint,
		http:     &http.Client{Timeout: requestTimeout},
		interval: freeInterval,
	}
}

func (c *FreeClient) wait(ctx context.Context) error {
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

type freeSource struct {
	Name     string   `json:"display_name"`
	ISSNL    string   `json:"issn_l"`
	ISSNList []string `json:"issn"`
	Stats    struct {
		Cited float64 `json:"2yr_mean_citedness"`
		H     int     `json:"h_index"`
	} `json:"summary_stats"`
	DOAJ   bool `json:"is_in_doaj"`
	OA     bool `json:"is_oa"`
	Scielo bool `json:"is_in_scielo"`
	Works  int  `json:"works_count"`
}

type freeResponse struct {
	Results []freeSource `json:"results"`
}

func (c *FreeClient) Lookup(ctx context.Context, name, issn string) (Free, bool, error) {
	if err := c.wait(ctx); err != nil {
		return Free{}, false, err
	}
	q := url.Values{}
	if k := ISSNKey(issn); k != "" {
		q.Set("filter", "issn:"+k)
	} else {
		n := Normalize(name)
		if n == "" {
			return Free{}, false, nil
		}
		q.Set("filter", "display_name.search:"+n+",type:journal")
	}
	q.Set("select", freeSelect)
	q.Set("per-page", "5")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+"?"+q.Encode(), nil)
	if err != nil {
		return Free{}, false, errors.New("OpenAlex 请求没发出去")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return Free{}, false, fmt.Errorf("连不上 OpenAlex: %w", err)
	}
	defer resp.Body.Close()
	if err := netlimit.Check(resp, "OpenAlex", time.Now()); err != nil {
		return Free{}, false, err
	}
	if resp.StatusCode != http.StatusOK {
		return Free{}, false, fmt.Errorf("OpenAlex 返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return Free{}, false, fmt.Errorf("OpenAlex 响应读取失败: %w", err)
	}
	return parseFree(body, name)
}

func parseFree(body []byte, name string) (Free, bool, error) {
	var res freeResponse
	if err := json.Unmarshal(body, &res); err != nil {
		return Free{}, false, errors.New("OpenAlex 响应看不懂")
	}
	want := Normalize(name)
	best := -1
	for i, s := range res.Results {
		if !sameJournal(s.Name, want) {
			continue
		}
		if best < 0 || s.Works > res.Results[best].Works {
			best = i
		}
	}
	if best < 0 {
		return Free{}, false, nil
	}
	s := res.Results[best]
	f := Free{Name: s.Name, Cited: round2(s.Stats.Cited), H: s.Stats.H, Works: s.Works,
		DOAJ: s.DOAJ, OA: s.OA, Scielo: s.Scielo}
	if s.ISSNL != "" {
		f.ISSN = s.ISSNL
	}
	if f.Cited == 0 && f.H == 0 && !f.DOAJ && !f.Scielo {
		return Free{}, false, nil
	}
	return f, true, nil
}

func sameJournal(got, want string) bool {
	if got == "" || want == "" {
		return false
	}
	g := Normalize(got)
	if g == want {
		return true
	}
	return strings.Contains(g, want) || strings.Contains(want, g)
}

func round2(v float64) float64 {
	if v < 0 {
		return 0
	}
	x, err := strconv.ParseFloat(strconv.FormatFloat(v, 'f', 2, 64), 64)
	if err != nil {
		return v
	}
	return x
}

func fmtCited(v float64) string {
	if v < 0.01 {
		return "<0.01"
	}
	return strconv.FormatFloat(v, 'f', 2, 64)
}

func FreeBadges(f Free) []Badge {
	if f.Empty() {
		return nil
	}
	var out []Badge
	if f.Cited > 0 {
		out = append(out, Badge{Text: "近两年篇均被引 " + fmtCited(f.Cited), Short: "被引 " + fmtCited(f.Cited), Src: FreeSourceName})
	}
	if f.H > 0 {
		out = append(out, Badge{Text: "h 指数 " + strconv.Itoa(f.H), Src: FreeSourceName})
	}
	if f.DOAJ {
		out = append(out, Badge{Text: "DOAJ", Short: "DOAJ", Src: FreeSourceName})
	}
	if f.Scielo {
		out = append(out, Badge{Text: "SciELO", Short: "SciELO", Src: FreeSourceName})
	}
	return out
}

func FreeListShort(f Free) string {
	for _, b := range FreeBadges(f) {
		if b.Short != "" {
			return b.Short
		}
	}
	return ""
}

func FreeShort(f Free) string {
	var parts []string
	for _, b := range FreeBadges(f) {
		if b.Short != "" {
			parts = append(parts, b.Short)
		}
	}
	return strings.Join(parts, " · ")
}
