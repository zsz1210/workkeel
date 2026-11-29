// Package jsv models JSON values the way the Node CLI sees them after
// JSON.parse, and prints them the way JSON.stringify does. The read-only Go
// commands must print byte-identical JSON, so this package keeps object key
// order (JavaScript property order), JavaScript number formatting and
// JSON.stringify string escaping.
//
// A Value is one of: nil (null), bool, float64, string, *Object, []Value, or
// Undefined. Strings are UTF-8; a lone UTF-16 surrogate from a JSON escape is
// kept as its 3-byte generalized UTF-8 (WTF-8) form so it prints back as the
// same \uXXXX escape.
package jsv

import (
	"sort"
	"strconv"
)

// Value is a JSON value; see the package comment for the dynamic types.
type Value = any

type undefinedType struct{}

// Undefined is JavaScript undefined: a missing property. JSON.stringify omits
// object properties whose value is Undefined and prints it as null in arrays.
var Undefined Value = undefinedType{}

// IsUndefined reports whether v is Undefined.
func IsUndefined(v Value) bool { _, ok := v.(undefinedType); return ok }

// IsNullish reports whether v is null or undefined.
func IsNullish(v Value) bool { return v == nil || IsUndefined(v) }

// Object is a JavaScript plain object with own enumerable data properties.
type Object struct {
	keys []string
	m    map[string]Value
}

// NewObject returns an empty object.
func NewObject() *Object { return &Object{m: map[string]Value{}} }

// O builds an object from key, value pairs, in order.
func O(pairs ...any) *Object {
	o := NewObject()
	for i := 0; i+1 < len(pairs); i += 2 {
		o.Set(pairs[i].(string), pairs[i+1])
	}
	return o
}

// Set creates or replaces a property. A replaced property keeps its position,
// as assignment does in JavaScript.
func (o *Object) Set(key string, v Value) {
	if _, ok := o.m[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.m[key] = Norm(v)
}

// Get returns the property, or Undefined when it is absent.
func (o *Object) Get(key string) Value {
	if o == nil {
		return Undefined
	}
	if v, ok := o.m[key]; ok {
		return v
	}
	return Undefined
}

// Has reports whether key is an own property (Object.hasOwn).
func (o *Object) Has(key string) bool {
	if o == nil {
		return false
	}
	_, ok := o.m[key]
	return ok
}

// Delete removes a property.
func (o *Object) Delete(key string) {
	if _, ok := o.m[key]; !ok {
		return
	}
	delete(o.m, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			break
		}
	}
}

// Len is the number of properties.
func (o *Object) Len() int { return len(o.keys) }

// Keys lists the property names in JavaScript order: array-index names in
// ascending numeric order first, then the other names in insertion order.
func (o *Object) Keys() []string {
	var index []string
	var named []string
	for _, k := range o.keys {
		if isArrayIndex(k) {
			index = append(index, k)
		} else {
			named = append(named, k)
		}
	}
	if len(index) == 0 {
		return named
	}
	sort.Slice(index, func(i, j int) bool {
		a, _ := strconv.ParseUint(index[i], 10, 64)
		b, _ := strconv.ParseUint(index[j], 10, 64)
		return a < b
	})
	return append(index, named...)
}

// Clone is a shallow copy ({...o}).
func (o *Object) Clone() *Object {
	c := NewObject()
	for _, k := range o.Keys() {
		c.Set(k, o.m[k])
	}
	return c
}

// isArrayIndex reports whether k is a canonical array index "0".."4294967294".
func isArrayIndex(k string) bool {
	if k == "" || len(k) > 10 || (len(k) > 1 && k[0] == '0') {
		return false
	}
	n, err := strconv.ParseUint(k, 10, 64)
	return err == nil && n < 4294967295
}

// Norm converts convenient Go values (ints, string slices) to Values.
func Norm(v Value) Value {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case []string:
		out := make([]Value, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	case []*Object:
		out := make([]Value, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	}
	return v
}

// A builds an array from values.
func A(values ...any) []Value {
	out := make([]Value, len(values))
	for i, v := range values {
		out[i] = Norm(v)
	}
	return out
}

// Get reads property key of v the way v[key] does for a parsed JSON value:
// Undefined unless v is an object with that own property.
func Get(v Value, key string) Value {
	if o, ok := v.(*Object); ok {
		return o.Get(key)
	}
	return Undefined
}

// Obj returns v as an object (nil if it is not one).
func Obj(v Value) *Object { o, _ := v.(*Object); return o }

// Arr returns v as an array and whether it is one.
func Arr(v Value) ([]Value, bool) { a, ok := v.([]Value); return a, ok }

// Str returns v as a string and whether it is one.
func Str(v Value) (string, bool) { s, ok := v.(string); return s, ok }

// Num returns v as a number and whether it is one.
func Num(v Value) (float64, bool) { n, ok := v.(float64); return n, ok }

// Truthy is JavaScript ToBoolean.
func Truthy(v Value) bool {
	switch x := v.(type) {
	case nil, undefinedType:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && x == x
	case string:
		return x != ""
	}
	return true
}

// StrictEqual is JavaScript === for primitives; objects and arrays compare by
// identity, which for arrays here means never equal.
func StrictEqual(a, b Value) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case undefinedType:
		return IsUndefined(b)
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case *Object:
		y, ok := b.(*Object)
		return ok && x == y
	}
	return false
}

// DeepEqual is structural equality, as Ajv's uniqueItems and const use it.
func DeepEqual(a, b Value) bool {
	switch x := a.(type) {
	case *Object:
		y, ok := b.(*Object)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for _, k := range x.keys {
			if !y.Has(k) || !DeepEqual(x.m[k], y.m[k]) {
				return false
			}
		}
		return true
	case []Value:
		y, ok := b.([]Value)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !DeepEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	return StrictEqual(a, b)
}

// Clone deep-copies v (structuredClone for JSON values).
func Clone(v Value) Value {
	switch x := v.(type) {
	case *Object:
		c := NewObject()
		for _, k := range x.Keys() {
			c.Set(k, Clone(x.m[k]))
		}
		return c
	case []Value:
		c := make([]Value, len(x))
		for i := range x {
			c[i] = Clone(x[i])
		}
		return c
	}
	return v
}
