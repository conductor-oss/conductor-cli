package render

import (
	"reflect"
	"time"
)

var timeType = reflect.TypeFor[time.Time]()

func secondPrecision(value any) any {
	if value == nil {
		return nil
	}
	return seconds(reflect.ValueOf(value)).Interface()
}

func seconds(value reflect.Value) reflect.Value {
	if value.Type() == timeType {
		return reflect.ValueOf(value.Interface().(time.Time).Round(time.Second))
	}
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if value.IsNil() {
			return value
		}
		child := seconds(value.Elem())
		if value.Kind() == reflect.Interface {
			return child
		}
		result := reflect.New(value.Type().Elem())
		result.Elem().Set(child)
		return result
	case reflect.Struct:
		return secondsStruct(value)
	case reflect.Slice, reflect.Array:
		return secondsList(value)
	case reflect.Map:
		return secondsMap(value)
	default:
		return value
	}
}

func secondsStruct(value reflect.Value) reflect.Value {
	result := reflect.New(value.Type()).Elem()
	result.Set(value)
	for i := range value.NumField() {
		if result.Field(i).CanSet() {
			result.Field(i).Set(seconds(value.Field(i)))
		}
	}
	return result
}

func secondsList(value reflect.Value) reflect.Value {
	if value.Kind() == reflect.Slice && value.IsNil() {
		return value
	}
	result := reflect.New(value.Type()).Elem()
	if value.Kind() == reflect.Slice {
		result = reflect.MakeSlice(value.Type(), value.Len(), value.Len())
	}
	for i := range value.Len() {
		result.Index(i).Set(seconds(value.Index(i)))
	}
	return result
}

func secondsMap(value reflect.Value) reflect.Value {
	if value.IsNil() {
		return value
	}
	result := reflect.MakeMapWithSize(value.Type(), value.Len())
	iter := value.MapRange()
	for iter.Next() {
		result.SetMapIndex(iter.Key(), seconds(iter.Value()))
	}
	return result
}
