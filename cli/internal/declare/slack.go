// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"fmt"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/filechange"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// SlackPlaces gives tenants an empty place for their Slack webhook, once that was done in memory. saved gets what was written.
func SlackPlaces(root string, c entail.SlackChange, saved func(model.Saved)) syncplan.Part {
	s := slackPlaces(root, "Empty places for Slack webhooks", c, model.ListChange{Is: c.Changed, Changed: c.Changed})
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
func SlackPlacesNext(c entail.SlackChange) []output.Part {
	fill := output.Instruction{Action: fmt.Sprintf("fill in the webhook of %s with `sops edit %s`: `autark8s check` fails until then", printable.Enumerate(c.Changed), c.File)}
	return []output.Part{append(output.Next{fill}, Next(c.Ingest)...)}
}

// NoSlack takes names out of the Slack webhooks, once that was done in memory. saved gets what was written.
func NoSlack(root string, c entail.SlackChange, saved func(model.Saved)) syncplan.Part {
	s := slackPlaces(root, "Slack webhooks", c, model.ListChange{Changed: c.Changed})
	for _, name := range c.Unchanged {
		s.messages = append(s.messages, syncplan.Message{Text: printable.Name(name) + " has no place in the Slack webhooks"})
	}
	return s.part("slack", c.Files.Dirty(), c.Files, saved)
}

// NoSlackNext says what to do once the webhooks are gone, and what a push before the sync would do.
func NoSlackNext(c entail.SlackChange) []output.Part {
	parts := []output.Part{Next(c.Ingest)}
	if len(c.Cut) == 0 {
		return parts
	}
	has := "has"
	if len(c.Cut) > 1 {
		has = "have"
	}
	return append(parts, output.Message{Warning: true, Text: fmt.Sprintf("if you push before that sync, %s %s no Alertmanager until you push the sync", printable.Enumerate(c.Cut), has)})
}

func slackPlaces(root, title string, c entail.SlackChange, tenants model.ListChange) stated {
	return stated{title: title, changes: append(filechange.Of(root, c.Files.Changes()), listChange("the Slack webhooks", tenants))}
}
