package ris

import (
	"regexp"
	"strings"
)

var (
	proCiteTagSplitRe = regexp.MustCompile(`([A-Za-z,\s]+)\s*:\s*([\s\S]*)`)
	proCiteAuthorsRe  = regexp.MustCompile(`;\s*`)
	roleStripRe       = regexp.MustCompile(`(?i)s\b|\.|\s+by\b|with an\s*`)
	roleSplitRe       = regexp.MustCompile(`\s*(?:,|and)\s*`)
	extentUnitsRe     = regexp.MustCompile(`(?i)^(\d+)\s*(pages?|p(?:p|gs?)?|vols?|volumes?)\.?$`)
	extentNumberRe    = regexp.MustCompile(`^\s*\d+\s*$`)
	packagingUnitsRe  = regexp.MustCompile(`(?i):\s*(pages?|p(?:p|gs?)?|vols?|volumes?)\.?\s*$`)
)

type proCiteCleaner struct {
	mode bool
}

func (c *proCiteCleaner) changeTag(e *entry, at int, toTags []string) {
	e.changeTag(at, toTags)
	c.mode = true
}

func (c *proCiteCleaner) cleanTags(e *entry, itemType string) {
	if c.mode {
		if ty, ok := e.first("TY"); ok && (ty.value == "CHAP" || ty.value == "BOOK") {
			if len(e.tags["VL"]) > 0 {
				e.changeAllTags("VL", "ET")
			}
		}
	}

	var extentOfWork, packagingMethod *tagValue
	for i := 0; i < len(e.pairs); i++ {
		p := e.pairs[i]
		if p.tag != "N1" {
			continue
		}
		m := proCiteTagSplitRe.FindStringSubmatch(strings.TrimSpace(p.value))
		if m == nil {
			continue
		}
		switch m[1] {
		case "Author, Subsidiary", "Author, Monographic":
			risTag := "A1"
			if _, ok := e.first("A1"); ok {
				if _, ok := e.first("A2"); ok {
					risTag = "A3"
				} else {
					risTag = "A2"
				}
			}
			authors := proCiteAuthorsRe.Split(m[2], -1)
			c.changeTag(e, i, []string{risTag})
			if i >= len(e.pairs) {
				break
			}
			e.pairs[i].value = fixAuthor(authors[0])
			for j := 1; j < len(authors); j++ {
				dup := &tagValue{tag: e.pairs[i].tag, value: authors[j], raw: e.pairs[i].raw}
				e.pairs = append(e.pairs, nil)
				copy(e.pairs[i+j+1:], e.pairs[i+j:])
				e.pairs[i+j] = dup
				e.tags[dup.tag] = append(e.tags[dup.tag], dup)
			}
			i += len(authors) - 1
		case "Artist Role", "Series Editor Role", "Editor/Compiler Role", "Cartographer Role",
			"Composer Role", "Producer Role", "Director Role", "Performer Role", "Author Role":
			roles := normalizeAuthorRole(m[2])
			var risTags []string
			fail := false
			for _, role := range roles {
				roleName, ok := proCiteAuthorRole[role]
				if !ok {
					continue
				}
				tag := importFields.reverseLookup(itemType, "creators/"+roleName)
				if tag == "" {
					fail = true
					break
				}
				if !containsString(risTags, tag) {
					risTags = append(risTags, tag)
				}
			}
			if fail || len(risTags) == 0 {
				continue
			}
			added, count := c.remapPrecedingTags(e, i, []string{"A1", "A2", "A3"}, risTags)
			if added {
				c.changeTag(e, i, nil)
				i--
				if count > 0 {
					i += count
				}
			}
		case "Record ID", "Record Number":
			c.changeTag(e, i, []string{"ID"})
			e.pairs[i].value = m[2]
		case "Notes":
			e.pairs[i].value = m[2]
		case "Connective Phrase":
			if strings.ToLower(strings.TrimSpace(m[2])) == "in" {
				c.changeTag(e, i, nil)
				i--
			}
		case "Extent of Work":
			extentOfWork = e.pairs[i]
		case "Packaging Method":
			packagingMethod = e.pairs[i]
		default:
			field, ok := proCiteFieldMap[m[1]]
			if !ok {
				continue
			}
			tag := importFields.reverseLookup(itemType, field)
			if tag == "" {
				continue
			}
			c.changeTag(e, i, []string{tag})
			e.pairs[i].value = m[2]
		}
	}

	if extentOfWork != nil {
		extent := ""
		if mm := proCiteTagSplitRe.FindStringSubmatch(extentOfWork.value); mm != nil {
			extent = mm[2]
		}
		units := ""
		deletePackagingMethod := false
		if m := extentUnitsRe.FindStringSubmatch(extent); m != nil {
			if strings.HasPrefix(strings.ToLower(m[2]), "p") {
				units = "numPages"
			} else {
				units = "numberOfVolumes"
			}
			extent = m[1]
		} else if packagingMethod != nil && extentNumberRe.MatchString(extent) {
			if m := packagingUnitsRe.FindStringSubmatch(packagingMethod.value); m != nil {
				if strings.HasPrefix(strings.ToLower(m[1]), "p") {
					units = "numPages"
				} else {
					units = "numberOfVolumes"
				}
				extent = strings.TrimSpace(extent)
				deletePackagingMethod = true
			}
		}
		if units != "" {
			if tag := importFields.reverseLookup(itemType, units); tag != "" {
				extentOfWork.value = extent
				c.changeTag(e, e.indexOf(extentOfWork), []string{tag})
				if deletePackagingMethod {
					c.changeTag(e, e.indexOf(packagingMethod), nil)
				}
			}
		}
	}

	if !c.mode {
		return
	}

	ty := ""
	if tv, ok := e.first("TY"); ok {
		ty = tv.value
	}

	if ty == "CHAP" {
		titleTags := []string{"T3", "T2", "TI"}
		for i := 0; i < len(e.pairs) && len(titleTags) > 0; i++ {
			tag := e.pairs[i].tag
			if tag != "TI" && tag != "T1" && tag != "T2" && tag != "T3" {
				continue
			}
			newTag := titleTags[len(titleTags)-1]
			titleTags = titleTags[:len(titleTags)-1]
			if tag == newTag {
				continue
			}
			c.changeTag(e, i, []string{newTag})
		}
	}

	if ty == "BOOK" && len(e.tags["IS"]) > 0 {
		e.changeAllTags("IS", "VL")
	}

	if (ty == "CHAP" || ty == "BOOK") && len(e.tags["VL"]) > 1 {
		c.changeTag(e, e.indexOf(e.tags["VL"][0]), []string{"ET"})
	}

	if ty == "COMP" && len(e.tags["IS"]) > 0 {
		e.changeAllTags("IS", "ET")
	}

	if ty == "BILL" {
		if len(e.tags["CY"]) > 0 {
			e.changeAllTags("CY", "T2")
		}
		if len(e.tags["VL"]) > 0 {
			e.changeAllTags("VL", "M1")
		}
		if len(e.tags["SP"]) > 0 {
			e.changeAllTags("SP", "SE")
		}
	}

	if ty == "ART" && len(e.tags["M1"]) > 0 {
		e.changeAllTags("M1", "M3")
	}
}

func (c *proCiteCleaner) remapPrecedingTags(e *entry, start int, allowedTags, risTags []string) (bool, int) {
	tag := ""
	added := 0
	for i := start - 1; i >= 0; i-- {
		if tag != "" && e.pairs[i].tag != tag {
			if added > 0 {
				return true, added
			}
			return true, 0
		}
		tag = e.pairs[i].tag
		if !containsString(allowedTags, tag) {
			return false, 0
		}
		c.changeTag(e, i, risTags)
		added += len(risTags) - 1
	}
	if tag != "" {
		if added > 0 {
			return true, added
		}
		return true, 0
	}
	return false, 0
}

func normalizeAuthorRole(role string) []string {
	cleaned := roleStripRe.ReplaceAllString(strings.ToLower(role), "")
	return roleSplitRe.Split(cleaned, -1)
}

func fixAuthor(author string) string {
	if strings.Contains(author, ",") || !strings.Contains(strings.TrimSpace(author), " ") {
		return author
	}
	author = strings.TrimSpace(author)
	idx := strings.LastIndex(author, " ")
	return author[idx+1:] + ", " + author[:idx]
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func endNoteClean(e *entry) {
	ty, ok := e.first("TY")
	if !ok || ty.value != "EDBOOK" {
		return
	}
	au := e.tags["AU"]
	for i := len(au) - 1; i >= 0; i-- {
		e.changeTag(e.indexOf(au[i]), []string{"A3"})
	}
}

func citaviClean(e *entry) {
	if len(e.tags["CN"]) > 0 || len(e.tags["DP"]) > 0 {
		return
	}
	if len(e.tags["H1"]) == 0 && len(e.tags["H2"]) == 0 {
		return
	}
	if len(e.tags["H1"]) == 0 {
		e.changeTag(e.indexOf(e.tags["H2"][0]), []string{"CN"})
		return
	}
	for i := 0; i < len(e.pairs)-1; i++ {
		if e.pairs[i].tag == "H1" && e.pairs[i+1].tag == "H2" {
			e.changeTag(i, []string{"DP"})
			e.changeTag(i+1, []string{"CN"})
			return
		}
	}
}
