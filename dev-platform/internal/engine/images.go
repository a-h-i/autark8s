// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// intakeImage writes the image a user named onto a new raw file, reading the user's file once and checking and
// copying only the engine's private copy of it.
func (e *Engine) intakeImage(ctx context.Context, image, to string, capacityGiB int) error {
	own := filepath.Join(filepath.Dir(to), "image"+filepath.Ext(image))
	defer os.Remove(own)
	if err := privateCopy(ctx, image, own); err != nil {
		return err
	}
	read, err := e.images.Inspect(ctx, own)
	if err == nil {
		err = holdImage(image, read, capacityGiB)
	}
	if err == nil {
		err = e.images.CopyRaw(ctx, read, to)
	}
	return asImage(err, own, image)
}

// holdImage holds an image to what a server's first drive takes: qcow2 or raw, standing alone, and no larger.
func holdImage(name string, image Image, capacityGiB int) error {
	switch {
	case image.Format != "qcow2" && image.Format != "raw":
		return fail(protocol.CodeInvalid, "the image %s is %s, not qcow2 or raw", name, image.Format)
	case image.Backing != "":
		return fail(protocol.CodeInvalid, "the image %s has a backing file, %s: give an image that stands alone", name, image.Backing)
	case image.Specific.Data.DataFile != "":
		return fail(protocol.CodeInvalid, "the image %s keeps its data in another file, %s: give an image that stands alone", name, image.Specific.Data.DataFile)
	case image.Size > gib(capacityGiB):
		return fail(protocol.CodeInvalid, "the image %s needs a first drive of %d GiB or more", name, (image.Size+gib(1)-1)>>30)
	}
	return nil
}

// asImage names the user's image in place of the engine's private copy in an error from reading the copy.
func asImage(err error, own, image string) error {
	var failed *protocol.Error
	if !errors.As(err, &failed) {
		return err
	}
	named := *failed
	named.Message = strings.ReplaceAll(failed.Message, own, image)
	return &named
}
