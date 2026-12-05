package jpx

const (
	dwtAlpha = -1.586134342059924
	dwtBeta  = -0.052980118572961
	dwtGamma = 0.882911075530934
	dwtDelta = 0.443506852043971
	dwtK     = 1.230174104914001
	dwtInvK  = 1 / dwtK
)

func interleaveI(dst, lo, hi []int32, p int) {
	for i, v := range lo {
		dst[p+2*i] = v
	}
	for i, v := range hi {
		dst[1-p+2*i] = v
	}
}

func interleaveF(dst, lo, hi []float32, p int, kl, kh float32) {
	for i, v := range lo {
		dst[p+2*i] = v * kl
	}
	for i, v := range hi {
		dst[1-p+2*i] = v * kh
	}
}

func idwt53(x []int32, p int) {
	n := len(x)
	if n < 2 {
		if n == 1 && p == 1 {
			x[0] /= 2
		}
		return
	}
	i := p
	if i == 0 {
		x[0] -= (x[1] + x[1] + 2) >> 2
		i = 2
	}
	for ; i+1 < n; i += 2 {
		x[i] -= (x[i-1] + x[i+1] + 2) >> 2
	}
	if i < n {
		x[i] -= (x[i-1] + x[i-1] + 2) >> 2
	}
	i = 1 - p
	if i == 0 {
		x[0] += x[1]
		i = 2
	}
	for ; i+1 < n; i += 2 {
		x[i] += (x[i-1] + x[i+1]) >> 1
	}
	if i < n {
		x[i] += x[i-1]
	}
}

func idwt53v(buf []int32, w, n, p int) {
	if n < 2 {
		if n == 1 && p == 1 {
			for k := range buf[:w] {
				buf[k] /= 2
			}
		}
		return
	}
	for i := p; i < n; i += 2 {
		a, b := i-1, i+1
		if a < 0 {
			a = b
		}
		if b >= n {
			b = a
		}
		rc := buf[i*w : i*w+w]
		ra := buf[a*w : a*w+w]
		rb := buf[b*w : b*w+w]
		for k := range rc {
			rc[k] -= (ra[k] + rb[k] + 2) >> 2
		}
	}
	for i := 1 - p; i < n; i += 2 {
		a, b := i-1, i+1
		if a < 0 {
			a = b
		}
		if b >= n {
			b = a
		}
		rc := buf[i*w : i*w+w]
		ra := buf[a*w : a*w+w]
		rb := buf[b*w : b*w+w]
		for k := range rc {
			rc[k] += (ra[k] + rb[k]) >> 1
		}
	}
}

func lift97(x []float32, start int, c float32) {
	n := len(x)
	i := start
	if i == 0 {
		x[0] += 2 * c * x[1]
		i = 2
	}
	for ; i+1 < n; i += 2 {
		x[i] += c * (x[i-1] + x[i+1])
	}
	if i < n {
		x[i] += 2 * c * x[i-1]
	}
}

func idwt97(x []float32, p int) {
	n := len(x)
	if n < 2 {
		if n == 1 && p == 1 {
			x[0] /= 2
		}
		return
	}
	lift97(x, p, -dwtDelta)
	lift97(x, 1-p, -dwtGamma)
	lift97(x, p, -dwtBeta)
	lift97(x, 1-p, -dwtAlpha)
}

func lift97v(buf []float32, w, n, start int, c float32) {
	for i := start; i < n; i += 2 {
		a, b := i-1, i+1
		if a < 0 {
			a = b
		}
		if b >= n {
			b = a
		}
		rc := buf[i*w : i*w+w]
		ra := buf[a*w : a*w+w]
		rb := buf[b*w : b*w+w]
		for k := range rc {
			rc[k] += c * (ra[k] + rb[k])
		}
	}
}

func idwt97v(buf []float32, w, n, p int) {
	if n < 2 {
		if n == 1 && p == 1 {
			for k := range buf[:w] {
				buf[k] /= 2
			}
		}
		return
	}
	for i := 0; i < n; i++ {
		k := float32(dwtInvK)
		if (i+p)&1 == 0 {
			k = dwtK
		}
		row := buf[i*w : i*w+w]
		for j := range row {
			row[j] *= k
		}
	}
	lift97v(buf, w, n, p, -dwtDelta)
	lift97v(buf, w, n, 1-p, -dwtGamma)
	lift97v(buf, w, n, p, -dwtBeta)
	lift97v(buf, w, n, 1-p, -dwtAlpha)
}

func (tc *tileComp) idwtInt() []int32 {
	cur := tc.res[0].bands[0].ci
	tc.res[0].bands[0].ci = nil
	var bufs [2][]int32
	for r := 1; r < tc.keep; r++ {
		res := &tc.res[r]
		prev := &tc.res[r-1]
		rw, rh := res.x1-res.x0, res.y1-res.y0
		lw, lh := prev.x1-prev.x0, prev.y1-prev.y0
		hw, hh := rw-lw, rh-lh
		need := rw * rh
		bi := r & 1
		if cap(bufs[bi]) < need {
			// Size each ping-pong buffer to the maximum resolution that will use this parity.
			maxNeed := need
			for nr := r + 2; nr < tc.keep; nr += 2 {
				nres := &tc.res[nr]
				if s := (nres.x1 - nres.x0) * (nres.y1 - nres.y0); s > maxNeed {
					maxNeed = s
				}
			}
			bufs[bi] = make([]int32, maxNeed)
		}
		out := bufs[bi][:need]
		if rw == 0 || rh == 0 {
			cur = out
			continue
		}
		px, py := res.x0&1, res.y0&1
		hl, lhb, hhb := res.bands[0].ci, res.bands[1].ci, res.bands[2].ci
		for y := 0; y < lh; y++ {
			oy := 2*y + py
			row := out[oy*rw : oy*rw+rw]
			interleaveI(row, cur[y*lw:y*lw+lw], hl[y*hw:y*hw+hw], px)
			idwt53(row, px)
		}
		for y := 0; y < hh; y++ {
			oy := 2*y + 1 - py
			row := out[oy*rw : oy*rw+rw]
			interleaveI(row, lhb[y*lw:y*lw+lw], hhb[y*hw:y*hw+hw], px)
			idwt53(row, px)
		}
		res.bands[0].ci, res.bands[1].ci, res.bands[2].ci = nil, nil, nil
		idwt53v(out, rw, rh, py)
		cur = out
	}
	return cur
}

func (tc *tileComp) idwtFloat() []float32 {
	cur := tc.res[0].bands[0].cf
	tc.res[0].bands[0].cf = nil
	var bufs [2][]float32
	for r := 1; r < tc.keep; r++ {
		res := &tc.res[r]
		prev := &tc.res[r-1]
		rw, rh := res.x1-res.x0, res.y1-res.y0
		lw, lh := prev.x1-prev.x0, prev.y1-prev.y0
		hw, hh := rw-lw, rh-lh
		need := rw * rh
		bi := r & 1
		if cap(bufs[bi]) < need {
			maxNeed := need
			for nr := r + 2; nr < tc.keep; nr += 2 {
				nres := &tc.res[nr]
				if s := (nres.x1 - nres.x0) * (nres.y1 - nres.y0); s > maxNeed {
					maxNeed = s
				}
			}
			bufs[bi] = make([]float32, maxNeed)
		}
		out := bufs[bi][:need]
		if rw == 0 || rh == 0 {
			cur = out
			continue
		}
		px, py := res.x0&1, res.y0&1
		kl, kh := float32(dwtK), float32(dwtInvK)
		if rw == 1 {
			kl, kh = 1, 1
		}
		hl, lhb, hhb := res.bands[0].cf, res.bands[1].cf, res.bands[2].cf
		for y := 0; y < lh; y++ {
			oy := 2*y + py
			row := out[oy*rw : oy*rw+rw]
			interleaveF(row, cur[y*lw:y*lw+lw], hl[y*hw:y*hw+hw], px, kl, kh)
			idwt97(row, px)
		}
		for y := 0; y < hh; y++ {
			oy := 2*y + 1 - py
			row := out[oy*rw : oy*rw+rw]
			interleaveF(row, lhb[y*lw:y*lw+lw], hhb[y*hw:y*hw+hw], px, kl, kh)
			idwt97(row, px)
		}
		res.bands[0].cf, res.bands[1].cf, res.bands[2].cf = nil, nil, nil
		idwt97v(out, rw, rh, py)
		cur = out
	}
	return cur
}
