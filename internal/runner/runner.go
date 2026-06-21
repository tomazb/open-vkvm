package runner

import (
	"context"

	"github.com/open-vkvm/open-vkvm/internal/session"
)

type Runner interface {
	Start(context.Context, session.Spec) (session.RunHandle, error)
	Stop(context.Context, string) error
}
