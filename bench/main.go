package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Hit struct {
	ID       int64
	Title    string
	Creators string
}

type CollRow struct {
	ID    int64
	Name  string
	Count int
}

type Row struct {
	ID       int64
	Title    string
	Creators string
	Date     string
}

type Store interface {
	Name() string
	Open(dir string) error
	Import(c *Corpus) error
	Search(q string, limit int) ([]Hit, error)
	Collections() ([]CollRow, error)
	ItemList(coll int64, sortBy string) ([]Row, error)
	Close() error
	SizeBytes() int64
}

type Metrics struct {
	Candidate  string             `json:"candidate"`
	Docs       int                `json:"docs"`
	ImportMS   float64            `json:"import_ms"`
	SizeMB     float64            `json:"size_mb"`
	RSSMB      float64            `json:"rss_mb"`
	OpenMS     float64            `json:"open_ms"`
	SearchP50  float64            `json:"search_p50_ms"`
	SearchP99  float64            `json:"search_p99_ms"`
	SearchMax  float64            `json:"search_max_ms"`
	SearchMean float64            `json:"search_mean_ms"`
	ZeroHits   int                `json:"zero_hits"`
	CollP50    float64            `json:"collections_p50_ms"`
	CollP99    float64            `json:"collections_p99_ms"`
	ListP50    float64            `json:"itemlist_p50_ms"`
	ListP99    float64            `json:"itemlist_p99_ms"`
	HitsSample int                `json:"hits_sample"`
	Notes      string             `json:"notes"`
	Extra      map[string]float64 `json:"extra,omitempty"`
}

func pct(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	i := int(float64(len(s)-1) * p)
	return s[i]
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func rssMB() float64 {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return 0
	}
	kb, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0
	}
	return kb / 1024
}

func dirSize(dir string) int64 {
	var total int64
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

func main() {
	src := flag.String("src", "", "zotero.sqlite copy")
	cand := flag.String("cand", "sqlite", "candidate")
	dir := flag.String("dir", "", "work dir")
	nq := flag.Int("q", 300, "queries")
	mult := flag.Int("mult", 1, "corpus multiplier")
	native := flag.String("lib", "", "native sqlite library")
	debug := flag.Bool("debug", false, "print slow queries")
	flag.Parse()
	if *native != "" {
		os.Setenv("MYGO_SQLITE_LIBRARY", *native)
	}

	c, err := LoadCorpus(*src)
	if err != nil {
		fmt.Fprintln(os.Stderr, "corpus:", err)
		os.Exit(1)
	}
	if *mult > 1 {
		c = c.Clone(*mult)
	}

	store := newStore(*cand)
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		panic(err)
	}
	if err := store.Open(*dir); err != nil {
		fmt.Fprintln(os.Stderr, "open:", err)
		os.Exit(1)
	}
	defer store.Close()

	m := Metrics{Candidate: *cand, Docs: len(c.Docs)}

	t0 := time.Now()
	if err := store.Import(c); err != nil {
		fmt.Fprintln(os.Stderr, "import:", err)
		os.Exit(1)
	}
	m.ImportMS = ms(time.Since(t0))
	m.SizeMB = float64(dirSize(*dir)) / (1 << 20)
	m.RSSMB = rssMB()

	qs := c.Queries(*nq)
	var lat []float64
	hitsTotal := 0
	for i := 0; i < min(20, len(qs)); i++ {
		store.Search(qs[i], 50)
	}
	t1 := time.Now()
	for _, q := range qs {
		s := time.Now()
		hits, err := store.Search(q, 50)
		el := ms(time.Since(s))
		lat = append(lat, el)
		if *debug && el > 3 {
			fmt.Fprintf(os.Stderr, "slow %.1fms q=%q hits=%d\n", el, q, len(hits))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "search:", q, err)
			os.Exit(1)
		}
		if len(hits) == 0 {
			m.ZeroHits++
		}
		hitsTotal += len(hits)
	}
	m.OpenMS = ms(time.Since(t1)) / float64(len(qs))
	m.SearchP50 = pct(lat, 0.50)
	m.SearchP99 = pct(lat, 0.99)
	m.SearchMax = pct(lat, 1)
	var sum float64
	for _, v := range lat {
		sum += v
	}
	m.SearchMean = sum / float64(len(lat))
	m.HitsSample = hitsTotal / len(qs)

	var cl []float64
	var colls []CollRow
	for i := 0; i < 30; i++ {
		s := time.Now()
		colls, err = store.Collections()
		cl = append(cl, ms(time.Since(s)))
		if err != nil {
			fmt.Fprintln(os.Stderr, "collections:", err)
			os.Exit(1)
		}
	}
	m.CollP50 = pct(cl, 0.5)
	m.CollP99 = pct(cl, 0.99)

	big := int64(0)
	best := 0
	for _, x := range colls {
		if x.Count > best {
			best = x.Count
			big = x.ID
		}
	}
	var ll []float64
	for i := 0; i < 30; i++ {
		s := time.Now()
		if _, err := store.ItemList(big, "title"); err != nil {
			fmt.Fprintln(os.Stderr, "itemlist:", err)
			os.Exit(1)
		}
		ll = append(ll, ms(time.Since(s)))
	}
	m.ListP50 = pct(ll, 0.5)
	m.ListP99 = pct(ll, 0.99)
	m.Notes = fmt.Sprintf("colls=%d biggest=%d", len(colls), best)
	m.RSSMB = rssMB()

	out, _ := json.Marshal(m)
	fmt.Println(string(out))
}
