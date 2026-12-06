package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hutchii/tk/internal/store"
)

func body(t *testing.T, id string) string {
	t.Helper()
	tk, err := (&store.Store{Dir: os.Getenv("TK_DIR")}).Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return tk.Body
}

func TestCheckTicksOwnBoxByLeadingWord(t *testing.T) {
	t.Setenv("TK_DIR", t.TempDir())
	today := store.Today()
	id := addTask(t, "Plan", "Phases:\n- [ ] 4 four\n- [ ] 40 forty\n- [ ] **1abcde** merged one\n  - [ ] 4 a sub step\n```\n- [ ] 4 example in a fence\n```\n")
	// "4" matches the item "4" and its sub step: ambiguous, nothing written.
	if _, err := run(t, "", "check", id, "4", "done"); err == nil || !strings.Contains(err.Error(), "4 four") {
		t.Fatalf("ambiguous 4 not refused with candidates: %v", err)
	}
	if _, err := run(t, "", "check", id, "40", "done", "abc123, 13/13"); err != nil {
		t.Fatal(err)
	}
	b := body(t, id)
	if !strings.Contains(b, "- [x] 40 forty ("+today+", abc123, 13/13)") || !strings.Contains(b, "- [ ] 4 four\n") {
		t.Fatalf("40 not ticked alone:\n%s", b)
	}
	if !strings.Contains(b, "- [ ] 4 example in a fence") {
		t.Fatalf("fenced example changed:\n%s", b)
	}
	// Bold id, and a state word with a required reason.
	if _, err := run(t, "", "check", id, "1abcde", "close"); err == nil {
		t.Fatal("close without a reason accepted")
	}
	if _, err := run(t, "", "check", id, "1abcde", "close", "merged into 1xyzab"); err != nil {
		t.Fatal(err)
	}
	if b = body(t, id); !strings.Contains(b, "- [-] **1abcde** merged one (closed: merged into 1xyzab, "+today+")") {
		t.Fatalf("bold id not closed:\n%s", b)
	}
	// Text match when no leading word fits; unknown item lists what exists.
	if _, err := run(t, "", "check", id, "sub step", "wait", "client reply"); err != nil {
		t.Fatal(err)
	}
	if b = body(t, id); !strings.Contains(b, "  - [~] 4 a sub step (waiting: client reply, "+today+")") {
		t.Fatalf("sub step not waiting:\n%s", b)
	}
	if _, err := run(t, "", "check", id, "nope", "done"); err == nil || !strings.Contains(err.Error(), "40 forty") {
		t.Fatalf("unknown item: %v", err)
	}
	if _, err := run(t, "", "check", id, "40", "finished"); err == nil {
		t.Fatal("bad state word accepted")
	}
}

func TestCheckWritesListFileAndHints(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TK_DIR", filepath.Join(dir, "tasks"))
	list := filepath.Join(dir, "one-list.md")
	orig := "Next: x\n\n## Bugs\n- [ ] L1 first\n- [x] L2 second (2026-11-01, abc)\n- [-] L12 twelfth (closed: dup, 2026-11-02)\n"
	if err := os.WriteFile(list, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	id := addTask(t, "List task", "List: "+list+"\nSlack: #team list item\n- [ ] own box ignored\n")
	// "L1" is the leading word of one item and text of two: the word wins.
	out, err := run(t, "", "check", id, "L1", "done")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(list)
	want := strings.Replace(orig, "- [ ] L1 first", "- [x] L1 first ("+store.Today()+")", 1)
	if string(got) != want {
		t.Fatalf("list file:\n%s\nwant:\n%s", got, want)
	}
	if !strings.Contains(body(t, id), "- [ ] own box ignored") {
		t.Fatal("task body changed for a list task")
	}
	for _, w := range []string{"✅ L1 first", "Slack", "tk done " + id} {
		if !strings.Contains(out, w) {
			t.Fatalf("output lacks %q:\n%s", w, out)
		}
	}
	// No Slack line, items still open: neither hint.
	plain := addTask(t, "Plain", "- [ ] a\n- [ ] b\n")
	out, _ = run(t, "", "check", plain, "a", "done")
	if strings.Contains(out, "Slack") || strings.Contains(out, "tk done") {
		t.Fatalf("unexpected hint:\n%s", out)
	}
	// Reopening takes back the note tk wrote with the done.
	run(t, "", "check", plain, "a", "open")
	if b := body(t, plain); !strings.HasPrefix(b, "- [ ] a\n") {
		t.Fatalf("reopen:\n%s", b)
	}
}

func TestCheckOpenTakesNoNote(t *testing.T) {
	t.Setenv("TK_DIR", t.TempDir())
	id := addTask(t, "x", "- [x] a (2026-12-01)\n")
	if _, err := run(t, "", "check", id, "a", "open", "reverted"); err == nil {
		t.Fatal("open with a note accepted")
	}
}

// Audit 2026-12-06: a note with a new line wrote a second box into the file, and a
// blank selector ticked the only bullet item.
func TestCheckNoteNewlineAndBlankSelector(t *testing.T) {
	t.Setenv("TK_DIR", t.TempDir())
	id := addTask(t, "Plan", "Phases:\n- [ ] a first\n")
	for _, sel := range []string{"", "*"} {
		if _, err := run(t, "", "check", id, sel, "done"); err == nil || !strings.Contains(err.Error(), "no item given") {
			t.Fatalf("selector %q not refused by Find: %v", sel, err)
		}
	}
	if b := body(t, id); !strings.Contains(b, "- [ ] a first") {
		t.Fatalf("blank selector changed the file:\n%s", b)
	}
	if _, err := run(t, "", "check", id, "a", "done", "line1\n- [ ] injected w\u00a0toku"); err != nil {
		t.Fatal(err)
	}
	b := body(t, id)
	if strings.Count(b, "\n- [") != 1 || !strings.Contains(b, "line1 - [ ] injected w\u00a0toku") {
		t.Fatalf("note new line not folded into one line:\n%s", b)
	}
}

// A note with round brackets (a commit message "fix (tk 1abc12)") was never replaced on a later
// tick, so notes stacked; it is kept as typed and still replaced (owner 2026-12-06).
func TestCheckNoteBracketsDoNotStack(t *testing.T) {
	t.Setenv("TK_DIR", t.TempDir())
	id := addTask(t, "Plan", "Phases:\n- [ ] a first\n- [x] b old (2026-12-01, fix parser (tk 1abc12))\n")
	if _, err := run(t, "", "check", id, "a", "done", "see https://x.dev/Go_(lang)"); err != nil {
		t.Fatal(err)
	}
	if b := body(t, id); !strings.Contains(b, "see https://x.dev/Go_(lang))") {
		t.Fatalf("note not kept as typed:\n%s", b)
	}
	if _, err := run(t, "", "check", id, "a", "wait", "on review (PR 3)"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "", "check", id, "a", "done", "second"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "", "check", id, "b", "open"); err != nil {
		t.Fatal(err)
	}
	b := body(t, id)
	if strings.Contains(b, "Go_") || strings.Contains(b, "review") || !strings.Contains(b, "- [ ] b old\n") && !strings.HasSuffix(b, "- [ ] b old") {
		t.Fatalf("a bracketed note stacked or stayed:\n%s", b)
	}
	if strings.Count(b, "- [x] a first ("+store.Today()+", second)") != 1 {
		t.Fatalf("item a does not end in one new note:\n%s", b)
	}
	// later and closed carry the same note shape.
	if _, err := run(t, "", "check", id, "a", "later", "after (phase 4)"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "", "check", id, "a", "open"); err != nil {
		t.Fatal(err)
	}
	if b = body(t, id); strings.Contains(b, "phase 4") {
		t.Fatalf("later note with brackets stayed:\n%s", b)
	}
	for _, n := range []string{"steps 1) and 2)", "see (a (b))", "see (draft"} {
		if _, err := run(t, "", "check", id, "a", "done", n); err == nil {
			t.Fatalf("note %q with unpaired or nested brackets accepted", n)
		}
	}
}

// The owner's own trailing text with a later date is not a tk note and survives a tick.
func TestCheckKeepsOwnersDatedText(t *testing.T) {
	t.Setenv("TK_DIR", t.TempDir())
	id := addTask(t, "Plan", "Phases:\n- [ ] call Anna (2999-12-10, re: (budget))\n")
	if _, err := run(t, "", "check", id, "call", "done"); err != nil {
		t.Fatal(err)
	}
	if b := body(t, id); !strings.Contains(b, "call Anna (2999-12-10, re: (budget)) ("+store.Today()+")") {
		t.Fatalf("owner's text lost:\n%s", b)
	}
}
