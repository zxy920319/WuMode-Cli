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
	raw := `{"input":{"Project":true,"Version":9007199254740993},"request_id":"` + key.String() + `"}`
	req, err := businessRequest([]string{"calendar.personal.notify"}, strings.NewReader(raw))
	var task struct {
		Input struct {
			Project bool
			Version int64
		}
	}
	if err != nil || req.Key != key || json.Unmarshal(req.Task, &task) != nil || !task.Input.Project || task.Input.Version != 9007199254740993 {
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
func TestBusinessDirectWrite(t *testing.T) {
	key := uuid.NewString()
	body := `{"request_id":"` + key + `","input":{"Name":"id:4711"}}`
	req, err := businessRequest([]string{"workspace.bind"}, strings.NewReader(body))
	if err != nil || req.Key.String() != key || string(req.Task) != `{"operation":"workspace.bind","input":{"Name":"id:4711"}}` {
		t.Fatal(req, err)
	}
	if _, err := businessRequest([]string{"workspace.bind", "--check"}, strings.NewReader(body)); err == nil {
		t.Fatal("obsolete read must never send a write")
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

func TestBusinessContextModes(t *testing.T) {
	for _, op := range []string{"assistant.review", "assistant.develop"} {
		for _, mode := range []string{"clean", "normal", "native", "snapshot", ""} {
			input := map[string]any{"TicketID": uuid.NewString(), "LeaseID": uuid.NewString(), "SnapshotID": uuid.NewString(), "DeviceID": uuid.NewString()}
			if mode != "" {
				input["context_mode"] = mode
			}
			if mode == "clean" {
				input["clean_brief"] = "Independent test"
			}
			key := uuid.New()
			wire, _ := json.Marshal(map[string]any{"request_id": key, "input": input})
			req, err := businessRequest([]string{op}, strings.NewReader(string(wire)))
			if mode == "" || mode == "clean" && op == "assistant.develop" {
				if err == nil {
					t.Fatal("accepted invalid context mode", op, mode)
				}
				continue
			}
			var out struct {
				Input     json.RawMessage
				Operation string
			}
			expected, _ := json.Marshal(input)
			if err != nil || req.Key != key || json.Unmarshal(req.Task, &out) != nil || out.Operation != op || string(out.Input) != string(expected) {
				t.Fatalf("changed %s %s context: %v", op, mode, err)
			}
		}
	}
}
