package jrank

import (
	"regexp"
	"strconv"
	"strings"
)

var reChinese = regexp.MustCompile(`[\p{Han}]`)

var extraKeys = []string{
	"JCR分区", "中科院分区升级版", "中科院分区基础版", "影响因子", "5年影响因子", "EI",
	"中文核心期刊/北大核心", "CSSCI/南大核心", "CSCD", "中国科技核心期刊",
	"A&HCI", "ESCI", "AMI", "SSCI", "CCF", "ABS", "FMS", "UTD24", "FT50",
	"中科院预警", "近两年篇均被引", "h 指数", "DOAJ", "SciELO",
}

var extraKeySet = func() map[string]bool {
	m := map[string]bool{}
	for _, k := range extraKeys {
		m[k] = true
	}
	return m
}()

func IsChineseJournal(name string) bool {
	return reChinese.MatchString(name)
}

func yesNo(v string) string {
	if strings.TrimSpace(v) == "" {
		return "否"
	}
	return "是"
}

func orUnknown(v string) string {
	if strings.TrimSpace(v) == "" {
		return "未知"
	}
	return strings.TrimSpace(v)
}

func ExtraLines(r Rank, chinese bool) []string {
	var out []string
	add := func(k, v string) {
		if strings.TrimSpace(v) == "" {
			return
		}
		out = append(out, k+": "+v)
	}
	if chinese {
		add("EI", yesNo(r.Official["eii"]))
		add("中文核心期刊/北大核心", yesNo(r.Official["pku"]))
		add("CSSCI/南大核心", yesNo(r.Official["cssci"]))
		if v := r.Official["cscd"]; v != "" {
			add("CSCD", "是")
		} else {
			add("CSCD", "否")
		}
		add("中国科技核心期刊", yesNo(r.Official["zhongguokejihexin"]))
	} else {
		add("JCR分区", orUnknown(r.Official["sci"]))
		add("中科院分区升级版", orUnknown(r.Official["sciUp"]))
		add("中科院分区基础版", orUnknown(r.Official["sciBase"]))
		add("影响因子", orUnknown(r.Official["sciif"]))
		add("5年影响因子", orUnknown(r.Official["sciif5"]))
		add("EI", yesNo(r.Official["eii"]))
	}
	add("A&HCI", yesNo(r.Official["ahci"]))
	add("ESCI", yesNo(r.Official["esci"]))
	add("AMI", r.Official["ami"])
	add("SSCI", r.Official["ssci"])
	add("CCF", strings.TrimSpace(reCCF.ReplaceAllString(r.Official["ccf"], "")))
	add("ABS", r.Official["ajg"])
	add("FMS", r.Official["fms"])
	add("UTD24", yesNo(r.Official["utd24"]))
	add("FT50", yesNo(r.Official["ft50"]))
	add("中科院预警", r.Official["sciwarn"])
	return out
}

func FreeExtraLines(f Free) []string {
	var out []string
	add := func(k, v string) {
		if strings.TrimSpace(v) == "" || v == "否" {
			return
		}
		out = append(out, k+": "+v)
	}
	if f.Cited > 0 {
		add("近两年篇均被引", fmtCited(f.Cited))
	}
	if f.H > 0 {
		add("h 指数", strconv.Itoa(f.H))
	}
	if f.DOAJ {
		add("DOAJ", "是")
	}
	if f.Scielo {
		add("SciELO", "是")
	}
	return out
}

func lineKey(line string) string {
	k, _, _ := strings.Cut(line, ":")
	return strings.TrimSpace(k)
}

func MergeExtra(old string, lines []string) string {
	if len(lines) == 0 {
		return old
	}
	var keep []string
	for _, line := range strings.Split(old, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if extraKeySet[lineKey(t)] {
			continue
		}
		keep = append(keep, t)
	}
	out := append([]string(nil), lines...)
	out = append(out, keep...)
	return strings.Join(out, "\n")
}
