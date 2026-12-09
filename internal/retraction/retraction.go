package retraction

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Record struct {
	DOI              string `json:"doi"`
	RetractionNature string `json:"retractionNature"`
	Reason           string `json:"reason"`
	RetractionDate   string `json:"retractionDate"`
	Title            string `json:"title"`
	Journal          string `json:"journal"`
}

type cachePayload struct {
	ETag    string   `json:"etag,omitempty"`
	Records []Record `json:"records"`
}

type Index struct {
	mu      sync.RWMutex
	records map[string]Record
	etag    string
	client  *http.Client
}

func NewIndex() *Index {
	return &Index{
		records: make(map[string]Record),
		client:  &http.Client{Timeout: 30 * time.Second},
	}
}

func NormalizeDOI(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	for {
		prev := s
		for _, prefix := range []string{
			"https://doi.org/",
			"http://doi.org/",
			"https://dx.doi.org/",
			"http://dx.doi.org/",
			"doi.org/",
			"dx.doi.org/",
			"doi:",
			"doi ",
		} {
			s = strings.TrimPrefix(s, prefix)
		}
		s = strings.TrimSpace(s)
		if s == prev {
			break
		}
	}
	s = strings.TrimRight(s, " \t\r\n.,;\"'")
	return strings.TrimSpace(s)
}

func ExtractDOI(fields map[string]string) string {
	if len(fields) == 0 {
		return ""
	}
	for _, k := range []string{"DOI", "doi"} {
		if doi := NormalizeDOI(fields[k]); doi != "" {
			return doi
		}
	}
	extra := fields["extra"]
	if extra == "" {
		extra = fields["Extra"]
	}
	if extra == "" {
		return ""
	}
	for _, line := range strings.Split(extra, "\n") {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) < 4 || !strings.EqualFold(trimmed[:4], "DOI:") {
			continue
		}
		if doi := NormalizeDOI(trimmed[4:]); doi != "" {
			return doi
		}
	}
	return ""
}

func parseCSV(r io.Reader) (map[string]Record, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true

	header, err := cr.Read()
	if err != nil {
		return nil, err
	}
	cols := make(map[string]int, len(header))
	for i, name := range header {
		clean := strings.TrimPrefix(strings.TrimSpace(name), "\ufeff")
		cols[strings.ToLower(clean)] = i
	}
	doiCol, ok := cols["originalpaperdoi"]
	if !ok {
		return nil, errors.New("missing OriginalPaperDOI column")
	}

	cell := func(row []string, key string) string {
		idx, exists := cols[key]
		if !exists || idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	out := make(map[string]Record)
	for {
		row, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if doiCol >= len(row) {
			continue
		}
		rawDOI := strings.TrimSpace(row[doiCol])
		if strings.EqualFold(rawDOI, "unavailable") {
			continue
		}
		doi := NormalizeDOI(rawDOI)
		if doi == "" {
			continue
		}
		out[doi] = Record{
			DOI:              doi,
			RetractionNature: cell(row, "retractionnature"),
			Reason:           cell(row, "reason"),
			RetractionDate:   cell(row, "retractiondate"),
			Title:            cell(row, "title"),
			Journal:          cell(row, "journal"),
		}
	}
	return out, nil
}

func (idx *Index) LoadCSV(r io.Reader) error {
	parsed, err := parseCSV(r)
	if err != nil {
		return err
	}
	idx.mu.Lock()
	idx.records = parsed
	idx.mu.Unlock()
	return nil
}

func (idx *Index) LoadCache(cachePath string) error {
	raw, err := os.ReadFile(cachePath)
	if err != nil {
		return err
	}
	var payload cachePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	records := make(map[string]Record, len(payload.Records))
	for _, rec := range payload.Records {
		doi := NormalizeDOI(rec.DOI)
		if doi == "" {
			continue
		}
		rec.DOI = doi
		records[doi] = rec
	}
	idx.mu.Lock()
	idx.records = records
	idx.etag = strings.TrimSpace(payload.ETag)
	idx.mu.Unlock()
	return nil
}

func (idx *Index) SaveCache(cachePath string) error {
	idx.mu.RLock()
	etag := idx.etag
	records := make([]Record, 0, len(idx.records))
	for _, rec := range idx.records {
		records = append(records, rec)
	}
	idx.mu.RUnlock()

	sort.Slice(records, func(i, j int) bool {
		return records[i].DOI < records[j].DOI
	})
	raw, err := json.Marshal(cachePayload{
		ETag:    etag,
		Records: records,
	})
	if err != nil {
		return err
	}
	dir := filepath.Dir(cachePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "retraction-cache-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, cachePath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func (idx *Index) Sync(ctx context.Context, url, cachePath string) error {
	if cachePath != "" && idx.Len() == 0 {
		_ = idx.LoadCache(cachePath)
	}
	if strings.TrimSpace(url) == "" {
		return nil
	}

	idx.mu.RLock()
	etag := idx.etag
	client := idx.client
	idx.mu.RUnlock()
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		if newETag := strings.TrimSpace(resp.Header.Get("ETag")); newETag != "" {
			idx.mu.Lock()
			idx.etag = newETag
			idx.mu.Unlock()
		}
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	parsed, err := parseCSV(resp.Body)
	if err != nil {
		return nil
	}
	if len(parsed) == 0 {
		return errors.New("retraction csv contains zero records")
	}
	idx.mu.Lock()
	idx.records = parsed
	idx.etag = strings.TrimSpace(resp.Header.Get("ETag"))
	idx.mu.Unlock()

	if cachePath != "" {
		return idx.SaveCache(cachePath)
	}
	return nil
}

func (idx *Index) Lookup(doi string) (Record, bool) {
	key := NormalizeDOI(doi)
	if key == "" {
		return Record{}, false
	}
	idx.mu.RLock()
	rec, ok := idx.records[key]
	idx.mu.RUnlock()
	return rec, ok
}

func (idx *Index) LookupFields(fields map[string]string) (Record, bool) {
	doi := ExtractDOI(fields)
	if doi == "" {
		return Record{}, false
	}
	return idx.Lookup(doi)
}

func (idx *Index) Len() int {
	idx.mu.RLock()
	n := len(idx.records)
	idx.mu.RUnlock()
	return n
}
