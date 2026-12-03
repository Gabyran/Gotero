package bibtex

import (
	"strconv"
	"sync"

	"gotero/internal/cite"
)

var (
	dateParserOnce sync.Once
	dateParser     *cite.DateParser
)

func dateParserInstance() *cite.DateParser {
	dateParserOnce.Do(func() {
		p, err := cite.NewDateParser("")
		if err != nil {
			panic(err)
		}
		dateParser = p
	})
	return dateParser
}

type parsedDate struct {
	year  string
	month int
	day   int
	ok    bool
}

func strToDate(value string) parsedDate {
	if value == "" {
		return parsedDate{}
	}
	d := dateParserInstance().StrToDate(value)
	return parsedDate{year: d.Year, month: d.Month, day: d.Day, ok: d.HasMonth}
}

func strToISO(value string) string {
	d := dateParserInstance().StrToDate(value)
	if d.Year == "" {
		return ""
	}
	out := lpad(d.Year, "0", 4)
	if d.HasMonth {
		out += "-" + lpad(strconv.Itoa(d.Month+1), "0", 2)
		if d.Day != 0 {
			out += "-" + lpad(strconv.Itoa(d.Day), "0", 2)
		}
	}
	return out
}

var longMonths = []string{
	"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December",
}

var shortMonths = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
