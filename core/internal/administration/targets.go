package administration

import (
	"encoding/json"
	"strconv"
	"strings"
)

func parseTargets(rawTargets []json.RawMessage, expectedTarget string) ([]Target, error) {
	if len(rawTargets) == 0 {
		return nil, invalidRequest()
	}
	var targets []Target
	seenTargets := make(map[string]bool, len(rawTargets))
	for _, raw := range rawTargets {
		var target Target
		keys, err := strictObject(raw, map[string]any{"kind": &target.Kind, "login": &target.Login, "id": &target.ID, "slug": &target.Slug})
		if err != nil || target.Kind != expectedTarget {
			return nil, invalidRequest()
		}
		switch target.Kind {
		case TargetLogin:
			if !keys["login"] || keys["id"] || keys["slug"] {
				return nil, invalidRequest()
			}
			target.Login = strings.TrimPrefix(strings.TrimSpace(target.Login), "@")
			if !loginPattern.MatchString(target.Login) {
				return nil, &InputError{Code: CodeInvalidLogin, Message: "Each username must be a safe GitHub username, not a URL or path."}
			}
			target.Ref = strings.ToLower(target.Login)
		case TargetInvitation:
			if !keys["id"] || target.ID <= 0 || keys["login"] || keys["slug"] {
				return nil, invalidRequest()
			}
			target.Ref = strconv.FormatInt(target.ID, 10)
		case TargetTeam:
			if !keys["slug"] || keys["login"] || keys["id"] {
				return nil, invalidRequest()
			}
			target.Slug = strings.ToLower(strings.TrimSpace(target.Slug))
			if !teamPattern.MatchString(target.Slug) {
				return nil, invalidRequest()
			}
			target.Ref = target.Slug
		}
		if seenTargets[target.Ref] {
			continue
		}
		seenTargets[target.Ref] = true
		targets = append(targets, target)
		if len(targets) > MaxTargets {
			return nil, &InputError{Code: CodeTooManyTargets, Message: "Choose at most 50 unique GitHub usernames."}
		}
	}
	return targets, nil
}
