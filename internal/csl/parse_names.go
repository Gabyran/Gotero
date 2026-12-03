package csl

import (
	"regexp"
	"strings"
)

var (
	reParticleFamily = regexp.MustCompile(`^([^ ]+(?:-|\x{02bb}|\x{2019}| |') *)(.+)$`)
	reParticleGiven  = regexp.MustCompile(`([^ ]+(?:\x{02bb} |\x{2019} | |' ) *)$`)
	reParticleLead   = regexp.MustCompile(`^[-'\x{02bb}\x{2019}\s]+`)
	reGivenSuffix    = regexp.MustCompile(`\s*,!*\s*`)
)

func splitFamilyParticles(family string) (string, string) {
	rest := family
	var parts []string
	for {
		m := reParticleFamily.FindStringSubmatch(rest)
		if m == nil {
			break
		}
		head := m[1]
		probe := reParticleLead.ReplaceAllString(head, "")
		if probe == "" {
			break
		}
		first := []rune(probe)[0]
		if string(first) == strings.ToUpper(string(first)) {
			break
		}
		parts = append(parts, head)
		rest = m[2]
	}
	if len(parts) == 0 {
		return family, ""
	}
	particle := trimParticle(strings.Join(parts, ""))
	if particle == "" {
		return family, ""
	}
	return rest, particle
}

func splitGivenParticles(given string) (string, string) {
	rest := given
	var parts []string
	for {
		loc := reParticleGiven.FindStringIndex(rest)
		if loc == nil || loc[0] == 0 {
			break
		}
		head := rest[loc[0]:]
		probe := reParticleLead.ReplaceAllString(head, "")
		if probe == "" {
			break
		}
		first := []rune(probe)[0]
		if string(first) == strings.ToUpper(string(first)) {
			break
		}
		parts = append([]string{head}, parts...)
		rest = rest[:loc[0]]
	}
	if len(parts) == 0 {
		return given, ""
	}
	return rest, strings.TrimSpace(strings.Join(parts, ""))
}

func trimParticle(s string) string {
	last := ""
	if s != "" {
		last = s[len(s)-1:]
	}
	s = strings.TrimSpace(s)
	if last == " " && (strings.HasSuffix(s, "'") || strings.HasSuffix(s, "\u2019")) {
		s += " "
	}
	return s
}

func parseNameSuffix(nv *nameValue) {
	if nv.suffix != "" || nv.given == "" {
		return
	}
	loc := reGivenSuffix.FindStringIndex(nv.given)
	if loc == nil {
		return
	}
	comma := strings.ReplaceAll(nv.given[loc[0]:loc[1]], " ", "")
	possible := strings.TrimSpace(nv.given[loc[1]:])
	if possible == "" {
		return
	}
	if strings.ReplaceAll(possible, ".", "") == "et al" && nv.droppingParticle == "" {
		nv.droppingParticle = possible
		return
	}
	if len(comma) == 2 {
		nv.commaSuffix = true
	}
	nv.suffix = possible
	nv.given = strings.TrimRight(nv.given[:loc[0]], " ")
}

func parseNameParticles(nv *nameValue) {
	if nv.literal != "" || nv.family == "" {
		return
	}
	if strings.HasPrefix(nv.family, "\"") && strings.HasSuffix(nv.family, "\"") {
		nv.family = strings.TrimSuffix(strings.TrimPrefix(nv.family, "\""), "\"")
		return
	}
	if nv.nonDroppingParticle == "" && nv.given != "" {
		fam, ndp := splitFamilyParticles(nv.family)
		if ndp != "" {
			nv.family = fam
			nv.nonDroppingParticle = ndp
		}
	}
	parseNameSuffix(nv)
	given, dp := splitGivenParticles(nv.given)
	if dp != "" {
		nv.given = given
		if nv.droppingParticle == "" {
			nv.droppingParticle = dp
		}
	}
}
