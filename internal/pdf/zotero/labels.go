package zotero

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
)

var romanMap = [30]string{
	"", "C", "CC", "CCC", "CD", "D", "DC", "DCC", "DCCC", "CM",
	"", "X", "XX", "XXX", "XL", "L", "LX", "LXX", "LXXX", "XC",
	"", "I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX",
}

func roman(n int, lower bool) string {
	if n > 100000 {
		n = 100000
	}
	s := strings.Repeat("M", n/1000) + romanMap[(n%1000)/100] + romanMap[10+(n%100)/10] + romanMap[20+n%10]
	if lower {
		return strings.ToLower(s)
	}
	return s
}

func treeAll(d *cos.Doc, root cos.Object, key cos.Name, fn func(k, v cos.Object)) error {
	seen := map[cos.Ref]bool{}
	if r, ok := root.(cos.Ref); ok {
		seen[r] = true
	}
	queue := []cos.Object{root}
	for n := 0; len(queue) > 0 && n < 1<<20; n++ {
		obj, _ := d.Resolve(queue[0]).(cos.Dict)
		queue = queue[1:]
		if obj == nil {
			continue
		}
		if kids, ok := obj["Kids"]; ok {
			arr, ok := d.Resolve(kids).(cos.Array)
			if !ok {
				continue
			}
			for _, k := range arr {
				if r, ok := k.(cos.Ref); ok {
					if seen[r] {
						return errors.New("zotero: duplicate tree entry")
					}
					seen[r] = true
				}
				queue = append(queue, k)
			}
			continue
		}
		entries, ok := d.Resolve(obj[key]).(cos.Array)
		if !ok {
			continue
		}
		for i := 0; i < len(entries); i += 2 {
			var v cos.Object
			if i+1 < len(entries) {
				v = d.Resolve(entries[i+1])
			}
			fn(d.Resolve(entries[i]), v)
		}
	}
	return nil
}

func catalogPageLabels(doc *pdf.Document) []string {
	d := doc.COS()
	root := doc.Catalog()["PageLabels"]
	if root == nil {
		return nil
	}
	nums := map[int]cos.Object{}
	if err := treeAll(d, root, "Nums", func(k, v cos.Object) {
		if f, ok := num(d, k); ok && f >= 0 && f < 1<<31 && f == math.Trunc(f) {
			nums[int(f)] = v
		}
	}); err != nil {
		return nil
	}
	n := doc.NumPages()
	labels := make([]string, n)
	style, prefix := "", ""
	cur := 1
	for i := 0; i < n; i++ {
		if o, ok := nums[i]; ok {
			ld, ok := o.(cos.Dict)
			if !ok {
				return nil
			}
			if t, ok := ld["Type"]; ok {
				if nm, _ := d.Resolve(t).(cos.Name); nm != "PageLabel" {
					return nil
				}
			}
			style = ""
			if s, ok := ld["S"]; ok {
				nm, ok := d.Resolve(s).(cos.Name)
				if !ok {
					return nil
				}
				style = string(nm)
			}
			prefix = ""
			if p, ok := ld["P"]; ok {
				b, ok := rawString(d.Resolve(p))
				if !ok {
					return nil
				}
				prefix = pdfString(b, false)
			}
			cur = 1
			if st, ok := ld["St"]; ok {
				f, ok := num(d, st)
				if !ok || f < 1 || f != math.Trunc(f) {
					return nil
				}
				cur = int(min(f, 1<<30))
			}
		}
		var label string
		switch style {
		case "D":
			label = strconv.Itoa(cur)
		case "R", "r":
			label = roman(cur, style == "r")
		case "A", "a":
			base := 'A'
			if style == "a" {
				base = 'a'
			}
			li := cur - 1
			label = strings.Repeat(string(base+rune(li%26)), min(li/26+1, 1000))
		case "":
		default:
			return nil
		}
		labels[i] = prefix + label
		cur++
	}
	return labels
}

func PageLabels(doc *pdf.Document) []string {
	if l := catalogPageLabels(doc); len(l) > 0 {
		return l
	}
	n := doc.NumPages()
	l := make([]string, n)
	for i := range l {
		l[i] = strconv.Itoa(i + 1)
	}
	return l
}
