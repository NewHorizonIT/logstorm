package health

import "context"

// FuncChecker adapts a function into a Checker.
type FuncChecker struct {
	CheckName  string
	IsCritical bool
	Fn         func(ctx context.Context) error
}

func (f FuncChecker) Name() string                    { return f.CheckName }
func (f FuncChecker) Critical() bool                  { return f.IsCritical }
func (f FuncChecker) Check(ctx context.Context) error { return f.Fn(ctx) }
