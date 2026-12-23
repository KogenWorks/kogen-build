package build

import (
	"fmt"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/silencing"
	"github.com/KogenAI/kogen-verification/verify"
)

func TestFormatSilencingResult(t *testing.T) {
	t.Run("cap at 40 places with remaining count and closing sentence", func(t *testing.T) {
		var markers []silencing.Marker
		for i := 1; i <= 50; i++ {
			markers = append(markers, silencing.Marker{
				Line: i,
				Rule: "SampleRule",
				Text: fmt.Sprintf("# credo:disable-for-next-line SampleRule %d", i),
			})
		}
		out := formatSilencingResult(silencing.Result{
			Rises: []silencing.Rise{{
				Files: []silencing.FileRise{{Path: "lib/many.ex", Markers: markers}},
			}},
		})
		lines := strings.Split(out, "\n")
		placeCount := 0
		for _, l := range lines {
			if strings.Contains(l, "lib/many.ex") {
				placeCount++
			}
		}
		if placeCount != 40 {
			t.Fatalf("got %d place lines, want 40:\n%s", placeCount, out)
		}
		if !strings.Contains(out, "10") {
			t.Fatalf("got output without remaining count 10:\n%s", out)
		}
		if !strings.HasSuffix(out, silencingClosingSentence) {
			t.Fatalf("got output without closing sentence:\n%s", out)
		}
	})

	t.Run("cuts long comment text at 160 runes", func(t *testing.T) {
		prefix := "# credo:disable-for-next-line SampleRule "
		longText := prefix + strings.Repeat("é", 160-len([]rune(prefix))) + "TAIL_BEYOND_160"
		out := formatSilencingResult(silencing.Result{
			Rises: []silencing.Rise{{
				Files: []silencing.FileRise{{
					Path:    "lib/long.ex",
					Markers: []silencing.Marker{{Line: 2, Rule: "SampleRule", Text: longText}},
				}},
			}},
		})
		if strings.Contains(out, "TAIL_BEYOND_160") {
			t.Fatalf("got output containing truncated tail:\n%s", out)
		}
		firstLine := strings.Split(out, "\n")[0]
		idx := strings.Index(firstLine, "# credo:disable-for-next-line")
		if idx < 0 {
			t.Fatalf("missing comment prefix in %q", firstLine)
		}
		got := len([]rune(firstLine[idx:]))
		if got != 160 {
			t.Fatalf("got %d comment runes, want 160", got)
		}
	})

	t.Run("lists lint configuration path", func(t *testing.T) {
		out := formatSilencingResult(silencing.Result{
			Configs: []silencing.ConfigChange{{Path: ".credo.exs", Change: "changed"}},
		})
		want := ".credo.exs\n" + silencingClosingSentence
		if out != want {
			t.Fatalf("got %q, want %q", out, want)
		}
	})
}

func TestAddedSilencingNotHostOrPreFailing(t *testing.T) {
	pass := verify.Pass{
		N: 1,
		Checks: []verify.CommandResult{{
			Name:   addedSilencingCheck,
			Status: 1,
			Output: "lib/a.ex:2: SampleRule # credo:disable-for-next-line SampleRule out of memory",
		}},
		Failing: []string{addedSilencingCheck},
	}
	if hostFailed(pass) {
		t.Fatal("got hostFailed=true for added-silencing with host-failure words, want false")
	}
	if hostFailedPass(pass) {
		t.Fatal("got hostFailedPass=true for added-silencing with host-failure words, want false")
	}
	b := &Attempt{
		State: State{
			CheckBaseline: []verify.CommandResult{{Name: addedSilencingCheck, Status: 1}},
		},
	}
	if got := b.preFailingChecks(); len(got) != 0 {
		t.Fatalf("got preFailingChecks %+v, want empty", got)
	}
}
