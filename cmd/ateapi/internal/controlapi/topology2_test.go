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
	"testing"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/internal/topology2policy"
)

type recordingTopology2Control struct {
	suspends []*ateapi.SuspendActorRequest
	resumes  []*ateapi.ResumeActorRequest
}

func (c *recordingTopology2Control) SuspendActor(_ context.Context, request *ateapi.SuspendActorRequest) (*ateapi.SuspendActorResponse, error) {
	c.suspends = append(c.suspends, request)
	return &ateapi.SuspendActorResponse{}, nil
}

func (c *recordingTopology2Control) ResumeActor(_ context.Context, request *ateapi.ResumeActorRequest) (*ateapi.ResumeActorResponse, error) {
	c.resumes = append(c.resumes, request)
	return &ateapi.ResumeActorResponse{}, nil
}

func TestTopology2PolicyDrivesProductionActorControlSurface(t *testing.T) {
	engine, err := topology2policy.New(time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	control := new(recordingTopology2Control)
	service := &RPCService{topology2: engine, topology2Control: control}
	signal := func(sequence uint64, kind string) *ateapi.Topology2SignalRequest {
		return &ateapi.Topology2SignalRequest{
			Version: 1, Id: kind, PublisherEpoch: "epoch-a", Sequence: sequence, Kind: kind,
			Atespace: "tenant-a", ActorName: "actor-a", ActorUid: "uid-a", SessionKey: "session-a",
		}
	}
	wait := signal(1, string(topology2policy.SignalSessionWaits))
	wait.WaitEstimateMillis = 10
	if _, err := service.ApplyTopology2Signal(t.Context(), wait); err != nil {
		t.Fatal(err)
	}
	if len(control.suspends) != 1 || control.suspends[0].GetOptions().GetUid() != "uid-a" {
		t.Fatalf("suspend requests = %#v, want one UID-guarded request", control.suspends)
	}
	if _, err := service.ApplyTopology2Signal(t.Context(), signal(2, string(topology2policy.SignalToolCallStarted))); err != nil {
		t.Fatal(err)
	}
	if len(control.resumes) != 1 || control.resumes[0].GetOptions().GetUid() != "uid-a" {
		t.Fatalf("resume requests = %#v, want one UID-guarded request", control.resumes)
	}
}
