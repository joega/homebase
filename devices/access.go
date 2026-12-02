package devices

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/date"

	"app/models"
)

type contextKey struct{}

// WithCurrent carries only the credential resolved for this request. Callers
// must resolve it again on the next request so revocation cannot be cached.
func WithCurrent(ctx context.Context, device *models.Device) context.Context {
	return context.WithValue(ctx, contextKey{}, device)
}

func Current(ctx context.Context) *models.Device {
	device, _ := ctx.Value(contextKey{}).(*models.Device)
	return device
}

func CanRead(ctx context.Context) bool {
	return models.CurrentUser(ctx) != nil || active(ctx, Current(ctx))
}

func CanAttribute(ctx context.Context) bool {
	if models.CurrentUser(ctx) != nil {
		return true
	}
	device := Current(ctx)
	return active(ctx, device) && device.AllowAttribution
}

func RequireRead(ctx context.Context) error {
	if CanRead(ctx) {
		return nil
	}
	return accessDenied(ctx)
}

func RequireAttribution(ctx context.Context) error {
	if CanAttribute(ctx) {
		return nil
	}
	return accessDenied(ctx)
}

func accessDenied(ctx context.Context) error {
	if Current(ctx) == nil {
		return auth.ErrUnauthenticated
	}
	return auth.Allow(false)
}

func active(ctx context.Context, device *models.Device) bool {
	return device != nil && device.HouseholdID == 1 && device.State == "approved" && device.ExpiresAt.After(date.Now(ctx))
}
