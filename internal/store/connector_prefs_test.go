package store

func boolPrefString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
