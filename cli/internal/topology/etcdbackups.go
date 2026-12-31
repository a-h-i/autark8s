// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/robfig/cron/v3"
)

// EtcdBackups is etcd.backups of a cluster's topology file: when its etcd snapshots are taken, and where they go.
type EtcdBackups struct {
	Schedule string `yaml:"schedule"`
	S3       struct {
		Bucket   string `yaml:"bucket"`
		Endpoint string `yaml:"endpoint"`
		Region   string `yaml:"region"`
	} `yaml:"s3"`
	// Recipients are the age recipients a snapshot is encrypted to; none stands for the project's admins.
	Recipients []string `yaml:"recipients"`
}

// Store is the host and the port of the object store.
func (b EtcdBackups) Store() (host string, port int, err error) {
	u, err := url.Parse(b.S3.Endpoint)
	if err != nil {
		return "", 0, err
	}
	if u.Port() == "" {
		return u.Hostname(), 443, nil
	}
	port, err = strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("%s is not a port", u.Port())
	}
	return u.Hostname(), port, nil
}

// checkEtcdBackups refuses a schedule and an endpoint that the schema lets through and that can't work, in the content of a
// cluster's topology file.
func checkEtcdBackups(path string, doc map[string]any) error {
	etcd, _ := doc["etcd"].(map[string]any)
	backups, stated := etcd["backups"].(map[string]any)
	if !stated {
		return nil
	}
	schedule := backups["schedule"].(string)
	times, err := cron.ParseStandard(schedule)
	if err != nil {
		return fmt.Errorf("%s: etcd.backups.schedule: %w", path, err)
	}
	if times.Next(time.Now()).IsZero() {
		return fmt.Errorf("%s: etcd.backups.schedule: %q is a time that never comes", path, schedule)
	}
	var b EtcdBackups
	b.S3.Endpoint = backups["s3"].(map[string]any)["endpoint"].(string)
	if _, _, err := b.Store(); err != nil {
		return fmt.Errorf("%s: etcd.backups.s3.endpoint: %w", path, err)
	}
	return nil
}
