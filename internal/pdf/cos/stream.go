package cos

import (
	"context"
	"errors"
	"io"

	"gotero/internal/pdf/filter"
)

const maxRawStream = 1 << 30

func (d *Doc) RawStreamData(s *Stream) ([]byte, error) {
	if s.plain {
		return s.data, nil
	}
	if s.length < 0 || s.length > maxRawStream {
		return nil, errors.New("cos: stream too large")
	}
	buf := make([]byte, s.length)
	n, err := d.r.ReadAt(buf, s.offset)
	if err != nil && err != io.EOF {
		return nil, err
	}
	buf = buf[:n]
	if d.crypt != nil && d.needsDecrypt(s) {
		buf = d.crypt.decryptStream(s.Ref, buf, d.cryptFilterName(s))
	}
	return buf, nil
}

func (d *Doc) needsDecrypt(s *Stream) bool {
	if s.Ref == d.encRef && s.Ref.Num != 0 {
		return false
	}
	switch s.Dict["Type"] {
	case Name("XRef"):
		return false
	case Name("Metadata"):
		if !d.crypt.encMeta {
			return false
		}
	}
	for _, f := range d.filters(s.Dict) {
		if f.name == "Crypt" {
			return true
		}
	}
	return true
}

func (d *Doc) cryptFilterName(s *Stream) Name {
	for _, f := range d.filters(s.Dict) {
		if f.name == "Crypt" {
			if n, ok := f.parms["Name"].(Name); ok {
				return n
			}
			return "Identity"
		}
	}
	return ""
}

type filterSpec struct {
	name  Name
	parms Dict
}

func (d *Doc) filters(dict Dict) []filterSpec {
	f := d.Resolve(dict["Filter"])
	if f == nil {
		f = d.Resolve(dict["F"])
	}
	p := d.Resolve(dict["DecodeParms"])
	if p == nil {
		p = d.Resolve(dict["DP"])
	}
	var out []filterSpec
	switch v := f.(type) {
	case Name:
		pd, _ := p.(Dict)
		if pa, ok := p.(Array); ok && len(pa) > 0 {
			pd, _ = d.Resolve(pa[0]).(Dict)
		}
		out = append(out, filterSpec{v, pd})
	case Array:
		pa, _ := p.(Array)
		for i, x := range v {
			n, ok := d.Resolve(x).(Name)
			if !ok {
				continue
			}
			var pd Dict
			if i < len(pa) {
				pd, _ = d.Resolve(pa[i]).(Dict)
			} else if i == 0 {
				pd, _ = p.(Dict)
			}
			out = append(out, filterSpec{n, pd})
		}
	}
	return out
}

func (d *Doc) Filters(dict Dict) (names []Name, parms []Dict) {
	for _, f := range d.filters(dict) {
		names = append(names, f.name)
		parms = append(parms, f.parms)
	}
	return
}

func (d *Doc) params(p Dict) filter.Params {
	fp := filter.DefaultParams()
	if p == nil {
		return fp
	}
	get := func(k Name, def int) int {
		if v, ok := AsInt(d.Resolve(p[k])); ok {
			return v
		}
		return def
	}
	fp.Predictor = get("Predictor", 1)
	fp.Colors = get("Colors", 1)
	fp.BPC = get("BitsPerComponent", 8)
	fp.Columns = get("Columns", 1)
	fp.EarlyChange = get("EarlyChange", 1)
	return fp
}

func (d *Doc) StreamData(s *Stream) ([]byte, error) {
	return d.decodeStream(s, true, 0)
}

func (d *Doc) StreamDataLimit(s *Stream, limit int) ([]byte, error) {
	return d.decodeStream(s, true, limit)
}

func (d *Doc) decodeStream(s *Stream, decrypt bool, limit int) ([]byte, error) {
	var data []byte
	var err error
	if decrypt {
		data, err = d.RawStreamData(s)
	} else {
		data, err = d.rawNoCrypt(s)
	}
	if err != nil {
		return nil, err
	}
	for _, f := range d.filters(s.Dict) {
		if f.name == "Crypt" {
			continue
		}
		if filter.IsImageFilter(string(f.name)) {
			return data, ErrImageFilter
		}
		out, ferr := filter.Decode(string(f.name), data, d.params(f.parms), limit)
		if ferr != nil {
			if len(out) == 0 {
				return nil, ferr
			}
			return out, nil
		}
		data = out
	}
	return data, nil
}

var ErrImageFilter = errors.New("cos: stream uses an image filter")

func (d *Doc) rawNoCrypt(s *Stream) ([]byte, error) {
	if s.plain {
		return s.data, nil
	}
	if s.length < 0 || s.length > maxRawStream {
		return nil, errors.New("cos: stream too large")
	}
	buf := make([]byte, s.length)
	n, err := d.r.ReadAt(buf, s.offset)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return buf[:n], nil
}

func (d *Doc) ImageStreamData(s *Stream, limit int) (data []byte, imageFilter Name, parms Dict, err error) {
	return d.ImageStreamDataCtx(nil, s, limit)
}

func (d *Doc) ImageStreamDataCtx(ctx context.Context, s *Stream, limit int) (data []byte, imageFilter Name, parms Dict, err error) {
	return d.ImageStreamDataHintCtx(ctx, s, limit, 0)
}

func (d *Doc) ImageStreamDataHintCtx(ctx context.Context, s *Stream, limit, hint int) (data []byte, imageFilter Name, parms Dict, err error) {
	data, err = d.RawStreamData(s)
	if err != nil {
		return nil, "", nil, err
	}
	fs := d.filters(s.Dict)
	for i, f := range fs {
		if f.name == "Crypt" {
			continue
		}
		if filter.IsImageFilter(string(f.name)) {
			if i != len(fs)-1 {
				return data, f.name, f.parms, errors.New("cos: filters after image filter")
			}
			return data, f.name, f.parms, nil
		}
		fp := d.params(f.parms)
		if i == len(fs)-1 && hint > 0 {
			fp.Hint = hint
		}
		out, ferr := filter.DecodeCtx(ctx, string(f.name), data, fp, limit)
		if ferr != nil {
			if ctx != nil && ctx.Err() != nil {
				return nil, "", nil, ferr
			}
			if len(out) == 0 {
				return nil, "", nil, ferr
			}
		}
		data = out
	}
	return data, "", nil, nil
}

func DecodeInline(name Name, parms Dict, data []byte, limit int) ([]byte, error) {
	d := &Doc{}
	return filter.Decode(string(name), data, d.params(parms), limit)
}
