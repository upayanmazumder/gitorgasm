package scores

import "testing"

func TestCSVTextNeutralizesEverySpreadsheetPrefix(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"plus", "+payload", "'+payload"},
		{"minus", "-payload", "'-payload"},
		{"at", "@payload", "'@payload"},
		{"tab", "\tpayload", "'\tpayload"},
		{"carriage_return", "\rpayload", "'\rpayload"},
		{"newline", "\npayload", "'\npayload"},
		{"ordinary", "acme/api", "acme/api"},
		{"already_quoted", "'=payload", "'=payload"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := csvText(tc.input); got != tc.want {
				t.Fatalf("unsafe or changed textual cell=%q want=%q", got, tc.want)
			}
		})
	}
}
