package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func addTask(t *testing.T, title, desc string) string {
	t.Helper()
	out, err := run(t, desc, "add", title, "-p", "demo", "--desc", "-")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(out)[1]
}

func TestCloseShowsClosedAndUndoClearsIt(t *testing.T) {
	t.Setenv("TK_DIR", t.TempDir())
	id := addTask(t, "Old task", "x")
	if _, err := run(t, "", "close", id); err == nil {
		t.Fatal("close without a reason accepted")
	}
	if _, err := run(t, "", "close", id, "merged into 1abcde"); err != nil {
		t.Fatal(err)
	}
	out, _ := run(t, "", "list", "--done")
	if !strings.Contains(out, "[-]") || !strings.Contains(out, "merged into 1abcde") {
		t.Fatalf("list does not show closed: %q", out)
	}
	out, _ = run(t, "", "show", id)
	if !strings.Contains(out, "closed: merged into 1abcde") {
		t.Fatalf("show: %q", out)
	}
	run(t, "", "undo", id)
	out, _ = run(t, "", "show", id)
	if strings.Contains(out, "closed") || strings.Contains(out, "done:") {
		t.Fatalf("undo left state: %q", out)
	}
	// done after close is a plain done.
	run(t, "", "close", id, "dropped")
	run(t, "", "done", id)
	if out, _ = run(t, "", "show", id); strings.Contains(out, "closed") {
		t.Fatalf("done kept closed: %q", out)
	}
}

func TestStatusOwnBoxesAndListFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TK_DIR", filepath.Join(dir, "tasks"))
	own := addTask(t, "Plan task", "Phases:\n- [x] 1 one\n- [ ] 2 two\nNext session: start 2\n")
	out, err := run(t, "", "status", own, "--all")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Next session: start 2", "✅ 1 one", "⬜ 2 two", "Total: 1 ✅  1 ⬜"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}

	merged := addTask(t, "Merged old task", "x")
	run(t, "", "done", merged)
	list := filepath.Join(dir, "list.md")
	os.WriteFile(list, []byte("Next: A2\n## A. Faults\n- [x] A1 done one\n- [ ] A2 open one (was "+merged+")\n## Notes\ntext\n"), 0o644)
	big := addTask(t, "List task", "List: "+list+"\nNext session: stale copy\n")
	out, err = run(t, "", "status", big)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"list: " + list, "Next: A2", "A. Faults   1 ✅  1 ⬜", merged + " is done in tk but its item is open"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "stale copy") || strings.Contains(out, "Notes") {
		t.Fatalf("task's own note or an empty section printed:\n%s", out)
	}
	// Closing the merged task clears the warning.
	run(t, "", "close", merged, "merged into "+big)
	if out, _ = run(t, "", "status", big); strings.Contains(out, "Warnings") {
		t.Fatalf("warning after close:\n%s", out)
	}

	os.Remove(list)
	if _, err := run(t, "", "status", big); err == nil || !strings.Contains(err.Error(), "List: line") {
		t.Fatalf("missing list file: %v", err)
	}
}

func TestCloseNeedsReasonAndRelativeListAndClosedItem(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TK_DIR", filepath.Join(dir, "tasks"))
	id := addTask(t, "x", "x")
	if _, err := run(t, "", "close", id, "  "); err == nil {
		t.Fatal("blank reason accepted")
	}
	if out, _ := run(t, "", "show", id); strings.Contains(out, "done:") {
		t.Fatalf("blank close wrote a done: %q", out)
	}
	// A relative List: path resolves in the task's repo, not the shell folder.
	repo := filepath.Join(dir, "repo")
	os.MkdirAll(filepath.Join(repo, "docs"), 0o755)
	os.WriteFile(filepath.Join(dir, "tasks", "projects.yaml"), []byte("demo: "+repo+"\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "docs", "l.md"), []byte("## A\n- [-] "+id+" dropped (closed: x)\n"), 0o644)
	big := addTask(t, "List task", "List: docs/l.md\n")
	out, err := run(t, "", "status", big)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, id+" is open in tk but its item is closed") {
		t.Fatalf("closed item with open task not warned:\n%s", out)
	}
}

// A waiting item whose task is already done is as stale as an open one.
func TestStatusWarnsWaitingItemOfDoneTask(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TK_DIR", dir)
	merged := addTask(t, "Waited task", "x")
	run(t, "", "done", merged)
	id := addTask(t, "List", "- [~] B1 waiting one (was "+merged+")\n")
	out, err := run(t, "", "status", id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"⏳ B1 waiting one", "1 ⏳", merged + " is done in tk but its item is waiting"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
}

func TestStatusJSON(t *testing.T) {
	t.Setenv("TK_DIR", t.TempDir())
	id := addTask(t, "j", "- [x] 1 one\n- [>] 2 two\n")
	out, err := run(t, "", "status", id, "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		ID       string
		Total    map[string]int
		Sections []struct {
			Items []struct{ State, Text string }
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err, out)
	}
	if got.ID != id || got.Total["done"] != 1 || got.Total["later"] != 1 || got.Sections[0].Items[1].State != "later" {
		t.Fatalf("%+v", got)
	}
}

func TestCloseKeepsAnEarlierDoneDate(t *testing.T) {
	t.Setenv("TK_DIR", t.TempDir())
	id := addTask(t, "x", "x")
	run(t, "", "done", id, "--on", "2026-11-23")
	run(t, "", "close", id, "merged into 1abcde")
	if out, _ := run(t, "", "show", id); !strings.Contains(out, "done: 2026-11-23") || !strings.Contains(out, "closed: merged") {
		t.Fatalf("%q", out)
	}
}

func TestStatusHidesFinishedItemsUnlessAll(t *testing.T) {
	t.Setenv("TK_DIR", t.TempDir())
	id := addTask(t, "Plan", "## A\n- [x] 1 done one (2026-12-01)\n- [-] 2 closed one (closed: x, 2026-12-01)\n- [ ] 3 open one\n  - [x] 3a done sub\n- [~] 4 waiting one (waiting: y, 2026-12-01)\n## B\n- [x] 5 all done here\n- [x] 6 shipped parent\n  - [ ] 6a follow-up\n")
	out, err := run(t, "", "status", id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"A   1 ✅  1 ⬜  1 ⏳  1 ✖️", "⬜ 3 open one", "⏳ 4 waiting one", "B   2 ✅", "Total: 3 ✅  1 ⬜  1 ⏳  1 ✖️", "✅ 6 shipped parent\n      ⬜ 6a follow-up", "3 done or closed items hidden"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
	for _, hide := range []string{"done one", "closed one", "done sub", "all done here"} {
		if strings.Contains(out, hide) {
			t.Fatalf("finished item %q shown without --all:\n%s", hide, out)
		}
	}
	out, _ = run(t, "", "status", id, "--all")
	for _, want := range []string{"✅ 1 done one", "✖️ 2 closed one", "✅ 3a done sub", "✅ 5 all done here"} {
		if !strings.Contains(out, want) {
			t.Fatalf("--all missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "hidden") {
		t.Fatalf("--all still says items are hidden:\n%s", out)
	}
}

func TestStatusShowsTaskNotesWhenListHasNone(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TK_DIR", filepath.Join(dir, "tasks"))
	list := filepath.Join(dir, "l.md")
	os.WriteFile(list, []byte("## A\n- [ ] one\n"), 0o644)
	id := addTask(t, "x", "List: "+list+"\nNext: only here\n")
	out, _ := run(t, "", "status", id)
	if !strings.Contains(out, "Next: only here") || !strings.Contains(out, "move them to the list") {
		t.Fatalf("task note lost:\n%s", out)
	}
	empty := addTask(t, "y", "no boxes")
	out, _ = run(t, "", "status", empty, "--json")
	if strings.Contains(out, `"sections": null`) {
		t.Fatalf("null sections:\n%s", out)
	}
}

func TestStatusPrintsShortNotesOverAgentNotes(t *testing.T) {
	t.Setenv("TK_DIR", t.TempDir())
	id := addTask(t, "Plan task", "Next session: in ~/x, read the plan; baseline: git log\nWaiting on owner: go for phase 3 (asked 2026-12-09)\nNext: phase 3 (needs your go)\nWaiting on bfgames: API key\nWaiting on you:\n- go for phase 3\n- push\n\n- [ ] 3 three\n")
	out, err := run(t, "", "status", id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Next: phase 3 (needs your go)", "Waiting on bfgames: API key", "Waiting on you:", "hidden: tk show " + id, "  - go for phase 3", "  - push", "⬜ 3 three"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "Next session:") || strings.Contains(out, "Waiting on owner:") {
		t.Fatalf("agent notes printed:\n%s", out)
	}
	js, err := run(t, "", "status", id, "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(js, "Next session") || !strings.Contains(js, "Waiting on owner") {
		t.Fatalf("--json lost the agent notes: %s", js)
	}
}
