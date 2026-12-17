// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package azure

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/runtime"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/dns/armdns"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// deletePoll is how often a running zone deletion is asked after.
const deletePoll = 2 * time.Second

func (p *provider) getZone(ctx context.Context, name string) (armdns.Zone, error) {
	response, err := p.zones.Get(ctx, p.ResourceGroup, name, nil)
	return response.Zone, failed(err, "reading the zone %s", name)
}

func (p *provider) Zone(ctx context.Context, name string) (*adiv1.Zone, error) {
	zone, err := p.getZone(ctx, name)
	if err != nil {
		return nil, err
	}
	return describe(name, zone), nil
}

func (p *provider) EnsureZone(ctx context.Context, name string) (*adiv1.Zone, bool, error) {
	found, err := p.Zone(ctx, name)
	if !isNotFound(err) {
		return found, false, err
	}
	response, err := p.zones.CreateOrUpdate(ctx, p.ResourceGroup, name, armdns.Zone{Location: to.Ptr("global")},
		&armdns.ZonesClientCreateOrUpdateOptions{IfNoneMatch: to.Ptr("*")})
	if changedMeanwhile(err) {
		found, err = p.Zone(ctx, name)
		return found, false, err
	}
	if err != nil {
		return nil, false, failed(err, "making the zone %s", name)
	}
	return describe(name, response.Zone), true, nil
}

func (p *provider) DeleteZone(ctx context.Context, name string) error {
	poller, err := p.zones.BeginDelete(ctx, p.ResourceGroup, name, nil)
	if err == nil {
		_, err = poller.PollUntilDone(ctx, &runtime.PollUntilDoneOptions{Frequency: deletePoll})
	}
	if err = failed(err, "deleting the zone %s", name); isNotFound(err) {
		return nil
	}
	return err
}

func describe(name string, zone armdns.Zone) *adiv1.Zone {
	described := &adiv1.Zone{Name: name}
	if zone.Properties != nil {
		for _, server := range zone.Properties.NameServers {
			described.NameServers = append(described.NameServers, value(server))
		}
	}
	return described
}

// changedMeanwhile says whether a conditional write found something else than the read before it.
func changedMeanwhile(err error) bool {
	var response *azcore.ResponseError
	return errors.As(err, &response) && response.StatusCode == http.StatusPreconditionFailed
}

// value is what a pointer of Azure's models points to, or the zero value.
func value[T any](pointer *T) T {
	if pointer == nil {
		return *new(T)
	}
	return *pointer
}
