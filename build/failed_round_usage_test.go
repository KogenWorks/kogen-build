package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
)

func TestFailedExternalRoundUsageInTotals(t *testing.T) {
	t.Parallel()
	type round = func(int, context.Context, string, executor.Input) (executor.RoundResult, error)
	fails := func(usage executor.Usage) round {
		return func(int, context.Context, string, executor.Input) (executor.RoundResult, error) {
			return executor.RoundResult{Usage: usage}, executor.Fail(executor.ReasonFailed, "scripted failure")
		}
	}
	red := externalWritesApp("red\n", harnessUsage(100, 10, 40, 0.25))
	const (
		unknown  = `{"input":null,"cached":null,"output":null,"reasoning":null,"state":"unknown","source":"harness"}`
		oneRound = `{"input":100,"cached":10,"output":40,"reasoning":null,"state":"partial","source":"harness","cost_usd":0.25}`
	)
	cases := []struct {
		name   string
		rounds []round
		usage  string
		done   float64
		stop   string
	}{
		{"first round fails without usage", []round{fails(executor.Usage{})}, unknown, 0, "executor/failed"},
		{"first round fails with usage", []round{fails(harnessUsage(100, 10, 40, 0.25))}, oneRound, 0, "executor/failed"},
		{"later round fails with usage", []round{red, fails(harnessUsage(50, 5, 20, 0.25))},
			`{"input":150,"cached":15,"output":60,"reasoning":null,"state":"partial","source":"harness","cost_usd":0.5}`, 1, "executor/failed"},
		{"later round fails without usage", []round{red, fails(executor.Usage{})}, oneRound, 1, "executor/failed"},
		{"later round fails with a usage without figures", []round{red, fails(executor.Usage{State: executor.UsageUnknown, Source: executor.UsageHarness})},
			oneRound, 1, "executor/failed"},
		{"finished round changes a protected file", []round{func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
			if err := os.WriteFile(filepath.Join(root, project.FeaturePath(testSlug)), []byte(testFeature+"# changed\n"), 0o644); err != nil {
				return executor.RoundResult{}, err
			}
			return executor.RoundResult{Usage: harnessUsage(100, 10, 40, 0.25)}, nil
		}}, oneRound, 0, "candidate/baseline_changed"},
		{"round with an unknown ending", []round{func(int, context.Context, string, executor.Input) (executor.RoundResult, error) {
			return executor.RoundResult{Ending: "surprise", Usage: harnessUsage(100, 10, 40, 0.25)}, nil
		}}, oneRound, 0, "executor/protocol"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.useExecutor("")
			f := newFakeExecutor(t, func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
				return tc.rounds[n-1](n, ctx, root, in)
			})
			a := e.build(withExecutor(f, nil))
			if a.exit != 1 {
				t.Fatalf("exit got %d, want 1\n%s", a.exit, a.shown())
			}
			contains(t, "stdout", a.out.String(), tc.stop+": ")
			state, ok := e.result(e.onlyRun())["executor"].(map[string]any)
			if !ok {
				t.Fatalf("got no executor in result.json\n%s", a.shown())
			}
			var want map[string]any
			if err := json.Unmarshal([]byte(tc.usage), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(state["usage"], want) {
				t.Errorf("usage got %v, want %v", state["usage"], want)
			}
			eq(t, "rounds", state["rounds"], any(tc.done))
		})
	}
}
