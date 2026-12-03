package function

import (
	"errors"
	"math"

	"gotero/internal/pdf/cos"
)

type psOp uint8

const (
	opPush psOp = iota
	opIf
	opIfElse
	opJump
	opAbs
	opAdd
	opAtan
	opCeiling
	opCos
	opCvi
	opCvr
	opDiv
	opExp
	opFloor
	opIdiv
	opLn
	opLog
	opMod
	opMul
	opNeg
	opRound
	opSin
	opSqrt
	opSub
	opTruncate
	opAnd
	opOr
	opNot
	opXor
	opBitshift
	opEq
	opNe
	opGt
	opGe
	opLt
	opLe
	opTrue
	opFalse
	opCopy
	opDup
	opExch
	opIndex
	opPop
	opRoll
)

var psOps = map[string]psOp{
	"abs": opAbs, "add": opAdd, "atan": opAtan, "ceiling": opCeiling, "cos": opCos, "cvi": opCvi, "cvr": opCvr,
	"div": opDiv, "exp": opExp, "floor": opFloor, "idiv": opIdiv, "ln": opLn, "log": opLog, "mod": opMod,
	"mul": opMul, "neg": opNeg, "round": opRound, "sin": opSin, "sqrt": opSqrt, "sub": opSub, "truncate": opTruncate,
	"and": opAnd, "or": opOr, "not": opNot, "xor": opXor, "bitshift": opBitshift, "eq": opEq, "ne": opNe,
	"gt": opGt, "ge": opGe, "lt": opLt, "le": opLe, "true": opTrue, "false": opFalse, "copy": opCopy,
	"dup": opDup, "exch": opExch, "index": opIndex, "pop": opPop, "roll": opRoll,
}

type psInstr struct {
	op  psOp
	val float64
	arg int
}

type psProg []psInstr

func compilePS(data []byte) (psProg, error) {
	lx := cos.NewLexer(data)
	t, _ := lx.Next()
	if t.Kind != cos.TokBraceOpen {
		return nil, errors.New("function: postscript must start with {")
	}
	var prog psProg
	if err := compileBlock(lx, &prog, 0); err != nil {
		return nil, err
	}
	return prog, nil
}

func compileBlock(lx *cos.Lexer, prog *psProg, depth int) error {
	if depth > 32 {
		return errors.New("function: postscript nesting too deep")
	}
	for {
		t, _ := lx.Next()
		switch t.Kind {
		case cos.TokEOF:
			return errors.New("function: unterminated postscript")
		case cos.TokBraceClose:
			return nil
		case cos.TokInt:
			*prog = append(*prog, psInstr{op: opPush, val: float64(t.Int), arg: 1})
		case cos.TokReal:
			*prog = append(*prog, psInstr{op: opPush, val: t.Real})
		case cos.TokBraceOpen:
			var a psProg
			if err := compileBlock(lx, &a, depth+1); err != nil {
				return err
			}
			save := lx.Pos()
			t2, _ := lx.Next()
			if t2.Kind == cos.TokBraceOpen {
				var b psProg
				if err := compileBlock(lx, &b, depth+1); err != nil {
					return err
				}
				t3, _ := lx.Next()
				if t3.Kind != cos.TokKeyword || string(t3.Data) != "ifelse" {
					return errors.New("function: expected ifelse")
				}
				*prog = append(*prog, psInstr{op: opIfElse, arg: len(a) + 1})
				*prog = append(*prog, a...)
				*prog = append(*prog, psInstr{op: opJump, arg: len(b)})
				*prog = append(*prog, b...)
				continue
			}
			if t2.Kind == cos.TokKeyword && string(t2.Data) == "if" {
				*prog = append(*prog, psInstr{op: opIf, arg: len(a)})
				*prog = append(*prog, a...)
				continue
			}
			lx.SetPos(save)
			return errors.New("function: expected if")
		case cos.TokKeyword:
			op, ok := psOps[string(t.Data)]
			if !ok {
				return errors.New("function: unknown operator " + string(t.Data))
			}
			*prog = append(*prog, psInstr{op: op})
		default:
			return errors.New("function: bad postscript token")
		}
	}
}

type psFunc struct {
	base
	prog psProg
}

func (f *psFunc) Out() int { return len(f.rng) / 2 }

const psStack = 100

func (f *psFunc) Eval(in, out []float64) {
	var st [psStack]float64
	var isInt [psStack]bool
	sp := 0
	for i := 0; i < f.In() && sp < psStack; i++ {
		v := 0.0
		if i < len(in) {
			v = in[i]
		}
		st[sp] = f.clipIn(i, v)
		sp++
	}
	runPS(f.prog, st[:], isInt[:], &sp)
	n := f.Out()
	for i := 0; i < n && i < len(out); i++ {
		j := sp - n + i
		if j >= 0 && j < psStack {
			out[i] = st[j]
		} else {
			out[i] = 0
		}
	}
	f.clipOut(out[:min(n, len(out))])
}

func runPS(prog psProg, st []float64, isInt []bool, spp *int) {
	sp := *spp
	defer func() { *spp = sp }()
	pop := func() float64 {
		if sp == 0 {
			return 0
		}
		sp--
		return st[sp]
	}
	push := func(v float64, integer bool) {
		if sp < len(st) {
			st[sp] = v
			isInt[sp] = integer
			sp++
		}
	}
	popBool := func() bool { return pop() != 0 }
	b2f := func(b bool) float64 {
		if b {
			return 1
		}
		return 0
	}
	for pc := 0; pc < len(prog); pc++ {
		in := prog[pc]
		switch in.op {
		case opPush:
			push(in.val, in.arg == 1)
		case opIf:
			if !popBool() {
				pc += in.arg
			}
		case opIfElse:
			if !popBool() {
				pc += in.arg
			}
		case opJump:
			pc += in.arg
		case opAbs:
			ii := sp > 0 && isInt[sp-1]
			push(math.Abs(pop()), ii)
		case opAdd, opSub, opMul:
			ii := sp > 1 && isInt[sp-1] && isInt[sp-2]
			b, a := pop(), pop()
			switch in.op {
			case opAdd:
				push(a+b, ii)
			case opSub:
				push(a-b, ii)
			default:
				push(a*b, ii)
			}
		case opAtan:
			den, num := pop(), pop()
			r := math.Atan2(num, den) * 180 / math.Pi
			if r < 0 {
				r += 360
			}
			push(r, false)
		case opCeiling:
			push(math.Ceil(pop()), false)
		case opCos:
			push(math.Cos(pop()*math.Pi/180), false)
		case opCvi:
			push(math.Trunc(pop()), true)
		case opCvr:
			push(pop(), false)
		case opDiv:
			b, a := pop(), pop()
			if b == 0 {
				push(0, false)
			} else {
				push(a/b, false)
			}
		case opExp:
			e, b := pop(), pop()
			r := math.Pow(b, e)
			if math.IsNaN(r) || math.IsInf(r, 0) {
				r = 0
			}
			push(r, false)
		case opFloor:
			push(math.Floor(pop()), false)
		case opIdiv:
			b, a := int64(pop()), int64(pop())
			if b == 0 {
				push(0, true)
			} else {
				push(float64(a/b), true)
			}
		case opLn:
			v := pop()
			if v <= 0 {
				push(0, false)
			} else {
				push(math.Log(v), false)
			}
		case opLog:
			v := pop()
			if v <= 0 {
				push(0, false)
			} else {
				push(math.Log10(v), false)
			}
		case opMod:
			b, a := int64(pop()), int64(pop())
			if b == 0 {
				push(0, true)
			} else {
				push(float64(a%b), true)
			}
		case opNeg:
			ii := sp > 0 && isInt[sp-1]
			push(-pop(), ii)
		case opRound:
			v := pop()
			push(math.Floor(v+0.5), false)
		case opSin:
			push(math.Sin(pop()*math.Pi/180), false)
		case opSqrt:
			v := pop()
			if v < 0 {
				v = 0
			}
			push(math.Sqrt(v), false)
		case opTruncate:
			push(math.Trunc(pop()), false)
		case opAnd, opOr, opXor:
			bi := sp > 0 && isInt[sp-1]
			b, a := pop(), pop()
			if bi {
				x, y := int64(a), int64(b)
				switch in.op {
				case opAnd:
					push(float64(x&y), true)
				case opOr:
					push(float64(x|y), true)
				default:
					push(float64(x^y), true)
				}
			} else {
				x, y := a != 0, b != 0
				switch in.op {
				case opAnd:
					push(b2f(x && y), false)
				case opOr:
					push(b2f(x || y), false)
				default:
					push(b2f(x != y), false)
				}
			}
		case opNot:
			bi := sp > 0 && isInt[sp-1]
			v := pop()
			if bi {
				push(float64(^int64(v)), true)
			} else {
				push(b2f(v == 0), false)
			}
		case opBitshift:
			s, v := int64(pop()), int64(pop())
			if s >= 0 && s < 64 {
				push(float64(v<<uint(s)), true)
			} else if s < 0 && s > -64 {
				push(float64(v>>uint(-s)), true)
			} else {
				push(0, true)
			}
		case opEq, opNe, opGt, opGe, opLt, opLe:
			b, a := pop(), pop()
			var r bool
			switch in.op {
			case opEq:
				r = a == b
			case opNe:
				r = a != b
			case opGt:
				r = a > b
			case opGe:
				r = a >= b
			case opLt:
				r = a < b
			default:
				r = a <= b
			}
			push(b2f(r), false)
		case opTrue:
			push(1, false)
		case opFalse:
			push(0, false)
		case opCopy:
			n := int(pop())
			if n < 0 || n > sp || sp+n > len(st) {
				break
			}
			copy(st[sp:sp+n], st[sp-n:sp])
			copy(isInt[sp:sp+n], isInt[sp-n:sp])
			sp += n
		case opDup:
			if sp > 0 {
				push(st[sp-1], isInt[sp-1])
			}
		case opExch:
			if sp > 1 {
				st[sp-1], st[sp-2] = st[sp-2], st[sp-1]
				isInt[sp-1], isInt[sp-2] = isInt[sp-2], isInt[sp-1]
			}
		case opIndex:
			n := int(pop())
			if n >= 0 && n < sp {
				push(st[sp-1-n], isInt[sp-1-n])
			}
		case opPop:
			pop()
		case opRoll:
			j := int(pop())
			n := int(pop())
			if n <= 0 || n > sp {
				break
			}
			j %= n
			if j < 0 {
				j += n
			}
			if j == 0 {
				break
			}
			seg := st[sp-n : sp]
			segI := isInt[sp-n : sp]
			var tmp [psStack]float64
			var tmpI [psStack]bool
			for i := 0; i < n; i++ {
				tmp[(i+j)%n] = seg[i]
				tmpI[(i+j)%n] = segI[i]
			}
			copy(seg, tmp[:n])
			copy(segI, tmpI[:n])
		}
	}
}
