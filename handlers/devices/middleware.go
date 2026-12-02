package devices

import (
	"go.laravel.com/auth"
	"go.laravel.com/view"
	"go.laravel.com/web"

	domain "app/devices"
	"app/models"
)

// Identify resolves the durable credential afresh on every HTTP request. It
// never installs a device as an authenticated account.
func Identify(r *web.Request, next web.Next) *web.Response {
	if credential, err := r.Cookie(domain.CookieName); err == nil {
		device, err := domain.Resolve(r, credential.Value)
		if err != nil {
			return web.Fail(err)
		}
		r = r.WithContext(domain.WithCurrent(r, device))
		if device != nil {
			r = view.Share(r, "currentDevice", device)
			if domain.CanRead(r) && device.State == "approved" {
				r = view.Share(r, "deviceLayout", device.Layout)
			}
		}
	}
	return next(r).WithHeader("Cache-Control", "no-store")
}

// HouseholdAccess keeps guest sign-in redirects while giving approved displays
// ordinary read access. A known pending/revoked browser returns to its status.
func HouseholdAccess(r *web.Request, next web.Next) *web.Response {
	if domain.CanRead(r) {
		return next(r)
	}
	if domain.Current(r) != nil {
		if r.Header.Get("HX-Request") == "true" {
			return web.HTML("").WithHeader("HX-Redirect", "/device").WithHeader("Cache-Control", "no-store")
		}
		return web.Redirect("/device")
	}
	return (auth.Authenticate{}).Handle(r, next)
}

func AttributionAccess(r *web.Request, next web.Next) *web.Response {
	return HouseholdAccess(r, func(r *web.Request) *web.Response {
		if err := domain.RequireAttribution(r); err != nil {
			return web.Fail(err)
		}
		return next(r)
	})
}

func canManage(r *web.Request) bool {
	user := models.CurrentUser(r)
	return user != nil && user.Role == models.RoleAdmin
}
