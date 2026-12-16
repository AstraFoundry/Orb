// Package inputgate coordinates a local desktop dispatch with the voice turn
// that requested it. A grant never substitutes for local user approval.
package inputgate

import "context"

type key struct{}

// Check returns true if a speech hold invalidated the last screen read.
// Wait on the action worker only, never on the microphone or socket reader.
type Check func(context.Context) (recheck bool, err error)

func With(ctx context.Context, check Check) context.Context {
	return context.WithValue(ctx, key{}, check)
}

func BeforeDispatch(ctx context.Context) (bool, error) {
	if check, ok := ctx.Value(key{}).(Check); ok && ctx.Err() == nil {
		return check(ctx)
	}
	return false, ctx.Err()
}
