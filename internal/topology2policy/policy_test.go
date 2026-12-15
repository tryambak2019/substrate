// Copyright 2026 The Agent Substrate Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package topology2policy

import (
	"testing"
	"time"
)

func signal(sequence uint64, kind SignalKind) Signal {
	return Signal{
		Version:        1,
		ID:             "signal",
		PublisherEpoch: "router-start-a",
		Sequence:       sequence,
		Kind:           kind,
		Atespace:       "tenant-a",
		ActorName:      "actor-a",
		ActorUID:       "uid-a",
		SessionKey:     "session-a",
	}
}

func TestWaitSuspendsAndToolStartResumes(t *testing.T) {
	engine, err := New(100 * time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	wait := signal(1, SignalSessionWaits)
	wait.WaitEstimate = 500 * time.Millisecond
	result, err := engine.Apply(wait)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Decisions[0].Action; got != ActionSuspend {
		t.Fatalf("wait action = %q, want %q", got, ActionSuspend)
	}
	result, err = engine.Apply(signal(2, SignalToolCallStarted))
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Decisions[0].Action; got != ActionResume {
		t.Fatalf("tool action = %q, want %q", got, ActionResume)
	}
}

func TestSaturationHoldsResumeUntilCapacityReturns(t *testing.T) {
	engine, err := New(time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	saturated := signal(1, SignalInferencePoolCapacity)
	saturated.Saturated = true
	if _, err := engine.Apply(saturated); err != nil {
		t.Fatal(err)
	}
	result, err := engine.Apply(signal(2, SignalToolCallStarted))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Decisions) != 0 {
		t.Fatalf("held resume produced %d decisions", len(result.Decisions))
	}
	available := signal(3, SignalInferencePoolCapacity)
	result, err = engine.Apply(available)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Decisions) != 1 || result.Decisions[0].Action != ActionResume {
		t.Fatalf("capacity decisions = %#v, want one resume", result.Decisions)
	}
}

func TestDuplicateAndGapDetection(t *testing.T) {
	engine, err := New(time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	ended := signal(1, SignalTurnEnded)
	ended.TurnEndReason = "completed"
	if _, err := engine.Apply(ended); err != nil {
		t.Fatal(err)
	}
	duplicate, err := engine.Apply(ended)
	if err != nil {
		t.Fatal(err)
	}
	if !duplicate.Duplicate {
		t.Fatal("duplicate signal was accepted")
	}
	third := ended
	third.ID = "signal-3"
	third.Sequence = 3
	gap, err := engine.Apply(third)
	if err != nil {
		t.Fatal(err)
	}
	if !gap.Gap || gap.Expected != 2 {
		t.Fatalf("gap result = %#v, want expected sequence 2", gap)
	}
}

func TestGapFailsClosedUntilCapacityIsObserved(t *testing.T) {
	engine, err := New(time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Apply(signal(1, SignalToolCallStarted)); err != nil {
		t.Fatal(err)
	}
	gap := signal(3, SignalToolCallStarted)
	result, err := engine.Apply(gap)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Gap || len(result.Decisions) != 0 {
		t.Fatalf("gap result = %#v, want no transition", result)
	}
	held, err := engine.Apply(signal(4, SignalToolCallStarted))
	if err != nil {
		t.Fatal(err)
	}
	if len(held.Decisions) != 0 {
		t.Fatalf("post-gap resume was not held: %#v", held)
	}
	available := signal(5, SignalInferencePoolCapacity)
	released, err := engine.Apply(available)
	if err != nil {
		t.Fatal(err)
	}
	if len(released.Decisions) != 1 || released.Decisions[0].Action != ActionResume {
		t.Fatalf("capacity release = %#v, want held resume", released)
	}
}

func TestNewEpochResetsSequenceAndFallbackSuspends(t *testing.T) {
	engine, err := New(time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	first := signal(8, SignalToolCallStarted)
	if _, err := engine.Apply(first); err != nil {
		t.Fatal(err)
	}
	first.PublisherEpoch = "router-start-b"
	first.Sequence = 1
	result, err := engine.Apply(first)
	if err != nil {
		t.Fatal(err)
	}
	if result.Gap || result.Duplicate {
		t.Fatalf("new epoch result = %#v", result)
	}
	fallback, err := engine.TimerFallback("session-a", "idle_timer")
	if err != nil {
		t.Fatal(err)
	}
	if fallback.Action != ActionSuspend {
		t.Fatalf("fallback action = %q, want %q", fallback.Action, ActionSuspend)
	}
}

func TestInterleavedPublishersKeepIndependentSequenceState(t *testing.T) {
	engine, err := New(time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	fromA := signal(1, SignalToolCallStarted)
	if _, err := engine.Apply(fromA); err != nil {
		t.Fatal(err)
	}
	fromB := fromA
	fromB.ID = "signal-b"
	fromB.PublisherEpoch = "router-start-b"
	if result, err := engine.Apply(fromB); err != nil || result.Gap || result.Duplicate {
		t.Fatalf("first signal from publisher B = %#v, %v", result, err)
	}
	duplicate, err := engine.Apply(fromA)
	if err != nil {
		t.Fatal(err)
	}
	if !duplicate.Duplicate || duplicate.Expected != 2 {
		t.Fatalf("publisher A duplicate = %#v, want duplicate with expected sequence 2", duplicate)
	}
	fromA.ID = "signal-a-2"
	fromA.Sequence = 2
	if result, err := engine.Apply(fromA); err != nil || result.Gap || result.Duplicate {
		t.Fatalf("second signal from publisher A = %#v, %v", result, err)
	}
}

func TestRejectsIncompleteAndInvalidSignals(t *testing.T) {
	engine, err := New(time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	invalid := signal(1, SignalKind("unknown"))
	if _, err := engine.Apply(invalid); err == nil {
		t.Fatal("unknown signal kind was accepted")
	}
	ended := signal(1, SignalTurnEnded)
	if _, err := engine.Apply(ended); err == nil {
		t.Fatal("turn end without reason was accepted")
	}
	if _, err := engine.TimerFallback("", "idle_timer"); err == nil {
		t.Fatal("fallback without session was accepted")
	}
}
