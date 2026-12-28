// Runs against temporary overlays. No tracked file is changed.
// Every mutation plants one deliberate mistake in the rules of Team Tracker
// and must be caught: by the independent model (TestRules) when it is about
// what people can do and see, by the one of the daily reports
// (TestDailyRules) when it is about those, by the flow file tests (TestFlow…) when it is
// about which flow files are accepted. The real program passes both.
import {mkdtempSync,readFileSync,writeFileSync,rmSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {resolve,join} from 'node:path'
import {spawn} from 'node:child_process'
import assert from 'node:assert/strict'

const dir=mkdtempSync(join(tmpdir(),'guildhall-tracker-'))
const sources=Object.fromEntries(['service','rules','flow','lists','daily','daily_memory','links'].map(name=>[name,readFileSync(resolve(`internal/tracker/${name}.go`),'utf8')]))
const run=(test,overlay)=>new Promise((done,fail)=>{
  const args=['test','-count=1','-failfast','-vet=off','-parallel=4','-run',test]
  if(overlay)args.push('-overlay='+overlay)
  const child=spawn('go',[...args,'./internal/tracker'],{env:{...process.env,GOGC:'400'}})
  let output=''
  child.stdout.on('data',d=>output+=d)
  child.stderr.on('data',d=>output+=d)
  child.on('error',fail)
  child.on('close',code=>done({code,output}))
})

const MODEL='^TestRules$', FLOW='^TestFlow', DAILY='^TestDailyRules$'
const mutations=[
  // [what goes wrong, file, original, mistake, who has to notice]
  ['the reviewer can be the assignee','rules','t.Reviewer == t.Assignee || slices.Contains(barred, t.Reviewer)','slices.Contains(barred, t.Reviewer)'],
  ['the assignee hands on the work and reviews it','service','sender, worker = v.Subject, t.Assignee','sender = v.Subject'],
  ['whoever sends the work reviews it','service','sender, worker = v.Subject, t.Assignee','worker = t.Assignee'],
  ['once the review has begun anybody can become the reviewer','service','sender, worker := s.flow.sending(r)','sender, worker := "", ""'],
  ['the page does not say who sent the work','rules','return e.Actor, e.Changes[Assignee][0]','return "", e.Changes[Assignee][0]'],
  ['reading one notice reads the older ones','service','s.repo.ReadNotices(ctx, v.Subject, from, upTo, sc.now)','s.repo.ReadNotices(ctx, v.Subject, 0, upTo, sc.now)'],
  ['the assignee can press the reviewer\'s buttons','rules','return t.holder(Seat(who)) == p.Subject','return t.holder(Seat(who)) == p.Subject || t.Assignee == p.Subject'],
  ['an old rev is good enough','service','err == nil && r.Ticket.Rev != rev','false'],
  ['a person is set without looking at what changed since','service','old.Rev != c.Rev','old.Rev < 0'],
  ['the same request opens a second ticket','service','s.repo.Create(ctx, t, key, Event{','s.repo.Create(ctx, t, "", Event{'],
  ['a file name turns the text around','service','unicode.Is(unicode.Bidi_Control, r)','false'],
  ['whoever did it gets a notice, too','rules','subject == sc.me.Subject || !p.Active','!p.Active'],
  ['deactivated people get notices','rules','subject == sc.me.Subject || !p.Active','subject == sc.me.Subject'],
  ['a ticket can be given to somebody deactivated','rules','case Assignee:\n\t\treturn sc.people[value].Active','case Assignee:\n\t\treturn sc.people[value].Subject != ""'],
  ['anybody can be made the reviewer','rules','sc.people[value].Active && slices.Contains(sc.flow.reviewerRoles(k), sc.people[value].Role)','sc.people[value].Active'],
  ['what is needed is checked before the fields are applied','rules','\tvar changed map[Field][2]string\n','\tif missing := t.missing(needs, note); len(missing) > 0 {\n\t\treturn nil, &MissingError{missing}\n\t}\n\tvar changed map[Field][2]string\n'],
  ['text with a NUL gets to the database','rules',' && !strings.ContainsRune(s, 0)',''],
  ['text that is not UTF-8 gets to the database','rules','utf8.ValidString(s) && ',''],
  ['deactivated people can go on','service','err == nil && !sc.me.Active','false'],
  ['an empty seat is nobody\'s turn','rules','sc.people[who].Active {\n\t\t\treturn s.Turn, who','true {\n\t\t\treturn s.Turn, who'],
  ['without QA nobody is asked','rules','if sc.anyQA() {\n\t\t\treturn SeatQA, ""\n\t\t}','return SeatQA, ""'],
  ['the reporter hands out an unconfirmed bug','rules','unconfirmed := t.Kind == Bug && s.Category == Todo && (s.Turn == SeatQA || s.Turn == SeatReporter)','unconfirmed := false'],
  ['the acceptance can be rewritten during the review','rules','case Assignee, Acceptance, FixedVersion:','case Assignee, FixedVersion:'],
  ['an action brings fields nobody asked for','rules','!slices.Contains(can, f) && !slices.Contains(needs, Need(f))','!slices.Contains(can, f) && false'],
  ['reopening leaves the closing time','service','t.State, t.Updated, t.Closed = a.To, sc.now, time.Time{}','t.State, t.Updated = a.To, sc.now'],
  ['an edit that changes nothing counts','service','if len(changes) > 0 {','if true {'],
  ['removed files can still be opened','service','!f.Removed.IsZero()','false'],
  ['people can deactivate themselves','service',' || c.Subject == v.Subject && !c.Active',''],
  ['tickets without a due date come first','rules','cmp.Or(t.Due, "~")','t.Due'],
  ['a handoff shows whatever the state','lists','r.State.Category == Review || r.State.Category == Returned','r.State.Category != ""'],
  ['the whole note is on the row','lists','len(all) > limit','false'],
  ['one unread ticket marks them all','lists','slices.Contains(unread, r.Ticket.ID)','len(unread) > 0'],
  ['opening a ticket reads what happened since','lists','s.repo.ReadTicket(ctx, v.Subject, id, upTo, sc.now)','s.repo.ReadTicket(ctx, v.Subject, id, 1<<62, sc.now)'],
  ['a ticket that does not exist can be read','lists','_, err := s.repo.Ticket(ctx, id); err != nil','_, err := s.repo.Ticket(ctx, id); err != nil && false'],
  ['late goes by the day in UTC','lists','\t\tf.DueBefore = DayOf(sc.now)\n','\t\tf.DueBefore = sc.now.UTC().Format("2006-01-02")\n'],
  ['closed tickets are late, too','lists','\tf.Open = true\n',''],
  ['A counts as severe','lists','[]string{"V", "S"}','[]string{"V", "S", "A"}'],
  ['due soon begins tomorrow','lists','f.DueFrom, f.DueBefore = DayOf(sc.now), ','f.DueFrom, f.DueBefore = DayOf(sc.now.AddDate(0, 0, 1)), '],
  ['the assignee holds what waits for its review','service','if st.Category == Review {','if st.Category == "" {'],
  ['what nobody holds is held by a person called minus','service','if q.Holder == Nobody {','if false {'],
  ['a closed ticket is still held','service','f.Holder, f.Open = &holder, true','f.Holder = &holder'],
  ['descending is ascending','lists','slices.Reverse(o.Values)',''],
  ['people are ordered by account, not by name','lists','cmp.Compare(a.Name(), b.Name()), ',''],
  ['states are ordered by kind first','lists','if st.Category == c {','if c == Todo {'],
  ['the next page forgets where the order was','lists','c.Value = t.valueOf(o.By)',''],
  ['somebody deactivated can be mentioned','rules',' || !sc.people[m.Person].Active {',' {'],
  ['a mention covers text that is not a name','rules',"all[m.At] != '@' || ",''],
  ['mentions overlap','rules','m.At < end || ','m.At < 0 || '],
  ['a text mentions as many as it likes','rules','len(mentions) > MaxMentions','false'],
  ['a mention goes on in the next line','rules',' || slices.ContainsFunc(all[m.At:end], unicode.IsControl)',''],
  ['whoever is mentioned is told no more than the others','rules','out = append(out, Recipient{subject, ReasonMention})',''],
  ['the note of an action mentions nobody','service','sc.recipients(t, true, mentions)','sc.recipients(t, true, nil)'],
  ['the comment forgets whom it mentions','service','Note: text, Mentions: mentions}','Note: text}'],
  ['the mentions of an action are not looked at','service','sc.apply(&t, c, note, mentions, a.Needs','sc.apply(&t, c, note, nil, a.Needs'],
  ['anybody can link tickets','links','len(s.flow.editable(t, sc.me)) == 0','false'],
  ['linking needs a right to the other ticket, too','links','len(s.flow.editable(t, sc.me)) == 0','len(s.flow.editable(t, sc.me)) == 0 || len(s.flow.editable(o, sc.me)) == 0'],
  ['a ticket is linked to itself','links','id == other','false'],
  ['the other ticket does not know of the link','links','\t\tm.record(o, back, nil)\n',''],
  ['the other ticket can have too many links','links',' || len(m.linksOf(p[1])) >= max',''],
  ['linking twice is written down twice','links','m.links[p] == from','m.links[p] == from || !from'],
  ['a flow file lets a ticket be done without a review','flow','to.Outcome == outcomeDone && s.Category != Review','s.Category == ""',FLOW],
  ['a flow file lets others than the reviewer pass','flow','to.Outcome == outcomeDone && !slices.Equal(a.Who, []string{string(SeatReviewer)})','false',FLOW],
  ['a flow file has a state nobody can reach','flow','!reached[s.Key] && !s.Retired','false',FLOW],
  ['a flow file leaves nobody when the reporter is gone','flow','!a.withManagers(flow.category(from))','false',FLOW],
  ['a flow file gives the managers a button that leads nowhere','flow','!left[s.Key]','!slices.ContainsFunc(flow.Actions, func(a actionFlow) bool { return slices.Contains(a.From, s.Key) && a.withManagers(s.Category) }) && s.Category != Closed',FLOW],
  ['a flow file finishes work nobody has reviewed','service','u.Closed != (st.Category == Closed)','st.Key == ""',FLOW],
  ['a flow file has a dead end','flow','!ends[s.Key]','false',FLOW],
  ['a flow file drops a state tickets are in','service','len(gone) > 0','false',FLOW],
  ['others see drafts','daily_memory',' && !d.Submitted.IsZero()','',DAILY],
  ['saving a draft submits it','daily','\tif save.Submit {\n','\tif true {\n',DAILY],
  ['a submitted report is hidden again','daily','submitted && !save.Submit','false',DAILY],
  ['submitting again forgets the first time','daily','\t\tif !submitted {','\t\tif true {',DAILY],
  ['days change at midnight in London','daily','save.Day != DayOf(sc.now)','save.Day != sc.now.UTC().Format(time.DateOnly)',DAILY],
  ['yesterday can still be written','daily','save.Day != DayOf(sc.now)','save.Day > DayOf(sc.now)',DAILY],
  ['the second tab wins','daily','if old.Rev != save.Rev {\n\t\treturn DailyView{}, ErrConflict\n\t}','',DAILY],
  ['whoever is on leave has to report','daily','if v.Attendance != OnLeave {','if true {',DAILY],
  ['missing the meeting excuses from reporting','daily','if v.Attendance != OnLeave {','if v.Attendance == Present {',DAILY],
  ['blocked without saying why','daily','v.Health != Normal && v.Blockers == ""','false',DAILY],
  ['a text of any length is stored','daily','!plain(v.Plan, MaxDailyText)','!plain(v.Plan, 9*MaxDailyText)',DAILY],
  ['somebody deactivated is asked to help','daily','!sc.people[v.Helper].Active','sc.people[v.Helper].Subject == ""',DAILY],
  ['people ask themselves for help','daily','v.Helper == sc.me.Subject || ','',DAILY],
  ['a helper who left blocks the report','daily','v.Helper != kept && ','',DAILY],
  ['submitting again tells the helper again','daily_memory','notify != "" && !told','notify != "" && (told || !told)',DAILY],
  ['the new helper is not told','daily','if values.Helper != kept {','if kept == "" {',DAILY],
  ['deactivated people are expected','daily','p.Active && DayOf(p.FirstSeen) <= out.Day','DayOf(p.FirstSeen) <= out.Day',DAILY],
  ['newcomers were late before they came','daily','p.Active && DayOf(p.FirstSeen) <= out.Day','p.Active',DAILY],
  ['saving the same again counts','daily','submitted == save.Submit && old.equal(values)','false',DAILY],
  ['tickets that do not exist are linked','daily','len(linked) < len(v.Tickets)','false',DAILY],
  ['the team is only sorted by name','daily','return -slices.Index(Healths(), e.Daily.Health)','return 0',DAILY],
]

async function check([name,file,original,mistake,test=MODEL],i){
  assert.equal(sources[file].split(original).length,2,'update mutation site for: '+name)
  const source=resolve(`internal/tracker/${file}.go`), copy=join(dir,i+'.go'), overlay=join(dir,i+'.json')
  writeFileSync(copy,sources[file].replace(original,()=>mistake))
  writeFileSync(overlay,JSON.stringify({Replace:{[source]:copy}}))
  const {code,output}=await run(test,overlay)
  const caught=output.match(test!==FLOW?/MODEL: ([^\n]+)/:/_test\.go:\d+: ([^\n]+)/)
  assert.ok(code===1&&caught&&!output.includes('[build failed]'),name+' was not caught:\n'+output.slice(0,4000))
  return name+' => '+caught[1].slice(0,120)
}

try {
  const clean=async()=>{
    const {code,output}=await run(`${MODEL}|${FLOW}|${DAILY}`)
    assert.equal(code,0,output.slice(0,8000))
    return 'the real program => passes'
  }
  const results=[], queue=[clean,...mutations.map((m,i)=>()=>check(m,i))].entries()
  await Promise.all(Array.from({length:4},async()=>{
    for(const [i,job] of queue)results[i]=await job()
  }))
  for(const line of results)console.log(line)
  console.log(`${mutations.length} deliberate mistakes caught`)
} finally {rmSync(dir,{recursive:true,force:true})}
