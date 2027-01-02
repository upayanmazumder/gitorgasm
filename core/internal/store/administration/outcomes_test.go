package administration_test

import (
	"testing"

	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

func TestExtendedOutcomesHaveSafeProductMessages(t *testing.T) {
	t.Parallel()
	for _, code := range []string{
		"member_removed", "team_member_removed", "invitation_cancelled", "team_created", "team_updated", "team_deleted",
		"not_member", "not_team_member", "invitation_absent", "team_unchanged", "self_removal_forbidden", "team_conflict", "cancelled",
		"team_or_user_not_found",
	} {
		t.Run(code, func(t *testing.T) {
			t.Parallel()
			if message := adminstore.OutcomeMessage(code); message == "" {
				t.Fatal("missing safe outcome message")
			}
		})
	}
	if message := adminstore.OutcomeMessage("github-token private@example.com"); message != "" {
		t.Fatalf("untrusted code reflected as %q", message)
	}
}
