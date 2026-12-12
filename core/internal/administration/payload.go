package administration

import (
	"encoding/json"
	"strings"
)

func parsePayload(raw json.RawMessage) (*TeamPayload, error) {
	payload := &TeamPayload{}
	p := payload
	if _, err := strictObject(raw, map[string]any{"name": &p.Name, "description": &p.Description, "privacy": &p.Privacy}); err != nil {
		return nil, err
	}
	if p.Name != nil {
		name := strings.TrimSpace(*p.Name)
		if !validText(name, 100, false) || name == "" {
			return nil, invalidRequest()
		}
		p.Name = &name
	}
	if p.Description != nil && !validText(*p.Description, 1024, true) {
		return nil, invalidRequest()
	}
	if p.Privacy != nil && *p.Privacy != "closed" && *p.Privacy != "secret" {
		return nil, invalidRequest()
	}
	// PostgreSQL JSONB renders literal Unicode/HTML, escapes quotes/backslashes/
	// newlines, and adds spaces after colons and commas.
	size, count := 2, 0
	for _, field := range [...]struct {
		key   string
		value *string
	}{{"name", p.Name}, {"description", p.Description}, {"privacy", p.Privacy}} {
		if field.value == nil {
			continue
		}
		if count > 0 {
			size += 2
		}
		count++
		size += len(field.key) + 6 + len(*field.value)
		for _, r := range *field.value {
			if r == '"' || r == '\\' || r == '\n' {
				size++
			}
		}
	}
	if size > 4096 {
		return nil, invalidRequest()
	}
	return payload, nil
}
