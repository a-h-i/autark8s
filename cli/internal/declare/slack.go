// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"fmt"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// SlackPlaces gives tenants an empty place for their Slack webhook, once that was done in memory. saved gets what was written.
func SlackPlaces(c entail.SlackChange, saved func(model.Saved)) syncplan.Part {
	s := stated{title: "Slack: an empty place for the webhook of " + named(c.Changed) + ", in " + c.File}
	if c.Keys == nil {
		s.lines = []string{"the file is new, and the kustomization beside it lists it"}
	}
	for _, name := range c.Unchanged {
		text := printable.Name(name) + " has a place for its Slack webhook already"
		if !c.Keys[name] {
			text += ", and it is empty: fill it in with `sops edit " + c.File + "`, and run `autark8s cluster sync " + c.Ingest + "`"
		}
		s.messages = append(s.messages, syncplan.Message{Text: text})
	}
	return s.part("slack", c.Files.Dirty(), c.Files, saved)
}

// SlackPlacesNext says what to do once the places are there.
func SlackPlacesNext(c entail.SlackChange) syncplan.Message {
	return syncplan.Message{Text: fmt.Sprintf("next: fill in the webhook of %s with `sops edit %s`, then run `autark8s cluster sync %s`, then commit and push. `autark8s check` fails while one is empty", named(c.Changed), c.File, c.Ingest)}
}

// NoSlack takes names out of the Slack webhooks, once that was done in memory. saved gets what was written.
func NoSlack(c entail.SlackChange, saved func(model.Saved)) syncplan.Part {
	s := stated{title: "Slack: the webhook of " + named(c.Changed) + " is taken out of " + c.File}
	if len(c.Changed) == len(c.Keys) {
		s.lines = []string{"the file goes with its last webhook, and so does its entry in the kustomization beside it"}
	}
	for _, name := range c.Unchanged {
		s.messages = append(s.messages, syncplan.Message{Text: printable.Name(name) + " has no place in the Slack webhooks"})
	}
	return s.part("slack", c.Files.Dirty(), c.Files, saved)
}

// NoSlackNext says what to do once the webhooks are gone, and what a push before the sync would do.
func NoSlackNext(c entail.SlackChange) syncplan.Message {
	if len(c.Cut) == 0 {
		return Next(c.Ingest)
	}
	has := "has"
	if len(c.Cut) > 1 {
		has = "have"
	}
	return syncplan.Message{Text: fmt.Sprintf("Run autark8s cluster sync %s before you push. If you push first, %s %s no Alertmanager until you push the sync.", c.Ingest, named(c.Cut), has)}
}

func named(names []string) string {
	var shown []string
	for _, name := range names {
		shown = append(shown, printable.Name(name))
	}
	return strings.Join(shown, ", ")
}
