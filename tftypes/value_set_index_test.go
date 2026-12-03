// Copyright IBM Corp. 2020, 2026
// SPDX-License-Identifier: MPL-2.0

package tftypes

import (
	"fmt"
	"maps"
	"math/big"
	"reflect"
	"sync"
	"testing"
)

// TestSetElementIndexMatchesScan checks that an ElementKeyValue step resolves
// to the same element, and not only an equal one, or to the same error, with
// and without the index.
func TestSetElementIndexMatchesScan(t *testing.T) {
	t.Parallel()

	inner := Set{ElementType: String}
	elemType := Object{AttributeTypes: map[string]Type{
		"name":  String,
		"count": Number,
		"flag":  Bool,
		"tags":  inner,
		"list":  List{ElementType: Number},
	}}

	// A small fixed-seed generator, so the test builds the same sets on
	// every run.
	state := uint64(1)
	intn := func(n int) int {
		state = state*6364136223846793005 + 1442695040888963407

		return int((state >> 33) % uint64(n))
	}

	randomString := func() Value {
		switch intn(6) {
		case 0:
			return NewValue(String, nil)
		case 1:
			return NewValue(String, UnknownValue)
		}
		return NewValue(String, fmt.Sprintf("s%d", intn(4)))
	}
	randomNumber := func() Value {
		switch intn(6) {
		case 0:
			return NewValue(Number, nil)
		case 1:
			return NewValue(Number, UnknownValue)
		case 2:
			// Same numeric value at a different precision.
			return NewValue(Number, new(big.Float).SetPrec(200).SetInt64(int64(intn(3))))
		}
		return NewValue(Number, big.NewFloat(float64(intn(3))))
	}
	randomElement := func() Value {
		var tags []Value
		for i := intn(4); i > 0; i-- {
			tags = append(tags, randomString())
		}
		var list []Value
		for i := intn(3); i > 0; i-- {
			list = append(list, randomNumber())
		}
		return NewValue(elemType, map[string]Value{
			"name":  randomString(),
			"count": randomNumber(),
			"flag":  NewValue(Bool, intn(2) == 0),
			"tags":  NewValue(inner, tags),
			"list":  NewValue(List{ElementType: Number}, list),
		})
	}

	for round := 0; round < 200; round++ {
		var elems []Value
		for i := intn(40); i > 0; i-- {
			elems = append(elems, randomElement())
		}

		// Equal elements backed by different maps, so that a lookup returning
		// any match other than the first one is caught.
		for i := intn(4); i > 0 && len(elems) > 0; i-- {
			var attrs map[string]Value

			if err := elems[intn(len(elems))].As(&attrs); err != nil {
				t.Fatal(err)
			}

			elems = append(elems, NewValue(elemType, maps.Clone(attrs)))
		}

		indexed := NewValue(Set{ElementType: elemType}, elems)
		scanned := Value{typ: indexed.typ, value: indexed.value}

		if (indexed.setIndex != nil) != (len(elems) >= setElementIndexMinLen) {
			t.Fatalf("round %d: unexpected index for a set of %d elements", round, len(elems))
		}

		steps := append([]Value{}, elems...)
		for i := 0; i < 20; i++ {
			steps = append(steps, randomElement())
		}
		steps = append(steps, NewValue(String, "wrong type"), Value{})

		for _, step := range steps {
			got, gotErr := indexed.ApplyTerraform5AttributePathStep(ElementKeyValue(step))
			want, wantErr := scanned.ApplyTerraform5AttributePathStep(ElementKeyValue(step))

			if (gotErr == nil) != (wantErr == nil) || (gotErr != nil && gotErr.Error() != wantErr.Error()) {
				t.Fatalf("round %d: error mismatch for %s: index %v, scan %v", round, step, gotErr, wantErr)
			}

			if gotErr != nil {
				continue
			}

			gotValue, ok := got.(Value)

			if !ok {
				t.Fatalf("round %d: index returned %T, expected Value", round, got)
			}

			wantValue, ok := want.(Value)

			if !ok {
				t.Fatalf("round %d: scan returned %T, expected Value", round, want)
			}

			if reflect.ValueOf(gotValue.value).Pointer() != reflect.ValueOf(wantValue.value).Pointer() {
				t.Fatalf("round %d: element mismatch for %s: index %s, scan %s", round, step, got, want)
			}
		}
	}
}

// TestSetElementIndexAnswers checks that the index, and not only the scan it
// falls back to, finds every element of a set.
func TestSetElementIndexAnswers(t *testing.T) {
	t.Parallel()

	stringsOf := func(typ Type, vals ...string) Value {
		elems := []Value{}

		for _, val := range vals {
			elems = append(elems, NewValue(String, val))
		}

		return NewValue(typ, elems)
	}

	listType := List{ElementType: String}
	setType := Set{ElementType: String}
	mapType := Map{ElementType: Bool}
	tupleType := Tuple{ElementTypes: []Type{String, Number}}
	objectType := Object{AttributeTypes: map[string]Type{"name": String, "flag": Bool}}

	type testCase struct {
		elementType Type
		elems       []Value
	}
	tests := map[string]testCase{
		"string": {
			elementType: String,
			elems: []Value{
				NewValue(String, "a"),
				NewValue(String, "b"),
				NewValue(String, nil),
				NewValue(String, UnknownValue),
			},
		},
		"number": {
			elementType: Number,
			elems: []Value{
				NewValue(Number, big.NewFloat(1)),
				NewValue(Number, big.NewFloat(2)),
				NewValue(Number, nil),
				NewValue(Number, UnknownValue),
			},
		},
		"bool": {
			elementType: Bool,
			elems: []Value{
				NewValue(Bool, true),
				NewValue(Bool, false),
			},
		},
		"list": {
			elementType: listType,
			elems: []Value{
				stringsOf(listType, "a", "b"),
				stringsOf(listType, "b", "a"),
				stringsOf(listType),
			},
		},
		"set": {
			elementType: setType,
			elems: []Value{
				stringsOf(setType, "a", "b"),
				stringsOf(setType, "a"),
				stringsOf(setType),
			},
		},
		"map": {
			elementType: mapType,
			elems: []Value{
				NewValue(mapType, map[string]Value{"a": NewValue(Bool, true)}),
				NewValue(mapType, map[string]Value{"a": NewValue(Bool, false)}),
				NewValue(mapType, map[string]Value{"b": NewValue(Bool, true)}),
			},
		},
		"tuple": {
			elementType: tupleType,
			elems: []Value{
				NewValue(tupleType, []Value{NewValue(String, "a"), NewValue(Number, big.NewFloat(1))}),
				NewValue(tupleType, []Value{NewValue(String, "a"), NewValue(Number, big.NewFloat(2))}),
			},
		},
		"object": {
			elementType: objectType,
			elems: []Value{
				NewValue(objectType, map[string]Value{"name": NewValue(String, "a"), "flag": NewValue(Bool, true)}),
				NewValue(objectType, map[string]Value{"name": NewValue(String, "a"), "flag": NewValue(Bool, false)}),
				NewValue(objectType, map[string]Value{"name": NewValue(String, nil), "flag": NewValue(Bool, true)}),
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			idx := &setElementIndex{}

			for i, el := range test.elems {
				got, found := idx.lookup(test.elementType, el, test.elems)

				if !found {
					t.Fatalf("expected the index to find element %d, %s", i, el)
				}

				if !got.Equal(el) {
					t.Fatalf("expected element %d, %s, got %s", i, el, got)
				}
			}
		})
	}
}

// TestSetElementIndexSkipsDynamicTypes checks which element types the index
// leaves to the scan.
func TestSetElementIndexSkipsDynamicTypes(t *testing.T) {
	t.Parallel()

	type testCase struct {
		elementType Type
		dynamic     bool
	}
	tests := map[string]testCase{
		"string":         {elementType: String},
		"list":           {elementType: List{ElementType: Number}},
		"set":            {elementType: Set{ElementType: Bool}},
		"map":            {elementType: Map{ElementType: String}},
		"tuple":          {elementType: Tuple{ElementTypes: []Type{String, Number}}},
		"object":         {elementType: Object{AttributeTypes: map[string]Type{"value": String}}},
		"dynamic":        {elementType: DynamicPseudoType, dynamic: true},
		"list-dynamic":   {elementType: List{ElementType: DynamicPseudoType}, dynamic: true},
		"set-dynamic":    {elementType: Set{ElementType: DynamicPseudoType}, dynamic: true},
		"map-dynamic":    {elementType: Map{ElementType: DynamicPseudoType}, dynamic: true},
		"tuple-dynamic":  {elementType: Tuple{ElementTypes: []Type{String, DynamicPseudoType}}, dynamic: true},
		"object-dynamic": {elementType: Object{AttributeTypes: map[string]Type{"value": DynamicPseudoType}}, dynamic: true},
		"tuple-empty":    {elementType: Object{AttributeTypes: map[string]Type{"value": Tuple{ElementTypes: []Type{}}}}, dynamic: true},
		"object-empty":   {elementType: List{ElementType: Object{AttributeTypes: map[string]Type{}}}, dynamic: true},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := typeContainsDynamic(test.elementType); got != test.dynamic {
				t.Fatalf("expected %t, got %t", test.dynamic, got)
			}
		})
	}

	// A tuple built without types fits a slot declared as an empty tuple and
	// can hold anything, so the scan reports an error here that the index
	// would step over.
	elemType := Object{AttributeTypes: map[string]Type{"value": Tuple{ElementTypes: []Type{}}}}
	elem := func(inner Value) Value {
		return NewValue(elemType, map[string]Value{"value": NewValue(Tuple{}, []Value{inner})})
	}
	elems := []Value{elem(NewValue(Number, big.NewFloat(1))), elem(NewValue(String, "a"))}

	if _, found := (&setElementIndex{}).lookup(elemType, elems[1], elems); found {
		t.Fatal("expected the index to leave an untyped tuple to the scan")
	}

	// A set large enough to be indexed whose elements hold different concrete
	// types has to give the scan's answer, here an error.
	dynamicType := Object{AttributeTypes: map[string]Type{"value": DynamicPseudoType}}
	dynamicElems := []Value{NewValue(dynamicType, map[string]Value{"value": NewValue(Number, big.NewFloat(1))})}

	for i := 0; i < setElementIndexMinLen; i++ {
		dynamicElems = append(dynamicElems, NewValue(dynamicType, map[string]Value{"value": NewValue(String, fmt.Sprintf("s%d", i))}))
	}

	indexed := NewValue(Set{ElementType: dynamicType}, dynamicElems)
	scanned := Value{typ: indexed.typ, value: indexed.value}
	step := ElementKeyValue(dynamicElems[len(dynamicElems)-1])

	if indexed.setIndex == nil {
		t.Fatal("expected the set to be large enough to carry an index")
	}

	_, gotErr := indexed.ApplyTerraform5AttributePathStep(step)
	_, wantErr := scanned.ApplyTerraform5AttributePathStep(step)

	if wantErr == nil || gotErr == nil || gotErr.Error() != wantErr.Error() {
		t.Fatalf("expected the scan's error %v, got %v", wantErr, gotErr)
	}
}

// TestSetElementIndexConcurrent checks that many goroutines can make the
// first lookups on the same set. Run with -race for it to mean anything.
func TestSetElementIndexConcurrent(t *testing.T) {
	t.Parallel()

	elems := make([]Value, 4*setElementIndexMinLen)

	for i := range elems {
		elems[i] = NewValue(String, fmt.Sprintf("s%d", i))
	}

	set := NewValue(Set{ElementType: String}, elems)

	var wg sync.WaitGroup

	for worker := 0; worker < 16; worker++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for _, el := range elems {
				got, err := set.ApplyTerraform5AttributePathStep(ElementKeyValue(el))

				if err != nil {
					t.Errorf("unexpected error looking up %s: %s", el, err)

					return
				}

				if gotValue, ok := got.(Value); !ok || !gotValue.Equal(el) {
					t.Errorf("expected %s, got %v", el, got)

					return
				}
			}
		}()
	}

	wg.Wait()
}

// TestSetElementIndexAfterMutation checks that an index built before the set's
// elements were changed in place never returns an element that does not equal
// the step.
func TestSetElementIndexAfterMutation(t *testing.T) {
	t.Parallel()

	elems := make([]Value, setElementIndexMinLen)

	for i := range elems {
		elems[i] = NewValue(String, fmt.Sprintf("s%d", i))
	}

	set := NewValue(Set{ElementType: String}, elems)
	lookup := func(val string) (Value, error) {
		got, err := set.ApplyTerraform5AttributePathStep(ElementKeyValue(NewValue(String, val)))

		if err != nil {
			return Value{}, err
		}

		gotValue, ok := got.(Value)

		if !ok {
			t.Fatalf("lookup returned %T, expected Value", got)
		}

		return gotValue, nil
	}

	if _, err := lookup("s1"); err != nil {
		t.Fatalf("unexpected error building the index: %s", err)
	}

	if set.setIndex == nil || set.setIndex.buckets == nil {
		t.Fatal("expected the first lookup to build the index")
	}

	// Slot 1 now holds a new element and slot 0 a second copy of "s2".
	elems[1] = NewValue(String, "new")
	elems[0] = NewValue(String, "s2")

	for _, val := range []string{"new", "s2"} {
		got, err := lookup(val)

		if err != nil {
			t.Fatalf("unexpected error looking up %q: %s", val, err)
		}

		if !got.Equal(NewValue(String, val)) {
			t.Fatalf("expected %q, got %s", val, got)
		}
	}

	for _, val := range []string{"s0", "s1"} {
		if got, err := lookup(val); err == nil {
			t.Fatalf("expected an error looking up the replaced element %q, got %s", val, got)
		}
	}
}

// TestSetElementIndexHashes checks that values deepEqual treats as equal hash
// the same, and that values differing only in small or very large numbers, or
// only in booleans, do not share a bucket.
func TestSetElementIndexHashes(t *testing.T) {
	t.Parallel()

	hash := func(val Value) uint64 {
		t.Helper()

		h, ok := hashValue(val)

		if !ok {
			t.Fatalf("expected %s to be hashable", val)
		}

		return h
	}

	// 2^exp + offset, exact at every precision used below.
	number := func(prec uint, exp int, offset int64) Value {
		f := new(big.Float).SetMantExp(big.NewFloat(1), exp)

		return NewValue(Number, new(big.Float).SetPrec(prec).Add(f, new(big.Float).SetInt64(offset)))
	}

	third := new(big.Float).SetPrec(512).Quo(big.NewFloat(1), big.NewFloat(3))

	setOf := func(vals ...string) Value {
		elems := []Value{}

		for _, val := range vals {
			elems = append(elems, NewValue(String, val))
		}

		return NewValue(Set{ElementType: String}, elems)
	}

	equal := map[string][2]Value{
		"beyond float64 precision": {number(128, 80, 7), number(512, 80, 7)},
		"below float64 range":      {number(64, -2000, 0), number(512, -2000, 0)},
		"above float64 range":      {number(64, 2000, 0), number(512, 2000, 0)},
		"repeating fraction":       {NewValue(Number, third), NewValue(Number, new(big.Float).SetPrec(600).Set(third))},
		"infinity":                 {NewValue(Number, new(big.Float).SetInf(false)), NewValue(Number, new(big.Float).SetPrec(512).SetInf(false))},
		"signed zero":              {NewValue(Number, big.NewFloat(0)), NewValue(Number, new(big.Float).Neg(big.NewFloat(0)))},
		"set order":                {setOf("a", "b", "c"), setOf("c", "a", "b")},
		"set duplicates":           {setOf("a", "a", "b"), setOf("a", "b", "b")},
	}

	for name, pair := range equal {
		if !pair[0].Equal(pair[1]) {
			t.Fatalf("%s: expected test values to be equal", name)
		}

		if hash(pair[0]) != hash(pair[1]) {
			t.Errorf("%s: expected equal values to hash the same", name)
		}
	}

	flags := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	flagTypes := map[string]Type{}

	for _, flag := range flags {
		flagTypes[flag] = Bool
	}

	portTypes := map[string]Type{"from": Number, "to": Number}

	distinct := map[string][]Value{
		"null and unknown": {NewValue(String, nil), NewValue(String, UnknownValue), NewValue(String, "")},
	}

	for i := 0; i < 1<<len(flags); i++ {
		attrs := map[string]Value{}

		for bit, flag := range flags {
			attrs[flag] = NewValue(Bool, i&(1<<bit) != 0)
		}

		distinct["strings"] = append(distinct["strings"], NewValue(String, fmt.Sprintf("s%d", i)))
		distinct["numbers a float64 rounds together"] = append(distinct["numbers a float64 rounds together"],
			number(128, 80, int64(i-1<<(len(flags)-1))))
		distinct["objects of booleans"] = append(distinct["objects of booleans"],
			NewValue(Object{AttributeTypes: flagTypes}, attrs))
		distinct["objects of small numbers"] = append(distinct["objects of small numbers"],
			NewValue(Object{AttributeTypes: portTypes}, map[string]Value{
				"from": NewValue(Number, big.NewFloat(float64(i%32))),
				"to":   NewValue(Number, big.NewFloat(float64(i/32))),
			}))
	}

	for name, vals := range distinct {
		hashes := map[uint64]struct{}{}

		for _, val := range vals {
			hashes[hash(val)] = struct{}{}
		}

		if len(hashes) != len(vals) {
			t.Errorf("%s: expected %d distinct hashes, got %d", name, len(vals), len(hashes))
		}
	}
}
