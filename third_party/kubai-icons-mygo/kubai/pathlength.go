package kubai

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	rePathTag     = regexp.MustCompile(`<path\b[^>]*\bpathLength="([^"]+)"[^>]*>`)
	reAttrD       = regexp.MustCompile(`\bd="([^"]+)"`)
	reAttrPathLen = regexp.MustCompile(`\s*\bpathLength="[^"]*"`)
	reAttrDashArr = regexp.MustCompile(`\bstroke-dasharray="([^"]+)"`)
	reAttrDashOff = regexp.MustCompile(`\bstroke-dashoffset="([^"]+)"`)
	rePathToken   = regexp.MustCompile(`[a-zA-Z]|[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?`)
	reNumToken    = regexp.MustCompile(`[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?`)
)

func expandPathLength(svg string) string {
	if !strings.Contains(svg, "pathLength=") {
		return svg
	}
	return rePathTag.ReplaceAllStringFunc(svg, func(tag string) string {
		m := rePathTag.FindStringSubmatch(tag)
		if len(m) < 2 {
			return tag
		}
		declared, err := strconv.ParseFloat(m[1], 64)
		if err != nil || declared <= 0 {
			return tag
		}
		dm := reAttrD.FindStringSubmatch(tag)
		if len(dm) < 2 {
			return tag
		}
		actual := svgPathLength(dm[1])
		if actual <= 0 {
			return tag
		}
		scale := actual / declared
		out := reAttrPathLen.ReplaceAllString(tag, "")
		out = reAttrDashArr.ReplaceAllStringFunc(out, func(attr string) string {
			sub := reAttrDashArr.FindStringSubmatch(attr)
			return `stroke-dasharray="` + scaleNumbers(sub[1], scale) + `"`
		})
		out = reAttrDashOff.ReplaceAllStringFunc(out, func(attr string) string {
			sub := reAttrDashOff.FindStringSubmatch(attr)
			return `stroke-dashoffset="` + scaleNumbers(sub[1], scale) + `"`
		})
		return out
	})
}

func scaleNumbers(s string, scale float64) string {
	return reNumToken.ReplaceAllStringFunc(s, func(tok string) string {
		v, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			return tok
		}
		return strconv.FormatFloat(math.Round(v*scale*1000)/1000, 'f', -1, 64)
	})
}

func svgPathLength(d string) float64 {
	toks := rePathToken.FindAllString(d, -1)
	var (
		total          float64
		cx, cy         float64
		sx, sy         float64
		cmd            byte
		i              int
		hasStart       bool
		prevCX, prevCY float64
		prevCmd        byte
	)
	nextF := func() (float64, bool) {
		if i >= len(toks) {
			return 0, false
		}
		v, err := strconv.ParseFloat(toks[i], 64)
		if err != nil {
			return 0, false
		}
		i++
		return v, true
	}
	for i < len(toks) {
		t := toks[i]
		if len(t) == 1 && ((t[0] >= 'a' && t[0] <= 'z') || (t[0] >= 'A' && t[0] <= 'Z')) {
			cmd = t[0]
			i++
		}
		switch cmd {
		case 'M', 'm':
			x, ok1 := nextF()
			y, ok2 := nextF()
			if !ok1 || !ok2 {
				return total
			}
			if cmd == 'm' {
				x += cx
				y += cy
			}
			cx, cy = x, y
			sx, sy = x, y
			hasStart = true
			if cmd == 'M' {
				cmd = 'L'
			} else {
				cmd = 'l'
			}
			prevCmd = 'M'
		case 'L', 'l':
			x, ok1 := nextF()
			y, ok2 := nextF()
			if !ok1 || !ok2 {
				return total
			}
			if cmd == 'l' {
				x += cx
				y += cy
			}
			total += math.Hypot(x-cx, y-cy)
			cx, cy = x, y
			prevCmd = 'L'
		case 'H', 'h':
			x, ok := nextF()
			if !ok {
				return total
			}
			if cmd == 'h' {
				x += cx
			}
			total += math.Abs(x - cx)
			cx = x
			prevCmd = 'H'
		case 'V', 'v':
			y, ok := nextF()
			if !ok {
				return total
			}
			if cmd == 'v' {
				y += cy
			}
			total += math.Abs(y - cy)
			cy = y
			prevCmd = 'V'
		case 'C', 'c':
			x1, ok1 := nextF()
			y1, ok2 := nextF()
			x2, ok3 := nextF()
			y2, ok4 := nextF()
			x, ok5 := nextF()
			y, ok6 := nextF()
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
				return total
			}
			if cmd == 'c' {
				x1 += cx
				y1 += cy
				x2 += cx
				y2 += cy
				x += cx
				y += cy
			}
			total += cubicLength(cx, cy, x1, y1, x2, y2, x, y)
			prevCX, prevCY = x2, y2
			cx, cy = x, y
			prevCmd = 'C'
		case 'S', 's':
			x2, ok1 := nextF()
			y2, ok2 := nextF()
			x, ok3 := nextF()
			y, ok4 := nextF()
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return total
			}
			x1, y1 := cx, cy
			if prevCmd == 'C' || prevCmd == 'S' {
				x1 = 2*cx - prevCX
				y1 = 2*cy - prevCY
			}
			if cmd == 's' {
				x2 += cx
				y2 += cy
				x += cx
				y += cy
			}
			total += cubicLength(cx, cy, x1, y1, x2, y2, x, y)
			prevCX, prevCY = x2, y2
			cx, cy = x, y
			prevCmd = 'S'
		case 'Q', 'q':
			x1, ok1 := nextF()
			y1, ok2 := nextF()
			x, ok3 := nextF()
			y, ok4 := nextF()
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return total
			}
			if cmd == 'q' {
				x1 += cx
				y1 += cy
				x += cx
				y += cy
			}
			total += quadLength(cx, cy, x1, y1, x, y)
			prevCX, prevCY = x1, y1
			cx, cy = x, y
			prevCmd = 'Q'
		case 'T', 't':
			x, ok1 := nextF()
			y, ok2 := nextF()
			if !ok1 || !ok2 {
				return total
			}
			x1, y1 := cx, cy
			if prevCmd == 'Q' || prevCmd == 'T' {
				x1 = 2*cx - prevCX
				y1 = 2*cy - prevCY
			}
			if cmd == 't' {
				x += cx
				y += cy
			}
			total += quadLength(cx, cy, x1, y1, x, y)
			prevCX, prevCY = x1, y1
			cx, cy = x, y
			prevCmd = 'T'
		case 'A', 'a':
			rx, ok1 := nextF()
			ry, ok2 := nextF()
			rot, ok3 := nextF()
			large, ok4 := nextF()
			sweep, ok5 := nextF()
			x, ok6 := nextF()
			y, ok7 := nextF()
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 {
				return total
			}
			if cmd == 'a' {
				x += cx
				y += cy
			}
			total += arcLength(cx, cy, rx, ry, rot, large != 0, sweep != 0, x, y)
			cx, cy = x, y
			prevCmd = 'A'
		case 'Z', 'z':
			if hasStart {
				total += math.Hypot(sx-cx, sy-cy)
				cx, cy = sx, sy
			}
			prevCmd = 'Z'
		default:
			i++
		}
	}
	return total
}

func cubicLength(x0, y0, x1, y1, x2, y2, x3, y3 float64) float64 {
	const steps = 24
	px, py := x0, y0
	total := 0.0
	for k := 1; k <= steps; k++ {
		t := float64(k) / steps
		u := 1 - t
		x := u*u*u*x0 + 3*u*u*t*x1 + 3*u*t*t*x2 + t*t*t*x3
		y := u*u*u*y0 + 3*u*u*t*y1 + 3*u*t*t*y2 + t*t*t*y3
		total += math.Hypot(x-px, y-py)
		px, py = x, y
	}
	return total
}

func quadLength(x0, y0, x1, y1, x2, y2 float64) float64 {
	const steps = 16
	px, py := x0, y0
	total := 0.0
	for k := 1; k <= steps; k++ {
		t := float64(k) / steps
		u := 1 - t
		x := u*u*x0 + 2*u*t*x1 + t*t*x2
		y := u*u*y0 + 2*u*t*y1 + t*t*y2
		total += math.Hypot(x-px, y-py)
		px, py = x, y
	}
	return total
}

func arcLength(x1, y1, rx, ry, rotDeg float64, largeArc, sweep bool, x2, y2 float64) float64 {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 {
		return math.Hypot(x2-x1, y2-y1)
	}
	phi := rotDeg * math.Pi / 180
	cosP, sinP := math.Cos(phi), math.Sin(phi)
	dx2, dy2 := (x1-x2)/2, (y1-y2)/2
	x1p := cosP*dx2 + sinP*dy2
	y1p := -sinP*dx2 + cosP*dy2
	lam := (x1p*x1p)/(rx*rx) + (y1p*y1p)/(ry*ry)
	if lam > 1 {
		s := math.Sqrt(lam)
		rx *= s
		ry *= s
	}
	num := max(0, rx*rx*ry*ry-rx*rx*y1p*y1p-ry*ry*x1p*x1p)
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	coef := 0.0
	if den > 0 {
		coef = math.Sqrt(num / den)
	}
	if largeArc == sweep {
		coef = -coef
	}
	cxp := coef * (rx * y1p / ry)
	cyp := coef * -(ry * x1p / rx)
	angle := func(ux, uy, vx, vy float64) float64 {
		dot := ux*vx + uy*vy
		mag := math.Hypot(ux, uy) * math.Hypot(vx, vy)
		if mag == 0 {
			return 0
		}
		c := max(-1, min(1, dot/mag))
		a := math.Acos(c)
		if ux*vy-uy*vx < 0 {
			a = -a
		}
		return a
	}
	theta1 := angle(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dtheta := angle((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dtheta > 0 {
		dtheta -= 2 * math.Pi
	} else if sweep && dtheta < 0 {
		dtheta += 2 * math.Pi
	}
	const steps = 24
	px, py := x1, y1
	total := 0.0
	cx := cosP*cxp - sinP*cyp + (x1+x2)/2
	cy := sinP*cxp + cosP*cyp + (y1+y2)/2
	for k := 1; k <= steps; k++ {
		th := theta1 + dtheta*float64(k)/steps
		ex, ey := rx*math.Cos(th), ry*math.Sin(th)
		x := cosP*ex - sinP*ey + cx
		y := sinP*ex + cosP*ey + cy
		total += math.Hypot(x-px, y-py)
		px, py = x, y
	}
	return total
}
