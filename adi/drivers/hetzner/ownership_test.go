// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// ownershipNames makes, lists and deletes records at the names of external-dns's ownership records, with the prefix
// _%{record_type}-owner. and the wildcard word _wildcard: those of a zone's apex, a host and a wildcard.
func ownershipNames(t *testing.T, conn grpc.ClientConnInterface, account *adiv1.Provider, zone string) {
	driver := adiv1.NewDriverClient(conn)
	wanted := map[string]*adiv1.RecordSet{}
	var creates, deletes []*adiv1.Change
	for _, name := range []string{"_a-owner.", "_aaaa-owner.", "_cname-owner.adi-host.", "_a-owner._wildcard.", "_a-owner._wildcard.adi-apps."} {
		set := &adiv1.RecordSet{
			Name: name + zone, Type: "TXT", Ttl: 300,
			Values: []string{"heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/apps/web"},
		}
		wanted[set.GetName()] = set
		creates = append(creates, &adiv1.Change{Change: &adiv1.Change_Create{Create: set}})
		deletes = append(deletes, &adiv1.Change{Change: &adiv1.Change_Delete{Delete: set}})
	}
	apply := func(changes []*adiv1.Change) {
		t.Helper()
		retryApply(t, func() error {
			_, err := driver.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account, Zone: zone, Changes: changes})
			return err
		})
	}
	held := func() map[string]*adiv1.RecordSet {
		t.Helper()
		response, err := driver.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account, Zone: zone})
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]*adiv1.RecordSet{}
		for _, set := range response.GetRecords() {
			if wanted[set.GetName()] != nil {
				found[set.GetName()] = set
			}
		}
		return found
	}
	apply(creates)
	listed := held()
	for name, set := range wanted {
		if !proto.Equal(listed[name], set) {
			t.Errorf("%s is listed as %v", name, listed[name])
		}
	}
	apply(deletes)
	if left := held(); len(left) > 0 {
		t.Errorf("after the delete the zone holds %v", left)
	}
}
