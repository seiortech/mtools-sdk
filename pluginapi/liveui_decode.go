package pluginapi

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"unicode/utf8"
)

// DecodeTree decodes and validates a UITree payload from raw JSON bytes.
func DecodeTree(data []byte) (UITree, error) {
	var tree UITree
	if len(data) == 0 || len(data) > MaxMessageBytes || !utf8.Valid(data) {
		return tree, ErrUITree
	}
	if err := checkJSONShapeWithDepth(data, reflect.TypeFor[UITree](), maxRPCJSONDepth); err != nil {
		return tree, ErrUITree
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&tree); err != nil {
		return tree, ErrUITree
	}
	if err := tree.Validate(); err != nil {
		return UITree{}, err
	}
	return tree, nil
}

type livePropField struct {
	typ   reflect.Type
	index []int
}

var livePropFieldCache sync.Map // reflect.Type -> map[string]livePropField

func cachedLivePropFields(t reflect.Type) map[string]livePropField {
	if v, ok := livePropFieldCache.Load(t); ok {
		return v.(map[string]livePropField)
	}
	fields := make(map[string]livePropField, t.NumField())
	type embedded struct {
		typ   reflect.Type
		index []int
	}
	var embeds []embedded
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		tag := field.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if field.Anonymous && name == "" {
			ft := field.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				embeds = append(embeds, embedded{typ: ft, index: []int{i}})
				continue
			}
		}
		if !field.IsExported() {
			continue
		}
		if name == "" {
			name = field.Name
		}
		fields[name] = livePropField{typ: field.Type, index: []int{i}}
	}
	for _, emb := range embeds {
		for k, f := range cachedLivePropFields(emb.typ) {
			if _, exists := fields[k]; !exists {
				idx := make([]int, len(emb.index)+len(f.index))
				copy(idx, emb.index)
				copy(idx[len(emb.index):], f.index)
				fields[k] = livePropField{typ: f.typ, index: idx}
			}
		}
	}
	livePropFieldCache.Store(t, fields)
	return fields
}

func fieldByIndexAlloc(v reflect.Value, index []int) reflect.Value {
	for _, i := range index {
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(i)
	}
	return v
}

// DecodeProps decodes a node's Props map into one of the typed prop structs,
// rejecting unknown fields, null values, trailing JSON, and excessive depth.
func DecodeProps[T any](n UINode) (T, error) {
	var out T
	if len(n.Props) == 0 {
		return out, nil
	}
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Struct {
		return out, ErrUITree
	}
	fields := cachedLivePropFields(t)
	rv := reflect.ValueOf(&out).Elem()
	for k, raw := range n.Props {
		f, ok := fields[k]
		if !ok || len(raw) == 0 || !utf8.Valid(raw) {
			return out, ErrUITree
		}
		if err := checkJSONShapeWithDepth(raw, f.typ, maxRPCJSONDepth-1); err != nil {
			return out, ErrUITree
		}
		fv := fieldByIndexAlloc(rv, f.index)
		if err := json.Unmarshal(raw, fv.Addr().Interface()); err != nil {
			return out, ErrUITree
		}
	}
	return out, nil
}
