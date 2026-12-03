package cite

import (
	"fmt"
	"regexp"
	"strconv"
)

var multipartRe = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2} `)

var yearDigitsRe = regexp.MustCompile(`^[0-9]{1,4}$`)

func IsMultipart(s string) bool { return multipartRe.MatchString(s) }

func MultipartToStr(s string) string {
	if IsMultipart(s) {
		return s[11:]
	}
	return s
}

func StrToMultipart(s string) string {
	if s == "" {
		return ""
	}
	if IsMultipart(s) {
		return s
	}
	p, err := NewDateParser("zh-CN")
	if err != nil {
		return "0000-00-00 " + s
	}
	d := p.StrToDate(s)
	year := "0000"
	if yearDigitsRe.MatchString(d.Year) {
		n, _ := strconv.Atoi(d.Year)
		year = fmt.Sprintf("%04d", n)
	}
	month := "00"
	if d.HasMonth {
		month = fmt.Sprintf("%02d", d.Month+1)
	}
	day := "00"
	if d.Day != 0 {
		day = fmt.Sprintf("%02d", d.Day)
	}
	return year + "-" + month + "-" + day + " " + s
}
