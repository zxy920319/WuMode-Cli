package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type diagnostics struct {
	Version     string `json:"codex_version"`
	Login       string `json:"codex_login"`
	Grant       string `json:"grant"`
	WuModeGrant string `json:"wumode_grant"`
}

func codexBinary() (string, error) {
	path, err := exec.LookPath("codex.exe")
	if err != nil || !filepath.IsAbs(path) {
		return "", errors.New("Codex executable unavailable")
	}
	return path, nil
}

func doctor(dir, native string, w io.Writer) error {
	info := diagnostics{Login: "unknown", Grant: "unconfigured"}
	if exe, err := codexBinary(); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if data, err := exec.CommandContext(ctx, exe, "--version").Output(); err == nil {
			info.Version = regexp.MustCompile(`\b[0-9]+\.[0-9]+\.[0-9]+\b`).FindString(string(data))
			var exit *exec.ExitError
			err = exec.CommandContext(ctx, exe, "login", "status").Run()
			if err == nil {
				info.Login = "authenticated"
			} else if errors.As(err, &exit) && exit.ExitCode() == 1 {
				info.Login = "login_required"
			}
		}
	}
	if dir != "" && native != "" {
		if p, err := threadProfile(dir, native); err == nil && p.Native == native && p.Token != "" {
			info.Grant = "unverified"
			if _, err := p.call("status", remote.Request{}); err == nil {
				info.Grant = "verified"
			}
		}
	}
	info.WuModeGrant = info.Grant
	return json.NewEncoder(w).Encode(info)
}

// Retain exact shipped revisions. A writable marker or a matching header
// alone is insufficient authority to replace user content.
const skillV1 = `---
name: witchup-remote
description: Use the Windows Witchup remote CLI for an explicitly requested Core v2 project task.
---

Run witchup status before working. Use the existing native session and protected
profile. Never print or request credentials. Read witchup context before claiming
a ticket. Confirm the scope, dependencies and workspace with the owner as needed.
`

const skillV2 = skillV1 + `
Pass one JSON object on stdin. For context provide ticket_id. For claim include
the same ticket_id plus snapshot_id and row_version from context and a fresh
request_id UUID. Claim only establishes assignment. Use start with updated
row_version, a new request_id and a nonempty workspace_report after checking
the workspace. Confirm the active execution before modifying files. Use report
with ticket_id, snapshot_id, execution_id, current row_version, summary and a
new request_id. Progress does not close work. Retry uncertain writes with the
original ID and payload. On conflict reread context. On revoked access stop.
`

const skillV3 = skillV2 + `
For project planning use overview and history. Use manage only with plan:write.
Read context again after claim and after a handoff or retarget. Use block for
an actual blocker and ack after reviewing changed requirements. Submit complete
with evidence keyed by acceptance ID. For repository work verify pushed commits
and a merged PR on the effective target, then include merges with pr, head,
result and contribution. Read context again to verify completion. Keep local
desktop tickets in their original system until the owner migrates them.
`

//go:embed SKILL.md
var skillCurrent string

var modified = errors.New("unmanaged or modified Skill preserved")

const skillFile = "SKILL.md"

// Compare only bundled revisions, allowing Windows checkout line endings.
func previousSkill(data []byte) bool {
	if bytes.Equal(data, []byte(skillV1)) || bytes.Equal(data, []byte(skillV2)) || bytes.Equal(data, []byte(skillV3)) {
		return true
	}
	switch fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))) {
	case "90a68dba3c065803b18ab003c5b32761052adcd9af87eae7ffbbb2c4829c48e0": // 7a784ba before compact preview guidance
		return true
	case "751fb96ade5dfc77aa28a32a2638f2e2904bab59f5ace12c2cd5bd4559298d73": // before compile-context handoff
		return true
	case "40062c48706137ee080079546bf30a8fbbdb83e50b717038f75c5884e636479c": // before read-only decision status
		return true
	case "f42c536dbd603fd41cdd21b579f1f6eba392a324f1926528ad861fbb49c8d325": // before per-action access feedback
		return true
	case "41aedcd2d12a0d3cd021864c96626e7b5b31c5f82b3ce343c08fe6bb92ffbeef": // bundled before business operations
		return true
	case "248f956c8803a1594dfb7a524ca7a5b2cf16582c9ac26a7774e1713f2e820ab2": // 36d301b bundled skill
		return true
	case "a5ebb75d161660eb23d11ec37f2e256d307fe9f45e83173dc84776017ff36fe1": // 2b29a50 bundled skill
		return true
	case "918197abea4344c2229b50dd4f5dfbb936d9587e29cb26364864e23fd1380160": // before business access discovery
		return true
	case "eb13cc573e3dce1ba355d5504d15cd89ae262e58aa079d3216a4616cb3fa9e42": // before wumode init onboarding
		return true
	case "1e33f2e3ab5c36f95233a425f39fa774eb7b3e9e84552194ec68a82ffc2e8b8c": // before ticket preparation lifecycle
		return true
	case "e14bbb2a2dc7b7fe3d06adcd279014e7f396a0d1e4d5d4596c70ee5944219050", // unified entry before split
		"b7bc6f83d6713840bcd0d5254c11ea72631f1e20715169fe6d142a88c56e2b48", // installed pre-continuation entry
		"31a9212100e5d6f363db2ecb663d9800c041bf458b05cdf2556389736ca25735", // before integrated Ideas editing guidance
		"c3d54bf84dfd9dec6e90d58649427057509f34d956f6c874bcc8803a6f00c39e", // before Space charter
		"484b0d16700e8b6a6dc02568841d87e1dde30fa74e4615c8f596c91a53527073",
		"c5d9fd1171f36a665a2fe8b8285dba9e2e27e680de0598689f7b2d1b37e07d13",
		"70d78b9f02f56435fc1643308d9f93d2c7ddac7f6a62cc8fb67d4b3946d9fcfa",
		"99ccd0ca25e2d3f876438e3c985cb9a9a76a5e3589144415e7b982bfd4c31243",
		"6add5bcf7124d4751bf78ea95a03f14aaee25e664cd29dd3e8c5811dfad78350",
		"dbd18debe8db3c63699ba91ffbf7127424b120217ebea106af93598ae3a8abe5",
		"c61aea7f5c3074c511e8f261b0985a8a6f8a567c7544537974299c3ce1d6ff57",
		"e62ef71172e95211cc7eb901d303d9f14b9b5382e16b68b02d11faf031100749", // Idea recovery
		"0c2b8d501a214e5a565480026b2e95f7a028b3caf7ca77bfec024acf5307c40b", // Idea Pocket
		"e36a2552c23382e90032986703354ef2e5458fad2ee64ab9b09b98a9b8e0f4df", // delivery approval
		"09f502abf249539f728109b986ae43a7616c5e413385499e22beb16413301d9a", // delivery ledger v1
		"93d2699fcb8a787ec08ca96b377f8a3996c9ad15e2a026f183fda6feca704a8a", // pre-discovery
		"fc9ed9cad2d61add9c2699ce714cc7bd3397aa512a0ba76ff8cc0c19d3b7cbed", // project discovery
		"d6ec31b80b0aba1cdfd36873a62308797403652b25fd0e3d4da65ffe475b1d0d", // pre-pagination
		"d4c5dada767b1f823b5e1ec095d241a4b76ab8fc640829f6ac944d7d448cebad", // pagination
		"1a3945d9c41f89d115b808105be74bc9b7ebd0330993e96fa98a4068f54d5d6a", // blocked continuation on the production baseline
		"ac0f8856aea0516a62da79bdab2dc14b6194c85a934e3c5be922c9320f62cefe", // blocked continuation on main
		"29d8bd810527c33027d348f0182c5ecb3a8ab317a2366210affa174b58ee5c49": // WuMode-Cli extract before rebrand
		return true
	}
	return false
}

func previousSkillFile(name, file string, data []byte) bool {
	if historicFile(name, file, data) {
		return true
	}
	if name == "wumode" && file == skillFile {
		return previousSkill(data)
	}
	if file == "guide.md" {
		if name == "wumode-memory" && fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))) == "a9088ce8768a281aa0b5a2600713b1c930c52e23cfdc0e3f4eab6c64be6284eb" {
			return true
		}
		beforeFeedback := map[string]string{
			"wumode-desktop": "854b78bdffe2546111d980b3ce548ac9a7e71043a540513cae321e8846f675e4",
			"wumode-ideas":   "3b000a18f45f8941e1964905cd6d08eaaaeee1f16f8214f13a0ba470d62ce849",
			"wumode-memory":  "298432964ea3f714d23bc77a23e065bc25e4d0d9a919e269b97ab1e1f0d2717a",
			"wumode-review":  "a1e1fa46aaf1a8d760b16bccfb47b69ad6e725ff86b25e1f52006547a7de2068",
			"wumode-tasks":   "ee8c2dd018c017386abe80029b021fbd311b2a23c81323816e39a2848d7dce20",
		}
		if beforeFeedback[name] == fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))) {
			return true
		}
		previousAccess := map[string]string{"wumode-desktop": "c153d715a570ca65e8835bee939adf5213eecc19a73f8af3630a9a279c4f1858", "wumode-ideas": "ae93c557ac430187f457aeca2530e36d9b785110724f849c378c28c1ebc89d90", "wumode-memory": "83bc97b81b40220a5427c97901e729b492b26baa7ad480f04a75bf3b01f10f8a", "wumode-review": "07a0822da1f6e24981a5bc340074398eb6539d9fa40a0f21109cdac818065719", "wumode-tasks": "6ef32ba6cc9b759851190f37c63c5f131bf941f034e65f3b63063ecec3c1659c"}
		if previousAccess[name] == fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))) {
			return true
		}
		prev := map[string]string{"wumode-memory": "edec5451cdf3cfd45c662113b11e3edc33ec7fbabe1380557143c97c17f69736", "wumode-review": "7465ef24e470e355f28c3506ba55c79f0db8269bf866a0863db63f55712684f6", "wumode-tasks": "c6d99b3997236bb13b894802858440313e265a9083771ebb6c01967b2b8426c9"}
		if prev[name] == fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))) {
			return true
		}
	}
	if name == "wumode-tasks" && file == "guide.md" {
		sum := fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))))
		return sum == "b0f630aeab5599f0d72b73d099c5cc086d289aed322dbf614da2e48bdb38e744" || // 7a784ba before compact preview guidance
			sum == "de1640de47feb920df62c30cc97bd259572f9d3197cc8b0ec5859d54ea2c2d9b" || // before compile-context handoff
			sum == "90a31dd987d66f4f2e67f5bad1141ecf342eed2dd745d983fb6e149b3ecf7dac" ||
			sum == "820ace4aab60510cf379f366b9a188b4508d073a93bdb1dcd3d6b4177c59a799"
	}
	return false
}

//go:embed skills
var modules embed.FS

func manageSkill(home, action string, w io.Writer) error {
	return manageSelection(home, action, "", w)
}

func skillFiles(name string) ([]string, error) {
	prefix := "skills/" + name
	var files []string
	err := fs.WalkDir(modules, prefix, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(path, prefix), "/")
		if rel == "" || strings.Contains(rel, "..") {
			return invalid
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(files, func(i, j int) bool {
		entry := func(file string) bool { return file == "guide.md" || file == skillFile }
		if entry(files[i]) != entry(files[j]) {
			return !entry(files[i])
		}
		if entry(files[i]) {
			return files[i] == "guide.md"
		}
		return files[i] < files[j]
	})
	return files, nil
}

func manageSelection(home, action, name string, w io.Writer) error {
	if name == "wumode-desktop" {
		name = "wumode-deck"
	}
	if action != "install" && action != "update" && action != "sync" && action != "list" {
		return invalid
	}
	// Keep standalone install/update compatible with the original single entry.
	if name == "" && (action == "install" || action == "update") {
		name = "wumode"
	}
	if action == "sync" || action == "update" {
		report, err := inspectSkills(home, name)
		if err != nil {
			return err
		}
		for _, f := range report.Files {
			if action == "update" && f.Path == name+"/"+skillFile && f.Status == "missing" {
				return modified
			}
			switch f.Status {
			case "custom", "incompatible", "damaged", "unsafe":
				return fmt.Errorf("%s: %w", f.Path, modified)
			}
		}
	}
	dirs, err := modules.ReadDir("skills")
	if err != nil {
		return err
	}
	found := false
	for _, dir := range dirs {
		if name != "" && name != dir.Name() {
			continue
		}
		found = true
		// Write references before exposing the entry point to a host.
		files, err := skillFiles(dir.Name())
		if err != nil {
			return err
		}
		for _, file := range files {
			data, err := modules.ReadFile("skills/" + dir.Name() + "/" + file)
			if err != nil {
				return err
			}
			method := action
			// A recognized installed entry may acquire new reference files.
			if method == "update" && file != skillFile {
				method = "sync"
			}
			if err = writeSkillFile(home, method, dir.Name(), file, string(data), w); err != nil {
				return fmt.Errorf("%s/%s: %w", dir.Name(), file, err)
			}
		}
	}
	if name != "" && name != "wumode" {
		if !found {
			return invalid
		}
		if name == "wumode-deck" && action == "sync" {
			return retireSkill(home, "wumode-desktop")
		}
		return nil
	}
	if err := writeSkillFile(home, action, "wumode", skillFile, skillCurrent, w); err != nil {
		return err
	}
	if action != "sync" || name != "" {
		return nil
	}
	for _, name := range []string{"wumode-desktop", "witchup", "witchup-tasks", "witchup-ideas", "witchup-review", "witchup-desktop", "witchup-memory", "witchup-remote", "witchup-codex"} {
		if err := retireSkill(home, name); err != nil {
			return fmt.Errorf("wumode installed; review preserved %s: %w", name, err)
		}
	}
	_, err = fmt.Fprintln(w, "wumode sync complete")
	return err
}

// Retire known originals only after the new entry point is in place.
func retireSkill(home, name string) error {
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, part := range []string{".agents", "skills", name} {
		info, err := root.Lstat(part)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return modified
		}
		child, err := root.OpenRoot(part)
		if err != nil {
			return err
		}
		defer child.Close()
		root = child
	}
	info, err := root.Lstat(skillFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
		return modified
	}
	data, err := root.ReadFile(skillFile)
	if err != nil {
		return err
	}
	if name == "wumode-desktop" {
		if !historicFile(name, skillFile, data) {
			return modified
		}
	} else if name == "witchup-codex" {
		// Exact desktop build. Locally generated variants require review.
		if fmt.Sprintf("%x", sha256.Sum256(data)) != "8ed4872a1d7c83fb5cae5a19b9e6e7fca07a5ee9bbbbb765cede2b929f7435d0" {
			return modified
		}
	} else if string(data) != skillV1 && string(data) != skillV2 && string(data) != skillV3 {
		return modified
	}
	backup := "previous-" + uuid.NewString() + ".bak"
	if err = root.Rename(skillFile, backup); err != nil {
		return err
	}
	saved, err := root.ReadFile(backup)
	if err != nil || !bytes.Equal(saved, data) {
		return modified
	}
	return nil
}

func skillFileParts(file string) ([]string, error) {
	if file == "" || strings.Contains(file, `\`) || strings.HasPrefix(file, "/") {
		return nil, invalid
	}
	parts := strings.Split(file, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, invalid
		}
	}
	return parts, nil
}

func writeSkillFile(home, action, name, file, content string, w io.Writer) error {
	if action == "list" {
		status, err := skillStatus(home, name, file, content)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%s/%s %x %s\n", name, file, sha256.Sum256([]byte(content)), status)
		return err
	}
	if !filepath.IsAbs(home) || (action != "install" && action != "update" && action != "sync") {
		return invalid
	}
	parts, err := skillFileParts(file)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	roots := []*os.Root{root}
	defer func() {
		for _, item := range roots {
			_ = item.Close()
		}
	}()
	dirs := append([]string{".agents", "skills", name}, parts[:len(parts)-1]...)
	leaf := parts[len(parts)-1]
	for _, component := range dirs {
		if action != "update" {
			if err := root.Mkdir(component, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
		}
		info, err := root.Lstat(component)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return modified
		}
		child, err := root.OpenRoot(component)
		if err != nil {
			return err
		}
		roots = append(roots, child)
		root = child
	}
	// Stage complete bytes before retiring a known revision. A crash before
	// publication leaves either the old entry or a recoverable missing file.
	staged := ".skill-" + uuid.NewString() + ".tmp"
	f, err := root.OpenFile(staged, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(staged)
	_, writeErr := io.WriteString(f, content)
	if err = f.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	// Verify exclusive linking works here before moving an existing file.
	probe:=staged+".check"
	if err=root.Link(staged,probe);err!=nil{return err}
	if err=root.Remove(probe);err!=nil{return err}
	existing, err := root.Lstat(leaf)
	backup := ""
	if err == nil {
		if !existing.Mode().IsRegular() || existing.Size() > 1<<20 {
			return modified
		}
		data, err := root.ReadFile(leaf)
		if err != nil {
			return err
		}
		if sameSkill(data, content) {
			_, err = fmt.Fprintln(w, "already current")
			return err
		}
		if action == "install" || !previousSkillFile(name, file, data) {
			return modified
		}
		// Move aside before exclusive creation. A concurrent editor's changes
		// stay in the backup even if the second comparison fails.
		backup = "previous-" + uuid.NewString() + ".bak"
		if err = root.Rename(leaf, backup); err != nil {
			return err
		}
		old, err := root.ReadFile(backup)
		if err != nil || !bytes.Equal(old, data) {
			return fmt.Errorf("changed during update, preserved in %s", backup)
		}
		fmt.Fprintln(w, "previous revision saved in", backup)
	} else if !errors.Is(err, os.ErrNotExist) || action == "update" {
		return modified
	}
	if err = root.Link(staged, leaf); err != nil {
		if backup != "" {
			_ = root.Link(backup, leaf)
		}
		return err
	}
	data, err := root.ReadFile(leaf)
	if err != nil || !bytes.Equal(data, []byte(content)) {
		return modified
	}
	_, err = fmt.Fprintln(w, "installed", name, file)
	return err
}

// Inventory never creates directories or follows links outside the skill tree.
func skillStatus(home, name, file, content string) (string, error) {
	status, _, err := inspectFile(home, name, file, content)
	switch status {
	case "custom", "unsafe", "incompatible", "damaged":
		status = "protected"
	case "previous":
		status = "updatable"
	}
	return status, err
}

func inspectFile(home, name, file, content string) (string, string, error) {
	parts, err := skillFileParts(file)
	if err != nil {
		return "", "", err
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return "", "", err
	}
	roots := []*os.Root{root}
	defer func() {
		for _, item := range roots {
			_ = item.Close()
		}
	}()
	segments := append([]string{".agents", "skills", name}, parts...)
	for i, part := range segments {
		info, err := root.Lstat(part)
		if errors.Is(err, os.ErrNotExist) {
			return "missing", "", nil
		}
		if err != nil {
			return "", "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "unsafe", "", nil
		}
		if i == len(segments)-1 {
			if !info.Mode().IsRegular() || info.Size() > 1<<20 {
				return "unsafe", "", nil
			}
			data, err := root.ReadFile(part)
			if err != nil {
				return "", "", err
			}
			return classifySkill(name, file, data, content), skillDigest(data), nil
		}
		if !info.IsDir() {
			return "unsafe", "", nil
		}
		child, err := root.OpenRoot(part)
		if err != nil {
			return "", "", err
		}
		roots = append(roots, child)
		root = child
	}
	return "", "", invalid
}
