package ingestion

import (
	"context"
	"errors"
	"io"
	"net"
	"syscall"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

type produceFailure int

const (
	failureNone produceFailure = iota
	failureCancelled
	failureUnavailable
	failureInternal
	failureTooLarge
)

func (f produceFailure) String() string {
	switch f {
	case failureNone:
		return "none"
	case failureCancelled:
		return "cancelled"
	case failureUnavailable:
		return "unavailable"
	case failureInternal:
		return "internal"
	case failureTooLarge:
		return "too_large"
	default:
		return "unknown"
	}
}

func classifyProduceError(err error) produceFailure {
	if err == nil {
		return failureNone
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		worst := failureNone
		for _, e := range multi.Unwrap() {
			worst = max(worst, classifyProduceError(e))
		}
		return worst
	}
	if f, ok := classifyKnown(err); ok {
		return f
	}
	if inner := errors.Unwrap(err); inner != nil {
		return classifyProduceError(inner)
	}
	return failureInternal
}

func classifyKnown(err error) (produceFailure, bool) {
	// classifyProduceError walks the tree itself; errors.As would descend into
	// nested joins and skip failure precedence.
	if ke, ok := err.(*kerr.Error); ok { //nolint:errorlint // intentional per-node check
		switch {
		case ke == kerr.MessageTooLarge:
			return failureTooLarge, true
		case ke.Retriable:
			return failureUnavailable, true
		default:
			return failureInternal, true
		}
	}

	switch err { //nolint:errorlint // intentional per-node check
	case context.Canceled:
		return failureCancelled, true
	case context.DeadlineExceeded,
		kgo.ErrRecordTimeout,
		kgo.ErrRecordRetries,
		kgo.ErrMaxBuffered,
		kgo.ErrAborting,
		kgo.ErrClientClosed,
		io.EOF,
		io.ErrUnexpectedEOF,
		net.ErrClosed:
		return failureUnavailable, true
	}

	var netErr net.Error
	if errors.As(err, &netErr) {
		return failureUnavailable, true
	}
	if errno, ok := err.(syscall.Errno); ok { //nolint:errorlint // intentional per-node check
		switch errno {
		case syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.EPIPE, syscall.ETIMEDOUT:
			return failureUnavailable, true
		default:
		}
	}

	return failureNone, false
}
