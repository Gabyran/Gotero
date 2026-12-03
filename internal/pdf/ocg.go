package pdf

import (
	"gotero/internal/pdf/cos"
)

type ocConfig struct {
	off map[cos.Ref]bool
}

func (d *Document) ocConfig() *ocConfig {
	d.ocOnce.Do(func() {
		cfg := &ocConfig{off: map[cos.Ref]bool{}}
		props := d.dict(d.Catalog()["OCProperties"])
		def := d.dict(props["D"])
		if def != nil {
			if base, _ := cos.AsName(d.Resolve(def["BaseState"])); base == "OFF" {
				if all, ok := cos.AsArray(d.Resolve(props["OCGs"])); ok {
					for _, g := range all {
						if r, ok := g.(cos.Ref); ok {
							cfg.off[r] = true
						}
					}
				}
			}
			if on, ok := cos.AsArray(d.Resolve(def["ON"])); ok {
				for _, g := range on {
					if r, ok := g.(cos.Ref); ok {
						delete(cfg.off, r)
					}
				}
			}
			if off, ok := cos.AsArray(d.Resolve(def["OFF"])); ok {
				for _, g := range off {
					if r, ok := g.(cos.Ref); ok {
						cfg.off[r] = true
					}
				}
			}
		}
		d.ocg = cfg
	})
	return d.ocg
}

func (d *Document) visibleFunc(print bool) func(cos.Object) bool {
	cfg := d.ocConfig()
	return func(o cos.Object) bool { return d.ocVisible(cfg, o, 0) }
}

func (d *Document) ocVisible(cfg *ocConfig, o cos.Object, depth int) bool {
	if depth > 16 {
		return true
	}
	if r, ok := o.(cos.Ref); ok && cfg.off[r] {
		return false
	}
	dict, ok := cos.AsDict(d.Resolve(o))
	if !ok {
		return true
	}
	typ, _ := cos.AsName(d.Resolve(dict["Type"]))
	if typ == "OCG" {
		return true
	}
	if ve, ok := cos.AsArray(d.Resolve(dict["VE"])); ok && len(ve) > 0 {
		return d.evalVE(cfg, ve, depth+1)
	}
	var groups []cos.Object
	switch v := dict["OCGs"].(type) {
	case cos.Array:
		groups = v
	case nil:
	case cos.Ref:
		if a, ok := cos.AsArray(d.Resolve(v)); ok {
			groups = a
		} else {
			groups = []cos.Object{v}
		}
	default:
		groups = []cos.Object{v}
	}
	if len(groups) == 0 {
		return true
	}
	policy, _ := cos.AsName(d.Resolve(dict["P"]))
	anyOn, allOn := false, true
	for _, g := range groups {
		on := d.ocVisible(cfg, g, depth+1)
		anyOn = anyOn || on
		allOn = allOn && on
	}
	switch policy {
	case "AllOn":
		return allOn
	case "AnyOff":
		return !allOn
	case "AllOff":
		return !anyOn
	}
	return anyOn
}

func (d *Document) evalVE(cfg *ocConfig, ve cos.Array, depth int) bool {
	if depth > 16 || len(ve) == 0 {
		return true
	}
	op, _ := cos.AsName(d.Resolve(ve[0]))
	var vals []bool
	for _, e := range ve[1:] {
		if a, ok := cos.AsArray(d.Resolve(e)); ok {
			vals = append(vals, d.evalVE(cfg, a, depth+1))
		} else {
			vals = append(vals, d.ocVisible(cfg, e, depth+1))
		}
	}
	switch op {
	case "Not":
		return len(vals) == 0 || !vals[0]
	case "And":
		for _, v := range vals {
			if !v {
				return false
			}
		}
		return true
	case "Or":
		for _, v := range vals {
			if v {
				return true
			}
		}
		return false
	}
	return true
}
