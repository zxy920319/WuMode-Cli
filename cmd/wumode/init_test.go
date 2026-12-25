package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestProjectConfigRoundTripsAndRejectsUnknownFields(t *testing.T) {
	root := t.TempDir()
	config := projectConfig{
		SchemaVersion: 1,
		HubURL:        "https://hub.example",
		ProjectID:     uuid.NewString(),
		Slug:          "demo",
	}
	changed, err := writeProjectConfig(root, config, false)
	if err != nil || !changed {
		t.Fatalf("write: %v %v", changed, err)
	}
	got, err := readProjectConfig(projectConfigPath(root))
	if err != nil || !sameProjectConfig(got, config) {
		t.Fatalf("read: %+v %v", got, err)
	}
	changed, err = writeProjectConfig(root, config, true)
	if err != nil || changed {
		t.Fatalf("identical config changed: %v %v", changed, err)
	}
	other := config
	other.ProjectID = uuid.NewString()
	if changed, err = writeProjectConfig(root, other, false); err != errProjectConfigExists || changed {
		t.Fatalf("non-replacing write: %v %v", changed, err)
	}
	if changed, err = writeProjectConfig(root, other, true); err != nil || !changed {
		t.Fatalf("replace: %v %v", changed, err)
	}
	raw, err := os.ReadFile(projectConfigPath(root))
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte(`"schema_version": 1`), []byte(`"schema_version": 1, "token": "secret"`), 1)
	if _, err = parseProjectConfig(raw); err == nil {
		t.Fatal("accepted unknown field")
	}
	for _, bad := range []string{
		`{"schema_version":2,"hub_url":"https://hub.example","project_id":"` + uuid.NewString() + `"}`,
		`{"schema_version":1,"hub_url":"http://hub.example","project_id":"` + uuid.NewString() + `"}`,
		`{"schema_version":1,"hub_url":"https://hub.example","project_id":"not-a-uuid"}`,
		`{"schema_version":1,"hub_url":"https://hub.example","project_id":"` + uuid.NewString() + `"} {}`,
	} {
		if _, err := parseProjectConfig([]byte(bad)); err == nil {
			t.Fatalf("accepted invalid config: %s", bad)
		}
	}
}

func TestFindCheckoutPrefersProjectConfig(t *testing.T) {
	root := t.TempDir()
	project := uuid.New()
	legacy := uuid.New()
	if err := os.MkdirAll(filepath.Join(root, ".wumode"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := writeProjectConfig(root, projectConfig{SchemaVersion: 1, HubURL: "https://hub.example", ProjectID: project.String(), Slug: "demo"}, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".wumode", "project.yaml"), []byte("project_id: "+legacy.String()+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	got, err := findCheckout(nested)
	if err != nil || got.ID != project || got.HubURL != "https://hub.example" || got.Slug != "demo" || got.Root != root {
		t.Fatalf("findCheckout: %+v %v", got, err)
	}
}

func TestResolveCheckoutPinsConfiguredHubOrigin(t *testing.T) {
	project := uuid.New()
	device := uuid.New()
	rows := []projectAccess{
		{Project: project, Device: device, Origin: "https://other.example"},
		{Project: project, Device: device, Origin: "https://hub.example"},
	}
	checkout := checkoutFile{ID: project, HubURL: "https://hub.example"}
	got, err := resolveCheckoutFromRows(t.TempDir(), uuid.NewString(), checkout, rows, resolveOptions{ReadOnly: true})
	if err != nil || got.Access.Origin != "https://hub.example" || got.Source != "config" {
		t.Fatalf("resolve: %+v %v", got, err)
	}
}

func TestSummarizeNextFiltersSortsAndLimits(t *testing.T) {
	project := uuid.New()
	tasks := make([]any, 0, 26)
	tasks = append(tasks,
		map[string]any{"id": uuid.NewString(), "key": "WI-1", "title": "done", "state": "done"},
		map[string]any{"id": uuid.NewString(), "key": "WI-2", "title": "cancelled", "state": "cancelled"},
		map[string]any{"id": uuid.NewString(), "key": "WI-3", "title": "archived", "state": "todo", "archived": true},
		map[string]any{"id": uuid.NewString(), "key": "WI-4", "title": "todo first", "state": "todo"},
		map[string]any{"id": uuid.NewString(), "key": "WI-5", "title": "progress", "state": "in_progress"},
		map[string]any{"id": uuid.NewString(), "key": "WI-6", "title": "blocked", "state": "blocked"},
	)
	for i := 0; i < 22; i++ {
		tasks = append(tasks, map[string]any{"id": uuid.NewString(), "key": "WI-" + string(rune('A'+i)), "title": "more", "state": "backlog"})
	}
	raw, _ := json.Marshal(map[string]any{"tasks": tasks})
	got, err := summarizeNext(project, raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 25 || len(got.Tickets) != nextTicketLimit || got.Tickets[0].Key != "WI-4" || got.Tickets[1].Key != "WI-5" || got.Tickets[2].Key != "WI-6" || got.Next != "wumode start WI-4" {
		t.Fatalf("unexpected summary: %+v", got)
	}
}

func TestSummarizeNextDoesNotSuggestStartingAnInProgressTicket(t *testing.T) {
	raw := []byte(`{"tasks":[{"id":"1","key":"WI-1","title":"someone else's work","state":"in_progress"}]}`)
	got, err := summarizeNext(uuid.New(), raw)
	if err != nil || got.Next != `wumode start --new "<title>"` {
		t.Fatalf("unexpected next command: %+v %v", got, err)
	}
}

func TestInitNoSessionExplainsNextStep(t *testing.T) {
	var out bytes.Buffer
	err := initCommand(t.TempDir(), "", t.TempDir(), uuid.Nil, uuid.Nil, nil, &out)
	if err == nil || !strings.Contains(err.Error(), "Next step:") {
		t.Fatalf("missing next step: %v", err)
	}
	var result initResult
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Status != "no_session" || result.Next == "" {
		t.Fatalf("unexpected result: %s", out.String())
	}
}
