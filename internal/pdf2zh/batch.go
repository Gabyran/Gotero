package pdf2zh

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	defaultBatchMaxItems = 10
	defaultBatchMaxChars = 2400
)

type textBatch struct {
	indices []int
	joined  string
}

var reBatchMarker = regexp.MustCompile(`(?m)^\s*[\[【]{3}\s*([0-9０-９]+)\s*[\]】]{3}\s*`)

// packTextBatches groups multiple short/medium paragraphs into combined payloads
// separated by unambiguous numbered markers ([[[0]]], [[[1]]], ...) to cut HTTP
// round trips by 8x-10x while preserving per-paragraph alignment.
func packTextBatches(texts []string, maxItems, maxChars int) []textBatch {
	if len(texts) == 0 {
		return nil
	}
	if maxItems <= 0 {
		maxItems = defaultBatchMaxItems
	}
	if maxChars <= 0 {
		maxChars = defaultBatchMaxChars
	}
	var out []textBatch
	var curIdx []int
	var sb strings.Builder

	flush := func() {
		if len(curIdx) == 0 {
			return
		}
		out = append(out, textBatch{
			indices: append([]int(nil), curIdx...),
			joined:  strings.TrimSpace(sb.String()),
		})
		curIdx = curIdx[:0]
		sb.Reset()
	}

	for i, txt := range texts {
		// Single huge paragraph goes solo without markers so we avoid delimiter risk.
		if len(txt) >= maxChars || strings.Contains(txt, "[[[") {
			flush()
			out = append(out, textBatch{indices: []int{i}, joined: txt})
			continue
		}
		if len(curIdx) > 0 && (len(curIdx) >= maxItems || sb.Len()+len(txt)+16 > maxChars) {
			flush()
		}
		if len(curIdx) == 0 {
			// Wait to see if a second item joins before writing markers; handled below.
		}
		curIdx = append(curIdx, i)
		fmt.Fprintf(&sb, "[[[%d]]]\n%s\n\n", len(curIdx)-1, txt)
	}
	flush()

	// Strip unnecessary markers for single-item batches.
	for i := range out {
		if len(out[i].indices) == 1 {
			out[i].joined = texts[out[i].indices[0]]
		}
	}
	return out
}

// parseBatchTranslation splits a batched translation response back into per-item
// strings. Returns ok=false if the translator mangled or dropped markers so the
// caller can cleanly fall back to single-block translation for that batch.
func parseBatchTranslation(resp string, expected int) ([]string, bool) {
	if expected <= 0 {
		return nil, true
	}
	if expected == 1 {
		s := strings.TrimSpace(resp)
		return []string{s}, s != ""
	}
	locs := reBatchMarker.FindAllStringSubmatchIndex(resp, -1)
	if len(locs) != expected {
		return nil, false
	}
	out := make([]string, expected)
	seen := make([]bool, expected)
	for i, loc := range locs {
		numRaw := resp[loc[2]:loc[3]]
		idx, err := parseBatchIndex(numRaw)
		if err != nil || idx < 0 || idx >= expected || seen[idx] {
			return nil, false
		}
		bodyStart := loc[1]
		bodyEnd := len(resp)
		if i+1 < len(locs) {
			bodyEnd = locs[i+1][0]
		}
		seg := strings.TrimSpace(resp[bodyStart:bodyEnd])
		if seg == "" {
			return nil, false
		}
		out[idx] = seg
		seen[idx] = true
	}
	for _, ok := range seen {
		if !ok {
			return nil, false
		}
	}
	return out, true
}

func parseBatchIndex(s string) (int, error) {
	var b strings.Builder
	for _, r := range s {
		if r >= '０' && r <= '９' {
			b.WriteByte(byte('0' + (r - '０')))
		} else {
			b.WriteRune(r)
		}
	}
	return strconv.Atoi(b.String())
}
