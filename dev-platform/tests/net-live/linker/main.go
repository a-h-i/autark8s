// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command linker asks the network daemon for a namespace's link, with a descriptor of any file, and prints the link, or
// the code and the message of the refusal: linker <namespace> <file> <resolver> <gateway>...
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) < 5 {
		log.Fatal("usage: linker <namespace> <file> <resolver> <gateway>...")
	}
	file, err := os.Open(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	var spec protocol.LinkSpec
	if spec.Resolver, err = netip.ParseAddrPort(os.Args[3]); err != nil {
		log.Fatal(err)
	}
	for _, arg := range os.Args[4:] {
		gateway, err := netip.ParsePrefix(arg)
		if err != nil {
			log.Fatal(err)
		}
		spec.Gateways = append(spec.Gateways, gateway)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	link, err := protocol.NewNetClient(protocol.NetSocket).MakeLink(ctx, os.Args[1], file, spec)
	var refusal *protocol.Error
	if errors.As(err, &refusal) {
		fmt.Printf("%s: %s\n", refusal.Code, refusal.Message)
		os.Exit(1)
	}
	if err != nil {
		log.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(link); err != nil {
		log.Fatal(err)
	}
}
