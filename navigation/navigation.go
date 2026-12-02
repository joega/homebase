// Package navigation shares only request-local navigation state with the shell.
package navigation

import (
	"go.laravel.com/view"
	"go.laravel.com/web"
)

func Share(r *web.Request, next web.Next) *web.Response {
	isToday := r.URL.Path == "/" || r.URL.Path == "/preview/today"
	base := "/"
	if isToday {
		base = ""
	}
	r = view.Share(r, "todayPage", isToday)
	return next(view.Share(r, "summaryBase", base))
}
