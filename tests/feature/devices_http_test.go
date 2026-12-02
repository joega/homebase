package feature_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/devices"
	"app/models"
	"app/tests"
)

func requestedBrowser(t *testing.T, client *laraveltest.Client, name string) (*laraveltest.Client, models.Device) {
	t.Helper()
	browser := client.NewBrowser()
	browser.WithoutRedirects().Post("/device", url.Values{"name": {name}, "state": {"approved"}, "role": {"admin"}, "allow_attribution": {"true"}}).
		AssertRedirect("/device").AssertCookiePresent(devices.CookieName)
	device, err := model.Query[models.Device]().WhereEq("name", name).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if device.State != "pending" || device.AllowAttribution {
		t.Fatal("browser registration elevated device permissions")
	}
	return browser, device
}

func devicePath(device models.Device) string { return "/devices/" + strconv.FormatInt(device.ID, 10) }
func deviceVersion(v int64) string           { return strconv.FormatInt(v, 10) }

func approveBrowser(t *testing.T, admin *laraveltest.Client, device models.Device, attribution bool) {
	t.Helper()
	values := url.Values{"version": {deviceVersion(device.Version)}, "code": {device.PairingCode}}
	if attribution {
		values.Set("allow_attribution", "true")
	}
	admin.WithoutRedirects().Post(devicePath(device)+"/approve", values).AssertRedirect(devicePath(device))
}

func TestDeviceRequestApprovalCapabilitiesAndImmediateRevocation(t *testing.T) {
	client, admin, member := preferencesHTTPFixture(t)
	adminBrowser := client.NewBrowser().ActingAs(&admin)
	browser, pending := requestedBrowser(t, client, "Kitchen display")
	path := devicePath(pending)
	browser.Get("/device").AssertOK().AssertSee("Waiting for approval").AssertSee(pending.PairingCode).AssertDontSee("Maple House")
	browser.WithoutRedirects().Get("/").AssertRedirect("/device")
	browser.WithoutRedirects().Get("/people").AssertRedirect("/device")
	browser.WithoutRedirects().Post("/device", url.Values{"name": {"Duplicate"}}).AssertRedirect("/device")
	client.AssertDatabaseCount("devices", 1)
	memberBrowser := client.NewBrowser().ActingAs(&member)
	for _, route := range []string{"/devices", path} {
		memberBrowser.Get(route).AssertForbidden()
	}
	for _, action := range []string{"approve", "revoke", "attribution"} {
		memberBrowser.Post(path+"/"+action, url.Values{"version": {"1"}, "code": {pending.PairingCode}, "allow_attribution": {"true"}}).AssertForbidden()
		browser.WithoutRedirects().Post(path+"/"+action, nil).AssertRedirect("/login")
	}
	adminBrowser.Post(path+"/approve", url.Values{"version": {"1"}, "code": {"BADCODE"}, "allow_attribution": {"true"}}).
		AssertUnprocessable().AssertSee("Enter the matching code").AssertSeeHTML(`value="BADCODE"`)
	client.AssertDatabaseHas("devices", db.Values{"id": pending.ID, "state": "pending", "version": 1})
	approveBrowser(t, adminBrowser, pending, false)
	browser.Get("/").AssertOK().AssertSee("Maple House").AssertDontSee("Attributing to:").AssertDontSee("Household settings")
	browser.Get("/people").AssertOK().AssertSee("Alex").AssertDontSee("Add person")
	browser.Get("/attribution").AssertForbidden()
	browser.Post("/attribution", url.Values{"person_id": {"0"}}).AssertForbidden()
	browser.WithoutRedirects().Get("/settings/household").AssertRedirect("/login")
	browser.WithoutRedirects().Post("/people", url.Values{"name": {"Forged"}}).AssertRedirect("/login")
	adminBrowser.WithoutRedirects().Post(path+"/attribution", url.Values{"version": {"2"}, "allow_attribution": {"true"}}).AssertRedirect(path)
	profile, err := model.Query[models.Person]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	browser.Get("/attribution").AssertOK().AssertSee("approved shared device").AssertDontSee("You remain signed in as")
	browser.WithoutRedirects().Post("/attribution", url.Values{"person_id": {deviceVersion(profile.ID)}, "user_id": {deviceVersion(admin.ID)}, "role": {"admin"}}).AssertRedirect("/")
	browser.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Alex</strong>`)
	browser.WithoutRedirects().Post("/people", url.Values{"name": {"Still forbidden"}}).AssertRedirect("/login")
	client.AssertDatabaseHas("users", db.Values{"id": member.ID, "role": "member", "person_id": nil})
	adminBrowser.WithoutRedirects().Post(path+"/revoke", url.Values{"version": {"3"}}).AssertRedirect(path)
	browser.WithoutRedirects().Get("/").AssertRedirect("/device")
	browser.WithoutRedirects().Get("/people").AssertRedirect("/device")
	browser.Get("/device").AssertOK().AssertSee("Device access revoked").AssertDontSee("Save device preferences")
	browser.Post("/device/preferences", url.Values{"_method": {"PATCH"}, "layout": {"display"}, "version": {"1"}}).AssertForbidden()
	adminBrowser.Post(path+"/approve", url.Values{"version": {"4"}, "code": {pending.PairingCode}}).AssertStatus(409).AssertSee("Requested action").AssertSee("Approve device").AssertSee(pending.PairingCode)
	client.AssertDatabaseHas("devices", db.Values{"id": pending.ID, "state": "revoked", "layout": "auto"})
}

func TestDevicePreferencesAreCredentialBoundVersionedAndPersistent(t *testing.T) {
	client, admin, _ := preferencesHTTPFixture(t)
	adminBrowser := client.NewBrowser().ActingAs(&admin)
	first, a := requestedBrowser(t, client, "Desk browser")
	second, b := requestedBrowser(t, client, "Hall frame")
	approveBrowser(t, adminBrowser, a, true)
	approveBrowser(t, adminBrowser, b, false)
	first.Get("/device").AssertOK().AssertSee("Save device preferences")
	first.Post("/device/preferences", url.Values{"_method": {"PATCH"}, "version": {"1"}, "layout": {"bogus"}}).AssertUnprocessable().AssertSee("Choose automatic")
	first.WithoutRedirects().Post("/device/preferences", url.Values{"_method": {"PATCH"}, "version": {"1"}, "layout": {"personal"}, "device_id": {deviceVersion(b.ID)}, "id": {deviceVersion(b.ID)}, "state": {"approved"}, "allow_attribution": {"false"}}).AssertRedirect("/device")
	first.Get("/").AssertOK().AssertSeeHTML(`data-layout="personal"`)
	second.Get("/").AssertOK().AssertSeeHTML(`data-layout="auto"`)
	first.Post("/device/preferences", url.Values{"_method": {"PATCH"}, "version": {"1"}, "layout": {"display"}}).
		AssertStatus(409).AssertSee("Your changes haven’t been saved.").AssertSeeHTML(`value="display" checked`).AssertSee("Load the saved preferences")
	first.Get("/device").AssertOK().AssertSeeHTML(`value="personal" checked`)
	adminBrowser.Get(devicePath(a)).AssertOK().AssertSee("personal")
	client.AssertDatabaseHas("devices", db.Values{"id": a.ID, "layout": "personal", "preferences_version": 2, "version": 2, "allow_attribution": true})
	client.AssertDatabaseHas("devices", db.Values{"id": b.ID, "layout": "auto", "preferences_version": 1, "version": 2})
	adminBrowser.Post("/device/preferences", url.Values{"_method": {"PATCH"}, "version": {"1"}, "layout": {"display"}, "device_id": {deviceVersion(a.ID)}}).AssertForbidden()
	first.WithoutRedirects().Post("/device/forget", nil).AssertRedirect("/device").AssertCookieExpired(devices.CookieName)
	first.WithoutRedirects().Get("/").AssertRedirect("/login")
	first.Get("/device").AssertOK().AssertSee("Request access").AssertDontSee("Desk browser")
	client.AssertDatabaseCount("devices", 2)
}

func TestDeviceApprovalConflictsAndCapabilityRemovalPreserveAccountAuthority(t *testing.T) {
	client, admin, member := preferencesHTTPFixture(t)
	manager := client.NewBrowser().ActingAs(&admin)
	browser, pending := requestedBrowser(t, client, "Shared tablet")
	approveBrowser(t, manager, pending, true)
	path := devicePath(pending)
	manager.WithoutRedirects().Post(path+"/attribution", url.Values{"version": {"2"}}).AssertRedirect(path)
	manager.Post(path+"/attribution", url.Values{"version": {"2"}, "allow_attribution": {"true"}}).AssertStatus(409).AssertSee("Load the saved device").AssertSeeHTML(`value="true" checked`)
	browser.Get("/").AssertOK().AssertDontSee("Attributing to:")
	browser.Get("/attribution").AssertForbidden()
	// Account authentication takes priority over the browser's narrower grant.
	browser.WithoutRedirects().Post("/login", url.Values{"email": {member.Email}, "password": {"member test password"}}).AssertRedirect("/")
	browser.Get("/attribution").AssertOK()
	browser.Get("/settings/household").AssertOK().AssertDontSee("Save settings")
	browser.Get(path).AssertForbidden()
	browser.WithoutRedirects().Post("/logout", nil).AssertRedirect("/login")
	browser.Get("/").AssertOK().AssertDontSee("Attributing to:")
	browser.Get("/attribution").AssertForbidden()
}

func TestDeviceRequestsValidationCSRFExpiryAndUnknownCredentials(t *testing.T) {
	unconfigured := tests.New(t)
	unconfigured.Get("/device").AssertOK().AssertSee("household is not ready")
	unconfigured.Post("/device", url.Values{"name": {"Too early"}}).AssertStatus(409)
	unconfigured.AssertDatabaseCount("devices", 0)
	client, admin, _ := preferencesHTTPFixture(t)
	for _, name := range []string{" ", strings.Repeat("x", 81)} {
		client.Post("/device", url.Values{"name": {name}}).AssertUnprocessable()
	}
	client.AssertDatabaseCount("devices", 0)
	noCSRF := client.NewBrowser().WithHeader("Sec-Fetch-Site", "")
	for _, path := range []string{"/device", "/device/forget", "/device/preferences"} {
		values := url.Values{"name": {"Frame"}}
		if path == "/device/preferences" {
			values.Set("_method", "PATCH")
		}
		noCSRF.Post(path, values).AssertStatus(419)
	}
	manager := client.NewBrowser().ActingAs(&admin).WithHeader("Sec-Fetch-Site", "")
	for _, action := range []string{"approve", "revoke", "attribution"} {
		manager.Post("/devices/1/"+action, nil).AssertStatus(419)
	}
	browser, pending := requestedBrowser(t, client, "Expired frame")
	_, err := db.Table("devices").WhereEq("id", pending.ID).Update(client.Context(), db.Values{"pending_until": time.Now().UTC().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	browser.Get("/device").AssertOK().AssertSee("Device request expired").AssertDontSee(pending.PairingCode)
	client.NewBrowser().ActingAs(&admin).Get("/devices").AssertOK().AssertSee("expired · auto layout")
	client.NewBrowser().ActingAs(&admin).Post(devicePath(pending)+"/approve", url.Values{"version": {"1"}, "code": {pending.PairingCode}}).AssertStatus(409)
	client.NewBrowser().WithCookie(devices.CookieName, "invalid-token").WithoutRedirects().Get("/").AssertRedirect("/login")
	manager = client.NewBrowser().ActingAs(&admin)
	manager.Get("/devices/999999").AssertNotFound()
	manager.Get("/devices/bad").AssertNotFound()
}

func TestDeviceAttributionDoesNotReviveAcrossPermissionGrants(t *testing.T) {
	client, admin, _ := preferencesHTTPFixture(t)
	manager := client.NewBrowser().ActingAs(&admin)
	browser, pending := requestedBrowser(t, client, "Entry display")
	approveBrowser(t, manager, pending, true)
	profile, err := model.Query[models.Person]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	browser.WithoutRedirects().Post("/attribution", url.Values{"person_id": {deviceVersion(profile.ID)}}).AssertRedirect("/")
	browser.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Alex</strong>`)
	path := devicePath(pending)
	// The display makes no request between these authority changes.
	manager.WithoutRedirects().Post(path+"/attribution", url.Values{"version": {"2"}}).AssertRedirect(path)
	manager.WithoutRedirects().Post(path+"/attribution", url.Values{"version": {"3"}, "allow_attribution": {"true"}}).AssertRedirect(path)
	browser.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Household</strong>`)
	browser.Get("/attribution").AssertOK().AssertSeeHTML(`value="0" checked`)
}
