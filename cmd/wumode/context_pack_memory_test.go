package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

const sampleHead = "0123456789012345678901234567890123456789"
const sampleSnapshot = "00000000-0000-4000-8000-000000000022"

type recallLab struct {
	owner                        uuid.UUID
	lists                        map[string][]memoryHit
	body                         map[string]string
	queries, expanded, documents []string
	checks, heads, opened        int
	fail                         error
	scenario                     string
	shared, charter              bool
}

func (l *recallLab) hit(doc string, line int, body string) memoryHit {
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(doc, line))))
	l.body[id] = body
	return memoryHit{Document: doc, Chunk: id, Start: line, End: line, Origin: memoryOrigin{Scope: "project", Project: l.owner.String()}}
}
func memoryLab(t *testing.T) (*recallLab, packReader, packView) {
	r, v, initial := recallFixture(t)
	l := &recallLab{owner: r.identity.Project, body: map[string]string{}, lists: map[string][]memoryHit{}}
	r.call = func(action string, q remote.Request) (remote.Response, error) {
		if action != "manage" || q.Kind != "memory_read" || string(q.Task) != `{"Action":"capabilities"}` {
			t.Fatal(action, q.Kind)
		}
		l.heads++
		out := initial
		head := sampleHead
		if l.scenario == "moved" && l.heads > 1 {
			head = strings.Repeat("a", 40)
		}
		out.Context = wireJSON(branchHead{LocalGit: true, Head: head})
		return out, nil
	}
	r.memory = func(who readerIdentity) (*memoryReadClient, error) {
		if who != r.identity {
			t.Fatal("identity changed")
		}
		l.opened++
		return &memoryReadClient{close: func() {}, check: func() error {
			l.checks++
			if l.scenario == "revoked" && l.checks > 1 {
				return memoryDenied
			}
			return nil
		}, read: func(action string, q map[string]any) ([]byte, error) {
			if action != "spaces" && q["include_shared"] != (l.shared || action == "document" && l.charter) {
				t.Fatal("scope widened")
			}
			out := map[string]any{"commit": sampleHead, "snapshot": sampleSnapshot}
			switch action {
			case "spaces":
				s := memorySpaces{Project: l.owner, Spaces: []string{"wumode"}, Snapshot: sampleSnapshot, Commit: sampleHead}
				if l.scenario == "active-drift" && l.heads > 1 {
					s.Snapshot = uuid.NewString()
				}
				if l.scenario == "lost-membership" && l.heads > 1 {
					s.Spaces = nil
				}
				if l.scenario == "legacy" {
					s.Snapshot = ""
					s.Commit = ""
				}
				return wireJSON(s), nil
			case "search":
				query := q["query"].(string)
				l.queries = append(l.queries, query)
				if q["limit"] != 8 || len(l.queries) > 4 {
					t.Fatal("unbounded search")
				}
				if l.fail != nil {
					return nil, l.fail
				}
				out["hits"] = append([]memoryHit{}, l.lists[query]...)
				text := "abc"
				if l.scenario == "conflicting_rule" {
					text = "not-abc"
				}
				out["instructions"] = []any{map[string]any{"id": "instruction:" + l.owner.String(), "version": "1", "text": text, "origin": memoryOrigin{Scope: "project", Project: l.owner.String()}}}
				if l.scenario == "lag" {
					out["commit"] = strings.Repeat("b", 40)
				}
			case "chunk":
				id := q["chunk_id"].(string)
				if q["snapshot"] != sampleSnapshot {
					t.Fatal("not pinned")
				}
				l.expanded = append(l.expanded, id)
				if _, ok := l.body[id]; !ok {
					t.Fatal("not selected")
				}
				for _, hits := range l.lists {
					for _, h := range hits {
						if h.Chunk == id {
							json.Unmarshal(wireJSON(h), &out)
						}
					}
				}
				out["text"] = l.body[id]
				switch l.scenario {
				case "chunk":
					out["chunk_id"] = strings.Repeat("c", 64)
				case "snapshot":
					out["snapshot"] = uuid.NewString()
				case "line":
					out["start_line"] = 123
				case "document":
					out["document_id"] = "reference:hidden"
				}
			case "document":
				if (!l.shared && !l.charter) || q["snapshot"] != sampleSnapshot || q["document_id"] != charterID && q["document_id"] != legacyCharterID {
					t.Fatal("unapproved document")
				}
				l.documents = append(l.documents, q["document_id"].(string))
				switch l.scenario {
				case "charter-denied":
					return nil, memoryDenied
				case "charter-missing":
					return nil, memoryMissing
				}
				out["origin"] = memoryOrigin{Scope: "space", Space: "wumode"}
				out["markdown"] = "verified principles"
				out["document_id"] = charterID
			default:
				t.Fatal("unsupported action", action)
			}
			return wireJSON(out), nil
		}}, nil
	}
	return l, r, v
}
func TestPackA10A11(t *testing.T) {
	l, r, v := memoryLab(t)
	v.Ticket.Title = "迁移 Waza"
	v.Ticket.Definition.Scope = []string{"保留 Harness 接口"}
	v.Ticket.Definition.Description = "change:github-7-pr-9"
	req := packRequest{Mode: "preview", Purpose: "handoff"}
	shared := l.hit("decision:old", 3, "旧记录")
	duplicate := l.hit("reference:other", 18, "旧记录")
	change := l.hit("change:github-7-pr-9", 12, "单行变更")
	newer := l.hit("decision:fix", 17, "更正\ncorrects: decision:old")
	later := l.hit("requirement:next", 20, "后继要求")
	review := l.hit("review:497-v2", 24, "复盘第二版")
	l.lists[change.Document] = []memoryHit{change}
	l.lists["Waza"] = []memoryHit{later, shared, shared, review, newer}
	l.lists["Harness"] = []memoryHit{shared, newer, duplicate}
	var in pack.Input
	if err := r.knowledge(req, v, &in); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(l.queries, []string{change.Document, "Waza", "Harness", "交接"}) || len(l.expanded) != 6 || len(in.Blocks) != 5 || len(in.Conflicts) != 1 || len(in.Blocks[1].Refs) != 2 || in.Blocks[0].Text != "单行变更" {
		t.Fatal(l.queries, l.expanded, in)
	}
	if strings.Contains(string(wireJSON(in)), `"abc"`) {
		t.Fatal("duplicated instructions")
	}
	l.queries = nil
	l.lists = nil
	in = pack.Input{}
	if err := r.knowledge(req, v, &in); err != nil || len(in.Blocks) != 0 || !slices.Contains(in.Missing, pack.Gap{Kind: "memory", Reason: "no_hits"}) {
		t.Fatal(in, err)
	}
}
func TestPackRankDeterminism(t *testing.T) {
	l, _, _ := memoryLab(t)
	a := l.hit("note:b", 3, "a")
	b := l.hit("note:a", 4, "b")
	p := QueryPlan{}
	for _, lists := range [][][]memoryHit{{{a, b, a}, {b, a}}, {{b, a}, {a, b, a}}} {
		hits, err := p.rank(lists)
		if err != nil || len(hits) != 2 || hits[0].Document != "note:a" || hits[0].score != hits[1].score {
			t.Fatal(hits, err)
		}
	}
	var lists [][]memoryHit
	for j := 0; j < 4; j++ {
		var list []memoryHit
		for i := 0; i < 8; i++ {
			list = append(list, l.hit(fmt.Sprintf("note:d%d", j*2+i/4), i+1, "s"))
		}
		lists = append(lists, list)
	}
	got, err := p.rank(lists)
	if err != nil || len(got) != 12 {
		t.Fatal(len(got), err)
	}
	count := map[string]int{}
	for _, e := range got {
		count[e.Document]++
		if count[e.Document] > 2 {
			t.Fatal(count)
		}
	}
}

func TestPackA12(t *testing.T) {
	for _, shared := range []bool{false, true} {
		l, r, v := memoryLab(t)
		l.shared = shared
		h := l.hit("reference:restricted", 4, "shared-secret")
		h.Origin = memoryOrigin{Scope: "space", Space: "wumode"}
		l.lists["Waza"] = []memoryHit{h}
		ref := uuid.NewString()
		var fields map[string]any
		json.Unmarshal(wireJSON(v), &fields)
		fields["space_principles"] = []any{map[string]any{"document_id": ref, "space_id": "wumode", "revision": 2, "body": "abc", "body_sha256": v.Instruction.SHA}}
		if err := json.Unmarshal(wireJSON(fields), &v); err != nil {
			t.Fatal(err)
		}
		in := pack.Input{Blocks: []pack.Block{{ID: "charter/" + ref}}, Missing: []pack.Gap{{Kind: "charter", Reason: "not_loaded"}}}
		if err := r.knowledge(packRequest{Shared: shared, Topics: []string{"Waza"}, Mode: "full"}, v, &in); err != nil {
			t.Fatal(err)
		}
		raw := string(wireJSON(in))
		for _, s := range []string{"shared-secret", h.Chunk, h.Document, ref, "verified principles"} {
			if strings.Contains(raw, s) != shared {
				t.Fatal(shared, s, raw)
			}
		}
		if shared && len(in.Missing) != 0 || !shared && len(l.expanded) != 0 {
			t.Fatal(l.expanded, in.Missing)
		}
	}
}
func TestPackA13(t *testing.T) {
	for _, scenario := range []string{"snapshot", "lag", "moved", "chunk", "line", "document", "conflicting_rule", "active-drift"} {
		t.Run(scenario, func(t *testing.T) {
			l, r, v := memoryLab(t)
			l.scenario = scenario
			l.lists["Waza"] = []memoryHit{l.hit("reference:only", 3, "discard")}
			var in pack.Input
			err := r.knowledge(packRequest{Topics: []string{"Waza"}}, v, &in)
			if err == nil || packFailure(err).Code != "source_changed" || len(in.Blocks) != 0 || in.Basis.MemorySnapshot != "" {
				t.Fatal(scenario, err, in)
			}
		})
	}
}
func TestPackA14(t *testing.T) {
	for code, reason := range map[int]string{401: "denied", 403: "denied", 404: "not_found", 409: "source_changed", 422: "limit", 503: "unavailable"} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			l, r, v := memoryLab(t)
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
			defer s.Close()
			_, l.fail = (profile{Origin: s.URL, Token: "synthetic"}).memoryFetch(s.Client(), "/api/memory/v1/search", nil)
			var in pack.Input
			err := r.knowledge(packRequest{Topics: []string{"Waza", "Harness"}}, v, &in)
			if code == 409 {
				if err == nil || packFailure(err).Code != reason {
					t.Fatal(err)
				}
			} else if err != nil || len(in.Missing) != 1 || in.Missing[0].Reason != reason {
				t.Fatal(err, in)
			}
			if len(l.queries) != 1 || l.opened != 1 {
				t.Fatal(l.queries, l.opened)
			}
		})
	}
	for scenario, reason := range map[string]string{"revoked": "denied", "offline": "offline", "index": "index_lag"} {
		l, r, v := memoryLab(t)
		l.scenario = scenario
		l.lists["Waza"] = []memoryHit{l.hit("reference:only", 3, "discard")}
		if scenario == "offline" {
			l.fail = errOffline
		} else if scenario == "index" {
			l.fail = memoryLag
		}
		var in pack.Input
		if err := r.knowledge(packRequest{Topics: []string{"Waza"}}, v, &in); err != nil || len(in.Missing) != 1 || in.Missing[0].Reason != reason || len(in.Blocks) != 0 || in.Basis.MemorySnapshot != "" || l.opened != 1 {
			t.Fatal(scenario, err, in)
		}
	}
}

func TestPackTrustedMainOnly(t *testing.T) {
	id := uuid.New()
	dir := t.TempDir()
	t.Setenv("WUMODE_MEMORY_BARE_"+strings.ReplaceAll(id.String(), "-", ""), dir)
	if err := os.MkdirAll(filepath.Join(dir, "objects"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "HEAD"), []byte(sampleHead), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := trustedMain(id); err == nil {
		t.Fatal("accepted checkout HEAD")
	}
	if err := os.WriteFile(filepath.Join(dir, "packed-refs"), []byte(sampleHead+" refs/heads/main\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if found, err := trustedMain(id); err != nil || found != sampleHead {
		t.Fatal(found, err)
	}
	if _, err := trustedMain(uuid.New()); err == nil {
		t.Fatal("accepted another project")
	}
}
