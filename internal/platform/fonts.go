package platform

type FontKind int

const (
	FontSans FontKind = iota
	FontSerif
	FontMono
)

func FontStack(goos string, kind FontKind) string {
	switch Normalize(goos) {
	case Darwin:
		switch kind {
		case FontMono:
			return `"SF Mono", Menlo, Monaco, monospace`
		case FontSerif:
			return `Georgia, "Songti SC", "STSong", serif`
		}
		return `-apple-system, "PingFang SC", "Helvetica Neue", sans-serif`
	case Windows:
		switch kind {
		case FontMono:
			return `Consolas, "Cascadia Mono", "Courier New", monospace`
		case FontSerif:
			return `Georgia, SimSun, serif`
		}
		return `"Microsoft YaHei UI", "Microsoft YaHei", "Segoe UI", sans-serif`
	}
	switch kind {
	case FontMono:
		return `"DejaVu Sans Mono", "Noto Sans Mono", monospace`
	case FontSerif:
		return `"Noto Serif CJK SC", "Source Han Serif SC", serif`
	}
	return `"Noto Sans CJK SC", "Noto Sans", "DejaVu Sans", sans-serif`
}

func FontFamily(goos string, kind FontKind) string {
	switch Normalize(goos) {
	case Darwin:
		switch kind {
		case FontMono:
			return "Menlo"
		case FontSerif:
			return "Songti SC"
		}
		return "PingFang SC"
	case Windows:
		switch kind {
		case FontMono:
			return "Consolas"
		case FontSerif:
			return "SimSun"
		}
		return "Microsoft YaHei UI"
	}
	switch kind {
	case FontMono:
		return "Noto Sans Mono"
	case FontSerif:
		return "Noto Serif CJK SC"
	}
	return "Noto Sans CJK SC"
}
