package main

import (
	"encoding/json"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestCorrectionReview(t *testing.T) {
	id, p := uuid.New(), uuid.New()
	input := `{"input":{"Corrections":[{"ID":"` + id.String() + `","Revision":1}]}}`
	refs, err := correctionReferences([]byte(input))
	if err != nil || refs[id] != 1 {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.Replace(input, "Revision", "Version", 1), strings.Replace(input, "1}]", "0}]", 1), strings.Replace(input, `"input"`, `"request_id":"`+uuid.NewString()+`","input"`, 1), strings.Replace(input, `"Revision"`, `"revision":2,"Revision"`, 1)} {
		if _, e := correctionReferences([]byte(bad)); e == nil {
			t.Fatal("invalid input accepted")
		}
	}
	reply := `{"project_id":"` + p.String() + `","version":1,"groups":[{"suggestion":"observe","route":"lesson","sources":[{"ID":"` + id.String() + `","Revision":1,"Body":"private","Decisions":[]}]}]}`
	d, err := verifyCorrectionDigest([]byte(reply), p, refs)
	raw, _ := json.Marshal(d)
	if err != nil || !strings.Contains(string(raw), id.String()) || strings.Contains(string(raw), "private") {
		t.Fatal(err, string(raw))
	}
	for _, bad := range []string{strings.Replace(reply, p.String(), uuid.NewString(), 1), strings.Replace(reply, "Revision\":1", "Revision\":2", 1), strings.Replace(reply, "observe", "private", 1)} {
		if _, e := verifyCorrectionDigest([]byte(bad), p, refs); e == nil {
			t.Fatal("unconfirmed reply accepted")
		}
	}
}
