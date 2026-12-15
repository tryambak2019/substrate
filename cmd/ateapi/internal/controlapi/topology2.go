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

package controlapi

import (
	"context"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/internal/apierror"
	"go.ate.dev/substrate/internal/topology2policy"
)

type topology2ActorControl interface {
	SuspendActor(context.Context, *ateapi.SuspendActorRequest) (*ateapi.SuspendActorResponse, error)
	ResumeActor(context.Context, *ateapi.ResumeActorRequest) (*ateapi.ResumeActorResponse, error)
}

// ApplyTopology2Signal evaluates one authenticated router observation and
// applies its actor transition through the same production workflows as the
// public SuspendActor and ResumeActor RPCs.
func (s *RPCService) ApplyTopology2Signal(ctx context.Context, req *ateapi.Topology2SignalRequest) (*ateapi.Topology2SignalResponse, error) {
	result, err := s.topology2.Apply(topology2policy.Signal{
		Version:        int(req.GetVersion()),
		ID:             req.GetId(),
		PublisherEpoch: req.GetPublisherEpoch(),
		Sequence:       req.GetSequence(),
		Kind:           topology2policy.SignalKind(req.GetKind()),
		Atespace:       req.GetAtespace(),
		ActorName:      req.GetActorName(),
		ActorUID:       req.GetActorUid(),
		SessionKey:     req.GetSessionKey(),
		WaitEstimate:   time.Duration(req.GetWaitEstimateMillis()) * time.Millisecond,
		Saturated:      req.GetSaturated(),
		TurnEndReason:  req.GetTurnEndReason(),
	})
	if err != nil {
		return nil, apierror.InvalidArgument("invalid topology-2 signal: %v", err)
	}

	response := &ateapi.Topology2SignalResponse{
		Duplicate:        result.Duplicate,
		Gap:              result.Gap,
		ExpectedSequence: result.Expected,
	}
	for _, decision := range result.Decisions {
		if err := s.applyTopology2Decision(ctx, decision); err != nil {
			return nil, err
		}
		response.Decisions = append(response.Decisions, &ateapi.Topology2Decision{
			Action:     string(decision.Action),
			SessionKey: decision.SessionKey,
			SignalId:   decision.SignalID,
			Reason:     decision.Reason,
		})
	}
	return response, nil
}

func (s *RPCService) applyTopology2Decision(ctx context.Context, decision topology2policy.Decision) error {
	actor := &ateapi.ObjectRef{Atespace: decision.Atespace, Name: decision.ActorName}
	switch decision.Action {
	case topology2policy.ActionNone:
		return nil
	case topology2policy.ActionSuspend:
		_, err := s.topology2Control.SuspendActor(ctx, &ateapi.SuspendActorRequest{
			Actor: actor,
			Options: &ateapi.SuspendOptions{
				Uid:  decision.ActorUID,
				Mode: ateapi.DurabilityMode_DURABILITY_MODE_ASYNCHRONOUS,
			},
		})
		return err
	case topology2policy.ActionResume:
		_, err := s.topology2Control.ResumeActor(ctx, &ateapi.ResumeActorRequest{
			Actor:   actor,
			Options: &ateapi.ResumeActorRequest_Options{Uid: decision.ActorUID},
		})
		return err
	default:
		return apierror.Internal("topology-2 policy returned unknown action %q", decision.Action)
	}
}
