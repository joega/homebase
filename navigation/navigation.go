// Package navigation shares only request-local navigation state with the shell.
package navigation

import (
	"go.laravel.com/view"
	"go.laravel.com/web"
	"strings"
)

func Share(r *web.Request, next web.Next) *web.Response {
	isToday := r.URL.Path == "/" || r.URL.Path == "/preview/today"
	base := "/"
	if isToday {
		base = ""
	}
	r = view.Share(r, "todayPage", isToday)
	r = view.Share(r, "weatherPage", r.URL.Path == "/weather" || r.URL.Path == "/preview/weather")
	r = view.Share(r, "sportsPage", r.URL.Path == "/sports" || r.URL.Path == "/preview/sports")
	r = view.Share(r, "calendarPage", strings.HasPrefix(r.URL.Path, "/calendar") || strings.HasPrefix(r.URL.Path, "/preview/calendar"))
	calendarLink := "/calendar"
	if r.URL.Path == "/preview/today" {
		calendarLink = "#calendar"
	}
	r = view.Share(r, "calendarLink", calendarLink)
	sportsLink := "/sports"
	if r.URL.Path == "/preview/today" {
		sportsLink = "#sports"
	}
	r = view.Share(r, "sportsLink", sportsLink)
	weatherLink := "/weather"
	if r.URL.Path == "/preview/today" {
		weatherLink = "#weather"
	}
	r = view.Share(r, "weatherLink", weatherLink)
	return next(view.Share(r, "summaryBase", base))
}
