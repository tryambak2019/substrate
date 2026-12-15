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

// Command topology2-smoke-token mints one five-minute actor token from an
// authority pool supplied on stdin. It is deliberately outside kubectl-ate:
// this is a cluster-admin qualification tool, not a public token-minting API.
// It never reads Kubernetes and never writes the pool or token to disk.
package main

import (
	"crypto/rand"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"go.ate.dev/substrate/internal/actoridjwt"
	"go.ate.dev/substrate/internal/localjwtauthority"
)

func main() {
	atespace := flag.String("atespace", "", "actor atespace")
	actorName := flag.String("actor", "", "actor name")
	actorUID := flag.String("uid", "", "actor UID")
	issuer := flag.String("issuer", "https://idp.ate-system.svc", "exact actor-token issuer")
	audience := flag.String("audience", "llm-d-router", "single required audience")
	flag.Parse()
	if *atespace == "" || *actorName == "" || *actorUID == "" || *issuer == "" || *audience == "" {
		fmt.Fprintln(os.Stderr, "atespace, actor, uid, issuer, and audience are required")
		os.Exit(2)
	}

	wire, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	if err != nil {
		fatal("read authority pool", err)
	}
	pool, err := localjwtauthority.Unmarshal(wire)
	if err != nil {
		fatal("parse authority pool", err)
	}
	now := time.Now().Truncate(time.Second)
	token, err := pool.SignJWT(&actoridjwt.Claims{
		Kind:       actoridjwt.KindActor,
		Issuer:     *issuer,
		Subject:    "actor/" + *atespace + "/" + *actorName,
		Audiences:  []string{*audience},
		IssuedAt:   now,
		NotBefore:  now.Add(-30 * time.Second),
		Expiration: now.Add(5 * time.Minute),
		JTI:        rand.Text(),
		Substrate: actoridjwt.SubstrateClaims{
			Atespace:  *atespace,
			ActorName: *actorName,
			ActorUID:  *actorUID,
		},
	})
	if err != nil {
		fatal("sign token", err)
	}
	if _, err := fmt.Fprintln(os.Stdout, token); err != nil {
		fatal("write token", err)
	}
}

func fatal(action string, err error) {
	fmt.Fprintf(os.Stderr, "%s: %v\n", action, err)
	os.Exit(1)
}
