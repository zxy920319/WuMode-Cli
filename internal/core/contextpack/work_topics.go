package contextpack

import (
	"regexp"
	"strings"
)

// Only whole, reviewed passages are optional. A rule book is keyed by its
// exact verified bytes, never by title, ticket number or a keyword in prose.
// Ranges are inclusive, one-based Markdown lines. Unlisted lines stay.
// No project text, IDs, user data or summaries are stored in the catalogue.
type workTopic uint16

const (
	memoryWork workTopic = 1 << iota
	rollout
	retrospective
	planning
	milestone
	metering
	measurement
	systemTest
	metadata            // provenance already supplied by the compiler
	allTopics workTopic = ^workTopic(0)
)

type passage struct {
	first, last int
	on          workTopic
}
type ruleBook struct {
	kind, source, revision string
	optional               []passage
}

var reviewedBooks = map[string]ruleBook{
	// Shared entry: routing already verified, retain human acceptance boundaries.
	"e1eeb37d0fddf1c32d051392cdf5d6e51a4f49d7c7c4683a17a9543835aeac39": {
		"charter", "hub", "8", []passage{{1, 7, memoryWork}}},
	// Shared charter: keep the complete P01–P14, including device and consent rules.
	"a30f862a688873941b4fa73ef1446c930128465de82adb62b96c6e147ebf3f79": {
		"charter", "memory", "", []passage{{1, 21, metadata}, {23, 30, planning | retrospective}, {48, 50, memoryWork}, {52, 54, rollout}, {56, 60, retrospective}}},
	// Execution instructions: intake, legacy milestones and retrospective only.
	"152f04c9e3e67c29020aad9ab1e8d179177a27b7dd562b875228d726634e1885": {
		"instruction", "hub", "8", []passage{{9, 9, planning}, {28, 28, milestone | retrospective | rollout}}},
	// Compiler specification: the response footer and delivery requirements
	// remain universal. Only the implementation/test procedures vary.
	"4681910d604b0a4c620f609e834866baadd73e03b071d5e4d184d40b535d7dd7": {
		"spec", "hub", "3", []passage{{27, 27, metering}, {29, 31, measurement}, {33, 35, systemTest}}},
}

var topicSignals = []struct {
	topic   workTopic
	pattern *regexp.Regexp
}{
	{memoryWork, regexp.MustCompile(`(?i)memory|知识库|记忆|经验|共享宪章|树莓派|资料维护|项目登记|索引同步|space 登记`)},
	{rollout, regexp.MustCompile(`(?i)deploy|rollout|go.live|production|release|rollback|上线|部署|投产|生产环境|切流|切换版本|回滚|发版|发布包|灰度|重启服务|推送到生产|切换服务`)},
	{retrospective, regexp.MustCompile(`(?i)retro|postmortem|closeout|复盘|长期目标|长期产品|收尾|收口|阶段总结|总结报告`)},
	{planning, regexp.MustCompile(`(?i)brainstorm|planning|roadmap|proposal|产品|愿景|架构|设计|规划|立项|拆票|拆工单|建票|待办|头脑风暴|需求分析|拟定|起草|撰写|评审`)},
	{milestone, regexp.MustCompile(`(?i)\bm[0-7]\b|core[ -]?v?2|milestone|双写|里程碑|生产切换|基线迁移`)},
	{metering, regexp.MustCompile(`(?i)meter|telemetry|usage|计量|投递|末行|字符数|文本量|用量|码点`)},
	{measurement, regexp.MustCompile(`(?i)benchmark|baseline|tiktoken|token|o200k|对照|量化|基准|分词|实测|降幅`)},
	{systemTest, regexp.MustCompile(`(?i)e2e|end.to.end|regression|回归|端到端|全流程|总验收|集成测试|矩阵|系统测试`)},
}

// Positive signals can only add topics. A general task needs an explicit
// engineering or documentation signal of its own. Ancestors cannot make
// an ambiguous leaf eligible for pruning.
var routineTask = regexp.MustCompile(`(?i)\b(cli|api|pwa|ui|sdk|docs?|fix|test|implement|refactor|client|bug)\b|修复|开发|代码|实现|文档|测试|前端|后端|组件|接口|编译|模块|重构|脚本|命令行`)
var requireAll = regexp.MustCompile(`(?i)全部规则|完整规则|完整宪章|所有规则|规则冲突|例外条款|另有规定|full rules|all policies|policy conflict`)
var directive = regexp.MustCompile(`(?i)例外|除非|必须|须|应当|要求|务必|禁止|不得|仅限|所有子|每张|每个|逐票|本票|仍需|需要|方可|前提|务须|更正|改为|\b(must|shall|unless|except|require[ds]?|only|before|every|all)\b`)

func (in *Input) RequireFullWorkRules() { in.workTopics = allTopics }

// Structured types and tags can add safeguards, never authorize pruning.
// Retain only the resulting flags. Raw labels stay out of the envelope.
func (in *Input) IncludeWorkTopics(labels ...string) {
	for _, s := range labels {
		if requireAll.MatchString(s) {
			in.workTopics = allTopics
			return
		}
		for _, signal := range topicSignals {
			if signal.pattern.MatchString(s) {
				in.workTopics |= signal.topic
			}
		}
	}
}

func taskTopics(blocks []Block) workTopic {
	var topics workTopic
	known := false
	for _, b := range blocks {
		local := b.Authority == "requirement" && !strings.HasPrefix(b.ID, "ancestor/")
		ancestor := strings.HasPrefix(b.ID, "ancestor/")
		switch {
		case reusableRule(b):
			if _, ok := bookFor(b); ok {
				continue
			}
			// Unknown policies are returned verbatim. Account for topics they
			// introduce without letting a policy establish the leaf's type.
		case b.Kind == "out_of_scope":
			// Negative scope is always displayed. A plain exclusion does not
			// commission the work, but a conditional exception needs review.
			if conditionalScope.MatchString(b.Text) {
				return allTopics
			}
			continue
		case b.Authority == "policy", b.Kind == "idea", b.Kind == "progress":
			// Late decisions and corrections may add applicable constraints.
		case b.Kind == "dependency":
			if !directive.MatchString(b.Text) {
				continue
			}
		case !local && !ancestor:
			// Diagnostics such as unknown=deployment are not task requests.
			continue
		}
		if requireAll.MatchString(b.Text) {
			return allTopics
		}
		if local && routineTask.MatchString(b.Text) {
			known = true
		}
		// Keep every ancestor verbatim. Its broader goals do not assign
		// sibling work to this leaf. Never ignore operational safeguards.
		// Check the clause containing a topic. For example, a parent's
		// "measure adoption; do not claim success" is not a request for
		// the leaf to implement the measurement subsystem.
		clauses := []string{b.Text}
		if ancestor {
			clauses = strings.FieldsFunc(b.Text, func(r rune) bool { return strings.ContainsRune("。;；\n", r) })
		}
		for _, clause := range clauses {
			broad := ancestor && !directive.MatchString(clause)
			for _, signal := range topicSignals {
				if broad && signal.topic&(rollout|memoryWork|milestone) == 0 {
					continue
				}
				if signal.pattern.MatchString(clause) {
					topics |= signal.topic
					if local {
						known = true
					}
				}
			}
		}
	}
	if !known {
		return allTopics
	}
	return topics
}

var conditionalScope = regexp.MustCompile(`(?i)但|除非|例外|仍须|仍需|另行|改为|若|条件|except|unless|however|\bif\b|\bbut\b`)

func bookFor(b Block) (ruleBook, bool) {
	if !reusableRule(b) {
		return ruleBook{}, false
	}
	book, ok := reviewedBooks[fingerprint(b.Text)]
	ref := b.Refs[0]
	if !ok || book.kind != b.Kind || book.source != ref.Source || book.revision != "" && book.revision != ref.Version {
		return ruleBook{}, false
	}
	return book, true
}

// Split only where tickets have different audiences. This keeps the common
// text shared even when a batch mixes unrelated types of work.
func (book ruleBook) project(b Block, topics workTopic, batch []workTopic) []Block {
	lines := strings.Split(b.Text, "\n")
	var out []Block
	var kept []string
	var audience uint64
	flush := func() {
		if text := strings.TrimSpace(strings.Join(kept, "\n")); text != "" {
			part := b
			part.Text = text
			out = append(out, part)
		}
		kept = nil
	}
	pos := 0
	for n, line := range lines {
		if pos < len(book.optional) && n+1 > book.optional[pos].last {
			pos++
		}
		var need workTopic
		if pos < len(book.optional) && n+1 >= book.optional[pos].first {
			need = book.optional[pos].on
		}
		var visible uint64
		for i, t := range batch {
			if need == 0 || t&need != 0 {
				visible |= 1 << i
			}
		}
		if visible == 0 {
			continue
		}
		if visible != audience {
			flush()
			audience = visible
		}
		if need == 0 || topics&need != 0 {
			kept = append(kept, line)
		}
	}
	flush()
	if len(out) == 0 {
		return []Block{b}
	}
	return out
}
