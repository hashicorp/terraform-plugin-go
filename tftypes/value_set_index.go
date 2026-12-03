// Copyright IBM Corp. 2020, 2026
// SPDX-License-Identifier: MPL-2.0

package tftypes

import (
	"hash/maphash"
	"math"
	"math/big"
	"slices"
	"sync"
)

// setElementIndexMinLen is the smallest set that gets an index. Smaller sets
// are left to the linear scan so that they cost what they did before.
const setElementIndexMinLen = 8

// setElementIndex lets an ElementKeyValue step find its element without
// comparing the step against every element of the set. Every hit is confirmed
// with deepEqual, and anything it cannot answer is left to the linear scan.
type setElementIndex struct {
	once    sync.Once
	buckets map[uint64][]int
}

var setElementIndexSeed = maphash.MakeSeed()

// lookup returns an element of elems that deepEquals step, which is the first
// such element unless elems was changed in place. It returns false when the
// caller must scan elems itself.
func (idx *setElementIndex) lookup(elementType Type, step Value, elems []Value) (Value, bool) {
	if len(elems) == 0 || step.Type() == nil {
		return Value{}, false
	}

	idx.once.Do(func() {
		// Dynamic types can hold values of differing concrete types, which
		// only the scan knows how to answer for.
		if typeContainsDynamic(elementType) {
			return
		}

		buckets := make(map[uint64][]int, len(elems))

		for i, el := range elems {
			if el.Type() == nil || !el.Type().Equal(elems[0].Type()) {
				return
			}

			h, ok := hashValue(el)

			if !ok {
				return
			}

			buckets[h] = append(buckets[h], i)
		}

		idx.buckets = buckets
	})

	if idx.buckets == nil || !step.Type().Equal(elems[0].Type()) {
		return Value{}, false
	}

	h, ok := hashValue(step)

	if !ok {
		return Value{}, false
	}

	for _, i := range idx.buckets[h] {
		el := elems[i]

		equal, err := step.deepEqual(el)

		if err != nil {
			return Value{}, false
		}

		if equal {
			return el, true
		}
	}

	return Value{}, false
}

// typeContainsDynamic reports whether values of type t can hold values of
// differing concrete types. That includes a tuple or object type with no
// element or attribute types, which accepts a value of any content.
func typeContainsDynamic(t Type) bool {
	switch typ := t.(type) {
	case primitive:
		return typ.name == DynamicPseudoType.name
	case List:
		return typeContainsDynamic(typ.ElementType)
	case Set:
		return typeContainsDynamic(typ.ElementType)
	case Map:
		return typeContainsDynamic(typ.ElementType)
	case Tuple:
		if len(typ.ElementTypes) == 0 {
			return true
		}

		for _, elementType := range typ.ElementTypes {
			if typeContainsDynamic(elementType) {
				return true
			}
		}

		return false
	case Object:
		if len(typ.AttributeTypes) == 0 {
			return true
		}

		for _, attributeType := range typ.AttributeTypes {
			if typeContainsDynamic(attributeType) {
				return true
			}
		}

		return false
	}

	return true
}

const (
	hashTagUnknown uint64 = 0x9e3779b97f4a7c15
	hashTagNull    uint64 = 0xc2b2ae3d27d4eb4f
	hashTagList    uint64 = 0x165667b19e3779f9
	hashTagSet     uint64 = 0x27d4eb2f165667c5
	hashTagMap     uint64 = 0x85ebca77c2b2ae63
)

// hashMix ends with the MurmurHash3 finalizer so that values whose hashes
// differ in only a few bits, such as booleans and small numbers, still differ
// across all 64 bits when the hashes of an object's attributes are summed.
func hashMix(h, v uint64) uint64 {
	h ^= v + 0x9e3779b97f4a7c15 + (h << 6) + (h >> 2)
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 33
	h *= 0xc4ceb9fe1a85ec53
	h ^= h >> 33

	return h
}

// hashValue returns a hash that is equal for any two values of the same
// non-dynamic type that deepEqual reports as equal. The second return value is
// false for values it does not handle.
func hashValue(val Value) (uint64, bool) {
	if val.Type() == nil {
		return 0, false
	}

	if !val.IsKnown() {
		return hashTagUnknown, true
	}

	if val.IsNull() {
		return hashTagNull, true
	}

	switch v := val.value.(type) {
	case string:
		return maphash.String(setElementIndexSeed, v), true
	case bool:
		if v {
			return 1, true
		}

		return 2, true
	case *big.Float:
		// deepEqual compares numbers with Cmp, so hash the numeric value and
		// not the representation.
		f, accuracy := v.Float64()

		if accuracy != big.Exact {
			// A float64 cannot hold this number. The 'p' format is exact and
			// is the same text for a number at any precision.
			return maphash.Bytes(setElementIndexSeed, v.Append(make([]byte, 0, 160), 'p', 0)), true
		}

		if f == 0 {
			f = 0
		}

		return math.Float64bits(f), true
	case []Value:
		if _, ok := val.Type().(Set); ok {
			hashes := make([]uint64, 0, len(v))

			for _, el := range v {
				h, ok := hashValue(el)

				if !ok {
					return 0, false
				}

				hashes = append(hashes, h)
			}

			slices.Sort(hashes)

			result := hashTagSet

			for i, h := range hashes {
				if i > 0 && h == hashes[i-1] {
					continue
				}

				result = hashMix(result, h)
			}

			return result, true
		}

		result := hashTagList

		for _, el := range v {
			h, ok := hashValue(el)

			if !ok {
				return 0, false
			}

			result = hashMix(result, h)
		}

		return result, true
	case map[string]Value:
		result := hashTagMap

		for k, el := range v {
			h, ok := hashValue(el)

			if !ok {
				return 0, false
			}

			result += hashMix(maphash.String(setElementIndexSeed, k), h)
		}

		return result, true
	}

	return 0, false
}
