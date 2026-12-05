// Package ordering sorts typed collections by their public JSON fields.
package ordering

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
)

type sortField struct {
	path  string
	index []int
}

type sortKey struct {
	field      sortField
	descending bool
}

// Order compares records using a validated sequence of typed fields.
type Order struct {
	element reflect.Type
	keys    []sortKey
}

// Fields lists the scalar JSON fields that can be used for sorting.
func Fields(sample any) []string {
	var paths []string
	for _, field := range sortFields(reflect.TypeOf(sample), "", nil) {
		paths = append(paths, field.path)
	}
	return paths
}

// MustParse creates an order from a fixed field specification.
func MustParse(sample any, value string) *Order {
	order, err := Parse(sample, value)
	if err != nil {
		panic(err)
	}
	return order
}

// String returns the field specification with canonical JSON field names.
func (order *Order) String() string {
	var fields []string
	for _, key := range order.keys {
		prefix := ""
		if key.descending {
			prefix = "-"
		}
		fields = append(fields, prefix+key.field.path)
	}
	return strings.Join(fields, ",")
}

// Compare orders records of the same type used to create this order.
func (order *Order) Compare(a, b any) int {
	return order.compare(reflect.ValueOf(a), reflect.ValueOf(b))
}

func (order *Order) compare(a, b reflect.Value) int {
	for _, key := range order.keys {
		left, right := sortValue(a, key.field.index), sortValue(b, key.field.index)
		if comparison := compareSortValues(left, right, key.descending); comparison != 0 {
			return comparison
		}
	}
	return 0
}

// Parse creates a typed order from comma-separated JSON field names.
func Parse(sample any, value string) (*Order, error) {
	order := &Order{element: reflect.TypeOf(sample)}
	fields := sortFields(order.element, "", nil)
	allowed := make(map[string]sortField, len(fields)*2)
	var names []string
	for _, field := range fields {
		allowed[field.path], allowed[SnakeCase(field.path)] = field, field
		names = append(names, field.path)
	}
	slices.Sort(names)
	seen := map[string]bool{}
	for part := range strings.SplitSeq(value, ",") {
		part = strings.TrimSpace(part)
		descending := strings.HasPrefix(part, "-")
		name := strings.TrimPrefix(part, "-")
		field, ok := allowed[name]
		if !ok {
			return nil, fault.New(2, fmt.Sprintf("invalid --sort-by field %q; available fields: %s", name, strings.Join(names, ", ")))
		}
		if seen[field.path] {
			return nil, fault.New(2, "duplicate --sort-by field: "+field.path)
		}
		seen[field.path] = true
		order.keys = append(order.keys, sortKey{field: field, descending: descending})
	}
	return order, nil
}

func sortFields(t reflect.Type, prefix string, index []int) []sortField {
	var fields []sortField
	for i := range t.NumField() {
		field := t.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if !field.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		path := prefix + name
		indices := append(slices.Clone(index), i)
		kind := field.Type
		if kind.Kind() == reflect.Pointer {
			kind = kind.Elem()
		}
		fields = append(fields, nestedSortFields(kind, path, indices)...)
	}
	return fields
}

func nestedSortFields(t reflect.Type, path string, index []int) []sortField {
	if t == reflect.TypeFor[time.Time]() {
		return []sortField{{path: path, index: index}}
	}
	switch t.Kind() {
	case reflect.Struct:
		return sortFields(t, path+".", index)
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return []sortField{{path: path, index: index}}
	default:
		return nil
	}
}

// SnakeCase returns a snake_case alias for a JSON field path.
func SnakeCase(value string) string {
	runes := []rune(value)
	var result strings.Builder
	for i, r := range runes {
		if unicode.IsUpper(r) {
			if i > 0 && runes[i-1] != '.' && (unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))) {
				result.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		result.WriteRune(r)
	}
	return result.String()
}

// Apply stably sorts a collection before it is formatted.
func (order *Order) Apply(value any) error {
	if order == nil {
		return nil
	}
	items := reflect.ValueOf(value)
	if items.Kind() != reflect.Slice || items.Type().Elem() != order.element {
		return fault.New(1, "sorting requires a collection of "+order.element.Name())
	}
	sort.SliceStable(value, func(i, j int) bool {
		return order.compare(items.Index(i), items.Index(j)) < 0
	})
	return nil
}

func sortValue(value reflect.Value, index []int) reflect.Value {
	for _, i := range index {
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				return reflect.Value{}
			}
			value = value.Elem()
		}
		value = value.Field(i)
	}
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}
	if value.Type() == reflect.TypeFor[time.Time]() && value.Interface().(time.Time).IsZero() {
		return reflect.Value{}
	}
	return value
}

func compareSortValues(a, b reflect.Value, descending bool) int {
	if !a.IsValid() {
		if !b.IsValid() {
			return 0
		}
		return 1
	}
	if !b.IsValid() {
		return -1
	}
	comparison := comparePresentValues(a, b)
	if descending {
		return -comparison
	}
	return comparison
}

func comparePresentValues(a, b reflect.Value) int {
	if a.Type() == reflect.TypeFor[time.Time]() {
		return a.Interface().(time.Time).Compare(b.Interface().(time.Time))
	}
	switch a.Kind() {
	case reflect.String:
		return strings.Compare(a.String(), b.String())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return cmp.Compare(a.Int(), b.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return cmp.Compare(a.Uint(), b.Uint())
	case reflect.Float32, reflect.Float64:
		return cmp.Compare(a.Float(), b.Float())
	default:
		if a.Bool() == b.Bool() {
			return 0
		}
		if a.Bool() {
			return 1
		}
		return -1
	}
}
