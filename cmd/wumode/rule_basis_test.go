package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestAdoptedBasis(t *testing.T) {
	for _, test := range []string{"full", "preview", "deck_recovery", "pointer", "drift", "project_switch", "bad_digest", "missing_basis", "budget"} {
		t.Run(test, func(t *testing.T) {
			p := pilotFixture(t)
			doc, other := uuid.New(), uuid.New()
			const text = "Inspect only reviewed reports"
			body := text
			if test == "budget" {
				body = strings.Repeat(text, 600)
			}
			fields := `,"mode":"full"`
			switch test {
			case "preview":
				fields = ""
			case "pointer":
				fields = `,"mode":"pointer"`
			case "deck_recovery":
				fields = `,"mode":"preview","purpose":"recovery","format":"json","audience":"self","memory":"off","include_shared":false`
			case "budget":
				fields += `,"budget_units":12000`
			}
			calls := 0
			call := func(action string, q remote.Request) (remote.Response, error) {
				out, err := p.call(action, q)
				if action == "context" {
					calls++
					var m map[string]any
					if err := json.Unmarshal(out.Context, &m); err != nil {
						t.Fatal(err)
					}
					project := p.project
					if test == "project_switch" {
						project = other
					}
					rev := 1
					if test == "drift" && calls > 1 {
						rev = calls
					}
					digest := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
					if test == "bad_digest" {
						digest = strings.Repeat("0", 64)
					}
					m["rule_basis"] = map[string]any{"project_id": project, "version": 1, "status": "available", "sources": []any{map[string]any{"kind": "charter.inherited", "source_project": other, "document_id": doc, "revision": rev, "fixed": true, "adoption": 2, "body": body, "sha256": digest}}}
					if test == "missing_basis" {
						delete(m, "rule_basis")
					}
					out.Context = wireJSON(m)
				}
				return out, err
			}
			r, err := readPack(defaultPackRequest(t, fields), p.project, projectAccess{}, call, p.memory)
			data := string(wireJSON(r))
			switch test {
			case "budget", "project_switch", "bad_digest", "drift", "missing_basis":
				if err == nil || r.Payload != nil || strings.Contains(data, text) {
					t.Fatal(test, err)
				}
				if test == "budget" && packFailure(err).Code != "budget_required" {
					t.Fatal(err)
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(data, text) != (test == "full") || strings.Contains(data, doc.String()) != (test == "preview" || test == "full") {
					t.Fatal("unexpected visibility", test)
				}
				if test == "deck_recovery" && (!strings.Contains(data, "restricted") || p.lab.opened > 0) {
					t.Fatal("missing boundary")
				}
			}
		})
	}
}
