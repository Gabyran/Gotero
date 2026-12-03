package attachname

import (
	"regexp"
	"runtime"
	"strings"

	"golang.org/x/text/unicode/norm"
	"gotero/internal/connector"
	"gotero/internal/platform"
	"gotero/internal/zschema"
)

const (
	and  = "和"
	etAl = "等"
)

var (
	yearRE      = regexp.MustCompile(`(?:^|\D)(\d{4})(?:\D|$)`)
	forbiddenRE = regexp.MustCompile(`[/\\?*:|"<>]`)
	spacesRE    = regexp.MustCompile(`[\r\n\t]+`)
	thinRE      = regexp.MustCompile(`[\x{2000}-\x{200A}\x{2028}\x{2029}\x{00A0}]`)
	zeroRE      = regexp.MustCompile(`[\x{200B}-\x{200E}\x{2068}\x{2069}]`)
	controlRE   = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f\x7f-\x9f\x{fffe}\x{ffff}]`)
	deviceRE    = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9¹²³]|lpt[0-9¹²³])$`)
)

const windowsNameLimit = 120

func FirstCreator(itemType string, creators []connector.Creator) string {
	primary := "author"
	if sc, err := zschema.Load(); err == nil {
		primary = sc.PrimaryCreatorType(itemType)
	}
	for _, role := range []string{primary, "editor", "contributor"} {
		var names []string
		for _, c := range creators {
			if c.CreatorType == role || (c.CreatorType == "" && role == "author") {
				if n := creatorName(c); n != "" {
					names = append(names, n)
				}
			}
		}
		switch len(names) {
		case 0:
			continue
		case 1:
			return names[0]
		case 2:
			return names[0] + " " + and + " " + names[1]
		}
		return names[0] + " " + etAl
	}
	return ""
}

func creatorName(c connector.Creator) string {
	if c.LastName != "" {
		return strings.TrimSpace(c.LastName)
	}
	if c.Name != "" {
		return strings.TrimSpace(c.Name)
	}
	return strings.TrimSpace(c.FirstName)
}

func Year(date string) string {
	m := yearRE.FindStringSubmatch(date)
	if m == nil || m[1] == "0000" {
		return ""
	}
	return m[1]
}

func Base(data connector.ItemData) string {
	out, _ := Format(DefaultTemplate, data)
	return out
}

func primaryRole(itemType string) string {
	if sc, err := zschema.Load(); err == nil {
		return sc.PrimaryCreatorType(itemType)
	}
	return "author"
}

func Valid(name string) string {
	return ValidFor(runtime.GOOS, name)
}

func ValidFor(goos, name string) string {
	name = forbiddenRE.ReplaceAllString(name, "")
	name = spacesRE.ReplaceAllString(name, " ")
	name = thinRE.ReplaceAllString(name, " ")
	name = zeroRE.ReplaceAllString(name, "")
	name = controlRE.ReplaceAllString(name, "")
	name = strings.ToValidUTF8(name, "")
	name = norm.NFC.String(name)
	name = strings.TrimPrefix(name, ".")
	name = strings.TrimSpace(name)
	if platform.Normalize(goos) == platform.Windows {
		name = strings.TrimRight(name, " .")
		if deviceRE.MatchString(name) {
			name = "_" + name
		}
		if rs := []rune(name); len(rs) > windowsNameLimit {
			name = strings.TrimRight(string(rs[:windowsNameLimit]), " .")
		}
	}
	if name == "" || name == "." || name == ".." {
		return "_"
	}
	return name
}

func Rename(data connector.ItemData, current string) string {
	return RenameWith(DefaultTemplate, data, current)
}
