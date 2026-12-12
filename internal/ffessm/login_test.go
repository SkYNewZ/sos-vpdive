package ffessm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	realm        = "/realms/test"
	privateUser  = "PRIVATE_USER-marker"
	privatePass  = "PRIVATE_PASS-marker"
	privateTrail = "PRIVATE_DESCRIPTION-marker"
)

// fakeToken serves Keycloak's token endpoint, answering status and body.
func fakeToken(t *testing.T, status int, body map[string]any) *Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+realm+"/protocol/openid-connect/token", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "application/x-www-form-urlencoded", r.Header.Get("Content-Type"))
		assert.Equal(t, "password", r.PostFormValue("grant_type"))
		assert.Equal(t, clientID, r.PostFormValue("client_id"))
		assert.Equal(t, scope, r.PostFormValue("scope"))
		assert.Equal(t, privateUser, r.PostFormValue("username"))
		assert.Equal(t, privatePass, r.PostFormValue("password"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		writeJSON(t, w, body)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Client{username: privateUser, password: privatePass, identity: srv.URL + realm, http: srv.Client()}
}

func TestLoginGetsToken(t *testing.T) {
	c := fakeToken(t, http.StatusOK, map[string]any{"access_token": "kc-token", "expires_in": 300, "token_type": "Bearer"})
	token, lifetime, err := c.login(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "kc-token", token)
	assert.Equal(t, 5*time.Minute, lifetime)
}

func TestLoginRefusedCredentials(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   map[string]any
	}{
		"invalid_grant": {http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": privateTrail}},
		"401":           {http.StatusUnauthorized, map[string]any{"error": "invalid_client"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := fakeToken(t, tc.status, tc.body).login(context.Background())
			assert.ErrorIs(t, err, ErrBadCredentials)
		})
	}
}

func TestLoginUnexpectedAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   map[string]any
		want   string
	}{
		"direct grant disabled": {http.StatusBadRequest, map[string]any{"error": "unauthorized_client", "error_description": privateTrail}, `400 "unauthorized_client"`},
		"server error":          {http.StatusInternalServerError, map[string]any{"message": privateTrail}, "500"},
		"no token":              {http.StatusOK, map[string]any{"expires_in": 300}, "200"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := fakeToken(t, tc.status, tc.body).login(context.Background())
			require.ErrorIs(t, err, ErrUnexpected)
			assert.Contains(t, err.Error(), tc.want)
			for _, secret := range []string{privateUser, privatePass, privateTrail} {
				assert.NotContains(t, err.Error(), secret)
			}
		})
	}
}
