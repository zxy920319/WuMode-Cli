package main

import (
	"encoding/json"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestBusinessEnvelope(t *testing.T) {
	key, decision := uuid.New(), uuid.New()
	for _, op := range []string{"workspace.records", "assistant.projectHealth.record", "assistant.project-summary"} {
		req, err := businessRequest([]string{op}, nil)
		if err != nil || req.Kind != "business" || req.Key != uuid.Nil || string(req.Task) != `{"operation":"`+op+`","input":{}}` {
			t.Fatal(req, err)
		}
	}
	raw := `{"input":{"Project":true,"Version":9007199254740993},"request_id":"` + key.String() + `","decision":"` + decision.String() + `"}`
	req, err := businessRequest([]string{"calendar.personal.notify"}, strings.NewReader(raw))
	var task struct {
		Decision uuid.UUID
		Input    struct {
			Project bool
			Version int64
		}
	}
	if err != nil || req.Key != key || json.Unmarshal(req.Task, &task) != nil || task.Decision != decision || !task.Input.Project || task.Input.Version != 9007199254740993 {
		t.Fatal("lost request binding or precision", err)
	}
	for _, in := range []string{"null", "[]", "{}{}", `{"project_id":"x"}`, `{"decision":"bad"}`, `{"request_id":null}`, `{"request_id":"` + uuid.Nil.String() + `"}`, `{"decision":"` + decision.String() + `"}`, `{"input":42}`, `{"input":{},"Input":{}}`, `{"input":{"Version":3,"version":2}}`, `{"input":{"ActorID":"x"}}`, `{"input":{"project":"x"}}`, `{"input":{"ConfirmDevelopment":true}}`, `{"input":{"approve":true}}`, raw, strings.Repeat(" ", (2<<20)+1)} {
		if _, err := businessRequest([]string{"workspace.bind"}, strings.NewReader(in)); err == nil {
			t.Fatal("accepted invalid request")
		}
	}
	for _, op := range [][]string{nil, {"workspace.records", "extra"}, {"../owner/business-decision"}, {" workspace.records"}} {
		if _, err := businessRequest(op, nil); err == nil {
			t.Fatal("accepted invalid operation", op)
		}
	}
}
func TestBusinessDecisionBinding(t *testing.T) {
	project, id := uuid.New(), uuid.NewString()
	task := json.RawMessage(`{"operation":"workspace.record","input":{"Version":9007199254740993,"Kind":"approved"}}`)
	raw := `{"operation":"workspace.record","input":{"Kind":"approved","Version":9007199254740993},"state":"pending","decision":"` + id + `","project":"` + project.String() + `","owner_path":"/owner/#decision=` + id + `","expires":"2030-01-01T10:00:00Z"}`
	for state, hint := range map[string]string{"pending": "owner_path", "approved": "context.decision", "cancelled": "Stop", "expired": "Stop", "applied": "Already applied"} {
		next, err := businessDecisionNext(json.RawMessage(strings.Replace(raw, "pending", state, 1)), project, task)
		if err != nil || !strings.Contains(next, hint) {
			t.Fatalf("%s: %v %s", state, err, next)
		}
	}
	for from, to := range map[string]string{project.String(): uuid.NewString(), "workspace.record": "workspace.bind", "pending": "unknown", "/owner/": "https://other.invalid/", "9007199254740993": "9007199254740992", "2030-01-01": "bad"} {
		if _, err := businessDecisionNext(json.RawMessage(strings.Replace(raw, from, to, 1)), project, task); err == nil {
			t.Fatal("accepted mismatched decision", from)
		}
	}
}

func TestBusinessDecisionCheck(t *testing.T) {
	project, key, id := uuid.New(), uuid.NewString(), uuid.NewString()
	args := []string{"workspace.record", "--check"}
	input := `{"Kind":"approved","Version":9007199254740993}`
	body := `{"request_id":"` + key + `","input":` + input + `,"decision":"` + id + `"}`
	req, err := businessRequest(args, strings.NewReader(body))
	if err != nil || req.Key.String() != key ||
		string(req.Task) != `{"operation":"workspace.record","input":`+input+`,"check_decision":"`+id+`"}` {
		t.Fatal("lookup must never include execution field", err)
	}
	for _, invalidBody := range []string{"{}", `{"request_id":"` + key + `"}`, `{"decision":"` + id + `"}`} {
		if _, err := businessRequest(args, strings.NewReader(invalidBody)); err == nil {
			t.Fatal("unbound check")
		}
	}
	raw := `{"operation":"workspace.record","input":` + input + `,"state":"approved","decision":"` + id + `","project":"` + project.String() + `","owner_path":"/owner/#decision=` + id + `","expires":"2030-01-01T10:00:00Z"}`
	if _, err := businessDecisionNext([]byte(raw), project, req.Task); err != nil {
		t.Fatal(err)
	}
	if _, err := businessDecisionNext([]byte(strings.ReplaceAll(raw, id, uuid.NewString())), project, req.Task); err == nil {
		t.Fatal("accepted another decision")
	}
}

func TestBusinessResourceInputs(t *testing.T) {
	if _, err := businessRequest([]string{"board.stream"}, strings.NewReader(`{"input":{"After":1}}`)); err == nil {
		t.Fatal("used a shared version cursor for independent tickets")
	}
	key, dispatch := uuid.NewString(), uuid.NewString()
	for _, op := range []string{"assistant.answerDevelopment", "assistant.controlDevelopment", "assistant.cancelDevelopment"} {
		for _, id := range []string{"", key, dispatch} {
			raw := `{"request_id":"` + key + `","input":{"RequestID":"` + id + `"}}`
			req, err := businessRequest([]string{op}, strings.NewReader(raw))
			if (err == nil) != (id == dispatch) || err == nil && (req.Key.String() != key || !strings.Contains(string(req.Task), dispatch)) {
				t.Fatal(op, err)
			}
		}
	}
}
