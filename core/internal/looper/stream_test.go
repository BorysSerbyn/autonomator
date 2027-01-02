package looper_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

func TestAStreamIsReadAsWhatItTells(t *testing.T) {
	const (
		warmth looper.Stream[int]    = "warmth"
		doors  looper.Stream[string] = "doors"
	)
	var by looper.Fired
	tell := func(ev looper.Event) { by.Events = append(by.Events, ev) }
	each := errors.Join(
		warmth.From(func(_ context.Context, tell func(int)) error { tell(19); tell(20); return nil })(t.Context(), tell),
		doors.From(func(_ context.Context, tell func(string)) error { tell("open"); return nil })(t.Context(), tell),
		looper.Stream[int]("another").From(func(_ context.Context, tell func(int)) error { tell(3); return nil })(t.Context(), tell))
	if got := warmth.In(by); each != nil || !slices.Equal(got, []int{19, 20}) {
		t.Errorf("it told %v, %v", got, each)
	}
}
