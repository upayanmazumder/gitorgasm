package store

import "strings"

var likeEscapes = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// LikePattern returns a substring LIKE/ILIKE pattern for s with backslash escapes,
// or "" when s is empty. Use it with ESCAPE '\'.
func LikePattern(s string) string {
	if s == "" {
		return ""
	}
	return "%" + likeEscapes.Replace(s) + "%"
}
