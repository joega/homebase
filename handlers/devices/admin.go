package devices

import (
	"errors"
	"net/http"
	"strconv"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	domain "app/devices"
	"app/models"
)

type AdminPage struct {
	Device           models.Device `json:"-"`
	Version          int64         `json:"version"`
	Code             string        `json:"code"`
	AllowAttribution bool          `json:"allow_attribution"`
	Conflict         bool          `json:"-"`
	Action           string        `json:"-"`
	Pending          bool          `json:"-"`
	Approved         bool          `json:"-"`
	Revocable        bool          `json:"-"`
	Status           string        `json:"-"`
}

func Index(r *web.Request) *web.Response {
	list, err := domain.List(r)
	if err != nil {
		return web.Fail(err)
	}
	type row struct {
		models.Device
		Status string
	}
	rows := make([]row, 0, len(list))
	now := date.Now(r)
	for _, device := range list {
		status := device.State
		if device.State != "revoked" && (!device.ExpiresAt.After(now) || device.State == "pending" && !device.PendingUntil.After(now)) {
			status = "expired"
		}
		rows = append(rows, row{Device: device, Status: status})
	}
	return web.View("devices.index", struct{ Devices []row }{rows})
}

func Inspect(r *web.Request) *web.Response {
	id, err := deviceID(r)
	if err != nil {
		return web.Fail(err)
	}
	device, err := domain.Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	page := adminPage(r, device)
	page.Status, _ = r.Session().Value[string]("status")
	return renderAdmin(page)
}

func Approve(r *web.Request) *web.Response        { return mutate(r, "approve") }
func Revoke(r *web.Request) *web.Response         { return mutate(r, "revoke") }
func SetAttribution(r *web.Request) *web.Response { return mutate(r, "attribution") }

func mutate(r *web.Request, action string) *web.Response {
	if err := auth.Authorize(r, models.ManageHousehold()); err != nil {
		return web.Fail(err)
	}
	id, err := deviceID(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[AdminPage]()
	if err != nil {
		return web.Fail(err)
	}
	switch action {
	case "approve":
		err = domain.Approve(r, id, form.Version, form.Code, form.AllowAttribution)
	case "revoke":
		err = domain.Revoke(r, id, form.Version)
	case "attribution":
		err = domain.SetAttribution(r, id, form.Version, form.AllowAttribution)
	}
	if err == nil {
		return web.Redirect("/devices/"+strconv.FormatInt(id, 10)).With("status", "Device access updated.")
	}
	if errors.Is(err, domain.ErrConflict) || errors.Is(err, domain.ErrInvalidCode) || isInputError(err) {
		device, findErr := domain.Find(r, id)
		if findErr != nil {
			return web.Fail(findErr)
		}
		page := adminPage(r, device)
		page.Version, page.Code, page.AllowAttribution = form.Version, form.Code, form.AllowAttribution
		if errors.Is(err, domain.ErrConflict) {
			page.Conflict = true
			page.Action = map[string]string{"approve": "Approve device", "revoke": "Revoke device access", "attribution": "Save device access"}[action]
			return renderAdmin(page).WithStatus(http.StatusConflict)
		}
		if errors.Is(err, domain.ErrInvalidCode) {
			err = &web.InputError{Fields: validation.Errors{{Field: "code", Messages: []string{"Enter the matching code shown on that browser."}}}}
		}
		invalid, _ := errors.AsType[*web.InputError](err)
		return renderAdmin(page).WithErrors(invalid).WithStatus(http.StatusUnprocessableEntity)
	}
	return web.Fail(err)
}

func isInputError(err error) bool { _, ok := errors.AsType[*web.InputError](err); return ok }

func adminPage(r *web.Request, device models.Device) AdminPage {
	now := date.Now(r)
	return AdminPage{Device: device, Version: device.Version, AllowAttribution: device.AllowAttribution,
		Pending:  device.State == "pending" && device.PendingUntil.After(now) && device.ExpiresAt.After(now),
		Approved: device.State == "approved" && device.ExpiresAt.After(now), Revocable: device.State != "revoked"}
}

func renderAdmin(page AdminPage) *web.Response { return web.View("devices.admin", page) }

func deviceID(r *web.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("device"), 10, 64)
	if err != nil || id < 1 {
		return 0, web.Errorf(http.StatusNotFound, "Device not found.")
	}
	return id, nil
}
