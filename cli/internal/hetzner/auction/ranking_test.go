// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"math"
	"os"
	"strings"
	"testing"
)

func read(t testing.TB, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func sample(t *testing.T) config {
	t.Helper()
	c, err := parseConfig(read(t, "../../../../autark8s-tools/share/hetzner-auction-watch.example.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestValues(t *testing.T) {
	c := sample(t)
	c.marks["test"] = marks{51121, 3854}
	for _, tc := range []struct {
		ram, ddr         int
		price, Big, Fast float64
	}{
		{128, 4, 137, 1, .8 * 99 / 137}, {256, 4, 137, 2, .8 * 99 / 137}, {128, 5, 99, 137.0 / 99, 1}, {128, 4, 99, 137.0 / 99, .8}, {128, 5, 198, 137.0 / 198, .5},
	} {
		s := listing{CPU: "Te st", RAM: tc.ram, DDR: tc.ddr, Price: tc.price}
		v := c.score(s)
		if math.Abs(v.Big-tc.Big) > 1e-12 || math.Abs(v.Fast-tc.Fast) > 1e-12 {
			t.Errorf("%+v => %+v", tc, v)
		}
	}
}

func TestSelection(t *testing.T) {
	c := sample(t)
	c.cpus = []string{"epyc", "ryzen 9"}
	s := listing{CPU: "AMD EPYC 7502", RAM: 128, Price: 137, DC: "FSN1", Disks: []string{"HDD"}}
	c.maxPrice = 137
	c.threshold = 0
	for _, tc := range []struct {
		cpu   string
		ram   int
		price float64
		want  bool
	}{
		{s.CPU, 128, 137, true}, {s.CPU, 127, 137, false}, {s.CPU, 256, 137.01, false}, {"RyZEN 9 unknown", 128, 137, true}, {"Ryzen9", 128, 137, false}, {"Other", 128, 137, false}, {"EPYC unknown", 128, 137.01, false},
	} {
		s.CPU, s.RAM, s.Price = tc.cpu, tc.ram, tc.price
		if got := c.hit(c.score(s)); got != tc.want {
			t.Errorf("%+v hit=%v", tc, got)
		}
	}
	c.cpus = nil
	if c.hit(c.score(s)) {
		t.Fatal("unscored without explicit family")
	}
	s.CPU = "Intel Xeon Gold 5412U"
	s.Price = 50
	if !c.hit(c.score(s)) {
		t.Fatal("Known model with omitted families")
	}
	s.CPU = "AMD EPYC 7502"
	s.Price = 137
	c.maxPrice = 400
	c.marks[cpuKey(s.CPU)] = marks{51120, 99999}
	if c.hit(c.score(s)) {
		t.Fatal("below memory boundary")
	}
}

func TestFeed(t *testing.T) {
	data := read(t, "testdata/replay/53.json")
	rows, err := decodeFeed(data)
	if err != nil || len(rows) != 4 || rows[0].Price != 86.7 {
		t.Fatalf("%v %v", rows, err)
	}
	for _, bad := range []string{"{}", "null", string(data) + "{}", strings.Replace(string(data), "3133473", "3132443", 1), strings.Replace(string(data), "Intel Core i7-6700", "", 1)} {
		if rows, err := decodeFeed([]byte(bad)); err == nil || len(rows) > 0 {
			t.Errorf("accepted malformed feed %v", rows)
		}
	}
}

func FuzzFeed(f *testing.F) {
	f.Add(read(f, "testdata/replay/53.json"))
	f.Add([]byte(single(85)))
	f.Add([]byte(`{"server":[{}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		rows, err := decodeFeed(b)
		if err != nil && len(rows) > 0 {
			t.Fatal("partial feed")
		}
		for _, s := range rows {
			if s.ID <= 0 || s.Price <= 0 || !finite(s.Price) {
				t.Fatal(s)
			}
		}
	})
}

func FuzzConfig(f *testing.F) {
	data := read(f, "testdata/replay/replay.toml")
	f.Add(data)
	f.Add(append(data, []byte("\n'INTEL  Core I7-6700' = [5000, 1000]")...))
	f.Add([]byte("[alert]\nthreshold=nan"))
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := parseConfig(b)
		if err == nil && (!finite(c.threshold) || c.maxPrice <= 0 || c.bonus <= 0) {
			t.Fatal(c)
		}
	})
}

func TestInvalidConfig(t *testing.T) {
	cfg := string(read(t, "testdata/replay/replay.toml"))
	for _, tc := range []struct{ old, new, key string }{
		{"0.15", "nan", "threshold"}, {"max_price = 140", "max_price = -1", "max_price"}, {"1.25", "0", "ddr5_bonus"}, {"10000, 2000", "1", "passmark"}, {"10000, 2000", "true, 1", "passmark"}, {"datacenters = [\"FSN\"]", "datacenters = []", "datacenters"},
	} {
		_, err := parseConfig([]byte(strings.Replace(cfg, tc.old, tc.new, 1)))
		if err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Errorf("%v: %v", tc, err)
		}
	}
}

func TestSampleFilters(t *testing.T) {
	c := sample(t)
	c.marks["testfastcpu"] = marks{30000, 3900}
	rows := []listing{
		{ID: 1, CPU: "Test Fast CPU", RAM: 64, DDR: 4, DC: "FSN1", Price: 67.7},
		{ID: 2, CPU: "AMD EPYC 7502P", RAM: 1024, DC: "FSN1", Price: 400},
		{ID: 3, CPU: "AMD EPYC Mystery", RAM: 64, DC: "NBG1", Price: 200},
		{ID: 4, CPU: "AMD EPYC Mystery", RAM: 128, DC: "NBG1", Price: 200},
		{ID: 5, CPU: "Intel Xeon Mystery", RAM: 256, DC: "NBG1", Price: 200},
		{ID: 6, CPU: "AMD Ryzen Threadripper 2950X", RAM: 256, DC: "FSN1", Price: 150},
	}
	got, err := c.rank(rows)
	if err != nil || len(got.scored) != 3 || len(got.unknown) != 2 {
		t.Fatal(got, err)
	}
	if got.scored[2].Fast < 1.17 || c.hit(got.scored[2]) || !c.hit(got.scored[0]) || !c.hit(got.scored[1]) || c.hit(got.unknown[0]) || !c.hit(got.unknown[1]) {
		t.Fatal(got)
	}
}

func TestPassmarkAliases(t *testing.T) {
	base, _, _ := strings.Cut(string(read(t, "testdata/replay/replay.toml")), "[passmark]")
	rows, err := decodeFeed(read(t, "testdata/replay/53.json"))
	if err != nil || len(rows) == 0 || rows[0].ID != 3132443 {
		t.Fatalf("frame 53: %v, %v", rows, err)
	}
	const high = `"Intel Core i7-6700" = [10000, 2000]`
	const low = `'INTEL  Core I7-6700' = [5000, 1000]`
	for _, tc := range []struct {
		name, table string
		big, fast   float64
		hit         bool
	}{
		{"lower last", "[passmark]\n" + high + "\n" + low, .5, .4, false},
		{"higher last", "[passmark]\n" + low + "\n" + high, 1, .8, true},
		{"equal", "[passmark]\n" + high + "\n" + strings.ToUpper(high), 1, .8, true},
		{"inline", "passmark = {" + low + ", " + high + "}", 1, .8, true},
		{"unrelated table", "[passmark]\n" + low + "\n" + high + "\n[other]\npassmark.extra = [1, 2]", 1, .8, true},
		{"dotted escaped", "passmark." + high + "\n" + `"passmark"."Intel\u0020CORE i7-6700" = [5000, 1000]`, .5, .4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := parseConfig([]byte(tc.table + "\n" + base))
			if err != nil {
				t.Fatal(err)
			}
			v := c.score(rows[0])
			if v.Big != tc.big || v.Fast != tc.fast || c.hit(v) != tc.hit {
				t.Fatalf("Big %v Fast %v hit %v", v.Big, v.Fast, c.hit(v))
			}
		})
	}
	for _, first := range []string{high, `"intelcorei7-6700" = [true, 1]`, `"intelcorei7-6700" = [1]`} {
		if _, err := parseConfig([]byte(base + "[passmark]\n" + first + "\n" + high)); err == nil {
			t.Errorf("accepted duplicate or invalid first pair %s", first)
		}
	}
}

func TestPassmarkErrors(t *testing.T) {
	base, _, _ := strings.Cut(string(read(t, "testdata/replay/replay.toml")), "[passmark]")
	const aliases = "[passmark]\nCPU = [1, 2]\ncpu = [3, 4]\n"
	for _, table := range []string{
		"[passmark]\nz = [1]\na = [2]",
		"[passmark]\nz.x = [1, 2]",
		aliases + "z.x = [1, 2]\na = [2]",
		aliases + "[passmark.z]\n[passmark.a]",
		aliases + "[[passmark.z]]\nx = 1",
		"passmark = {z.x = [1, 2], a = [2]}",
	} {
		for range 50 {
			_, err := parseConfig([]byte(table + "\n" + base))
			if err == nil || err.Error() != "passmark.z needs CPU Mark and single thread" {
				t.Errorf("first invalid model in %q: %v", table, err)
				break
			}
		}
	}
}
