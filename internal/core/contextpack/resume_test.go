package contextpack

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestResumeSelection(t *testing.T) {
	r := Result{Mode: "preview", Purpose: "resume", Status: "partial", Missing: []Gap{{"scope", "unknown"}}, Conflicts: []Gap{{"charter", "conflict"}}, Restrictions: []string{"preview_only"}, selected: []Block{
		{ID: "old", State: "historical", Text: "old proof"},
		{ID: "instruction", Kind: "instruction", Authority: "policy", Text: strings.Repeat("规", 120)},
		{ID: "facts/block", Kind: "block", Authority: "reported", Text: "step one then two"},
		{ID: "facts/test", Kind: "check", Authority: "verified", Text: "failed"},
		{ID: "ac/1", Kind: "acceptance", Authority: "requirement", Text: "review"},
	}}
	b, _ := json.Marshal(r.ResumePreview("T-1"))
	s := string(b)
	if strings.Contains(s, "old proof") || strings.Index(s, "step one") > strings.Index(s, "failed") {
		t.Fatal(s)
	}
	for _, x := range []string{"scope", "conflict", "preview_only", "old", "shortened", "reported", "verified", "step one then two", "requirement", "failed"} {
		if !strings.Contains(s, x) {
			t.Fatal(x, s)
		}
	}
}
