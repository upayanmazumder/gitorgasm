package models

import "testing"

func TestIsBotAccount(t *testing.T) {
	for _, tc := range []struct {
		userType, login string
		want            bool
	}{
		{"Bot", "anything", true},
		{"User", "github-actions[bot]", true},
		{"User", "k8s-ci-robot", true},
		{"User", "deploy-bot", true},
		{"User", "Dependabot-preview", true},
		{"User", "renovate-runner", true},
		{"User", "alice", false},
		{"User", "robotics", false},
		{"User", "botanist", false},
	} {
		if got := IsBotAccount(tc.userType, tc.login); got != tc.want {
			t.Errorf("IsBotAccount(%q, %q) = %t, want %t", tc.userType, tc.login, got, tc.want)
		}
	}
}
