// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package auction reads public Hetzner listings and watches for matching offers.
package auction

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

const directory = "hetzner-auction-watch"

func xdg(key, fallback string) (string, error) {
	root := os.Getenv(key)
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(home, fallback)
	}
	return filepath.Join(root, directory), nil
}

func configPath(path string) (string, error) {
	if path != "" {
		return path, nil
	}
	dir, err := xdg("XDG_CONFIG_HOME", ".config")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

func loadConfig(file string) (config, error) {
	path, err := configPath(file)
	if err != nil {
		return config{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return config{}, err
		}
		hint := "run autark8s hetzner auction init"
		if file != "" {
			hint += " with the same --config path"
		} else {
			hint += " or use --config"
		}
		return config{}, fmt.Errorf("%w (%s). See hetzner-auction-watch.example.toml at https://autark8s.org/docs/latest/cli/autark8s-hetzner-auction-watch/", err, hint)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return config{}, err
	}
	c, err := parseConfig(data)
	if err != nil {
		return config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

type config struct {
	dcs, cpus                                                 []string
	listedRAM, alertRAM, maxPrice, threshold                  float64
	baseMark, baseRAM, bigPrice, baseSingle, fastPrice, bonus float64
	userscript                                                bool
	marks                                                     map[string]marks
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func unsafeRune(r rune) bool { return !unicode.IsGraphic(r) }

// Display escapes terminal controls without changing the strings used for matching or history.
func Display(s string) string {
	if strings.IndexFunc(s, unsafeRune) < 0 {
		return s
	}
	return strconv.QuoteToGraphic(s)
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case float64:
		return x, finite(x)
	}
	return 0, false
}

func names(value any, key string) ([]string, error) {
	list, _ := value.([]any)
	if len(list) == 0 {
		return nil, fmt.Errorf("%s must be a nonempty list of names", key)
	}
	var result []string
	for _, item := range list {
		s, _ := item.(string)
		if strings.TrimSpace(s) == "" || Display(s) != s {
			return nil, fmt.Errorf("%s requires printable names", key)
		}
		result = append(result, s)
	}
	return result, nil
}

func parseConfig(data []byte) (config, error) {
	var c config
	var raw map[string]any
	if len(data) > maxBytes {
		return c, fmt.Errorf("config exceeds 16 MiB")
	}
	if err := toml.Unmarshal(data, &raw); err != nil {
		return c, err
	}
	get := func(key string) any {
		var value any = raw
		for _, part := range strings.Split(key, ".") {
			table, _ := value.(map[string]any)
			value = table[part]
		}
		return value
	}
	var err error
	c.dcs, err = names(get("listings.datacenters"), "listings.datacenters")
	if err != nil {
		return c, err
	}
	if v := get("alert.cpus"); v != nil {
		c.cpus, err = names(v, "alert.cpus")
		if err != nil {
			return c, err
		}
		for i, s := range c.cpus {
			c.cpus[i] = strings.ToLower(s)
		}
	}
	switch get("alert.order") {
	case "userscript":
		c.userscript = true
	case "none":
	default:
		return c, fmt.Errorf("alert.order must be userscript or none")
	}
	for _, field := range []struct {
		key      string
		dst      *float64
		positive bool
	}{
		{"listings.min_ram_gb", &c.listedRAM, false}, {"alert.min_ram_gb", &c.alertRAM, false},
		{"alert.max_price", &c.maxPrice, true}, {"alert.threshold", &c.threshold, false},
		{"baseline.big_memory.cpu_mark", &c.baseMark, true}, {"baseline.big_memory.ram_gb", &c.baseRAM, true},
		{"baseline.big_memory.price", &c.bigPrice, true}, {"baseline.fast_cores.single_thread", &c.baseSingle, true},
		{"baseline.fast_cores.price", &c.fastPrice, true}, {"baseline.fast_cores.ddr5_bonus", &c.bonus, true},
	} {
		n, ok := number(get(field.key))
		if !ok {
			return c, fmt.Errorf("%s must be a finite number", field.key)
		}
		if field.positive && n <= 0 {
			return c, fmt.Errorf("%s must be above zero", field.key)
		}
		*field.dst = n
	}
	table, ok := raw["passmark"].(map[string]any)
	if !ok {
		return c, fmt.Errorf("passmark must be a table of CPU score pairs")
	}
	c.marks = make(map[string]marks)
	models, err := orderedModels(data)
	if err != nil {
		return c, err
	}
	for _, cpu := range models {
		value := table[cpu]
		delete(table, cpu)
		pair, _ := value.([]any)
		if len(pair) != 2 {
			return c, fmt.Errorf("passmark.%s needs CPU Mark and single thread", cpu)
		}
		mark, a := number(pair[0])
		single, b := number(pair[1])
		if !a || !b {
			return c, fmt.Errorf("passmark.%s requires two finite scores", cpu)
		}
		c.marks[cpuKey(cpu)] = marks{mark, single}
	}
	if len(table) != 0 {
		cpu := slices.Min(slices.Collect(maps.Keys(table)))
		return c, fmt.Errorf("passmark.%s needs CPU Mark and single thread", cpu)
	}
	return c, nil
}

// The decoded map loses source order, which determines the first error and the last matching score.
func orderedModels(data []byte) ([]string, error) {
	var parser unstable.Parser
	parser.Reset(data)
	var models []string
	var table []string
	for parser.NextExpression() {
		n := parser.Expression()
		switch n.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = keyPath(n)
			if len(table) > 1 && table[0] == "passmark" {
				models = append(models, table[1])
			}
		case unstable.KeyValue:
			path := append(table, keyPath(n)...)
			if path[0] != "passmark" {
				continue
			}
			if len(path) >= 2 {
				models = append(models, path[1])
			} else if len(path) == 1 && n.Value().Kind == unstable.InlineTable {
				for it := n.Value().Children(); it.Next(); {
					models = append(models, keyPath(it.Node())[0])
				}
			}
		}
	}
	return models, parser.Error()
}

func keyPath(n *unstable.Node) []string {
	var path []string
	for it := n.Key(); it.Next(); {
		path = append(path, string(it.Node().Data))
	}
	return path
}
