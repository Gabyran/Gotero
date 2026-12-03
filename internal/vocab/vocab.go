package vocab

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"
	"time"
)

const (
	MasteryNew = iota
	MasteryLearning
	MasteryKnown
)

const (
	dateLayout  = "2006-01-02"
	stampLayout = "2006-01-02 15:04:05"
)

var intervals = []int{1, 3, 7, 14, 30}

type Entry struct {
	ID            int64
	Term          string
	Lemma         string
	Context       string
	Translation   string
	Item          int64
	ItemTitle     string
	AttachmentKey string
	Pos           string
	PosLabel      string
	Lang          string
	Added         string
	Mastery       int
	Step          int
	Due           string
	Reviewed      string
}

func MasteryName(m int) string {
	switch m {
	case MasteryLearning:
		return "学习中"
	case MasteryKnown:
		return "已掌握"
	}
	return "新词"
}

func MasteryNames() []string { return []string{"新词", "学习中", "已掌握"} }

func Intervals() []int {
	out := make([]int, len(intervals))
	copy(out, intervals)
	return out
}

func Today(now time.Time) string { return now.Format(dateLayout) }

func Stamp(now time.Time) string { return now.Format(stampLayout) }

func ParseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if len(s) > len(dateLayout) {
		s = s[:len(dateLayout)]
	}
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func Schedule(step int, known bool, now time.Time) (int, int, string) {
	if !known {
		return -1, MasteryLearning, now.AddDate(0, 0, intervals[0]).Format(dateLayout)
	}
	next := step + 1
	if next >= len(intervals) {
		next = len(intervals) - 1
	}
	mastery := MasteryLearning
	if next == len(intervals)-1 {
		mastery = MasteryKnown
	}
	return next, mastery, now.AddDate(0, 0, intervals[next]).Format(dateLayout)
}

func NextIntervalLabel(step int, known bool) string {
	if !known {
		return fmt.Sprintf("%d 天后", intervals[0])
	}
	next := step + 1
	if next >= len(intervals) {
		next = len(intervals) - 1
	}
	return fmt.Sprintf("%d 天后", intervals[next])
}

func Due(e Entry, now time.Time) bool {
	d, ok := ParseDate(e.Due)
	if !ok {
		return true
	}
	return d.Format(dateLayout) <= now.Format(dateLayout)
}

func Sentence(text string, start, end int) string {
	rs := []rune(text)
	n := len(rs)
	if n == 0 {
		return ""
	}
	if start < 0 {
		start = 0
	}
	if start > n {
		start = n
	}
	if end < start {
		end = start
	}
	if end > n {
		end = n
	}
	left := start
	for left > 0 {
		r := rs[left-1]
		if r == '\n' || r == '.' || r == '!' || r == '?' || r == '…' {
			break
		}
		left--
	}
	right := end
	for right < n {
		r := rs[right]
		if r == '.' || r == '!' || r == '?' || r == '…' || r == '\n' {
			right++
			break
		}
		right++
	}
	out := strings.TrimSpace(string(rs[left:right]))
	if out == "" {
		out = strings.TrimSpace(string(rs[start:end]))
	}
	const limit = 240
	or := []rune(out)
	if len(or) > limit {
		out = string(or[:limit]) + "…"
	}
	return out
}

func CSV(entries []Entry) []byte {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"词", "原形", "上下文", "译文", "条目", "位置", "加入时间", "掌握程度"})
	for _, e := range entries {
		_ = w.Write([]string{
			e.Term, e.Lemma, e.Context, e.Translation, e.ItemTitle,
			e.PosLabel, e.Added, MasteryName(e.Mastery),
		})
	}
	w.Flush()
	return b.Bytes()
}

func TSV(entries []Entry) []byte {
	var b strings.Builder
	for _, e := range entries {
		front := tsvClean(e.Term)
		if ctx := tsvClean(e.Context); ctx != "" {
			front += "<br>" + ctx
		}
		fmt.Fprintf(&b, "%s\t%s\n", front, tsvClean(e.Translation))
	}
	return []byte(b.String())
}

func tsvClean(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

func GuessLemma(word string) string {
	w := strings.TrimSpace(word)
	if w == "" || strings.ContainsAny(w, " \t\n") {
		return ""
	}
	lower := strings.ToLower(w)
	for _, suf := range []string{"ábamos", "abamos", "ábais", "abais", "aban", "abas", "aba", "aron"} {
		if !strings.HasSuffix(lower, suf) {
			continue
		}
		stem := lower[:len(lower)-len(suf)]
		if len([]rune(stem)) < 2 {
			continue
		}
		return stem + "ar"
	}
	return ""
}
