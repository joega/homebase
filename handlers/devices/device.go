package devices

import (
	"errors"
	"net/http"

	"go.laravel.com/cookie"
	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/attribution"
	domain "app/devices"
	"app/households"
	"app/models"
)

type BrowserPage struct {
	Device   *models.Device
	Name     string `json:"name"`
	Layout   string `json:"layout"`
	Version  int64  `json:"version"`
	Ready    bool   `json:"-"`
	Approved bool   `json:"-"`
	Pending  bool   `json:"-"`
	Conflict bool   `json:"-"`
	Status   string `json:"-"`
}

func Show(r *web.Request) *web.Response {
	page, err := browserPage(r)
	if err != nil {
		return web.Fail(err)
	}
	return renderBrowser(page)
}

func Register(r *web.Request) *web.Response {
	page, err := browserPage(r)
	if err != nil {
		return web.Fail(err)
	}
	if !page.Ready {
		return renderBrowser(page).WithStatus(http.StatusConflict)
	}
	// A browser must explicitly forget its old credential before requesting a
	// new identity. Repeated submissions never mint extra pending devices.
	if page.Device != nil {
		return web.Redirect("/device")
	}
	form, err := r.Bind[struct {
		Name string `json:"name"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	_, token, err := domain.Register(r, form.Name)
	if invalid, ok := errors.AsType[*web.InputError](err); ok {
		page.Name = form.Name
		return renderBrowser(page).WithErrors(invalid).WithStatus(http.StatusUnprocessableEntity)
	}
	if err != nil {
		return web.Fail(err)
	}
	attribution.Forget(r)
	credential := cookie.New(domain.CookieName, token, domain.Lifetime)
	credential.SameSite = http.SameSiteLaxMode
	return web.Redirect("/device").WithCookie(credential)
}

func Forget(r *web.Request) *web.Response {
	attribution.Forget(r)
	return web.Redirect("/device").WithoutCookie(domain.CookieName).
		With("status", "This browser’s device access was removed. An administrator can revoke the saved device to end its access everywhere.")
}

func Preferences(r *web.Request) *web.Response {
	page, err := browserPage(r)
	if err != nil {
		return web.Fail(err)
	}
	if !page.Approved {
		return web.Fail(web.Errorf(http.StatusForbidden, "An approved device credential is required."))
	}
	form, err := r.Bind[struct {
		Layout  string `json:"layout"`
		Version int64  `json:"version"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	credential, err := r.Cookie(domain.CookieName)
	if err != nil {
		return web.Fail(web.Errorf(http.StatusForbidden, "An approved device credential is required."))
	}
	_, err = domain.SavePreferences(r, credential.Value, domain.PreferencesInput{Layout: form.Layout, Version: form.Version})
	page.Layout, page.Version = form.Layout, form.Version
	if errors.Is(err, domain.ErrConflict) {
		page.Conflict = true
		return renderBrowser(page).WithStatus(http.StatusConflict)
	}
	if errors.Is(err, domain.ErrUnavailable) {
		return web.Fail(web.Errorf(http.StatusForbidden, "This device no longer has access. Reload its status."))
	}
	if invalid, ok := errors.AsType[*web.InputError](err); ok {
		return renderBrowser(page).WithErrors(invalid).WithStatus(http.StatusUnprocessableEntity)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/device").With("status", "Device preferences saved.")
}

func browserPage(r *web.Request) (BrowserPage, error) {
	home, err := households.Current(r)
	if err != nil {
		return BrowserPage{}, err
	}
	device := domain.Current(r)
	page := BrowserPage{Device: device, Ready: home != nil, Layout: "auto"}
	page.Status, _ = r.Session().Value[string]("status")
	if device != nil {
		page.Approved = device.State == "approved" && device.ExpiresAt.After(date.Now(r))
		page.Pending = device.State == "pending" && device.PendingUntil.After(date.Now(r)) && device.ExpiresAt.After(date.Now(r))
		page.Layout, page.Version = device.Layout, device.PreferencesVersion
	}
	return page, nil
}

func renderBrowser(page BrowserPage) *web.Response {
	return web.View("devices.browser", page).WithHeader("Cache-Control", "no-store")
}
