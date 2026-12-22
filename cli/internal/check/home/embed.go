// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package home holds the checks and schemas shipped with the CLI.
package home

import "embed"

//go:embed all:check.d all:lib all:share
var FS embed.FS
