package tracker

import (
	"strings"
	"testing"
)

// changed is the built-in flow with each old text, which has to be there once, replaced.
func changed(t *testing.T, oldnew ...string) []byte {
	t.Helper()
	s := string(defaultFlow)
	for i := 0; i < len(oldnew); i += 2 {
		if strings.Count(s, oldnew[i]) != 1 {
			t.Fatalf("%q is in the flow %d times", oldnew[i], strings.Count(s, oldnew[i]))
		}
		s = strings.Replace(s, oldnew[i], oldnew[i+1], 1)
	}
	return []byte(s)
}

const (
	needInfo = `{"key": "need_info", "name": "待補充", "category": "todo", "turn": "reporter"},`
	ask      = `{"key": "ask", "name": "請回報者補充", "from": ["triage"], "to": "need_info", "who": ["qa", "manager"], "needs": ["note"]},`
	supply   = `{"key": "supply", "name": "補充完成", "from": ["need_info"], "to": "triage", "who": ["reporter", "manager"], "needs": ["note"]},`
	fixing   = `{"key": "fixing", "name": "修正中", "category": "doing", "turn": "assignee"},`
	passBug  = `{"key": "pass", "name": "通過", "from": ["verify"], "to": "done", "who": ["reviewer"], "needs": []},`
	reopen   = `"from": ["done", "dropped"], "to": "returned"`
	improved = `{"name": "改善需求", "sameAs": "task"}`
	retired  = `{"key": "need_info", "name": "待補充", "category": "todo", "turn": "reporter", "retired": true},`
)

// Every way a flow file can be wrong is refused, and the message says what
// and where, with the rule when there is one.
func TestFlowFileRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		change []string
		says   []string
	}{
		// Rule 17: no way around the review.
		"done without a review": {[]string{`"from": ["ready", "fixing", "failed"], "to": "verify", "who": ["assignee", "manager"]`,
			`"from": ["ready", "fixing", "failed"], "to": "done", "who": ["reviewer"]`}, []string{"bug", "submit", `from "ready" to "done"`, "rule 17"}},
		"done from review and elsewhere": {[]string{passBug, strings.Replace(passBug, `["verify"]`, `["verify", "fixing"]`, 1)}, []string{"pass", `"fixing"`, "rule 17"}},
		"done from another closed state": {[]string{`"from": ["invalid"], "to": "triage", "who": ["reporter", "qa", "manager"]`,
			`"from": ["invalid"], "to": "done", "who": ["reviewer"]`}, []string{"recheck", `"invalid"`, "rule 17"}},
		"the assignee passes":           {[]string{passBug, strings.Replace(passBug, `["reviewer"]`, `["assignee"]`, 1)}, []string{"pass", "reviewer alone", "rule 17"}},
		"managers pass, too":            {[]string{passBug, strings.Replace(passBug, `["reviewer"]`, `["reviewer", "manager"]`, 1)}, []string{"pass", "reviewer alone", "rule 17"}},
		"it starts done":                {[]string{`"initial": "todo"`, `"initial": "done"`}, []string{"task", "initial", "rule 17"}},
		"it starts done for some":       {[]string{`{"state": "ready"`, `{"state": "done"`}, []string{"initialByRole qa", `"done"`, "rule 17"}},
		"it starts dropped":             {[]string{`"initial": "todo"`, `"initial": "dropped"`}, []string{"initial", "closed"}},
		"done is not called an outcome": {[]string{`"name": "已完成", "category": "closed", "outcome": "done"`, `"name": "已完成", "category": "closed"`}, []string{`"done"`, "outcome"}},

		// Rule 18: names, paths, turns.
		"two states with one key":   {[]string{`"key": "failed"`, `"key": "fixing"`}, []string{"two states", `"fixing"`, "rule 18"}},
		"two states with one name":  {[]string{`"name": "複驗未過"`, `"name": "修正中"`}, []string{"two states", "修正中", "rule 18"}},
		"two actions with one key":  {[]string{`"key": "recheck"`, `"key": "reopen"`}, []string{"two actions", `"reopen"`, "rule 18"}},
		"two actions with one name": {[]string{`"name": "重新認證"`, `"name": "重開"`}, []string{"two actions", "重開", "rule 18"}},
		"two kinds with one name":   {[]string{`"name": "改善需求"`, `"name": "Bug"`}, []string{"improvement", `"Bug"`, "rule 18"}},
		"a state without a name":    {[]string{`"name": "待補充"`, `"name": " "`}, []string{`"need_info"`, "no name"}},
		"a key for no URL":          {[]string{`"key": "recheck"`, `"key": "Re check"`}, []string{`"Re check"`, "key"}},
		"never reached":             {[]string{ask, ""}, []string{"bug", `"need_info"`, "never be reached", "rule 18"}},
		"reached only from itself":  {[]string{ask, strings.Replace(ask, `["triage"]`, `["need_info"]`, 1)}, []string{`"need_info"`, "never be reached"}},
		"a dead end":                {[]string{supply, ""}, []string{"bug", `"need_info"`, "dead end", "rule 18"}},
		"a circle without an end": {[]string{
			`"to": "need_info", "who": ["qa", "manager"], "needs": ["note"]},`, `"to": "need_info", "who": ["qa", "manager"], "needs": ["note"]},
			 {"key": "wait", "name": "等", "from": ["need_info"], "to": "waiting", "who": ["reporter"]},
			 {"key": "on", "name": "再等", "from": ["waiting"], "to": "need_info", "who": ["reporter"]},`,
			supply, "", needInfo, needInfo + `{"key": "waiting", "name": "等待", "category": "todo", "turn": "reporter"},`}, []string{`"need_info"`, "dead end"}},
		"nobody for a reporter who left": {[]string{`"who": ["reporter", "manager"]`, `"who": ["reporter"]`}, []string{`"need_info"`, "no reporter", "rule 18"}},
		"no way on for the managers alone": {[]string{supply, `{"key": "supply", "name": "補充完成", "from": ["need_info"], "to": "triage", "who": ["reporter"], "needs": ["note"]},
			 {"key": "nudge", "name": "催一下", "from": ["need_info"], "to": "need_info", "who": ["manager"], "needs": ["note"]},`}, []string{`"need_info"`, "no reporter", "only managers", "rule 18"}},
		"managers go round in circles": {[]string{supply, `{"key": "supply", "name": "補充完成", "from": ["need_info"], "to": "triage", "who": ["reporter"], "needs": ["note"]},
			 {"key": "wait", "name": "等", "from": ["need_info"], "to": "waiting", "who": ["reporter", "manager"]},
			 {"key": "on", "name": "再等", "from": ["waiting"], "to": "need_info", "who": ["reporter", "manager"]},`,
			needInfo, needInfo + `{"key": "waiting", "name": "等待", "category": "todo", "turn": "reporter"},`}, []string{"only managers", "rule 18"}},
		"no manager for bugs without QA": {[]string{
			`"to": "ready", "who": ["qa", "manager"]`, `"to": "ready", "who": ["qa", "pm"]`, `"to": "need_info", "who": ["qa", "manager"]`, `"to": "need_info", "who": ["qa", "pm"]`,
			`"to": "invalid", "who": ["qa", "manager"]`, `"to": "invalid", "who": ["qa", "admin"]`}, []string{`"triage"`, "no qa", "only managers", "rule 18"}},
		"the assignee's turn in a review": {[]string{
			`{"key": "review", "name": "待驗收", "category": "review", "turn": "reviewer"},`,
			`{"key": "review", "name": "待驗收", "category": "review", "turn": "reviewer"},
			 {"key": "demo", "name": "待展示", "category": "review", "turn": "assignee"},`,
			`{"key": "drop", "name": "不做了"`,
			`{"key": "plan", "name": "約展示", "from": ["doing"], "to": "demo", "who": ["assignee"]},
			 {"key": "shown", "name": "展示完", "from": ["demo"], "to": "review", "who": ["assignee"], "needs": ["reviewer"]},
			 {"key": "drop", "name": "不做了"`}, []string{`"demo"`, "no assignee", "only managers", "rule 18"}},
		"only a circle on one's turn": {[]string{supply, `{"key": "supply", "name": "補充完成", "from": ["need_info"], "to": "triage", "who": ["manager"], "needs": ["note"]},
			 {"key": "nudge", "name": "催一下", "from": ["need_info"], "to": "need_info", "who": ["reporter"], "needs": ["note"]},`}, []string{`"need_info"`, "reporter", "no action that leads out", "rule 18"}},
		"nothing to do on one's turn": {[]string{`"to": "triage", "who": ["reporter", "manager"]`, `"to": "triage", "who": ["manager"]`}, []string{`"need_info"`, "reporter", "no action", "rule 18"}},
		"QA has nothing to do": {[]string{
			`"to": "ready", "who": ["qa", "manager"]`, `"to": "ready", "who": ["manager"]`, `"to": "need_info", "who": ["qa", "manager"]`, `"to": "need_info", "who": ["manager"]`,
			`"to": "invalid", "who": ["qa", "manager"]`, `"to": "invalid", "who": ["manager"]`}, []string{`"triage"`, "qa", "no action"}},
		"a retired state is entered":     {[]string{needInfo, retired}, []string{"ask", `"need_info"`, "retired", "rule 18"}},
		"a retired state is a start":     {[]string{`"name": "待處理", "category": "todo"`, `"name": "待處理", "retired": true, "category": "todo"`}, []string{"initial", "retired"}},
		"a retired state cannot be left": {[]string{needInfo, retired, ask, "", supply, ""}, []string{`"need_info"`, "dead end"}},

		// The rest of the format.
		"other categories":        {[]string{`"returned", "closed"],`, `"closed"],`}, []string{"categories", "rule 15"}},
		"a category nobody knows": {[]string{`"name": "修正中", "category": "doing"`, `"name": "修正中", "category": "busy"`}, []string{`"fixing"`, `"busy"`, "rule 15"}},
		"an open state with an outcome": {[]string{`"category": "doing", "turn": "assignee"},
        {"key": "verify"`, `"category": "doing", "turn": "assignee", "outcome": "done"},
        {"key": "verify"`}, []string{`"fixing"`, "outcome"}},
		"a closed state with a turn":    {[]string{`"name": "不處理", "category": "closed"`, `"name": "不處理", "turn": "qa", "category": "closed"`}, []string{`"invalid"`, "nobody's turn"}},
		"an open state without a turn":  {[]string{fixing, strings.Replace(fixing, `, "turn": "assignee"`, "", 1)}, []string{`"fixing"`, "turn", "rule 20"}},
		"the managers' turn":            {[]string{fixing, strings.Replace(fixing, `"assignee"`, `"manager"`, 1)}, []string{`"fixing"`, `"manager"`, "rule 20"}},
		"no such initial":               {[]string{`"initial": "todo"`, `"initial": "new"`}, []string{"initial", `"new"`}},
		"no initial":                    {[]string{`"initial": "todo",`, ""}, []string{"initial"}},
		"no such role to open":          {[]string{`"initialByRole": {"qa"`, `"initialByRole": {"boss"`}, []string{"initialByRole", `"boss"`}},
		"no such state to open in":      {[]string{`{"state": "ready"`, `{"state": "redy"`}, []string{"initialByRole qa", `"redy"`}},
		"opening needs a note":          {[]string{`"state": "ready", "needs": ["assignee", "rank"]`, `"state": "ready", "needs": ["note"]`}, []string{"initialByRole qa", "note", "rule 10"}},
		"opening needs what one cannot": {[]string{`{"qa": {"state": "ready"`, `{"member": {"state": "ready"`}, []string{"initialByRole member", "rank", "rule 10"}},
		"no such reviewer role":         {[]string{`"reviewerRoles": ["qa", "pm", "admin"]`, `"reviewerRoles": ["qa", "manager"]`}, []string{"reviewerRoles", `"manager"`}},
		"to nowhere":                    {[]string{`"from": ["need_info"], "to": "triage"`, `"from": ["need_info"], "to": "triaje"`}, []string{"supply", `"triaje"`}},
		"from nowhere":                  {[]string{`"from": ["need_info"]`, `"from": ["needinfo"]`}, []string{"supply", `"needinfo"`}},
		"from no state":                 {[]string{`"from": ["need_info"]`, `"from": []`}, []string{"supply", "from"}},
		"for nobody":                    {[]string{`"to": "triage", "who": ["reporter", "manager"]`, `"to": "triage", "who": []`}, []string{"supply", "who"}},
		"for somebody unknown":          {[]string{`"to": "triage", "who": ["reporter", "manager"]`, `"to": "triage", "who": ["reporter", "boss"]`}, []string{"supply", `"boss"`}},
		"a need nobody knows":           {[]string{`"needs": ["assignee", "reviewer", "acceptance", "note"]`, `"needs": ["due"]`}, []string{"submit", `"due"`}},
		"a need of another kind":        {[]string{`"needs": ["reviewer", "fixedVersion", "note"]`, `"needs": ["acceptance"]`}, []string{"bug", "submit", "acceptance"}},
		"a kind nobody knows":           {[]string{`"improvement": {`, `"story": {"name": "x", "sameAs": "task"}, "improvement": {`}, []string{`"story"`}},
		"the same with other fields":    {[]string{improved, `{"name": "改善需求", "sameAs": "bug"}`}, []string{"improvement", "this kind has no"}},
		"a missing kind":                {[]string{`"improvement": ` + improved + `,`, ""}, []string{"improvement", "missing"}},
		"the same as itself":            {[]string{improved, `{"name": "改善需求", "sameAs": "improvement"}`}, []string{"improvement", "sameAs"}},
		"the same as nothing":           {[]string{improved, `{"name": "改善需求", "sameAs": "story"}`}, []string{"improvement", "sameAs", `"story"`}},
		"the same, but":                 {[]string{improved, `{"name": "改善需求", "sameAs": "task", "initial": "doing"}`}, []string{"improvement", "sameAs"}},
		"a misspelt key":                {[]string{`"initial": "todo"`, `"inital": "todo"`}, []string{"inital"}},
	} {
		_, err := ParseFlow(changed(t, tc.change...))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		for _, part := range tc.says {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: %q does not mention %q", name, err, part)
			}
		}
	}
}

// What a team may well want to change is accepted.
func TestFlowFileAccepted(t *testing.T) {
	for name, change := range map[string][]string{
		"as it is":           nil,
		"other names":        {`"name": "待補充"`, `"name": "等回報者"`},
		"a retired state":    {needInfo, retired, ask, ""},
		"a step less":        {needInfo, "", ask, "", supply, ""},
		"no way back":        {reopen, `"from": ["dropped"], "to": "returned"`},
		"a second review":    {passBug, strings.Replace(passBug, `"done"`, `"release"`, 1) + `{"key": "ship", "name": "上線", "from": ["release"], "to": "done", "who": ["reviewer"]},`, fixing, fixing + `{"key": "release", "name": "待上線", "category": "review", "turn": "reviewer"},`},
		"own improvements":   {improved, `{"name": "改善需求", "initial": "open", "states": [{"key": "open", "name": "開", "category": "review", "turn": "reviewer"}, {"key": "done", "name": "完", "category": "closed", "outcome": "done"}], "actions": [{"key": "pass", "name": "過", "from": ["open"], "to": "done", "who": ["reviewer"]}]}`},
		"PMs open them, too": {`"initialByRole": {`, `"initialByRole": {"pm": {"state": "ready", "needs": ["assignee"]}, `},
	} {
		if _, err := ParseFlow(changed(t, change...)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
