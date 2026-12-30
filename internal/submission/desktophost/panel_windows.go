package desktophost

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/zxy920319/WuMode-Cli/internal/submission"
	"golang.org/x/sys/windows"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

var watchMu sync.Mutex
var deckPID uint32

var u = windows.NewLazySystemDLL("user32.dll")
var rectFn = u.NewProc("GetWindowRect")
var cursorFn = u.NewProc("GetCursorPos")
var iconicFn = u.NewProc("IsIconic")
var dpiFn = u.NewProc("SetProcessDpiAwarenessContext")

type frame struct {
	Seq                             uint64
	Visible, Mark                   bool
	X, Y, W, H, DPR, ClickX, ClickY float64
}

func foreground(f *frame) submission.Window {
	return windowAt(windows.GetForegroundWindow(), f)
}
func windowAt(h windows.HWND, f *frame) submission.Window {
	var zero submission.Window
	var pid uint32
	if _, e := windows.GetWindowThreadProcessId(h, &pid); e != nil || pid == 0 {
		return zero
	}
	path, born := image(pid)
	path = strings.ToLower(path)
	if filepath.Base(path) != "chatgpt.exe" || !strings.HasSuffix(path, `__2p2nqsd0c76g0\app\chatgpt.exe`) || !strings.Contains(path, `\windowsapps\openai.codex_`) {
		return zero
	}
	if v, _, _ := iconicFn.Call(uintptr(h)); v != 0 {
		return zero
	}
	if f != nil {
		var r [4]int32
		if ok, _, _ := rectFn.Call(uintptr(h), uintptr(unsafe.Pointer(&r[0]))); ok == 0 {
			return zero
		}
		if f.DPR < 0.5 || f.DPR > 5 || math.Abs(float64(r[2]-r[0])-f.W*f.DPR) > 8 || math.Abs(float64(r[3]-r[1])-f.H*f.DPR) > 8 {
			return zero
		}
		if f.Mark {
			var pt [2]int32
			if ok, _, _ := cursorFn.Call(uintptr(unsafe.Pointer(&pt[0]))); ok == 0 {
				return zero
			}
			if math.Abs(float64(pt[0]-r[0])-(f.ClickX-f.X)*f.DPR) > 50 || math.Abs(float64(pt[1]-r[1])-(f.ClickY-f.Y)*f.DPR) > 50 {
				return zero
			}
		}
	}
	if h != windows.GetForegroundWindow() {
		return zero
	}
	return submission.Window{Handle: uintptr(h), Process: pid, Born: born}
}
func token() string { var b [24]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

// Observe the owner and the Codex window in one serialized sample. A pair
// of independent foreground reads can otherwise mix Deck and Codex during
// Alt+W. Never publish from this path. During a transient null HWND wait at
// most one frame for a stable sample. No last-known window is substituted.
func owner(f *frame) (submission.Window, bool) {
	for attempt := 0; attempt < 6; attempt++ {
		h := windows.GetForegroundWindow()
		if h != 0 {
			var pid uint32
			if _, err := windows.GetWindowThreadProcessId(h, &pid); err != nil || pid == 0 {
				break
			}
			if deck && pid == deckPID && h == windows.GetForegroundWindow() {
				return submission.Window{}, true
			}
			w := windowAt(h, f)
			if h == windows.GetForegroundWindow() {
				if w.Handle != uintptr(h) {
					break
				}
				return w, false
			}
			// Only a transfer to/from the known parent can be retried.
			if !deck {
				break
			}
			if pid != deckPID {
				// A failed geometry or identity check must remain a rejection.
				var next uint32
				if _, err := windows.GetWindowThreadProcessId(windows.GetForegroundWindow(), &next); err != nil || next != deckPID {
					break
				}
			}
		}
		time.Sleep(3 * time.Millisecond)
	}
	return submission.Window{}, false
}

func observe(panel *submission.Panel) (submission.Window, submission.Binding) {
	watchMu.Lock()
	defer watchMu.Unlock()
	w, parent := owner(nil)
	if parent {
		panel.Suspend(0, time.Now())
		return w, submission.Binding{}
	}
	b, _ := panel.Check(w, time.Now())
	return w, b
}

func servePanel(panel *submission.Panel) error {
	if deck {
		deckPID = uint32(os.Getppid())
	}
	dpiFn.Call(^uintptr(3))
	sock, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return e
	}
	origin := "http://" + sock.Addr().String()
	route := "/" + token()
	proof := "/" + token()
	var issued, armed atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		if r.Host != sock.Addr().String() {
			w.WriteHeader(403)
			return
		}
		if r.Method == "GET" && r.URL.Path == route && issued.CompareAndSwap(false, true) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, strings.Replace(panelHTML, "ENDPOINT", proof, 1))
			diagnostic("page issued")
			return
		}
		if r.Method != "POST" || r.URL.Path != proof || r.Header.Get("Origin") != origin {
			w.WriteHeader(403)
			return
		}
		var f frame
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&f) != nil {
			w.WriteHeader(400)
			return
		}
		watchMu.Lock()
		host, parent := owner(&f)
		ok := false
		if f.Visible && !f.Mark && parent {
			panel.Suspend(f.Seq, time.Now())
		} else {
			ok = panel.Pulse(f.Seq, host, f.Visible, f.Mark, time.Now())
		}
		watchMu.Unlock()
		if old := armed.Swap(ok); !deck && (old != ok || f.Mark) {
			fmt.Printf("active=%t visible=%t marked=%t window_checked=%t\n", ok, f.Visible, f.Mark, host.Handle != 0)
		}
		fmt.Fprint(w, ok)
	})
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second}
	go func() { _ = srv.Serve(sock); panel.Revoke() }()
	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			if !deck && armed.Load() {
				if _, b := observe(panel); b.TargetRef == "" && armed.Swap(false) {
					diagnostic("active=false native_or_frame_lost")
				}
			}
		}
	}()
	if deck {
		emit(map[string]string{"type": "panel", "url": origin + route})
	} else {
		fmt.Println(origin + route)
	}
	return nil
}

const panelHTML = `<!doctype html><meta charset="utf-8"><title>Waza · 会话绑定</title>
<style>html{color-scheme:light dark;font:15px/1.65 'Microsoft YaHei UI',sans-serif}body{max-width:420px;margin:12vh auto;padding:24px}small{font:600 12px monospace;letter-spacing:1px;color:#0b9886}h1{font-size:23px}p{opacity:.76}button{background:#087667;padding:10px 24px;color:white;border:0;border-radius:8px;cursor:pointer;font:inherit}strong{display:block;margin:20px auto}</style>
<small>WAZA · CODEX</small><h1>当前对话</h1>
<p>切换对话、隐藏页面或切到其他应用后，请重新绑定。只有绑定期间才核对当前会话的本机提交。</p>
<strong id="status">尚未绑定</strong><button id="bind">绑定此窗口</button>
<script>
const statusLabel=document.getElementById("status"),button=document.getElementById("bind");
let seq=0,applied=0,busy=false,last=0,closed=false;
async function send(e=null,hide=false){
 if(closed)return;
 const n=++seq; const visible=!document.hidden&&!hide;
 if(!visible)statusLabel.textContent='已解除绑定';
 busy=true;
 try{
 const r=await fetch("ENDPOINT",{method:'POST',credentials:'omit',cache:'no-store',keepalive:true,body:JSON.stringify({seq:n,visible,mark:!!e,x:screenX,y:screenY,w:outerWidth,h:outerHeight,dpr:devicePixelRatio,clickX:e?.screenX||0,clickY:e?.screenY||0})});
 if(!r.ok)throw 0;
 const ok=await r.json();
 if(n>applied){applied=n;statusLabel.textContent=ok?'已绑定 · 仅限当前对话':'尚未绑定';}
 }catch{closed=true;statusLabel.textContent='连接已结束，可以关闭此页。';button.disabled=true}finally{busy=false}
}
button.onclick=e=>{if(e.isTrusted&&document.hasFocus())send(e)};
document.onvisibilitychange=()=>send(null,true);
window.onpagehide=()=>send(null,true);
function loop(t){if(!busy&&!document.hidden&&!closed&&t-last>55){last=t;send()}if(!closed)requestAnimationFrame(loop)}
requestAnimationFrame(loop)
</script>`
