package sync

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
)

type Change struct {
	Field string
	Op    string
	Value any
}

const (
	OpAdd                  = "add"
	OpModify               = "modify"
	OpDelete               = "delete"
	OpMemberAdd            = "member-add"
	OpMemberRemove         = "member-remove"
	OpPropertyMemberAdd    = "property-member-add"
	OpPropertyMemberRemove = "property-member-remove"
)

type FieldConflict struct {
	Local  Change
	Remote Change
}

type ReconcileResult struct {
	Changes      []Change
	Conflicts    []FieldConflict
	LocalChanged bool
}

func Diff(a, b map[string]any, ignore []string) []Change {
	changeset := []Change{}
	skip := map[string]bool{"key": true, "version": true}
	for _, f := range ignore {
		skip[f] = true
	}
	for field, val1 := range a {
		if skip[field] {
			continue
		}
		val2, ok2 := b[field]
		if !ok2 {
			val2 = nil
		}
		v1Has := hasValue(val1)
		v2Has := hasValue(val2)
		if !v1Has && !v2Has {
			skip[field] = true
			continue
		}
		switch field {
		case "creators", "collections", "conditions", "relations", "tags":
			changeset = append(changeset, diffField(field, val1, val2)...)
		case "note":
			changeset = append(changeset, diffHTML(field, asString(val1), asString(val2))...)
		default:
			if !valueEqual(val1, val2) {
				switch {
				case v1Has && !v2Has:
					changeset = append(changeset, Change{Field: field, Op: OpDelete})
				case !v1Has && v2Has:
					changeset = append(changeset, Change{Field: field, Op: OpAdd, Value: val2})
				default:
					changeset = append(changeset, Change{Field: field, Op: OpModify, Value: val2})
				}
			}
		}
		skip[field] = true
	}
	for field, val := range b {
		if skip[field] {
			continue
		}
		if isEmptyValue(val) {
			continue
		}
		changeset = append(changeset, Change{Field: field, Op: OpAdd, Value: val})
	}
	return changeset
}

func diffField(field string, a, b any) []Change {
	switch field {
	case "creators":
		return diffCreators(a, b)
	case "collections":
		return diffMembers(field, asStringSlice(a), asStringSlice(b))
	case "tags":
		return diffTags(a, b)
	case "relations":
		return diffRelations(a, b)
	case "conditions":
		if len(asAnySlice(b)) == 0 {
			if len(asAnySlice(a)) == 0 {
				return nil
			}
			return []Change{{Field: field, Op: OpDelete}}
		}
		if valueEqual(a, b) {
			return nil
		}
		return []Change{{Field: field, Op: OpModify, Value: b}}
	}
	return nil
}

func diffCreators(a, b any) []Change {
	ca := asMapSlice(a)
	cb := asMapSlice(b)
	if len(cb) == 0 {
		if len(ca) == 0 {
			return nil
		}
		return []Change{{Field: "creators", Op: OpDelete}}
	}
	if len(ca) == len(cb) {
		same := true
		for i := range ca {
			if !creatorEqual(ca[i], cb[i]) {
				same = false
				break
			}
		}
		if same {
			return nil
		}
	}
	return []Change{{Field: "creators", Op: OpModify, Value: b}}
}

func creatorEqual(a, b map[string]any) bool {
	for _, f := range []string{"creatorType", "firstName", "lastName", "name"} {
		if stringField(a, f) != stringField(b, f) {
			return false
		}
	}
	return true
}

func diffMembers(field string, a, b []string) []Change {
	var changes []Change
	inB := make(map[string]bool, len(b))
	for _, v := range b {
		inB[v] = true
	}
	inA := make(map[string]bool, len(a))
	for _, v := range a {
		inA[v] = true
	}
	for _, v := range a {
		if !inB[v] {
			changes = append(changes, Change{Field: field, Op: OpMemberRemove, Value: v})
		}
	}
	for _, v := range b {
		if !inA[v] {
			changes = append(changes, Change{Field: field, Op: OpMemberAdd, Value: v})
		}
	}
	return changes
}

type tagValue struct {
	Tag  string
	Type int
}

func asTags(v any) []tagValue {
	var out []tagValue
	for _, item := range asAnySlice(v) {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, tagValue{Tag: strings.TrimSpace(stringField(m, "tag")), Type: int(intField(m, "type"))})
	}
	return out
}

func tagEqual(a, b tagValue) bool {
	return a.Tag == b.Tag && ((a.Type == 0 && b.Type == 0) || a.Type == b.Type)
}

func diffTags(a, b any) []Change {
	ta := asTags(a)
	tb := asTags(b)
	var changes []Change
	for _, x := range ta {
		found := false
		for _, y := range tb {
			if tagEqual(x, y) {
				found = true
				break
			}
		}
		if !found {
			changes = append(changes, Change{Field: "tags", Op: OpMemberRemove, Value: tagJSON(x)})
		}
	}
	for _, y := range tb {
		found := false
		for _, x := range ta {
			if tagEqual(x, y) {
				found = true
				break
			}
		}
		if !found {
			changes = append(changes, Change{Field: "tags", Op: OpMemberAdd, Value: tagJSON(y)})
		}
	}
	return changes
}

func tagJSON(t tagValue) map[string]any {
	m := map[string]any{"tag": t.Tag}
	if t.Type != 0 {
		m["type"] = t.Type
	}
	return m
}

func asRelations(v any) map[string][]string {
	out := make(map[string][]string)
	m, ok := v.(map[string]any)
	if !ok {
		return out
	}
	for pred, raw := range m {
		switch x := raw.(type) {
		case string:
			out[pred] = []string{x}
		case []any:
			for _, item := range x {
				if s, ok := item.(string); ok {
					out[pred] = append(out[pred], s)
				}
			}
		case []string:
			out[pred] = append(out[pred], x...)
		}
	}
	return out
}

func diffRelations(a, b any) []Change {
	ra := asRelations(a)
	rb := asRelations(b)
	var changes []Change
	remove := func(pred, val string) {
		changes = append(changes, Change{
			Field: "relations",
			Op:    OpPropertyMemberRemove,
			Value: map[string]any{"key": pred, "value": val},
		})
	}
	add := func(pred, val string) {
		changes = append(changes, Change{
			Field: "relations",
			Op:    OpPropertyMemberAdd,
			Value: map[string]any{"key": pred, "value": val},
		})
	}
	preds := make([]string, 0, len(ra))
	for p := range ra {
		preds = append(preds, p)
	}
	sort.Strings(preds)
	for _, pred := range preds {
		for _, v := range ra[pred] {
			if !contains(rb[pred], v) {
				remove(pred, v)
			}
		}
		for _, v := range rb[pred] {
			if !contains(ra[pred], v) {
				add(pred, v)
			}
		}
	}
	predsB := make([]string, 0, len(rb))
	for p := range rb {
		if _, ok := ra[p]; !ok {
			predsB = append(predsB, p)
		}
	}
	sort.Strings(predsB)
	for _, pred := range predsB {
		for _, v := range rb[pred] {
			add(pred, v)
		}
	}
	return changes
}

func diffHTML(field, a, b string) []Change {
	if a == "" && b != "" {
		return []Change{{Field: field, Op: OpAdd, Value: b}}
	}
	if a != "" && b == "" {
		return []Change{{Field: field, Op: OpDelete}}
	}
	norm := func(s string) string {
		s = strings.ReplaceAll(s, "<p>&nbsp;</p>", "<p>\u00a0</p>")
		return s
	}
	if norm(a) != norm(b) {
		return []Change{{Field: field, Op: OpModify, Value: b}}
	}
	return nil
}

func ApplyChanges(data map[string]any, changes []Change) {
	for _, c := range changes {
		switch c.Op {
		case OpDelete:
			delete(data, c.Field)
		case OpAdd, OpModify:
			data[c.Field] = c.Value
		case OpMemberAdd:
			switch c.Field {
			case "collections":
				key, _ := c.Value.(string)
				if key == "" {
					continue
				}
				list := asStringSlice(data[c.Field])
				if !contains(list, key) {
					data[c.Field] = append(list, key)
				}
			case "tags":
				ct, ok := c.Value.(map[string]any)
				if !ok {
					continue
				}
				tv := tagValue{Tag: strings.TrimSpace(stringField(ct, "tag")), Type: int(intField(ct, "type"))}
				list := asTags(data[c.Field])
				found := false
				for _, existing := range list {
					if tagEqual(existing, tv) {
						found = true
						break
					}
				}
				if !found {
					raw := asAnySlice(data[c.Field])
					data[c.Field] = append(raw, c.Value)
				}
			}
		case OpMemberRemove:
			switch c.Field {
			case "collections":
				key, _ := c.Value.(string)
				list := asStringSlice(data[c.Field])
				var out []any
				for _, v := range list {
					if v != key {
						out = append(out, v)
					}
				}
				data[c.Field] = out
			case "tags":
				ct, ok := c.Value.(map[string]any)
				if !ok {
					continue
				}
				tv := tagValue{Tag: strings.TrimSpace(stringField(ct, "tag")), Type: int(intField(ct, "type"))}
				var out []any
				for _, raw := range asAnySlice(data[c.Field]) {
					m, _ := raw.(map[string]any)
					existing := tagValue{Tag: strings.TrimSpace(stringField(m, "tag")), Type: int(intField(m, "type"))}
					if !tagEqual(existing, tv) {
						out = append(out, raw)
					}
				}
				data[c.Field] = out
			}
		case OpPropertyMemberAdd:
			kv, _ := c.Value.(map[string]any)
			pred := stringField(kv, "key")
			val := stringField(kv, "value")
			rel := asRelations(data[c.Field])
			if !contains(rel[pred], val) {
				raw := data[c.Field]
				m, ok := raw.(map[string]any)
				if !ok {
					m = map[string]any{}
					data[c.Field] = m
				}
				switch existing := m[pred].(type) {
				case nil:
					m[pred] = []any{val}
				case string:
					if existing == val {
						continue
					}
					m[pred] = []any{existing, val}
				case []any:
					m[pred] = append(existing, val)
				case []string:
					m[pred] = append(existing, val)
				}
			}
		case OpPropertyMemberRemove:
			kv, _ := c.Value.(map[string]any)
			pred := stringField(kv, "key")
			val := stringField(kv, "value")
			m, ok := data[c.Field].(map[string]any)
			if !ok {
				continue
			}
			switch existing := m[pred].(type) {
			case nil:
				continue
			case string:
				if existing == val {
					delete(m, pred)
				}
			case []any:
				var out []any
				for _, v := range existing {
					if s, _ := v.(string); s != val {
						out = append(out, v)
					}
				}
				if len(out) == 0 {
					delete(m, pred)
				} else {
					m[pred] = out
				}
			}
		}
	}
}

func Reconcile(typ ObjectType, original, current, remote map[string]any, ignore []string) ReconcileResult {
	if original == nil {
		return reconcileWithoutCache(typ, current, remote, ignore)
	}
	cs1 := Diff(original, current, ignore)
	cs2 := Diff(original, remote, ignore)

	isAutoMergeType := typ != TypeItem
	var conflicts []FieldConflict
	matched := make(map[int]bool)
	droppedRemote := make(map[int]bool)

	for i := 0; i < len(cs1); i++ {
		c1 := cs1[i]
		for j := 0; j < len(cs2); j++ {
			if droppedRemote[j] {
				continue
			}
			c2 := cs2[j]
			if c1.Field != c2.Field {
				continue
			}
			if strings.HasPrefix(c1.Op, "member-") && strings.HasPrefix(c2.Op, "member-") {
				switch c1.Field {
				case "collections":
					if !valueEqual(c1.Value, c2.Value) {
						continue
					}
				case "tags":
					if !tagChangeEqual(c1.Value, c2.Value) {
						if c1.Op == OpMemberAdd && c2.Op == OpMemberAdd &&
							stringField(anyMap(c1.Value), "tag") == stringField(anyMap(c2.Value), "tag") {
							cs1 = append(cs1[:i], cs1[i+1:]...)
							i--
							if i < 0 {
								i = 0
							}
							droppedRemote[j] = true
							if intField(anyMap(c1.Value), "type") > 0 {
								cs2 = append(cs2, Change{Field: "tags", Op: OpMemberRemove, Value: c1.Value})
								cs2 = append(cs2, Change{Field: "tags", Op: OpMemberAdd, Value: c2.Value})
							}
						}
						continue
					}
				}
			}
			if strings.HasPrefix(c1.Op, "property-member-") && strings.HasPrefix(c2.Op, "property-member-") {
				v1 := anyMap(c1.Value)
				v2 := anyMap(c2.Value)
				if stringField(v1, "key") != stringField(v2, "key") || stringField(v1, "value") != stringField(v2, "value") {
					continue
				}
			}
			if c1.Field == "creators" && c1.Op == OpModify && c2.Op == OpModify {
				ca := asMapSlice(c1.Value)
				cb := asMapSlice(c2.Value)
				if len(ca) == len(cb) {
					same := true
					for k := range ca {
						if !creatorEqual(ca[k], cb[k]) {
							same = false
							break
						}
					}
					if same {
						matched[i] = true
						droppedRemote[j] = true
						continue
					}
				}
			}
			if c1.Op == OpDelete && c2.Op == OpDelete {
				matched[i] = true
				droppedRemote[j] = true
				continue
			}
			if (c1.Op == OpMemberAdd && c2.Op == OpMemberAdd) ||
				(c1.Op == OpMemberRemove && c2.Op == OpMemberRemove) ||
				(c1.Op == OpPropertyMemberAdd && c2.Op == OpPropertyMemberAdd) ||
				(c1.Op == OpPropertyMemberRemove && c2.Op == OpPropertyMemberRemove) {
				matched[i] = true
				droppedRemote[j] = true
				continue
			}
			if c1.Op != OpDelete && c2.Op != OpDelete && valueEqual(c1.Value, c2.Value) {
				matched[i] = true
				droppedRemote[j] = true
				continue
			}
			if (typ == TypeItem && boolField(current, "deleted") && boolField(remote, "deleted")) || isAutoMergeType {
				continue
			}
			if c1.Field == "lastRead" {
				if intField(map[string]any{"v": c1.Value}, "v") > intField(map[string]any{"v": c2.Value}, "v") {
					droppedRemote[j] = true
				} else {
					matched[i] = true
				}
				continue
			}
			matched[i] = true
			droppedRemote[j] = true
			conflicts = append(conflicts, FieldConflict{Local: c1, Remote: c2})
		}
	}

	localChanged := len(cs1) > len(matched)
	if isAutoMergeType && localChanged {
		remoteFields := make(map[string]bool)
		for j, c := range cs2 {
			if droppedRemote[j] {
				continue
			}
			remoteFields[c.Field] = true
		}
		all := true
		for _, c := range cs1 {
			if !remoteFields[c.Field] {
				all = false
				break
			}
		}
		if all {
			localChanged = false
		}
	}

	changes := make([]Change, 0, len(cs2))
	for j, c := range cs2 {
		if droppedRemote[j] {
			continue
		}
		changes = append(changes, c)
	}
	return ReconcileResult{Changes: changes, Conflicts: conflicts, LocalChanged: localChanged}
}

func reconcileWithoutCache(typ ObjectType, current, remote map[string]any, ignore []string) ReconcileResult {
	changeset := Diff(current, remote, ignore)
	var changes []Change
	var conflicts []FieldConflict
	localChanged := false

	bothDeleted := typ == TypeItem && boolField(current, "deleted") && boolField(remote, "deleted")
	for _, c2 := range changeset {
		if strings.HasSuffix(c2.Op, "-remove") {
			continue
		}
		if strings.HasPrefix(c2.Op, "member-") || strings.HasPrefix(c2.Op, "property-member-") {
			changes = append(changes, c2)
			continue
		}
		if bothDeleted || typ != TypeItem {
			changes = append(changes, c2)
			continue
		}
		if c2.Field == "lastRead" {
			if intField(map[string]any{"v": current["lastRead"]}, "v") > intField(map[string]any{"v": c2.Value}, "v") {
				localChanged = true
			} else {
				changes = append(changes, c2)
			}
			continue
		}
		op := c2.Op
		if op == OpModify {
			op = OpAdd
		}
		var c1 Change
		if val, ok := current[c2.Field]; ok {
			c1 = Change{Field: c2.Field, Op: OpAdd, Value: val}
		} else {
			c1 = Change{Field: c2.Field, Op: OpDelete}
		}
		conflicts = append(conflicts, FieldConflict{Local: c1, Remote: Change{Field: c2.Field, Op: op, Value: c2.Value}})
	}
	return ReconcileResult{Changes: changes, Conflicts: conflicts, LocalChanged: localChanged}
}

func tagChangeEqual(a, b any) bool {
	ta := tagValue{Tag: strings.TrimSpace(stringField(anyMap(a), "tag")), Type: int(intField(anyMap(a), "type"))}
	tb := tagValue{Tag: strings.TrimSpace(stringField(anyMap(b), "tag")), Type: int(intField(anyMap(b), "type"))}
	return tagEqual(ta, tb)
}

func anyMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

func asAnySlice(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	}
	return nil
}

func asMapSlice(v any) []map[string]any {
	var out []map[string]any
	for _, item := range asAnySlice(v) {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func asStringSlice(v any) []string {
	switch x := v.(type) {
	case []string:
		return append([]string(nil), x...)
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		return []string{x}
	}
	return nil
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func hasValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	}
	return true
}

func isEmptyValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case bool:
		return !x
	case map[string]any:
		return len(x) == 0
	case []any:
		return len(x) == 0
	}
	return false
}

func valueEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if af, ok := toFloat(a); ok {
		if bf, ok := toFloat(b); ok {
			return af == bf
		}
	}
	as, aok := a.(string)
	bs, bok := b.(string)
	if aok || bok {
		return aok && bok && as == bs
	}
	return reflect.DeepEqual(a, b)
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}
