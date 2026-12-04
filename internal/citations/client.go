package citations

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
	worksEndpoint    = "https://api.openalex.org/works"
	crossrefEndpoint = "https://api.crossref.org/works"
	userAgent        = "gotero/0.1 (https://github.com/Gabyran/gotero)"
	workSelect       = "doi,display_name,cited_by_count"
	requestTimeout   = 15 * time.Second
	maxBody          = 4 << 20
	maxDOIs          = 50
	minInterval      = 350 * time.Millisecond
	crossInterval    = 1 * time.Second
	searchPages      = 10
)

type Fetcher interface {
	Works(ctx context.Context, dois []string) (map[string]Work, error)
	Search(ctx context.Context, q Query) (Work, bool, error)
	Crossref(ctx context.Context, dois []string) (map[string]int, error)
}

type Client struct {
	works   string
	cross   string
	http    *http.Client
	ua      string
	doiSpan time.Duration
	crossSp time.Duration

	mu    sync.Mutex
	next  time.Time
	nextX time.Time
}

func NewClient() *Client {
	return &Client{
		works:   worksEndpoint,
		cross:   crossrefEndpoint,
		http:    &http.Client{Timeout: requestTimeout},
		ua:      userAgent,
		doiSpan: minInterval,
		crossSp: crossInterval,
	}
}

func (c *Client) wait(ctx context.Context, at *time.Time, span time.Duration) error {
	now := time.Now()
	next := *at
	if next.Before(now) {
		next = now
	}
	*at = next.Add(span)
	d := next.Sub(now)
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

func (c *Client) worksWait(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wait(ctx, &c.next, c.doiSpan)
}

func (c *Client) crossWait(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wait(ctx, &c.nextX, c.crossSp)
}

func (c *Client) get(ctx context.Context, u, what string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, errors.New(what + " 请求没发出去")
	}
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("连不上 %s: %w", what, err)
	}
	defer resp.Body.Close()
	if err := netlimit.Check(resp, what, time.Now()); err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s 返回 HTTP %d", what, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("%s 响应读取失败: %w", what, err)
	}
	return body, nil
}

func chunks(dois []string, size int) [][]string {
	out := make([][]string, 0, (len(dois)+size-1)/size)
	for len(dois) > 0 {
		n := min(size, len(dois))
		out = append(out, dois[:n])
		dois = dois[n:]
	}
	return out
}

func (c *Client) Works(ctx context.Context, dois []string) (map[string]Work, error) {
	out := map[string]Work{}
	for _, part := range chunks(dois, maxDOIs) {
		if err := c.worksWait(ctx); err != nil {
			return nil, err
		}
		q := url.Values{}
		q.Set("filter", "doi:"+strings.Join(part, "|"))
		q.Set("select", workSelect)
		q.Set("per-page", strconv.Itoa(len(part)))
		body, err := c.get(ctx, c.works+"?"+q.Encode(), "OpenAlex")
		if err != nil {
			return nil, err
		}
		got, err := parseWorks(body)
		if err != nil {
			return nil, err
		}
		for k, v := range got {
			out[k] = v
		}
	}
	return out, nil
}

func (c *Client) Search(ctx context.Context, q Query) (Work, bool, error) {
	title := searchText(q.Title)
	if title == "" || len(strings.TrimSpace(q.Year)) != 4 {
		return Work{}, false, nil
	}
	if err := c.worksWait(ctx); err != nil {
		return Work{}, false, err
	}
	v := url.Values{}
	v.Set("filter", "title.search:"+title+",publication_year:"+strings.TrimSpace(q.Year))
	v.Set("per-page", strconv.Itoa(searchPages))
	body, err := c.get(ctx, c.works+"?"+v.Encode(), "OpenAlex")
	if err != nil {
		return Work{}, false, err
	}
	return parseSearch(body, q)
}

func (c *Client) Crossref(ctx context.Context, dois []string) (map[string]int, error) {
	out := map[string]int{}
	for _, part := range chunks(dois, maxDOIs) {
		if err := c.crossWait(ctx); err != nil {
			return nil, err
		}
		v := url.Values{}
		v.Set("filter", "doi:"+strings.Join(part, ","))
		v.Set("select", "DOI,is-referenced-by-count")
		v.Set("rows", strconv.Itoa(len(part)))
		body, err := c.get(ctx, c.cross+"?"+v.Encode(), "Crossref")
		if err != nil {
			return nil, err
		}
		got, err := parseCrossref(body)
		if err != nil {
			return nil, err
		}
		for k, n := range got {
			out[k] = n
		}
	}
	return out, nil
}

type oaName struct {
	Name string `json:"display_name"`
}

type oaAuthorship struct {
	Author oaName `json:"author"`
}

type oaWork struct {
	DOI     string         `json:"doi"`
	Title   string         `json:"display_name"`
	Title2  string         `json:"title"`
	Cited   int            `json:"cited_by_count"`
	Year    int            `json:"publication_year"`
	Authors []oaAuthorship `json:"authorships"`
}

func authorship(name string) oaAuthorship {
	return oaAuthorship{Author: oaName{Name: name}}
}

type oaResponse struct {
	Results []oaWork `json:"results"`
}

func (w oaWork) work() Work {
	title := w.Title
	if title == "" {
		title = w.Title2
	}
	return Work{DOI: NormalizeDOI(w.DOI), Title: title, Cited: max(0, w.Cited)}
}

func (w oaWork) firstAuthor() string {
	if len(w.Authors) == 0 {
		return ""
	}
	parts := strings.Fields(w.Authors[0].Author.Name)
	if len(parts) == 0 {
		return ""
	}
	return cleanText(parts[len(parts)-1])
}

func parseWorks(body []byte) (map[string]Work, error) {
	var res oaResponse
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, errors.New("OpenAlex 响应看不懂")
	}
	out := make(map[string]Work, len(res.Results))
	for _, r := range res.Results {
		w := r.work()
		if w.DOI == "" {
			continue
		}
		out[w.DOI] = w
	}
	return out, nil
}

func parseSearch(body []byte, q Query) (Work, bool, error) {
	var res oaResponse
	if err := json.Unmarshal(body, &res); err != nil {
		return Work{}, false, errors.New("OpenAlex 响应看不懂")
	}
	want, author, year := cleanTitle(q.Title), cleanText(q.Author), strings.TrimSpace(q.Year)
	best := -1
	for i, r := range res.Results {
		title := r.Title
		if title == "" {
			title = r.Title2
		}
		if cleanTitle(title) != want {
			continue
		}
		if strconv.Itoa(r.Year) != year {
			continue
		}
		if author != "" && r.firstAuthor() != author {
			continue
		}
		if best < 0 || r.Cited > res.Results[best].Cited {
			best = i
		}
	}
	if best < 0 {
		return Work{}, false, nil
	}
	return res.Results[best].work(), true, nil
}

type crossResponse struct {
	Message struct {
		Items []struct {
			DOI   string `json:"DOI"`
			Cited int    `json:"is-referenced-by-count"`
		} `json:"items"`
	} `json:"message"`
}

func parseCrossref(body []byte) (map[string]int, error) {
	var res crossResponse
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, errors.New("Crossref 响应看不懂")
	}
	out := make(map[string]int, len(res.Message.Items))
	for _, it := range res.Message.Items {
		d := NormalizeDOI(it.DOI)
		if d == "" {
			continue
		}
		out[d] = max(0, it.Cited)
	}
	return out, nil
}
