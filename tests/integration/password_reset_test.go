//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/models"
	"go.laravel.com/hash"
	"go.laravel.com/model"
)

func TestLocalPasswordResetSQLiteRealSessionsAndConcurrentProfileLink(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	one, two, owner, member, person, _ := userLinkApplications(t, ctx)
	oldPassword := "original HTTP reset fixture password"
	replacement := "replacement HTTP reset fixture password"
	checked(t, "set known fixture login password", accounts.ResetPasswordLocally(one.Context(ctx), owner.Email, oldPassword))
	first, second := httptest.NewServer(one), httptest.NewServer(two)
	defer first.Close()
	defer second.Close()
	browsers := []*http.Client{calendarHTTPBrowser(t), calendarHTTPBrowser(t)}
	origins := []string{first.URL, second.URL}
	for i, b := range browsers {
		login := exchange(t, ctx, b, origins[i], http.MethodGet, "/login", nil, false)
		exchange(t, ctx, b, origins[i], http.MethodPost, "/login", url.Values{"_token": {login.csrf(t)}, "email": {owner.Email}, "password": {oldPassword}}, false).status(t, 302)
		exchange(t, ctx, b, origins[i], http.MethodGet, "/people", nil, false).status(t, 200)
	}
	// The user row is shared with deliberate profile linking; narrow password
	// updates must not replace a concurrent mapping or create a lock cycle.
	results := calendarPair(t, ctx, func() error { return accounts.ResetPasswordLocally(one.Context(ctx), owner.Email, replacement) }, func() error { return accounts.LinkPersonLocally(two.Context(ctx), owner.ID, person.ID, 0) })
	for _, e := range results {
		checked(t, "concurrent password recovery and profile mapping", e)
	}
	saved, e := model.Find[models.User](two.Context(ctx), owner.ID)
	checked(t, "read recovered account through independent pool", e)
	if saved.Role != owner.Role || saved.PersonID == nil || *saved.PersonID != person.ID || !hash.Check(replacement, saved.Password) || hash.Check(oldPassword, saved.Password) {
		t.Fatal("password recovery lost role, profile or new credentials")
	}
	untouched, e := model.Find[models.User](two.Context(ctx), member.ID)
	checked(t, "read unaffected account", e)
	if untouched.Password != member.Password || untouched.Role != member.Role {
		t.Fatal("password recovery changed another account")
	}
	for i, b := range browsers {
		r := exchange(t, ctx, b, origins[i], http.MethodGet, "/people", nil, false)
		r.status(t, 302)
		location, e := url.Parse(r.header.Get("Location"))
		if e != nil || location.Path != "/login" {
			t.Fatal("pre-reset session retained household account access")
		}
	}
	login := exchange(t, ctx, browsers[0], first.URL, http.MethodGet, "/login", nil, false)
	exchange(t, ctx, browsers[0], first.URL, http.MethodPost, "/login", url.Values{"_token": {login.csrf(t)}, "email": {owner.Email}, "password": {oldPassword}}, false).status(t, 302)
	login = exchange(t, ctx, browsers[0], first.URL, http.MethodGet, "/login", nil, false)
	login.contains(t, "These credentials do not match our records.")
	exchange(t, ctx, browsers[0], first.URL, http.MethodPost, "/login", url.Values{"_token": {login.csrf(t)}, "email": {owner.Email}, "password": {replacement}}, false).status(t, 302)
	exchange(t, ctx, browsers[0], first.URL, http.MethodGet, "/people", nil, false).status(t, 200)
	checked(t, "reset same fixture password with new hash", accounts.ResetPasswordLocally(two.Context(ctx), owner.Email, replacement))
	exchange(t, ctx, browsers[0], first.URL, http.MethodGet, "/people", nil, false).status(t, 302)
}

func TestLocalPasswordResetRealTerminalPreservesHiddenWhitespace(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	app, _ := application(t, vars)
	call(t, ctx, app, "migrate", "--force")
	user, e := accounts.CreateAdministrator(app.Context(ctx), "Terminal fixture", "terminal-password@example.invalid", "original terminal password")
	checked(t, "create terminal recovery fixture", e)
	root, e := filepath.Abs("../..")
	checked(t, "resolve password command build", e)
	binary := filepath.Join(t.TempDir(), "homebase")
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, ".")
	build.Dir = root
	if e = build.Run(); e != nil {
		t.Fatal("build private terminal recovery fixture failed")
	}
	replacement := "  FICTIONAL_PRIVATE_TERMINAL_PASSWORD  "
	controls := struct {
		Binary          string
		Env             map[string]string
		Email, Password string
	}{binary, vars, user.Email, replacement}
	encoded, e := json.Marshal(controls)
	checked(t, "encode private terminal test controls", e)
	configPath := filepath.Join(t.TempDir(), "terminal.json")
	checked(t, "write private terminal test controls", os.WriteFile(configPath, encoded, 0o600))
	const script = `import errno,json,os,pty,select,signal,sys,termios,time
cfg=json.load(open(sys.argv[1])); cancelling=sys.argv[2]=='cancel'; pid,fd=pty.fork(); data=b''
if pid==0:
 env={**os.environ,**cfg['Env'],'TERM':'xterm-256color','NO_COLOR':'1'}
 os.chdir(os.path.dirname(cfg['Binary'])) # Never load the checkout's private .env.
 os.execve(cfg['Binary'],[cfg['Binary'],'homebase:user-password'],env)
def wait_for(text):
 global data
 end=time.monotonic()+12
 while text.encode() not in data:
  if time.monotonic()>end: raise RuntimeError('terminal prompt deadline')
  if select.select([fd],[],[],0.1)[0]:
   chunk=os.read(fd,65536)
   if not chunk: raise RuntimeError('terminal ended early')
   data+=chunk
try:
 wait_for('Account email');os.write(fd,(cfg['Email']+'\r').encode())
 wait_for('New password')
 if termios.tcgetattr(fd)[3]&termios.ECHO:raise RuntimeError('new-password prompt preceded echo suppression')
 if cancelling:
  os.kill(pid,signal.SIGINT)
 else:
  os.write(fd,(cfg['Password']+'\r').encode())
  wait_for('Confirm new password')
  if termios.tcgetattr(fd)[3]&termios.ECHO:raise RuntimeError('confirmation prompt preceded echo suppression')
  os.write(fd,(cfg['Password']+'\r').encode())
  wait_for('Password updated.')
 end=time.monotonic()+8
 while True:
  ended,status=os.waitpid(pid,os.WNOHANG)
  if ended:
   if os.waitstatus_to_exitcode(status)!=(130 if cancelling else 0): raise RuntimeError('terminal command failed')
   pid=0;break
  if time.monotonic()>end: raise RuntimeError('terminal exit deadline')
  if select.select([fd],[],[],0.1)[0]:
   try:data+=os.read(fd,65536)
   except OSError as e:
    if e.errno!=errno.EIO:raise
 if not termios.tcgetattr(fd)[3]&termios.ECHO:raise RuntimeError('terminal echo was not restored')
 if b'FICTIONAL_PRIVATE_TERMINAL_PASSWORD' in data:raise RuntimeError('secret echoed')
 print('Hidden terminal password recovery passed.')
except BaseException as error:
 reason=str(error) if isinstance(error,RuntimeError) else type(error).__name__
 raise SystemExit('Private terminal recovery verification failed: '+reason+'; transcript withheld.')
finally:
 if pid:
  try:os.kill(pid,signal.SIGKILL);os.waitpid(pid,0)
  except ProcessLookupError:pass
 os.close(fd)
`
	for _, mode := range []string{"save", "cancel"} {
		command := exec.CommandContext(ctx, "python3", "-c", script, configPath, mode)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("real hidden terminal recovery %s failed: %s", mode, strings.TrimSpace(string(output)))
		}
	}
	stored, e := model.Find[models.User](app.Context(ctx), user.ID)
	checked(t, "read terminal recovery result", e)
	if !hash.Check(replacement, stored.Password) || hash.Check(strings.TrimSpace(replacement), stored.Password) || stored.Role != user.Role || stored.ID != user.ID {
		t.Fatal("real terminal changed password whitespace or account authority")
	}
}
