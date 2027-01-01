package tenths

import (
	"math"
	"reflect"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func Of(v float64) float64 { return math.Round(v*10) / 10 }

func Point(x, y float64) runstatus.Point { return runstatus.Point{X: Of(x), Y: Of(y)} }

func All(in any) { all(reflect.ValueOf(in)) }

func all(v reflect.Value) {
	switch v.Kind() {
	case reflect.Float64:
		v.SetFloat(Of(v.Float()))
	case reflect.Struct:
		for i := range v.NumField() {
			all(v.Field(i))
		}
	case reflect.Slice:
		for i := range v.Len() {
			all(v.Index(i))
		}
	case reflect.Pointer:
		if !v.IsNil() {
			all(v.Elem())
		}
	}
}
