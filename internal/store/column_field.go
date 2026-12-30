package store

import (
	"slices"
	"strings"
	"sync"

	"gotero/internal/zschema"
)

type columnFieldPlan struct {
	names      []string
	candidates map[string][]string
	fallback   []string
	sortExpr   string
}

var columnFieldPlans sync.Map

func loadColumnFieldPlan(colField string) *columnFieldPlan {
	if v, ok := columnFieldPlans.Load(colField); ok {
		return v.(*columnFieldPlan)
	}
	plan := buildColumnFieldPlan(colField)
	actual, _ := columnFieldPlans.LoadOrStore(colField, plan)
	return actual.(*columnFieldPlan)
}

func buildColumnFieldPlan(colField string) *columnFieldPlan {
	if colField == "" {
		return &columnFieldPlan{}
	}
	plan := &columnFieldPlan{
		names:      []string{colField},
		candidates: map[string][]string{},
		fallback:   []string{colField},
	}
	seenName := map[string]bool{colField: true}
	sc, err := zschema.Load()
	if err == nil {
		for _, typ := range sc.TypeNames() {
			cands := computeColumnFieldCandidates(sc, typ, colField)
			plan.candidates[typ] = cands
			for _, name := range cands {
				if !seenName[name] {
					seenName[name] = true
					plan.names = append(plan.names, name)
				}
			}
		}
	}
	plan.sortExpr = buildColumnFieldSortExpr(colField, plan)
	return plan
}

func computeColumnFieldCandidates(sc *zschema.Schema, itemType, colField string) []string {
	if colField == "" {
		return nil
	}
	var out []string
	add := func(name string) {
		if name == "" || slices.Contains(out, name) {
			return
		}
		out = append(out, name)
	}
	mapped := ""
	if sc != nil && itemType != "" {
		mapped = sc.FieldForBase(itemType, colField)
	}
	add(mapped)
	add(colField)
	if colField != "publicationTitle" || itemType == "" {
		return out
	}
	if mapped != "" {
		switch itemType {
		case "conferencePaper":
			add("conferenceName")
		case "presentation":
			add("meetingName")
		}
		return out
	}
	switch itemType {
	case "case":
		add("reporter")
		add("court")
	case "standard":
		add("organization")
		add("publisher")
	case "patent":
		add("issuingAuthority")
	case "report":
		add("institution")
		add("seriesTitle")
	case "podcast", "audioRecording", "videoRecording", "map":
		add("seriesTitle")
		if sc != nil {
			add(sc.FieldForBase(itemType, "publisher"))
		}
	default:
		if sc != nil {
			add(sc.FieldForBase(itemType, "publisher"))
		}
	}
	return out
}

func sqlQuoteLit(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func sqlFieldSubquery(name string) string {
	return "(SELECT val FROM fields WHERE item=i.id AND name=" + sqlQuoteLit(name) + ")"
}

func buildColumnFieldSortExpr(colField string, plan *columnFieldPlan) string {
	baseExpr := "ifnull(" + sqlFieldSubquery(colField) + ", '')"
	if len(plan.names) <= 1 {
		return baseExpr
	}
	sc, err := zschema.Load()
	if err != nil {
		return baseExpr
	}
	var b strings.Builder
	hasBranch := false
	for _, typ := range sc.TypeNames() {
		cands := plan.candidates[typ]
		if len(cands) == 1 && cands[0] == colField {
			continue
		}
		if !hasBranch {
			b.WriteString("CASE i.type")
			hasBranch = true
		}
		b.WriteString(" WHEN ")
		b.WriteString(sqlQuoteLit(typ))
		b.WriteString(" THEN ")
		if len(cands) == 1 {
			b.WriteString("ifnull(")
			b.WriteString(sqlFieldSubquery(cands[0]))
			b.WriteString(", '')")
		} else {
			b.WriteString("coalesce(")
			for _, name := range cands {
				b.WriteString("nullif(")
				b.WriteString(sqlFieldSubquery(name))
				b.WriteString(", ''), ")
			}
			b.WriteString("'')")
		}
	}
	if !hasBranch {
		return baseExpr
	}
	b.WriteString(" ELSE ")
	b.WriteString(baseExpr)
	b.WriteString(" END")
	return b.String()
}

func ColumnFieldNames(colField string) []string {
	return loadColumnFieldPlan(colField).names
}

func ColumnFieldCandidates(itemType, colField string) []string {
	plan := loadColumnFieldPlan(colField)
	if cands, ok := plan.candidates[itemType]; ok {
		return cands
	}
	return plan.fallback
}

func ResolveColumnField(itemType, colField string, fields map[string]string) string {
	if len(fields) == 0 || colField == "" {
		return ""
	}
	for _, name := range ColumnFieldCandidates(itemType, colField) {
		if v := fields[name]; v != "" {
			return v
		}
	}
	return ""
}
