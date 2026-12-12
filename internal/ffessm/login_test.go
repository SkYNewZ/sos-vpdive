package ffessm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const realm = "/realms/test"

// fakeKeycloak serves the authorize page, the login form and the token
// endpoint. refuse sets the status of a re-rendered form (0 accepts the
// account); action overrides the form's target, "{host}" standing for the
// server's address.
func fakeKeycloak(t *testing.T, refuse int, action string) (*Client, *int) {
	t.Helper()
	posts := 0
	var state string
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	if action == "" {
		action = "http://{host}" + realm + "/login-actions/authenticate?session_code=s&amp;client_id=" + clientID
	}
	action = strings.ReplaceAll(action, "{host}", srv.Listener.Addr().String())
	form := fmt.Sprintf(`<form id="kc-form-login" onsubmit="return true;" action="%s" method="post"></form>`, action)

	mux.HandleFunc("GET "+realm+"/protocol/openid-connect/auth", func(w http.ResponseWriter, r *http.Request) {
		state = r.URL.Query().Get("state")
		assert.Equal(t, "S256", r.URL.Query().Get("code_challenge_method"))
		http.SetCookie(w, &http.Cookie{Name: "AUTH_SESSION_ID", Value: "session", Path: realm})
		_, _ = fmt.Fprint(w, form)
	})
	mux.HandleFunc("POST "+realm+"/login-actions/authenticate", func(w http.ResponseWriter, r *http.Request) {
		posts++
		assert.Equal(t, clientID, r.URL.Query().Get("client_id"), "the form action is unescaped")
		_, err := r.Cookie("AUTH_SESSION_ID")
		assert.NoError(t, err, "the session cookie comes back")
		assert.Equal(t, "01010001", r.PostFormValue("username"))
		assert.Equal(t, "secret", r.PostFormValue("password"))
		if refuse != 0 {
			w.WriteHeader(refuse)
			_, _ = fmt.Fprint(w, form)
			return
		}
		http.Redirect(w, r, redirectURI+"?"+url.Values{"state": {state}, "code": {"the-code"}}.Encode(), http.StatusFound)
	})
	mux.HandleFunc("POST "+realm+"/protocol/openid-connect/token", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "the-code", r.PostFormValue("code"))
		assert.NotEmpty(t, r.PostFormValue("code_verifier"))
		writeJSON(t, w, map[string]any{"access_token": "kc-token", "expires_in": 300})
	})

	return &Client{username: "01010001", password: "secret", identity: srv.URL + realm, http: srv.Client()}, &posts
}

func TestLoginGetsToken(t *testing.T) {
	c, posts := fakeKeycloak(t, 0, "")
	token, lifetime, err := c.login(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "kc-token", token)
	assert.Equal(t, 5*time.Minute, lifetime)
	assert.Equal(t, 1, *posts)
}

func TestLoginRefusedCredentials(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			c, _ := fakeKeycloak(t, status, "")
			_, _, err := c.login(context.Background())
			assert.ErrorIs(t, err, ErrBadCredentials)
		})
	}
}

func TestLoginFollowsRelativeFormAction(t *testing.T) {
	c, _ := fakeKeycloak(t, 0, realm+"/login-actions/authenticate?session_code=s&amp;client_id="+clientID)
	token, _, err := c.login(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "kc-token", token)
}

func TestLoginRefusesForeignFormAction(t *testing.T) {
	for name, action := range map[string]string{
		"other host":   "http://elsewhere.example.org" + realm + "/login-actions/authenticate?session_code=s",
		"other scheme": "https://{host}" + realm + "/login-actions/authenticate?session_code=s",
	} {
		t.Run(name, func(t *testing.T) {
			c, posts := fakeKeycloak(t, 0, action)
			_, _, err := c.login(context.Background())
			require.ErrorIs(t, err, ErrUnexpected)
			assert.Zero(t, *posts, "the password is never sent")
		})
	}
}
