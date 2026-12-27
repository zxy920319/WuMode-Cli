package main

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Isolated release rehearsal only. No configuration, scheduling, model,
// credential or production ticket is needed by these tests.
type pilotTransport struct {
	t                 *testing.T
	project           uuid.UUID
	call              packCall
	memory            memoryOpener
	lab               *recallLab
	requests, traffic int
	denied            bool
	private           []string
}

func pilotFixture(t *testing.T) *pilotTransport {
	hub := handoffFixture(t)
	lab, reader, _ := memoryLab(t)
	lab.lists["Waza"] = []memoryHit{lab.hit("note:waza", 3, "Review the report list before counting.")}
	p := &pilotTransport{t: t, project: lab.owner, lab: lab, private: []string{"canary", "pilot-private", "synthetic-native"}}
	count := func(q any, response []byte) { p.requests++; p.traffic += len(wireJSON(q)) + len(response) }
	var device, session uuid.UUID
	p.call = func(action string, q remote.Request) (remote.Response, error) {
		var out remote.Response
		if q.Key != uuid.Nil || !slices.Contains([]string{"context/", "status/", "manage/capabilities", "manage/memory_read", "evidence/", "context-facts/"}, action+"/"+q.Kind) {
			t.Fatal("unexpected action or replay")
		}
		if p.denied {
			p.requests++
			return out, coreHTTPError(403)
		}
		var err error
		if q.Kind == "memory_read" {
			out, err = reader.call(action, q)
			out.Device, out.Session = device, session
			out.Ticket = nil
			out.Snapshot = nil
			out.Version = 0
			out.State = ""
			out.TicketKey = ""
		} else {
			out, err = hub(action, q)
			if action == "status" {
				device, session = out.Device, out.Session
				p.private = append(p.private, out.Device.String(), out.Session.String())
				var s map[string]any
				json.Unmarshal(out.Context, &s)
				s["unified_device"] = true
				s["memory_read"] = true
				out.Context = wireJSON(s)
			}
		}
		q.Native = "synthetic-native"
		q.Project = p.project
		count(q, wireJSON(out))
		return out, err
	}
	p.memory = func(who readerIdentity) (*memoryReadClient, error) {
		if who.Project != p.project || who.Device != device || who.Session != session || !who.Memory {
			t.Fatal("unbound source")
		}
		// The Memory fixture has its own synthetic identity. Only its data
		// handlers are used here, after the caller was bound above.
		c, err := reader.memory(reader.identity)
		if err != nil {
			return nil, err
		}
		return &memoryReadClient{close: c.close, check: func() error {
			count(map[string]string{"Device": who.Device.String(), "Project": who.Project.String()}, wireJSON(map[string]string{"Scope": "memory:read"}))
			return c.check()
		}, read: func(action string, q map[string]any) ([]byte, error) {
			b, e := c.read(action, q)
			count(q, b)
			return b, e
		}}, nil
	}
	return p
}
func (p *pilotTransport) check(raw []byte) {
	for _, s := range p.private {
		if bytes.Contains(raw, []byte(s)) {
			p.t.Fatal("private marker escaped")
		}
	}
}

type pilotMetrics struct {
	Units, Sources, Requests, Bytes int
	Gaps                            map[string]int
	Duration                        time.Duration
}

func (p *pilotTransport) compile(mode string) (pack.Result, pilotMetrics, error) {
	p.requests = 0
	p.traffic = 0
	p.lab.queries = nil
	p.lab.expanded = nil
	req := packRequest{Key: "OLD-17", Purpose: "handoff", Mode: mode, Memory: "off"}
	if mode == "full" {
		req.Memory = "required"
		req.Topics = []string{"Waza"}
	}
	start := time.Now()
	res, err := readPack(req, p.project, projectAccess{}, p.call, p.memory)
	metrics := pilotMetrics{res.Metering.Units, len(res.Sources), p.requests, p.traffic, map[string]int{}, time.Since(start)}
	if err != nil {
		metrics.Gaps["unavailable"]++
	}
	for _, g := range res.Missing {
		switch g.Kind {
		case "memory", "facts", "instruction", "acceptance":
			metrics.Gaps[g.Kind]++
		default:
			metrics.Gaps["other"]++
		}
	}
	p.check(wireJSON(res))
	p.check(wireJSON(metrics))
	return res, metrics, err
}

// Owner is an independent Hub gate. Entering this phase cannot grant the
// CLI a new permission, even when full is enabled for a pilot.
type pilotPhase int

const (
	legacyPilot pilotPhase = iota
	shadowPilot
	cliPilot
	ownerPilot
	fullPilot
)

func (p *pilotTransport) run(phase pilotPhase) ([]byte, pilotMetrics, error) {
	if phase <= shadowPilot {
		row, err := p.call("context", remote.Request{TicketKey: "OLD-17"})
		if err != nil {
			return nil, pilotMetrics{}, err
		}
		var metrics pilotMetrics
		if phase == shadowPilot {
			_, metrics, _ = p.compile("preview")
		}
		return row.Context, metrics, nil
	}
	mode := "preview"
	if phase == fullPilot {
		mode = "full"
	}
	res, metrics, err := p.compile(mode)
	if err != nil {
		return nil, metrics, err
	}
	return wireJSON(res), metrics, nil
}

func TestPilotA20A32(t *testing.T) {
	dir := t.TempDir()
	p := pilotFixture(t)
	old := fixtureHub(t)
	preview, err := old.preview()
	if err != nil || preview.Status != "partial" || !slices.Contains(preview.Missing, pack.Gap{Kind: "facts", Reason: "not_loaded"}) {
		t.Fatal("old Hub not marked incomplete")
	}
	if got, err := readPack(packRequest{Key: "OLD-17", Mode: "full"}, old.project, projectAccess{}, fixtureHub(t).call); err == nil || got.Payload != nil {
		t.Fatal("old Hub produced a full package")
	}
	t.Chdir(dir)
	for _, phase := range []pilotPhase{legacyPilot, shadowPilot, cliPilot, ownerPilot, fullPilot, ownerPilot, cliPilot, legacyPilot} {
		out, metrics, err := p.run(phase)
		if err != nil {
			t.Fatal("pilot phase failed", phase)
		}
		p.check(out)
		if phase <= shadowPilot {
			if !bytes.Equal(out, old.reply.Context) {
				t.Fatal("legacy context changed")
			}
			if phase == shadowPilot {
				// A sub-tick in-process sample can measure zero on Windows.
				if metrics.Sources == 0 || metrics.Units == 0 || metrics.Requests == 0 || metrics.Bytes == 0 || metrics.Duration < 0 || len(metrics.Gaps) != 0 {
					t.Fatal("shadow missing metrics")
				}
				raw := wireJSON(metrics)
				if bytes.Contains(raw, []byte("OLD-17")) || bytes.Contains(raw, []byte("Count")) {
					t.Fatal("shadow logged content")
				}
				t.Logf("shadow %s", raw)
			}
		} else {
			var result pack.Result
			if json.Unmarshal(out, &result) != nil || (result.Mode == "full") != (phase == fullPilot) {
				t.Fatal("wrong exposure")
			}
		}
		p.denied = true
		p.requests = 0
		denied, _, err := p.run(phase)
		if err == nil || len(denied) > 0 || p.requests != 1 {
			t.Fatal("access bypass or replay")
		}
		p.denied = false
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatal("unexpected working file")
	}
}

func TestPilotResources(t *testing.T) {
	for _, mode := range []string{"preview", "full"} {
		p := pilotFixture(t)
		var times []time.Duration
		var first []byte
		var m pilotMetrics
		for i := -5; i < 100; i++ {
			res, s, err := p.compile(mode)
			if err != nil || mode == "full" && res.Basis.MemorySnapshot == "" {
				t.Fatal("incomplete sample")
			}
			if i < 0 {
				continue
			}
			raw := wireJSON(res)
			if i == 0 {
				first = raw
				m = s
			}
			if !bytes.Equal(first, raw) || s.Requests != m.Requests || s.Bytes != m.Bytes {
				t.Fatal("not deterministic", mode, i)
			}
			if i < 50 {
				times = append(times, s.Duration)
			}
		}
		slices.Sort(times)
		t.Logf("%s warmup=5 n=50 p95=%s requests=%d JSON_bytes=%d units=%d sources=%d deterministic=100/100", mode, times[47], m.Requests, m.Bytes, m.Units, m.Sources)
	}
}
