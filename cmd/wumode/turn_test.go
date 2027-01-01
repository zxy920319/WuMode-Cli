package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func splitTurn(t *testing.T, receipt string) (string, string) {
	t.Helper()
	prefix, line, ok := strings.Cut(receipt, "\n")
	if !ok || !strings.HasPrefix(prefix, "--turn T") {
		t.Fatalf("bad receipt %q", receipt)
	}
	return strings.TrimPrefix(prefix, "--turn "), line
}

func TestTurnFooter(t *testing.T) {
	for total, want := range map[int64]string{
		0:       "",
		999:     "WuMode · 本轮提供 999 个字符\n",
		1000:    "WuMode · 本轮提供 1,000 个字符\n",
		3428:    "WuMode · 本轮提供 3,428 个字符\n",
		1000001: "WuMode · 本轮提供 1,000,001 个字符\n",
	} {
		var out strings.Builder
		writeTotal(&out, total)
		if out.String() != want {
			t.Errorf("total %d: got %q, want %q", total, out.String(), want)
		}
	}
}

func TestTurnCLI(t *testing.T) {
	t.Setenv("WUMODE_SESSION_ID", "turn-cli")
	dir := t.TempDir()
	invoke := func(args ...string) (int, string, string) {
		t.Helper()
		var out, diag bytes.Buffer
		code := cliExit(args, dir, strings.NewReader(""), &out, &diag)
		return code, out.String(), diag.String()
	}
	_, plain, diag := invoke("commands", "--json")
	if diag != "" || !json.Valid([]byte(plain)) {
		t.Fatal(diag)
	}
	code, body, receipt := invoke("--turn", "new", "commands", "--json")
	key, footer := splitTurn(t, receipt)
	total := utf8.RuneCountInString(plain)
	want := func() string {
		var out strings.Builder
		writeTotal(&out, int64(total))
		return out.String()
	}
	if code != 0 || body != plain || footer != want() {
		t.Fatal(receipt)
	}
	for _, args := range [][]string{{"guide", "access"}, {"guide", "access"}, {"missing-command"}, {"--errors", "json", "missing-command"}} {
		exit, text, diagnostic := invoke(args...)
		code, body, receipt = invoke(append([]string{"--turn", key}, args...)...)
		total += utf8.RuneCountInString(text + diagnostic)
		if code != exit || body != text || !strings.HasPrefix(receipt, diagnostic) {
			t.Fatal(args, code, receipt)
		}
		key, footer = splitTurn(t, strings.TrimPrefix(receipt, diagnostic))
		if footer != want() {
			t.Fatalf("%v: got %q expected %q", args, footer, want())
		}
	}
	if code, body, diag := invoke("--turn", key); code != 0 || body != want() || diag != "" {
		t.Fatal("readback changed total")
	}
	_, _, fresh := invoke("--turn", "new", "commands", "--json")
	total = utf8.RuneCountInString(plain)
	other, line := splitTurn(t, fresh)
	if key == other || line != want() {
		t.Fatal(fresh)
	}
	if code, out, _ := invoke("--turn", key+"+"+other); code == 0 || out != "" {
		t.Fatal("mixed replies")
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatal("stored turn state")
	}
	t.Setenv("WUMODE_SESSION_ID", "other-session")
	for _, bad := range []string{key, "../bad", "T00000000000000000000"} {
		code, body, receipt = invoke("--turn", bad, "commands", "--json")
		if code != 0 || body != plain || receipt != "" {
			t.Fatal("unknown turn leaked or changed command", bad)
		}
	}
}

func TestTurnText(t *testing.T) {
	first := beginTurn("new", nil)
	var buf, diag bytes.Buffer
	w := &countedOutput{dst: &buf, turn: first}
	const text = "汉 e\u0301\n🙂\r\n\uFFFD"
	for i := range len(text) {
		_, _ = w.Write([]byte{text[i]})
	}
	first.report(&diag)
	if buf.String() != text || !strings.HasSuffix(diag.String(), "\nWuMode · 本轮提供 9 个字符\n") {
		t.Fatal(diag.String())
	}
	if doctorStderr(&countedOutput{dst: os.Stdout, turn: first}) == nil || doctorStderr(w) != nil {
		t.Fatal("doctor output routing")
	}
}

func TestTurnSessionFlagAndEmptyParent(t *testing.T) {
	var out, diag bytes.Buffer
	if cliExit([]string{"--turn", "new", "--session", "sample"}, "", nil, &out, &diag) != 0 {
		t.Fatal("parallel start")
	}
	key, line := splitTurn(t, out.String())
	if line != "" || diag.Len() != 0 {
		t.Fatal("empty turn reported a total")
	}
	out.Reset()
	if cliExit([]string{"--turn", key, "--session", "sample", "--version"}, "", nil, &out, &diag) != 0 {
		t.Fatal("measured command")
	}
	next, line := splitTurn(t, diag.String())
	out.Reset()
	diag.Reset()
	if cliExit([]string{"--turn", next, "--session", "sample"}, "", nil, &out, &diag) != 0 || out.String() != line || line == "" {
		t.Fatal("explicit session lost")
	}
	if beginTurn(next, []string{"--session", "other"}) != nil {
		t.Fatal("wrong session accepted")
	}
}

func TestTurnPartialWrite(t *testing.T) {
	tr := beginTurn("new", nil)
	_, dst := io.Pipe()
	_ = dst.Close()
	w := &countedOutput{dst: dst, turn: tr}
	_, _ = w.Write([]byte("data"))
	var diag bytes.Buffer
	tr.report(&diag)
	if diag.Len() != 0 {
		t.Fatal("failed output was counted")
	}
}

func TestTurnIncomplete(t *testing.T) {
	for _, p := range [][]byte{{0xff}, {0xe4, 0xb8}} {
		first := beginTurn("new", nil)
		var diag bytes.Buffer
		w := &countedOutput{dst: io.Discard, turn: first}
		_, _ = w.Write(p)
		first.report(&diag)
		if diag.Len() != 0 {
			t.Fatal("reported incomplete total", diag.String())
		}
	}
}

func TestTurnConcurrent(t *testing.T) {
	first := beginTurn("new", nil)
	first.count.Add(1)
	var report bytes.Buffer
	first.report(&report)
	key, _ := splitTurn(t, report.String())
	const n = 20
	var wg sync.WaitGroup
	receipts := make([]string, n)
	for i := range n {
		wg.Go(func() {
			tr := beginTurn(key, nil)
			if tr == nil {
				t.Error("lost concurrent join")
				return
			}
			tr.count.Add(2)
			var b bytes.Buffer
			tr.report(&b)
			receipts[i] = strings.TrimPrefix(strings.SplitN(b.String(), "\n", 2)[0], "--turn ")
		})
	}
	wg.Wait()
	joined := strings.Join(append(receipts, receipts[1]), "+")
	var out bytes.Buffer
	if code := cliExit([]string{"--turn", joined}, "", nil, &out, io.Discard); code != 0 || out.String() != "WuMode · 本轮提供 41 个字符\n" {
		t.Fatal(code, out.String())
	}
	if tr := beginTurn(joined, nil); tr == nil || tr.base != 41 {
		t.Fatal("bad continuation")
	}
	if beginTurn(key+"+"+receipts[0], nil) != nil {
		t.Fatal("combined ancestor and descendant")
	}
	if beginTurn(key[:8]+"!"+key[9:], nil) != nil {
		t.Fatal("corrupt receipt")
	}
}
