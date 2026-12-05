// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package loader

import (
	"reflect"

	"github.com/getkin/kin-openapi/openapi3"
)

// cloneDoc returns a deep copy of doc that keeps resolved $ref values.
//
// A JSON round trip is not enough here: kin-openapi marshals a ref as a bare
// {"$ref": ...}, so the clone would lose the resolved value of every
// external ref and InternalizeRefs could not inline them. The copy walks
// exported fields with reflection, preserving pointer identity (shared
// *SchemaRef / *Schema pointers stay shared within the clone, and recursive
// schemas terminate). Unexported fields are copied shallowly; the only ones
// that hold mutable OpenAPI objects are the maps behind Paths, Responses and
// Callback, which are rebuilt through their exported Set methods.
func cloneDoc(doc *openapi3.T) *openapi3.T {
	c := &deepCopier{memo: map[memoKey]reflect.Value{}}
	return c.copy(reflect.ValueOf(doc)).Interface().(*openapi3.T)
}

type memoKey struct {
	t reflect.Type
	p uintptr
}

type deepCopier struct {
	memo map[memoKey]reflect.Value
}

func (c *deepCopier) copy(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		key := memoKey{v.Type(), v.Pointer()}
		if r, ok := c.memo[key]; ok {
			return r
		}
		n := reflect.New(v.Type().Elem())
		c.memo[key] = n
		n.Elem().Set(v.Elem()) // shallow copy, unexported fields included
		if v.Elem().Kind() == reflect.Struct {
			c.copyExportedFields(n.Elem(), v.Elem())
			c.rebuildMapLike(n, v)
		} else {
			n.Elem().Set(c.copy(v.Elem()))
		}
		return n
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		key := memoKey{v.Type(), v.Pointer()}
		if r, ok := c.memo[key]; ok {
			return r
		}
		n := reflect.MakeMapWithSize(v.Type(), v.Len())
		c.memo[key] = n
		iter := v.MapRange()
		for iter.Next() {
			n.SetMapIndex(iter.Key(), c.copy(iter.Value()))
		}
		return n
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		n := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := 0; i < v.Len(); i++ {
			n.Index(i).Set(c.copy(v.Index(i)))
		}
		return n
	case reflect.Array:
		n := reflect.New(v.Type()).Elem()
		for i := 0; i < v.Len(); i++ {
			n.Index(i).Set(c.copy(v.Index(i)))
		}
		return n
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		n := reflect.New(v.Type()).Elem()
		n.Set(c.copy(v.Elem()))
		return n
	case reflect.Struct:
		n := reflect.New(v.Type()).Elem()
		n.Set(v)
		c.copyExportedFields(n, v)
		return n
	default:
		return v
	}
}

func (c *deepCopier) copyExportedFields(dst, src reflect.Value) {
	t := src.Type()
	for i := 0; i < t.NumField(); i++ {
		if !t.Field(i).IsExported() {
			continue
		}
		dst.Field(i).Set(c.copy(src.Field(i)))
	}
}

// rebuildMapLike replaces the shallow-copied unexported map of the
// kin-openapi "map-like" types with a deep copy. A nil map is left alone so
// flags such as Responses.explicitlyNull survive the copy.
func (c *deepCopier) rebuildMapLike(dst, src reflect.Value) {
	switch s := src.Interface().(type) {
	case *openapi3.Paths:
		if s.Len() == 0 {
			return
		}
		d := dst.Interface().(*openapi3.Paths)
		fresh := &openapi3.Paths{Extensions: d.Extensions, Origin: d.Origin}
		for k, item := range s.Map() {
			fresh.Set(k, c.copy(reflect.ValueOf(item)).Interface().(*openapi3.PathItem))
		}
		*d = *fresh
	case *openapi3.Responses:
		if s.Len() == 0 {
			return
		}
		d := dst.Interface().(*openapi3.Responses)
		fresh := &openapi3.Responses{Extensions: d.Extensions, Origin: d.Origin}
		for k, r := range s.Map() {
			fresh.Set(k, c.copy(reflect.ValueOf(r)).Interface().(*openapi3.ResponseRef))
		}
		*d = *fresh
	case *openapi3.Callback:
		if s.Len() == 0 {
			return
		}
		d := dst.Interface().(*openapi3.Callback)
		fresh := &openapi3.Callback{Extensions: d.Extensions, Origin: d.Origin}
		for k, item := range s.Map() {
			fresh.Set(k, c.copy(reflect.ValueOf(item)).Interface().(*openapi3.PathItem))
		}
		*d = *fresh
	}
}
