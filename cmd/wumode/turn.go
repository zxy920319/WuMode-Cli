package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// A receipt carries the previous total and this invocation's increment.
// Only the Skill knows when a user starts a new request. Never infer that
// boundary from a thread ID, the working directory or a timeout.
type outputTurn struct {
	session string
	parent  [4]byte
	base    int64
	count   atomic.Int64
	invalid atomic.Bool
	partial atomic.Int32
}

// Detect copying errors and mixing sessions. A receipt is not a credential,
// proof of model delivery or a source of authorization.
func turnCheck(session string, data []byte) [4]byte {
	h := sha256.New()
	io.WriteString(h, session)
	h.Write([]byte{0})
	h.Write(data)
	return [4]byte(h.Sum(nil))
}

func beginTurn(key string, args []string) *outputTurn {
	id, _, err := resolveSession(args, os.Getenv)
	if err != nil {
		return nil
	}
	if id.Native == "" {
		id, _, err = resolveDSHEnv(os.Getenv)
		if err != nil {
			return nil
		}
	}
	t := &outputTurn{session: id.Native}
	if key == "new" {
		rand.Read(t.parent[:])
		return t
	}
	// Parallel invocations inherit the same parent. Add the common prefix
	// once, ignore repeated receipts, and reject unrelated branches.
	ids := strings.Split(key, "+")
	slices.Sort(ids)
	ids = slices.Compact(ids)
	var parent [4]byte
	var base uint64
	for i, s := range ids {
		// 4-byte parent, 4-byte nonce, two varints and 4-byte checksum.
		if len(s) < 20 || len(s) > 44 || s[0] != 'T' {
			return nil
		}
		b, err := base64.RawURLEncoding.Strict().DecodeString(s[1:])
		if err != nil || len(b) < 14 || strings.ContainsAny(s, "\r\n") {
			return nil
		}
		payload := b[:len(b)-4]
		if turnCheck(id.Native, payload) != [4]byte(b[len(payload):]) {
			return nil
		}
		prefix, n := binary.Uvarint(payload[8:])
		if n <= 0 || prefix > math.MaxInt64 {
			return nil
		}
		inc, m := binary.Uvarint(payload[8+n:])
		if m <= 0 || 8+n+m != len(payload) {
			return nil
		}
		if i == 0 {
			parent = [4]byte(payload)
			base = prefix
			t.base = int64(base)
		}
		if [4]byte(payload) != parent || prefix != base || inc > uint64(math.MaxInt64-t.base) {
			return nil
		}
		t.base += int64(inc)
	}
	t.parent = turnCheck(id.Native, []byte(strings.Join(ids, "+")))
	return t
}

func (t *outputTurn) report(w io.Writer) {
	n := t.count.Load()
	if t.invalid.Load() || t.partial.Load() != 0 || n < 0 || n > math.MaxInt64-t.base {
		return
	}
	// Fresh nonce distinguishes two real calls even with identical text.
	p := make([]byte, 8, 32)
	copy(p, t.parent[:])
	rand.Read(p[4:])
	p = binary.AppendUvarint(p, uint64(t.base))
	p = binary.AppendUvarint(p, uint64(n))
	check := turnCheck(t.session, p)
	fmt.Fprintf(w, "--turn T%s\n", base64.RawURLEncoding.EncodeToString(append(p, check[:]...)))
	writeTotal(w, t.base+n)
}

func writeTotal(w io.Writer, total int64) {
	if total <= 0 {
		return
	}
	digits := strconv.FormatInt(total, 10)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	fmt.Fprintf(w, "WuMode · 本轮提供 %s 个字符\n", digits)
}

type countedOutput struct {
	mu   sync.Mutex
	dst  io.Writer
	turn *outputTurn
	tail [utf8.UTFMax]byte
	used int
}

func (w *countedOutput) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.dst.Write(p)
	if err != nil || n != len(p) {
		w.turn.invalid.Store(true)
		return n, err
	}
	if w.used != 0 {
		for len(p) > 0 && !utf8.FullRune(w.tail[:w.used]) {
			w.tail[w.used] = p[0]
			w.used++
			p = p[1:]
		}
		if !utf8.FullRune(w.tail[:w.used]) {
			return n, err
		}
		if !utf8.Valid(w.tail[:w.used]) {
			w.turn.invalid.Store(true)
		}
		w.used = 0
		w.turn.partial.Add(-1)
		w.turn.count.Add(1)
	}
	var count int64
	for len(p) > 0 {
		if p[0] < utf8.RuneSelf {
			count++
			p = p[1:]
			continue
		}
		if !utf8.FullRune(p) {
			w.used = copy(w.tail[:], p)
			w.turn.partial.Add(1)
			break
		}
		_, size := utf8.DecodeRune(p)
		if size == 1 {
			w.turn.invalid.Store(true)
			break
		}
		count++
		p = p[size:]
	}
	w.turn.count.Add(count)
	return n, err
}

func doctorStderr(out io.Writer) io.Writer {
	if out == os.Stdout {
		return os.Stderr
	}
	if w, ok := out.(*countedOutput); ok && w.dst == os.Stdout {
		return &countedOutput{dst: os.Stderr, turn: w.turn}
	}
	return nil
}
