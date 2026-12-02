// Package runner runs ansible-playbook, streams its output line by line and
// turns the default callback's text output into structured events.
package runner

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// Status of a task, ordered so a higher value wins when results are merged
// (several hosts or loop items reporting on the same task).
type Status int

const (
	Pending Status = iota
	Running
	Skipped
	OK
	Changed
	Failed
)

func (s Status) String() string {
	return [...]string{"pending", "running", "skipped", "ok", "changed", "failed"}[s]
}

type Kind int

const (
	KindPlay   Kind = iota // PLAY [name]
	KindTask               // TASK [role : name] or RUNNING HANDLER [...]
	KindResult             // ok: / changed: / skipping: / fatal: / failed: / unreachable:
	KindMsg                // "msg" printed inside a multi-line result (debug tasks)
	KindRecap              // one host line of PLAY RECAP
)

type Event struct {
	Kind    Kind
	Name    string // play or task name
	Role    string // role part of "role : task"
	Handler bool
	Host    string
	Item    string // loop item, if any
	Status  Status
	Msg     string
	Recap   Recap
}

// Recap is one host's line from PLAY RECAP.
type Recap struct {
	Host                                                        string
	OK, Changed, Unreachable, Failed, Skipped, Rescued, Ignored int
}

var (
	reHeader = regexp.MustCompile(`^(PLAY|TASK|RUNNING HANDLER) \[(.*)\]\s*\**\s*$`)
	reRecap  = regexp.MustCompile(`^PLAY RECAP\b`)
	reResult = regexp.MustCompile(`^(ok|changed|skipping|fatal|failed|unreachable): \[([^\]]*)\](.*)$`)
	reItem   = regexp.MustCompile(`\(item=(.*?)\)`)
	reHost   = regexp.MustCompile(`^(\S+)\s+:\s+(ok=\d+.*)$`)
	reKV     = regexp.MustCompile(`(\w+)=(\d+)`)
	reMsg    = regexp.MustCompile(`^\s+"msg": (".*"),?$`)
)

var resultStatus = map[string]Status{
	"ok": OK, "changed": Changed, "skipping": Skipped,
	"fatal": Failed, "failed": Failed, "unreachable": Failed,
}

// Parser is fed ansible-playbook output (default callback, no colour) one
// line at a time. It keeps a little state for multi-line blocks.
type Parser struct {
	inRecap bool
	inBlock bool // inside a multi-line "=> {" result body
}

func (p *Parser) Parse(line string) []Event {
	if p.inBlock {
		if line == "}" {
			p.inBlock = false
			return nil
		}
		if m := reMsg.FindStringSubmatch(line); m != nil {
			var s string
			if json.Unmarshal([]byte(m[1]), &s) == nil {
				return []Event{{Kind: KindMsg, Msg: s}}
			}
		}
		return nil
	}

	if m := reHeader.FindStringSubmatch(line); m != nil {
		p.inRecap = false
		if m[1] == "PLAY" {
			return []Event{{Kind: KindPlay, Name: m[2]}}
		}
		e := Event{Kind: KindTask, Name: m[2], Handler: m[1] == "RUNNING HANDLER"}
		if role, name, ok := strings.Cut(m[2], " : "); ok {
			e.Role, e.Name = role, name
		}
		return []Event{e}
	}

	if reRecap.MatchString(line) {
		p.inRecap = true
		return nil
	}
	if p.inRecap {
		if m := reHost.FindStringSubmatch(line); m != nil {
			return []Event{{Kind: KindRecap, Host: m[1], Recap: parseRecap(m[1], m[2])}}
		}
		return nil
	}

	if m := reResult.FindStringSubmatch(line); m != nil {
		e := Event{Kind: KindResult, Status: resultStatus[m[1]], Host: m[2]}
		rest := m[3]
		if im := reItem.FindStringSubmatch(rest); im != nil {
			e.Item = im[1]
		}
		if i := strings.Index(rest, "=> {"); i >= 0 {
			body := strings.TrimSpace(rest[i+3:])
			if body == "{" {
				p.inBlock = true
			} else {
				e.Msg = resultMsg(body)
			}
		}
		return []Event{e}
	}
	return nil
}

func parseRecap(host, kv string) Recap {
	r := Recap{Host: host}
	for _, m := range reKV.FindAllStringSubmatch(kv, -1) {
		n, _ := strconv.Atoi(m[2])
		switch m[1] {
		case "ok":
			r.OK = n
		case "changed":
			r.Changed = n
		case "unreachable":
			r.Unreachable = n
		case "failed":
			r.Failed = n
		case "skipped":
			r.Skipped = n
		case "rescued":
			r.Rescued = n
		case "ignored":
			r.Ignored = n
		}
	}
	return r
}

// resultMsg pulls a human message out of a one-line JSON result body.
func resultMsg(body string) string {
	var v map[string]any
	if json.Unmarshal([]byte(body), &v) != nil {
		return body
	}
	for _, k := range []string{"msg", "stderr", "module_stderr"} {
		if s, ok := v[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
