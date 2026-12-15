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

// Package topology2policy evaluates advisory router facts for actor lifecycle policy.
package topology2policy

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// SignalKind identifies a router fact consumed by the policy.
type SignalKind string

const (
	SignalSessionWaits          SignalKind = "session_waits"
	SignalToolCallStarted       SignalKind = "tool_call_started"
	SignalTurnEnded             SignalKind = "turn_ended"
	SignalInferencePoolCapacity SignalKind = "inference_pool_saturation"
)

// Action is an actor lifecycle request produced by the policy.
type Action string

const (
	ActionNone    Action = "none"
	ActionSuspend Action = "suspend"
	ActionResume  Action = "resume"
)

// Signal is one versioned router fact. Sequence is monotonic within one
// publisher epoch.
type Signal struct {
	Version        int
	ID             string
	PublisherEpoch string
	Sequence       uint64
	Kind           SignalKind
	Atespace       string
	ActorName      string
	ActorUID       string
	SessionKey     string
	WaitEstimate   time.Duration
	Saturated      bool
	TurnEndReason  string
}

// Decision records the policy result and the signal that caused it.
type Decision struct {
	Action     Action
	Atespace   string
	ActorName  string
	ActorUID   string
	SessionKey string
	SignalID   string
	Reason     string
}

// Result describes delivery and any actor lifecycle requests.
type Result struct {
	Duplicate bool
	Gap       bool
	Expected  uint64
	Decisions []Decision
}

// Engine evaluates facts from the authenticated router publishers in one
// cluster. Sequence ordering is independent for each publisher epoch.
type Engine struct {
	mu            sync.Mutex
	waitThreshold time.Duration
	lastSequences map[string]uint64
	saturated     bool
	heldResumes   map[string]Signal
}

// New returns a policy engine. waitThreshold must be positive.
func New(waitThreshold time.Duration) (*Engine, error) {
	if waitThreshold <= 0 {
		return nil, errors.New("wait threshold must be positive")
	}
	return &Engine{
		waitThreshold: waitThreshold,
		lastSequences: make(map[string]uint64),
		heldResumes:   make(map[string]Signal),
	}, nil
}

// Apply validates and evaluates one advisory fact.
func (e *Engine) Apply(signal Signal) (Result, error) {
	if err := validate(signal); err != nil {
		return Result{}, err
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	lastSequence := e.lastSequences[signal.PublisherEpoch]
	result := Result{Expected: lastSequence + 1}
	if signal.Sequence <= lastSequence {
		result.Duplicate = true
		return result, nil
	}
	result.Gap = signal.Sequence > lastSequence+1
	e.lastSequences[signal.PublisherEpoch] = signal.Sequence
	if result.Gap {
		// Missing advisory state can make a resume unsafe. Drop held decisions
		// and require a fresh capacity observation before any later resume.
		e.saturated = true
		clear(e.heldResumes)
		return result, nil
	}

	switch signal.Kind {
	case SignalSessionWaits:
		if signal.WaitEstimate >= e.waitThreshold {
			result.Decisions = []Decision{decision(ActionSuspend, signal, "model_wait")}
		}
	case SignalToolCallStarted:
		if e.saturated {
			e.heldResumes[signal.SessionKey] = signal
			return result, nil
		}
		result.Decisions = []Decision{decision(ActionResume, signal, "tool_call")}
	case SignalTurnEnded:
		result.Decisions = []Decision{decision(ActionNone, signal, signal.TurnEndReason)}
	case SignalInferencePoolCapacity:
		e.saturated = signal.Saturated
		if !e.saturated {
			result.Decisions = make([]Decision, 0, len(e.heldResumes))
			for sessionKey, held := range e.heldResumes {
				result.Decisions = append(result.Decisions, decision(ActionResume, held, "capacity_available"))
				delete(e.heldResumes, sessionKey)
			}
		}
	}
	return result, nil
}

// TimerFallback requests suspension when the advisory stream misses a wait
// signal. The actor controller remains responsible for applying the request.
func (e *Engine) TimerFallback(sessionKey, cause string) (Decision, error) {
	if sessionKey == "" || cause == "" {
		return Decision{}, errors.New("session key and cause are required")
	}
	return Decision{Action: ActionSuspend, SessionKey: sessionKey, Reason: cause}, nil
}

func decision(action Action, signal Signal, reason string) Decision {
	return Decision{
		Action:     action,
		Atespace:   signal.Atespace,
		ActorName:  signal.ActorName,
		ActorUID:   signal.ActorUID,
		SessionKey: signal.SessionKey,
		SignalID:   signal.ID,
		Reason:     reason,
	}
}

func validate(signal Signal) error {
	if signal.Version != 1 {
		return fmt.Errorf("unsupported signal version %d", signal.Version)
	}
	if signal.ID == "" || signal.PublisherEpoch == "" || signal.Sequence == 0 {
		return errors.New("signal ID, publisher epoch, and sequence are required")
	}
	if signal.Atespace == "" || signal.ActorName == "" || signal.ActorUID == "" || signal.SessionKey == "" {
		return errors.New("actor identity and session key are required")
	}
	switch signal.Kind {
	case SignalSessionWaits:
		if signal.WaitEstimate < 0 {
			return errors.New("wait estimate must not be negative")
		}
	case SignalToolCallStarted, SignalInferencePoolCapacity:
	case SignalTurnEnded:
		if signal.TurnEndReason == "" {
			return errors.New("turn end reason is required")
		}
	default:
		return fmt.Errorf("unknown signal kind %q", signal.Kind)
	}
	return nil
}
