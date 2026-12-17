package server

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/oidc"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
)

// toStandIn sends every request, whatever host its URL names, to the
// stand-in issuer on loopback, so an issuer URL may be any spelling of a
// host and no request leaves the machine.
type toStandIn struct {
	base   http.RoundTripper
	target *url.URL
}

func (s toStandIn) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	u := *req.URL
	u.Scheme, u.Host = s.target.Scheme, s.target.Host
	clone.URL, clone.Host = &u, s.target.Host
	return s.base.RoundTrip(clone)
}

// verifiedPair verifies a GitLab CI token of user 1001 from an issuer at
// ciURL, and signs user 1001 in, with the code flow, at a people issuer
// at peopleURL. Both URLs reach one stand-in on loopback.
func verifiedPair(t *testing.T, ciURL, peopleURL string) (ci, person *oidc.Token) {
	t.Helper()
	ctx := context.Background()
	is := oidctest.New(t)
	target, err := url.Parse(is.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := is.Client()
	client.Transport = toStandIn{base: client.Transport, target: target}

	is.URL = ciURL
	v := oidc.New(oidc.Options{})
	if ref := v.Add(ctx, oidc.Issuer{Name: "gitlab", Kind: oidc.GitLabCI, URL: ciURL, Audience: "https://writ.example.com", Client: client}); ref != nil {
		t.Fatal(ref)
	}
	job := oidctest.GitLabJob(ciURL, "https://writ.example.com", time.Now())
	job["user_id"] = "1001"
	ci, ref := v.Verify(ctx, oidctest.Sign(is.Keys()[0], job))
	if ref != nil {
		t.Fatal(ref)
	}

	is.URL = peopleURL
	is.SetClient("writ-client", "synthetic-client-secret")
	claims, userinfo := oidctest.GitLabPerson()
	claims["sub"], userinfo["sub"] = "1001", "1001"
	is.SetPerson(claims, userinfo)
	p, ref := oidc.NewProvider(ctx, oidc.ProviderOptions{Name: "sso", URL: peopleURL, ClientID: "writ-client", ClientSecret: "synthetic-client-secret", Client: client})
	if ref != nil {
		t.Fatal(ref)
	}
	const redirect = "https://writ.example.com/ui/callback"
	auth, verifier := p.AuthCodeURL(redirect, "state", "nonce")
	browser := *client
	browser.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := browser.Get(auth)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	back, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || resp.StatusCode != http.StatusFound {
		t.Fatalf("the stand-in's authorize answered %d: %v", resp.StatusCode, err)
	}
	person, ref = p.Exchange(ctx, back.Query().Get("code"), verifier, redirect, "nonce")
	if ref != nil {
		t.Fatal(ref)
	}
	return ci, person
}

func issuers(ciURL, ciIdentity, peopleURL, peopleIdentity string) *Config {
	return &Config{Issuers: []Issuer{
		{Name: "gitlab", Kind: oidc.GitLabCI, URL: ciURL, Identity: ciIdentity},
		{Name: "sso", Kind: oidc.People, URL: peopleURL, Identity: peopleIdentity},
	}}
}

// A token of an issuer the config gives no identity names no person, and
// such an issuer starts no session.
func TestNoIdentityNoPerson(t *testing.T) {
	t.Parallel()
	const u = "https://gitlab.example.com"
	ciTok, personTok := verifiedPair(t, u, u)
	if p := newPrincipal(ciTok, "", &authz.Policy{}); p.info.Person != "" {
		t.Errorf("a token without an identity names person %q", p.info.Person)
	}
	s := &Server{cfg: issuers(u, "", u, ""), now: time.Now, log: slog.New(slog.DiscardHandler)}
	if _, _, err := s.startSession(context.Background(), personTok, control.CLI, time.Now(), &control.Entry{Request: "R"}); err == nil {
		t.Error("an issuer without an identity started a session")
	}
}
