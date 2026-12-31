// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package component

import (
	"bytes"
	"errors"
	"io"
	"os/exec"
	"slices"
	"testing"

	"github.com/google/cel-go/cel"
	"go.yaml.in/yaml/v4"
)

// admission holds every field that the policies and bindings may set: the decoder refuses one the test does not evaluate.
type admission struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string
	Metadata   struct{ Name string }
	Spec       struct {
		FailurePolicy    string `yaml:"failurePolicy"`
		MatchConstraints struct {
			ResourceRules []struct {
				APIGroups   []string `yaml:"apiGroups"`
				APIVersions []string `yaml:"apiVersions"`
				Resources   []string
				Operations  []string
			} `yaml:"resourceRules"`
		} `yaml:"matchConstraints"`
		MatchConditions   []struct{ Name, Expression string } `yaml:"matchConditions"`
		Validations       []struct{ Expression, Message string }
		PolicyName        string   `yaml:"policyName"`
		ValidationActions []string `yaml:"validationActions"`
	}
}

type object = map[string]any

// write is a request to version v1 of its group; extra is what a token says besides its user.
type write struct {
	user, group, resource, operation, name string
	extra                                  map[string][]string
	object, oldObject                      any
}

// topolvmManifests are the policies and bindings shipped with TopoLVM, and the prefix its release gives its service accounts.
func topolvmManifests(t *testing.T) ([]admission, string) {
	t.Helper()
	if _, err := exec.LookPath("kustomize"); err != nil {
		t.Skip("kustomize is not installed")
	}
	out, err := exec.Command("kustomize", "build", "../../../kubernetes/controllers/topolvm").Output()
	if err != nil {
		t.Fatal(err)
	}
	var all []admission
	var accounts string
	for dec := yaml.NewDecoder(bytes.NewReader(out)); ; {
		var doc yaml.Node
		if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
			return all, accounts
		} else if err != nil {
			t.Fatal(err)
		}
		var head struct {
			Kind     string
			Metadata struct{ Namespace string }
			Spec     struct {
				ReleaseName string `yaml:"releaseName"`
			}
		}
		if err := doc.Decode(&head); err != nil {
			t.Fatal(err)
		}
		switch head.Kind {
		case "HelmRelease":
			accounts = "system:serviceaccount:" + head.Metadata.Namespace + ":" + head.Spec.ReleaseName
		case "ValidatingAdmissionPolicy", "ValidatingAdmissionPolicyBinding":
			text, err := yaml.Marshal(&doc)
			if err != nil {
				t.Fatal(err)
			}
			strict := yaml.NewDecoder(bytes.NewReader(text))
			strict.KnownFields(true)
			var a admission
			if err := strict.Decode(&a); err != nil {
				t.Fatalf("a field this test does not evaluate: %v", err)
			}
			all = append(all, a)
		}
	}
}

// holds evaluates a policy's expression on a request, with the CEL features every supported API server has.
func holds(t *testing.T, expression string, w write) (bool, error) {
	t.Helper()
	env, err := cel.NewEnv(cel.OptionalTypes(), cel.HomogeneousAggregateLiterals(),
		cel.Variable("request", cel.DynType), cel.Variable("object", cel.DynType), cel.Variable("oldObject", cel.DynType))
	if err != nil {
		t.Fatal(err)
	}
	ast, issues := env.Compile(expression)
	if issues.Err() != nil {
		t.Fatal(issues.Err())
	}
	program, err := env.Program(ast)
	if err != nil {
		t.Fatal(err)
	}
	user := object{"username": w.user}
	if w.extra != nil {
		user["extra"] = w.extra
	}
	got, _, err := program.Eval(object{
		"request": object{"name": w.name, "operation": w.operation, "userInfo": user},
		"object":  w.object, "oldObject": w.oldObject,
	})
	return err == nil && got.Value() == true, err
}

// refusals are the messages of the rules that refuse the request, as the API server applies policies with a Deny binding.
func refusals(t *testing.T, all []admission, w write) []string {
	t.Helper()
	var messages []string
	for _, p := range all {
		bound := slices.ContainsFunc(all, func(b admission) bool {
			return b.Kind == "ValidatingAdmissionPolicyBinding" && b.Spec.PolicyName == p.Metadata.Name && slices.Contains(b.Spec.ValidationActions, "Deny")
		})
		if p.Kind != "ValidatingAdmissionPolicy" || !bound {
			continue
		}
		applies := false
		for _, r := range p.Spec.MatchConstraints.ResourceRules {
			applies = applies || slices.Contains(r.APIGroups, w.group) && (slices.Contains(r.APIVersions, "*") || slices.Contains(r.APIVersions, "v1")) && slices.Contains(r.Resources, w.resource) && slices.Contains(r.Operations, w.operation)
		}
		for _, c := range p.Spec.MatchConditions {
			met, err := holds(t, c.Expression, w)
			if err != nil {
				t.Fatal(err)
			}
			applies = applies && met
		}
		if !applies {
			continue
		}
		for _, v := range p.Spec.Validations {
			ok, err := holds(t, v.Expression, w)
			if err != nil {
				t.Errorf("%s: %v", v.Expression, err)
			}
			if !ok {
				messages = append(messages, v.Message)
			}
		}
	}
	return messages
}

func TestTopoLVMsNodeServiceAccountWritesOnlyWhatIsItsNodes(t *testing.T) {
	const (
		otherNode    = "topolvm-node may change only the Node its pod runs on"
		spec         = "topolvm-node may not change a Node's spec, which holds its taints"
		owners       = "topolvm-node may not change a Node's owner references"
		otherVolumes = "topolvm-node may change only the LogicalVolumes of the node its pod runs on"
	)
	all, accounts := topolvmManifests(t)
	account, controller := accounts+"-node", accounts+"-controller"
	onA := map[string][]string{"authentication.kubernetes.io/node-name": {"a"}}
	node := func(free string, taints ...any) object {
		return object{"metadata": object{"annotations": object{"capacity.topolvm.io/data": free}}, "spec": object{"taints": taints}}
	}
	volume := func(node, size string) object { return object{"spec": object{"nodeName": node, "size": size}} }
	nodeWrite := func(name string, before, after object) write {
		return write{account, "", "nodes", "UPDATE", name, onA, after, before}
	}
	volumeWrite := func(resource, operation string, before, after any) write {
		return write{account, "topolvm.io", resource, operation, "v", onA, after, before}
	}
	owned := node("1")
	owned["metadata"].(object)["ownerReferences"] = []any{object{"kind": "ConfigMap", "name": "gone"}}
	capacity := nodeWrite("b", node("1"), node("2"))
	byController, noNode, noExtra := capacity, capacity, volumeWrite("logicalvolumes", "DELETE", volume("a", "1Gi"), nil)
	byController.user, byController.extra = controller, nil
	noNode.extra = map[string][]string{"authentication.kubernetes.io/credential-id": {"JTI=1"}}
	noExtra.extra = nil

	for name, c := range map[string]struct {
		w    write
		want []string
	}{
		"its own Node's capacity":                  {nodeWrite("a", node("1"), node("2")), nil},
		"another Node's capacity":                  {capacity, []string{otherNode}},
		"a Node, with a token that names no node":  {noNode, []string{otherNode}},
		"its own Node's taints":                    {nodeWrite("a", node("1", "runners"), node("1")), []string{spec}},
		"its own Node's owners":                    {nodeWrite("a", node("1"), owned), []string{owners}},
		"any Node, by TopoLVM's controller":        {byController, nil},
		"a volume of its node, made":               {volumeWrite("logicalvolumes", "CREATE", nil, volume("a", "1Gi")), nil},
		"a volume of its node, changed":            {volumeWrite("logicalvolumes", "UPDATE", volume("a", "1Gi"), volume("a", "2Gi")), nil},
		"a volume of its node, its status":         {volumeWrite("logicalvolumes/status", "UPDATE", volume("a", "1Gi"), volume("a", "1Gi")), nil},
		"a volume of its node, deleted":            {volumeWrite("logicalvolumes", "DELETE", volume("a", "1Gi"), nil), nil},
		"a volume of another node, made":           {volumeWrite("logicalvolumes", "CREATE", nil, volume("b", "1Gi")), []string{otherVolumes}},
		"a volume of another node, its status":     {volumeWrite("logicalvolumes/status", "UPDATE", volume("b", "1Gi"), volume("b", "1Gi")), []string{otherVolumes}},
		"a volume of another node, deleted":        {volumeWrite("logicalvolumes", "DELETE", volume("b", "1Gi"), nil), []string{otherVolumes}},
		"a volume of another node, taken":          {volumeWrite("logicalvolumes", "UPDATE", volume("b", "1Gi"), volume("a", "1Gi")), []string{otherVolumes}},
		"a volume, with a token that says nothing": {noExtra, []string{otherVolumes}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := refusals(t, all, c.w); !slices.Equal(got, c.want) {
				t.Errorf("refused with %q, want %q", got, c.want)
			}
		})
	}
	for _, m := range all {
		if m.Kind == "ValidatingAdmissionPolicy" && m.Spec.FailurePolicy != "Fail" {
			t.Errorf("%s lets a request through when a rule cannot be evaluated", m.Metadata.Name)
		}
	}
}
