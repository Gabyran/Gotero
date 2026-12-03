package cite

import (
	"regexp"
	"strings"
)

var (
	particleGivenRe  = regexp.MustCompile(`^([^ ]+(?:ʻ |’ | |' ) *)(.+)$`)
	particleFamilyRe = regexp.MustCompile(`^([^ ]+(?:\-|ʻ|’| |') *)(.+)$`)
	firstLetterRe    = regexp.MustCompile(`^[-ʻ’'\s]*(.)`)
	givenSuffixRe    = regexp.MustCompile(`(\s*,!*\s*)`)
	spaceRe          = regexp.MustCompile(`\s*`)
)

type particleSplit struct {
	hasParticle bool
	nameValue   string
	particles   []string
}

func splitParticles(nameValue string, firstNameFlag bool) particleSplit {
	original := nameValue
	particleList := []string{}
	rex := particleFamilyRe
	if firstNameFlag {
		nameValue = reverseString(nameValue)
		rex = particleGivenRe
	}
	match := rex.FindStringSubmatch(nameValue)
	for match != nil {
		m1 := match[1]
		if firstNameFlag {
			m1 = reverseString(m1)
		}
		firstChar := ""
		if m1 != "" {
			if sub := firstLetterRe.FindStringSubmatch(m1); sub != nil {
				firstChar = sub[1]
			}
		}
		hasParticle := false
		if firstChar != "" {
			hasParticle = strings.ToUpper(firstChar) != firstChar
		}
		if !hasParticle {
			break
		}
		if firstNameFlag {
			particleList = append(particleList, original[len(original)-len(m1):])
			original = original[:len(original)-len(m1)]
		} else {
			particleList = append(particleList, original[:len(m1)])
			original = original[len(m1):]
		}
		nameValue = match[2]
		match = rex.FindStringSubmatch(nameValue)
	}
	if firstNameFlag {
		nameValue = reverseString(nameValue)
		reverseStrings(particleList)
		for i := 1; i < len(particleList); i++ {
			if strings.HasPrefix(particleList[i], " ") {
				particleList[i-1] += " "
			}
		}
		for i := range particleList {
			if strings.HasPrefix(particleList[i], " ") {
				particleList[i] = particleList[i][1:]
			}
		}
		nameValue = original[:len(nameValue)]
	} else if len(nameValue) >= len(original) {
		nameValue = original
	} else {
		nameValue = original[len(original)-len(nameValue):]
	}
	return particleSplit{hasParticle: len(particleList) > 0, nameValue: nameValue, particles: particleList}
}

func reverseString(value string) string {
	runes := []rune(value)
	for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
		runes[i], runes[j] = runes[j], runes[i]
	}
	return string(runes)
}

func reverseStrings(values []string) {
	for i, j := 0, len(values)-1; i < j; i, j = i+1, j-1 {
		values[i], values[j] = values[j], values[i]
	}
}

func trimLast(value string) string {
	lastChar := ""
	if value != "" {
		lastChar = value[len(value)-1:]
	}
	trimmed := strings.TrimSpace(value)
	if lastChar == " " && trimmed != "" {
		last := trimmed[len(trimmed)-1:]
		if last == "'" || last == "’" {
			trimmed += " "
		}
	}
	return trimmed
}

func parseSuffix(name map[string]any) {
	suffix, _ := name["suffix"].(string)
	given, _ := name["given"].(string)
	if suffix != "" || given == "" {
		return
	}
	match := givenSuffixRe.FindStringSubmatch(given)
	if match == nil {
		return
	}
	idx := strings.Index(given, match[1])
	possibleSuffix := given[idx+len(match[1]):]
	possibleComma := spaceRe.ReplaceAllString(given[idx:idx+len(match[1])], "")
	if strings.ReplaceAll(possibleSuffix, ".", "") == "et al" && name["dropping-particle"] == nil {
		name["dropping-particle"] = possibleSuffix
		name["comma-dropping-particle"] = ","
	} else {
		if len(possibleComma) == 2 {
			name["comma-suffix"] = true
		}
		name["suffix"] = possibleSuffix
	}
	name["given"] = given[:idx]
}

func ParseParticles(name map[string]any) {
	family, _ := name["family"].(string)
	result := splitParticles(family, false)
	name["family"] = result.nameValue
	if particle := trimLast(strings.Join(result.particles, "")); particle != "" {
		name["non-dropping-particle"] = particle
	}
	parseSuffix(name)
	given, _ := name["given"].(string)
	result = splitParticles(given, true)
	name["given"] = result.nameValue
	if particle := strings.TrimSpace(strings.Join(result.particles, "")); particle != "" {
		name["dropping-particle"] = particle
	}
}
