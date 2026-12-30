package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestLocalSubmitDiagnostics(t *testing.T) {
	for _, op := range []string{"capabilities", "inspect"} {
		var out bytes.Buffer
		input := `{"hook_event_name":"UserPromptSubmit","session_id":"00112233-4455-4677-8899-aabbccddeeff","turn_id":"11112233-4455-4677-8899-aabbccddeeff","prompt":"private marker","target_ref":"untrusted"}`
		if err := run([]string{"prompt-submit", op}, t.TempDir(), "", strings.NewReader(input), &out); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"private marker", "00112233", "11112233", "untrusted"} {
			if strings.Contains(out.String(), secret) {
				t.Fatal("private output")
			}
		}
		if op == "inspect" && (!strings.Contains(out.String(), `"valid_candidate":true`) || !strings.Contains(out.String(), `"published":false`)) {
			t.Fatal("incorrect capability")
		}
		if op == "capabilities" && strings.Count(out.String(), `"supported":false`) != 2 {
			t.Fatal("false support claim")
		}
	}
}
