/*
Copyright 2026 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package merge_test

import (
	"bytes"
	"testing"

	"sigs.k8s.io/structured-merge-diff/v7/fieldpath"
	. "sigs.k8s.io/structured-merge-diff/v7/internal/fixture"
	"sigs.k8s.io/structured-merge-diff/v7/merge"
	"sigs.k8s.io/structured-merge-diff/v7/typed"
)

var numericParser = func() Parser {
	parser, err := typed.NewParser(`types:
- name: type
  map:
    fields:
    - name: amount
      type:
        scalar: numeric
    - name: note
      type:
        scalar: string
    - name: items
      type:
        list:
          elementRelationship: associative
          keys: [id]
          elementType:
            map:
              fields:
              - name: id
                type:
                  scalar: numeric
              - name: note
                type:
                  scalar: string
`)
	if err != nil {
		panic(err)
	}
	return SameVersionParser{T: parser.Type("type")}
}()

// MaxInt64 rounds to 2^63 as a float64. The ".0" makes YAML decode 2^63 as a
// float64 instead of a uint64.
func TestApplyIntAndFloatThatRoundToSameValue(t *testing.T) {
	applyInt := Apply{
		Manager:    "int",
		APIVersion: "v1",
		Object:     `amount: 9223372036854775807`,
	}
	intOwner := fieldpath.NewVersionedSet(_NS(_P("amount")), "v1", true)

	tests := map[string]TestCase{
		"conflict": {
			Ops: []Operation{
				applyInt,
				Apply{
					Manager:    "float",
					APIVersion: "v1",
					Object:     `{amount: 9223372036854775808.0, note: changed}`,
					Conflicts:  merge.Conflicts{{Manager: "int", Path: _P("amount")}},
				},
			},
			Object:     `amount: 9223372036854775807`,
			APIVersion: "v1",
			Managed:    fieldpath.ManagedFields{"int": intOwner},
		},
		"force_transfers_ownership": {
			Ops: []Operation{
				applyInt,
				ForceApply{
					Manager:    "float",
					APIVersion: "v1",
					Object:     `amount: 9223372036854775808.0`,
				},
			},
			Object:     `amount: 9223372036854775808.0`,
			APIVersion: "v1",
			Managed: fieldpath.ManagedFields{
				"float": fieldpath.NewVersionedSet(_NS(_P("amount")), "v1", true),
			},
		},
		"same_number_is_shared": {
			Ops: []Operation{
				Apply{
					Manager:    "int",
					APIVersion: "v1",
					Object:     `amount: 1`,
				},
				Apply{
					Manager:    "float",
					APIVersion: "v1",
					Object:     `amount: 1.0`,
				},
			},
			Object:     `amount: 1`,
			APIVersion: "v1",
			Managed: fieldpath.ManagedFields{
				"int":   intOwner,
				"float": fieldpath.NewVersionedSet(_NS(_P("amount")), "v1", true),
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if err := test.Test(numericParser); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Reading managedFields back decodes 2^53+1 as the float64 2^53, which still has
// to match the int64 key in the live object.
func TestStoredLargeIntKeyStillConflicts(t *testing.T) {
	updater := merge.UpdaterBuilder{Converter: &specificVersionConverter{AcceptedVersions: []fieldpath.APIVersion{"v1"}}}
	state := State{Updater: updater.BuildUpdater(), Parser: numericParser}
	if err := state.Apply(`items: [{id: 9007199254740993, note: a}]`, "v1", "one", false); err != nil {
		t.Fatal(err)
	}

	stored, err := state.Managers["one"].Set().ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	set := fieldpath.NewSet()
	if err := set.FromJSON(bytes.NewReader(stored)); err != nil {
		t.Fatal(err)
	}
	state.Managers["one"] = fieldpath.NewVersionedSet(set, "v1", true)

	if err := state.Apply(`items: [{id: 9007199254740993, note: b}]`, "v1", "two", false); err == nil {
		t.Error("expected a conflict on note")
	}
}
