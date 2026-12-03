package type1

import (
	"fmt"

	"gotero/internal/pdf/geom"
)

const (
	maxStack     = 64
	maxCallDepth = 16
	maxOps       = 1 << 18
	widthOps     = 1 << 12
)

var (
	errStackOverflow  = fmt.Errorf("%w: operand stack overflow", ErrCharstring)
	errStackUnderflow = fmt.Errorf("%w: operand stack underflow", ErrCharstring)
	errCallDepth      = fmt.Errorf("%w: subroutines nested too deeply", ErrCharstring)
	errBadSubr        = fmt.Errorf("%w: undefined subroutine", ErrCharstring)
	errTruncated      = fmt.Errorf("%w: truncated", ErrCharstring)
	errBudget         = fmt.Errorf("%w: operation limit exceeded", ErrCharstring)
	errSeac           = fmt.Errorf("%w: bad seac", ErrCharstring)
)

const (
	opHstem           = 1
	opVstem           = 3
	opVmoveto         = 4
	opRlineto         = 5
	opHlineto         = 6
	opVlineto         = 7
	opRrcurveto       = 8
	opClosepath       = 9
	opCallsubr        = 10
	opReturn          = 11
	opEscape          = 12
	opHsbw            = 13
	opEndchar         = 14
	opRmoveto         = 21
	opHmoveto         = 22
	opVhcurveto       = 30
	opHvcurveto       = 31
	opDotsection      = 32 + 0
	opVstem3          = 32 + 1
	opHstem3          = 32 + 2
	opSeac            = 32 + 6
	opSbw             = 32 + 7
	opDiv             = 32 + 12
	opCallothersubr   = 32 + 16
	opPop             = 32 + 17
	opSetcurrentpoint = 32 + 33
)

type interp struct {
	f         *Font
	path      *geom.Path
	stack     [maxStack]float64
	sp        int
	ps        [maxStack]float64
	psn, psi  int
	x, y      float64
	ox, oy    float64
	sbx       float64
	width     float64
	hasWidth  bool
	open      bool
	flex      bool
	flexN     int
	flexX     float64
	flexY     float64
	flexPts   [7]geom.Point
	budget    int
	inSeac    bool
	widthOnly bool
}

func (in *interp) push(v float64) error {
	if in.sp >= maxStack {
		return errStackOverflow
	}
	in.stack[in.sp] = v
	in.sp++
	return nil
}

func (in *interp) args(n int) ([]float64, error) {
	if in.sp < n {
		return nil, errStackUnderflow
	}
	return in.stack[in.sp-n : in.sp], nil
}

func (in *interp) begin() {
	if in.open {
		return
	}
	in.open = true
	if in.path != nil {
		in.path.MoveTo(in.x+in.ox, in.y+in.oy)
	}
}

func (in *interp) moveTo(dx, dy float64) {
	in.x += dx
	in.y += dy
	if !in.flex {
		in.closePath()
	}
}

func (in *interp) lineTo(dx, dy float64) {
	in.begin()
	in.x += dx
	in.y += dy
	if in.path != nil {
		in.path.LineTo(in.x+in.ox, in.y+in.oy)
	}
}

func (in *interp) curveTo(dx1, dy1, dx2, dy2, dx3, dy3 float64) {
	in.begin()
	x1, y1 := in.x+dx1, in.y+dy1
	x2, y2 := x1+dx2, y1+dy2
	in.x, in.y = x2+dx3, y2+dy3
	if in.path != nil {
		in.path.CubeTo(x1+in.ox, y1+in.oy, x2+in.ox, y2+in.oy, in.x+in.ox, in.y+in.oy)
	}
}

func (in *interp) closePath() {
	if !in.open {
		return
	}
	in.open = false
	if in.path != nil {
		in.path.Close()
	}
}

func (in *interp) endFlex() {
	if !in.flex {
		return
	}
	in.flex = false
	if !in.open {
		in.open = true
		if in.path != nil {
			in.path.MoveTo(in.flexX+in.ox, in.flexY+in.oy)
		}
	}
	if in.path == nil {
		return
	}
	if in.flexN < 7 {
		in.path.LineTo(in.x+in.ox, in.y+in.oy)
		return
	}
	p := &in.flexPts
	o := geom.Point{X: in.ox, Y: in.oy}
	in.path.CubeTo(p[1].X+o.X, p[1].Y+o.Y, p[2].X+o.X, p[2].Y+o.Y, p[3].X+o.X, p[3].Y+o.Y)
	in.path.CubeTo(p[4].X+o.X, p[4].Y+o.Y, p[5].X+o.X, p[5].Y+o.Y, p[6].X+o.X, p[6].Y+o.Y)
}

func (in *interp) otherSubr(num int, args []float64) {
	in.psn, in.psi = 0, 0
	switch num {
	case 0:
		if in.flex && in.flexN == 7 {
			in.x, in.y = in.flexPts[6].X, in.flexPts[6].Y
		}
		in.endFlex()
		in.ps[0], in.ps[1] = in.x, in.y
		in.psn = 2
	case 1:
		in.flex = true
		in.flexN = 0
		in.flexX, in.flexY = in.x, in.y
	case 2:
		if in.flex && in.flexN < len(in.flexPts) {
			in.flexPts[in.flexN] = geom.Point{X: in.x, Y: in.y}
			in.flexN++
		}
	case 12, 13:
		in.sp = 0
	default:
		in.psn = copy(in.ps[:], args)
	}
}

func (in *interp) reset(ox, oy float64) {
	in.sp, in.psn, in.psi = 0, 0, 0
	in.x, in.y = 0, 0
	in.ox, in.oy = ox, oy
	in.open, in.flex, in.flexN = false, false, 0
}

func (in *interp) seac(a []float64) error {
	if in.inSeac {
		return errSeac
	}
	asb, adx, ady := a[0], a[1], a[2]
	bc, ok1 := intVal(a[3])
	ac, ok2 := intVal(a[4])
	if !ok1 || !ok2 || bc < 0 || bc > 255 || ac < 0 || ac > 255 {
		return errSeac
	}
	base, ok1 := in.f.lookup(standardEncoding[bc])
	accent, ok2 := in.f.lookup(standardEncoding[ac])
	if !ok1 || !ok2 {
		return errSeac
	}
	in.closePath()
	ox, oy, sbx := in.ox, in.oy, in.sbx
	in.inSeac = true
	in.reset(ox, oy)
	_, err := in.run(base, 0)
	in.closePath()
	if err != nil {
		return err
	}
	in.reset(ox+adx+sbx-asb, oy+ady)
	_, err = in.run(accent, 0)
	in.closePath()
	return err
}

func (in *interp) run(cs []byte, depth int) (bool, error) {
	for i := 0; i < len(cs); {
		in.budget--
		if in.budget < 0 {
			return true, errBudget
		}
		b := cs[i]
		i++
		if b >= 32 {
			var v int32
			switch {
			case b <= 246:
				v = int32(b) - 139
			case b <= 250:
				if i >= len(cs) {
					return true, errTruncated
				}
				v = (int32(b)-247)*256 + int32(cs[i]) + 108
				i++
			case b <= 254:
				if i >= len(cs) {
					return true, errTruncated
				}
				v = -(int32(b)-251)*256 - int32(cs[i]) - 108
				i++
			default:
				if i+4 > len(cs) {
					return true, errTruncated
				}
				v = int32(uint32(cs[i])<<24 | uint32(cs[i+1])<<16 | uint32(cs[i+2])<<8 | uint32(cs[i+3]))
				i += 4
			}
			if err := in.push(float64(v)); err != nil {
				return true, err
			}
			continue
		}
		op := int(b)
		if b == opEscape {
			if i >= len(cs) {
				return true, errTruncated
			}
			op = 32 + int(cs[i])
			i++
		}
		done, err := in.exec(op, depth)
		if done || err != nil {
			return true, err
		}
		if op == opReturn {
			return false, nil
		}
	}
	return false, nil
}

func (in *interp) exec(op, depth int) (bool, error) {
	switch op {
	case opHstem, opVstem, opVstem3, opHstem3, opDotsection:
		in.sp = 0
	case opRmoveto:
		a, err := in.args(2)
		if err != nil {
			return true, err
		}
		in.moveTo(a[0], a[1])
		in.sp = 0
	case opHmoveto:
		a, err := in.args(1)
		if err != nil {
			return true, err
		}
		in.moveTo(a[0], 0)
		in.sp = 0
	case opVmoveto:
		a, err := in.args(1)
		if err != nil {
			return true, err
		}
		in.moveTo(0, a[0])
		in.sp = 0
	case opRlineto:
		a, err := in.args(2)
		if err != nil {
			return true, err
		}
		in.lineTo(a[0], a[1])
		in.sp = 0
	case opHlineto:
		a, err := in.args(1)
		if err != nil {
			return true, err
		}
		in.lineTo(a[0], 0)
		in.sp = 0
	case opVlineto:
		a, err := in.args(1)
		if err != nil {
			return true, err
		}
		in.lineTo(0, a[0])
		in.sp = 0
	case opRrcurveto:
		a, err := in.args(6)
		if err != nil {
			return true, err
		}
		in.curveTo(a[0], a[1], a[2], a[3], a[4], a[5])
		in.sp = 0
	case opHvcurveto:
		a, err := in.args(4)
		if err != nil {
			return true, err
		}
		in.curveTo(a[0], 0, a[1], a[2], 0, a[3])
		in.sp = 0
	case opVhcurveto:
		a, err := in.args(4)
		if err != nil {
			return true, err
		}
		in.curveTo(0, a[0], a[1], a[2], a[3], 0)
		in.sp = 0
	case opClosepath:
		in.closePath()
		in.sp = 0
	case opCallsubr:
		if in.sp < 1 {
			return true, errStackUnderflow
		}
		in.sp--
		k, ok := intVal(in.stack[in.sp])
		if !ok || k < 0 || k >= len(in.f.subrs) || in.f.subrs[k] == nil {
			return true, errBadSubr
		}
		if depth >= maxCallDepth {
			return true, errCallDepth
		}
		return in.run(in.f.subrs[k], depth+1)
	case opReturn:
	case opHsbw:
		a, err := in.args(2)
		if err != nil {
			return true, err
		}
		in.sbx, in.x, in.y = a[0], a[0], 0
		if !in.inSeac {
			in.width, in.hasWidth = a[1], true
		}
		in.sp = 0
		return in.widthOnly, nil
	case opSbw:
		a, err := in.args(4)
		if err != nil {
			return true, err
		}
		in.sbx, in.x, in.y = a[0], a[0], a[1]
		if !in.inSeac {
			in.width, in.hasWidth = a[2], true
		}
		in.sp = 0
		return in.widthOnly, nil
	case opEndchar:
		in.closePath()
		return true, nil
	case opSeac:
		a, err := in.args(5)
		if err != nil {
			return true, err
		}
		if in.widthOnly {
			return true, nil
		}
		var v [5]float64
		copy(v[:], a)
		return true, in.seac(v[:])
	case opDiv:
		a, err := in.args(2)
		if err != nil {
			return true, err
		}
		v := 0.0
		if a[1] != 0 {
			v = a[0] / a[1]
		}
		in.sp -= 2
		return false, in.push(v)
	case opCallothersubr:
		if in.sp < 2 {
			return true, errStackUnderflow
		}
		num, ok1 := intVal(in.stack[in.sp-1])
		n, ok2 := intVal(in.stack[in.sp-2])
		in.sp -= 2
		if !ok1 || !ok2 || n < 0 || n > in.sp {
			return true, errStackUnderflow
		}
		in.sp -= n
		in.otherSubr(num, in.stack[in.sp:in.sp+n])
	case opPop:
		if in.psi < in.psn {
			if err := in.push(in.ps[in.psi]); err != nil {
				return true, err
			}
			in.psi++
		}
	case opSetcurrentpoint:
		a, err := in.args(2)
		if err != nil {
			return true, err
		}
		in.x, in.y = a[0], a[1]
		in.sp = 0
	default:
		in.sp = 0
	}
	return false, nil
}
