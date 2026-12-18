package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"
)

// readYAML decodes the file into the struct, rejecting any key the struct does not declare.
func readYAML(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := decodeStrict(data, into); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func decodeStrict(data []byte, into any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	return dec.Decode(into)
}

// entry is one key of a YAML mapping, in file order.
type entry[T any] struct {
	Key string
	Val T
}

// ordered is a YAML mapping that keeps the order of its keys and decodes its values strictly.
type ordered[T any] []entry[T]

func (o *ordered[T]) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected a mapping", n.Line)
	}
	lines := map[string]int{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key := n.Content[i].Value
		if first, ok := lines[key]; ok {
			return fmt.Errorf("%s (line %d): already defined on line %d", key, n.Content[i].Line, first)
		}
		lines[key] = n.Content[i].Line
		data, err := yaml.Marshal(n.Content[i+1])
		if err != nil {
			return err
		}
		var val T
		if err := decodeStrict(data, &val); err != nil {
			return fmt.Errorf("%s (line %d): %w", key, n.Content[i].Line, err)
		}
		*o = append(*o, entry[T]{Key: key, Val: val})
	}
	return nil
}
