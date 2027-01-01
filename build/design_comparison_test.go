package build

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
)

// designRound is one round of the scripted builder of a design-comparison Build.
type designRound struct {
	n        int
	feedback string
	reviews  int // reviews started before the round
	root     string
	emit     executor.Sink
}

// captures are the kept captures the round's feedback names, by file name.
func (r designRound) captures() map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(r.feedback, "\n") {
		if path, ok := strings.CutPrefix(line, "kept capture: "); ok {
			out[filepath.Base(path)] = path
		}
	}
	return out
}

func (r designRound) picture(name string) string {
	return filepath.Join(r.root, ".kogen/local/knowledge/cited", name)
}

// read reports a Read of path; extra overrides fields of the event.
func (r designRound) read(path string, extra ...map[string]any) {
	event := map[string]any{"event": "executor_tool", "name": "Read", "arguments": map[string]any{"file_path": path}, "denied": false, "result_error": false}
	for _, fields := range extra {
		for k, v := range fields {
			event[k] = v
		}
	}
	r.emit(event)
}

// open reads the picture and the named kept capture.
func (r designRound) open(picture, capture string) {
	r.read(r.picture(picture))
	r.read(r.captures()[capture])
}

func (r designRound) write(t *testing.T, content string) {
	if err := os.WriteFile(filepath.Join(r.root, "app.txt"), []byte(content+"\n"), 0o644); err != nil {
		t.Error(err)
	}
	r.emit(map[string]any{"event": "executor_tool", "name": "Write", "denied": false, "result_error": false})
}

// sinkExecutor is the fake executor with its event sink kept for the scripted rounds.
type sinkExecutor struct {
	*fakeExecutor
	sink executor.Sink
}

func (x *sinkExecutor) Start(ctx context.Context, task executor.Task, emit executor.Sink) (executor.Session, error) {
	x.sink = emit
	return x.fakeExecutor.Start(ctx, task, emit)
}

type designCase struct {
	entries   [][2]string // picture file and capture name
	captures  []string    // what the acceptance command leaves in KOGEN_CAPTURE_DIR
	noImages  bool
	unbounded bool // the executor has no round limit
}

// oneDesignEntry is a case with one entry whose capture the acceptance run keeps.
func oneDesignEntry() designCase {
	return designCase{entries: [][2]string{{"a.png", "a.png"}}, captures: []string{"a.png"}}
}

type designResult struct {
	e       *env
	a       *attempt
	id      string
	start   string
	rounds  []designRound
	reviews int
}

func (r *designResult) events(name string) []map[string]any {
	return eventsNamed(r.e.events(r.id), name)
}

// landed checks a Build that committed after the given rounds, verification passes and reviews.
func (r *designResult) landed(t *testing.T, rounds, passes, reviews int) {
	t.Helper()
	if r.a.exit != 0 {
		t.Fatalf("got exit %d, want 0:\n%s", r.a.exit, r.a.shown())
	}
	eq(t, "rounds", len(r.rounds), rounds)
	eq(t, "verification passes", r.e.result(r.id)["passes"], any(float64(passes)))
	eq(t, "reviews", r.reviews, reviews)
	eq(t, "commits", r.e.gitOut("rev-list", "--count", r.start+"..HEAD"), "1")
}

// stoppedUnopened checks a Build that stopped because a pair was not opened.
func (r *designResult) stoppedUnopened(t *testing.T, rounds int) {
	t.Helper()
	if r.a.exit != 1 || !strings.Contains(r.a.shown(), "candidate/design_comparison_missing") {
		t.Fatalf("got exit %d, want the design_comparison_missing stop:\n%s", r.a.exit, r.a.shown())
	}
	eq(t, "rounds", len(r.rounds), rounds)
	eq(t, "reviews", r.reviews, 0)
	eq(t, "commits", r.e.gitOut("rev-list", "--count", r.start+"..HEAD"), "0")
	eq(t, "design_comparison events", len(r.events("design_comparison")), 0)
}

func designShot(t *testing.T, size int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, size, size))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// runDesignBuild runs one Build whose acceptance command leaves the case's captures and whose
// external builder follows round.
func runDesignBuild(t *testing.T, c designCase, round func(r designRound)) *designResult {
	t.Helper()
	var shots string
	e := newEnv(t, func(cfg *project.Config) {
		aux := filepath.Dir(cfg.Acceptance.Run)
		shots = filepath.Join(aux, "shots")
		script := filepath.Join(aux, "capture.sh")
		writeFile(t, script, "#!/bin/sh\nif [ -n \"$KOGEN_CAPTURE_DIR\" ]; then cp '"+shots+"'/*.png \"$KOGEN_CAPTURE_DIR\"/ || exit 9; fi\nexec '"+cfg.Acceptance.Run+"'\n", 0o755)
		cfg.Acceptance.Run = script
	})
	for i, name := range c.captures {
		writeFile(t, filepath.Join(shots, name), designShot(t, i+1), 0o644)
	}
	var rows []string
	for i, entry := range c.entries {
		writeFile(t, filepath.Join(e.root, ".kogen/local/knowledge/cited", entry[0]), designShot(t, i+10), 0o644)
		rows = append(rows, `{"file": "`+entry[0]+`", "governs": "The whole screen.", "capture": "`+entry[1]+`"}`)
	}
	block := "```kogen-design-reference\n[" + strings.Join(rows, ",\n") + "]\n```\n\n"
	e.write(project.IntentMDPath(testSlug), strings.Replace(e.read(project.IntentMDPath(testSlug)), "## Tests\n", block+"## Tests\n", 1))
	e.useExecutor("")

	result := &designResult{e: e, start: e.head()}
	x := &sinkExecutor{}
	x.fakeExecutor = newFakeExecutor(t, func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
		r := designRound{n: n, feedback: in.Feedback, reviews: result.reviews, root: root, emit: x.sink}
		result.rounds = append(result.rounds, r)
		round(r)
		return executor.RoundResult{Ending: executor.EndFinish, Claim: "exact parity"}, nil
	})
	x.desc.Capabilities.Images = !c.noImages
	if c.unbounded {
		x.desc.Capabilities.MaxRounds = 0
	}
	result.a = e.build(func(in *Input) {
		in.External = func(project.Role) (executor.Executor, error) { return x, nil }
		in.Reviewer = countingReviewer{approveWithoutReview{}, &result.reviews}
	})
	result.id = e.onlyRun()
	return result
}

func TestDesignComparisonBeforeReview(t *testing.T) {
	t.Parallel()
	r := runDesignBuild(t, oneDesignEntry(), func(r designRound) {
		if r.n == 1 {
			r.write(t, "first")
			return
		}
		r.open("a.png", "a.png")
	})
	r.landed(t, 2, 1, 1)
	asked := r.rounds[1]
	eq(t, "reviews before the comparison round", asked.reviews, 0)
	capture := asked.captures()["a.png"]
	if _, err := os.Stat(capture); err != nil || !strings.Contains(capture, r.id) {
		t.Errorf("got kept capture %q (%v), want a file of run %s", capture, err, r.id)
	}
	eq(t, "feedback, with no finish reminder", asked.feedback,
		designComparisonText+"\n\napproved picture: "+asked.picture("a.png")+"\nkept capture: "+capture)
	events := r.events("design_comparison")
	if len(events) != 1 {
		t.Fatalf("got %d design_comparison events, want 1", len(events))
	}
	eq(t, "compared tree", strippedTree(t, r.e, events[0]["tree"].(string)), r.e.gitOut("rev-parse", "HEAD^{tree}"))
}

func TestDesignComparisonRoundThatEditsIsVerifiedAndComparedAgain(t *testing.T) {
	t.Parallel()
	r := runDesignBuild(t, oneDesignEntry(), func(r designRound) {
		switch r.n {
		case 1:
			r.write(t, "first")
		case 2:
			r.open("a.png", "a.png")
			r.write(t, "second")
		default:
			r.open("a.png", "a.png")
		}
	})
	r.landed(t, 3, 2, 1)
	if first, second := r.rounds[1].captures()["a.png"], r.rounds[2].captures()["a.png"]; second == "" || second == first {
		t.Errorf("got the captures %q then %q, want the later pass's own capture", first, second)
	}
	eq(t, "design_comparison events", len(r.events("design_comparison")), 2)
}

func TestDesignComparisonWithAClosedFileStops(t *testing.T) {
	t.Parallel()
	r := runDesignBuild(t, oneDesignEntry(), func(r designRound) {
		if r.n == 1 {
			r.write(t, "first")
			return
		}
		r.read(r.captures()["a.png"])
	})
	r.stoppedUnopened(t, 3)
	eq(t, "the candidate stays", r.e.read("app.txt"), "first\n")
	eq(t, "the second request repeats the first", r.rounds[2].feedback, r.rounds[1].feedback)
	for _, path := range []string{r.rounds[1].picture("a.png"), r.rounds[1].captures()["a.png"]} {
		if !strings.Contains(r.a.shown(), path) {
			t.Errorf("got %s, want the stop to name %s", r.a.shown(), path)
		}
	}
	_, state := r.e.checkpoint(r.id)
	eq(t, "a second request for one tree is not another green tree", state["design_comparisons"], any(float64(1)))
}

func TestDesignComparisonCountsReads(t *testing.T) {
	t.Parallel()
	link := func(t *testing.T, r designRound, target string) string {
		// The picture and the capture share a file name; their folders tell the links apart.
		path := filepath.Join(r.root, ".kogen/local", filepath.Base(filepath.Dir(target))+"-"+filepath.Base(target))
		if err := os.Symlink(target, path); err != nil {
			t.Error(err)
		}
		return path
	}
	relative := func(t *testing.T, r designRound, target string) string {
		path, err := filepath.Rel(r.root, target)
		if err != nil {
			t.Error(err)
		}
		return path
	}
	capture := func(fields map[string]any) func(*testing.T, designRound) {
		return func(_ *testing.T, r designRound) {
			r.read(r.picture("a.png"))
			r.read(r.captures()["a.png"], fields)
		}
	}
	for _, tc := range []struct {
		name    string
		counted bool
		// round is what the comparison round with this number (2 or 3) opens.
		round func(t *testing.T, r designRound)
	}{
		{"one file in each round", false, func(_ *testing.T, r designRound) {
			if r.n == 2 {
				r.read(r.picture("a.png"))
			} else {
				r.read(r.captures()["a.png"])
			}
		}},
		{"failed", false, capture(map[string]any{"result_error": true})},
		{"denied", false, capture(map[string]any{"denied": true})},
		{"rejected before the hook", false, capture(map[string]any{"rejected_before_hook": true})},
		{"unanswered", false, capture(map[string]any{"unanswered": true})},
		{"another tool", false, capture(map[string]any{"name": "Grep"})},
		{"relative paths", true, func(t *testing.T, r designRound) {
			r.read(relative(t, r, r.picture("a.png")))
			r.read(relative(t, r, r.captures()["a.png"]))
		}},
		{"symbolic links", true, func(t *testing.T, r designRound) {
			r.read(link(t, r, r.picture("a.png")))
			r.read(link(t, r, r.captures()["a.png"]))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := runDesignBuild(t, oneDesignEntry(), func(r designRound) {
				if r.n == 1 {
					r.write(t, "first")
					return
				}
				tc.round(t, r)
			})
			if !tc.counted {
				r.stoppedUnopened(t, 3)
				return
			}
			r.landed(t, 2, 1, 1)
			eq(t, "design_comparison events", len(r.events("design_comparison")), 1)
		})
	}
}

func TestDesignComparisonNeedsEveryPairWithAKeptCapture(t *testing.T) {
	t.Parallel()
	c := designCase{
		entries:  [][2]string{{"a.png", "a.png"}, {"settings.png", "b.png"}, {"profile.png", "c.png"}},
		captures: []string{"a.png", "b.png"},
	}
	r := runDesignBuild(t, c, func(r designRound) {
		switch r.n {
		case 1:
			r.write(t, "first")
		case 2:
			r.open("a.png", "a.png")
		default:
			r.open("a.png", "a.png")
			r.open("settings.png", "b.png")
		}
	})
	r.landed(t, 3, 1, 1)
	for _, round := range r.rounds[1:] {
		if strings.Contains(round.feedback, "profile.png") || !strings.Contains(round.feedback, round.picture("settings.png")) {
			t.Errorf("got %q, want the two pairs with a kept capture only", round.feedback)
		}
	}
}

func TestDesignComparisonLimitsGreenTrees(t *testing.T) {
	t.Parallel()
	c := oneDesignEntry()
	c.unbounded = true
	r := runDesignBuild(t, c, func(r designRound) {
		if r.n > 1 {
			r.open("a.png", "a.png")
		}
		r.write(t, "tree "+itoa(r.n))
	})
	r.landed(t, 4, 4, 1)
	limit := r.events("design_comparison_limit")
	if len(limit) != 1 {
		t.Fatalf("got %d design_comparison_limit events, want 1", len(limit))
	}
	eq(t, "the tree that went to Review", strippedTree(t, r.e, limit[0]["tree"].(string)), r.e.gitOut("rev-parse", "HEAD^{tree}"))
}

func TestDesignComparisonNeedsImages(t *testing.T) {
	t.Parallel()
	c := oneDesignEntry()
	c.noImages = true
	r := runDesignBuild(t, c, func(r designRound) { r.write(t, "first") })
	r.landed(t, 1, 1, 1)
	eq(t, "design_comparison events", len(r.events("design_comparison")), 0)
}

func TestDesignReferences(t *testing.T) {
	t.Parallel()
	const block = "```kogen-design-reference\n[{\"file\": \"a.png\", \"capture\": \"b.png\", \"governs\": \"all\"}]\n```\n"
	one := []designReference{{File: "a.png", Capture: "b.png"}}
	for _, tc := range []struct {
		name, text string
		want       []designReference
	}{
		{"a block", "# Intent\n\n" + block, one},
		{"CRLF line ends", strings.ReplaceAll(block, "\n", "\r\n"), one},
		{"two blocks", block + "\n" + block, append(one, one...)},
		{"after another block", "```go\nx := 1\n```\n" + block, one},
		{"inside a longer fence", "````markdown\n" + block + "````\n", nil},
		{"inside a tilde fence", "~~~\n" + block + "~~~\n", nil},
		{"indented", "  " + block, nil},
		{"unclosed", strings.TrimSuffix(block, "```\n"), nil},
		{"not an array", "```kogen-design-reference\n{\"file\": \"a.png\"}\n```\n", nil},
		{"not JSON", "```kogen-design-reference\nfile: a.png\n```\n", nil},
		{"another info string", "```json\n[{\"file\": \"a.png\"}]\n```\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := designReferences(tc.text)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				eq(t, "entry", got[i], tc.want[i])
			}
		})
	}
}
