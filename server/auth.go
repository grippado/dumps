package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
)

type authenticator interface {
	authenticate(r *http.Request) (string, error)
}

type principal struct {
	user      string
	publisher bool
	admin     bool
}

type principalAuth interface {
	principal(r *http.Request) (principal, error)
}

func identify(a authenticator, r *http.Request) (principal, error) {
	if pa, ok := a.(principalAuth); ok {
		return pa.principal(r)
	}
	user, err := a.authenticate(r)
	if err != nil {
		return principal{}, err
	}
	return principal{user: user, publisher: true, admin: true}, nil
}

type accessAuth struct{ v tokenVerifier }

func (a accessAuth) authenticate(r *http.Request) (string, error) {
	c, err := a.v.verify(r.Header.Get("Cf-Access-Jwt-Assertion"))
	if err != nil {
		return "", err
	}
	if c.Email != "" {
		return c.Email, nil
	}
	if c.CommonName != "" {
		return "service:" + c.CommonName, nil
	}
	return "", nil
}

type tailscaleAuth struct{ allow map[string]bool }

func fromLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (a tailscaleAuth) authenticate(r *http.Request) (string, error) {
	if !fromLoopback(r) {
		return "", errors.New("tailscale: pedido fora do loopback")
	}
	login := strings.TrimSpace(r.Header.Get("Tailscale-User-Login"))
	if login == "" {
		return "", errors.New("tailscale: sem Tailscale-User-Login")
	}
	if len(a.allow) > 0 && !a.allow[strings.ToLower(login)] {
		return "", errors.New("tailscale: login fora da lista")
	}
	return login, nil
}

type noAuth struct{}

func forwarded(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "Forwarded", "Cf-Connecting-Ip", "X-Real-Ip", "Cf-Access-Jwt-Assertion"} {
		if r.Header.Get(h) != "" {
			return true
		}
	}
	return false
}

func (noAuth) authenticate(r *http.Request) (string, error) {
	if !fromLoopback(r) || forwarded(r) {
		return "", errors.New("sem login só aceita pedido direto do loopback")
	}
	return "local", nil
}

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

type roleSet struct {
	users  map[string]bool
	groups map[string]bool
}

func parseRoleSet(entries []string) (roleSet, error) {
	rs := roleSet{users: map[string]bool{}, groups: map[string]bool{}}
	for _, raw := range entries {
		e := strings.ToLower(strings.TrimSpace(raw))
		switch {
		case strings.HasPrefix(e, "@"):
			if len(e) == 1 || strings.ContainsAny(e, " \t,") {
				return rs, fmt.Errorf("grupo inválido: %q", raw)
			}
			rs.groups[e[1:]] = true
		case strings.Count(e, "@") == 1 && !strings.HasSuffix(e, "@") && !strings.ContainsAny(e, " \t,"):
			rs.users[e] = true
		default:
			return rs, fmt.Errorf("entrada inválida %q: use um e-mail ou @grupo", raw)
		}
	}
	return rs, nil
}

func (rs roleSet) empty() bool { return len(rs.users) == 0 && len(rs.groups) == 0 }

func (rs roleSet) matches(email string, groups []string) bool {
	if rs.users[email] {
		return true
	}
	for _, g := range groups {
		if rs.groups[strings.ToLower(g)] {
			return true
		}
	}
	return false
}

type jwtAuth struct {
	v          tokenVerifier
	header     string
	allow      roleSet
	publishers roleSet
	admins     roleSet
}

func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, c := range name {
		if !(c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

func (a jwtAuth) token(r *http.Request) string {
	raw := strings.TrimSpace(r.Header.Get(a.header))
	if !strings.EqualFold(a.header, "Authorization") {
		return raw
	}
	scheme, rest, ok := strings.Cut(raw, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(rest)
}

func (a jwtAuth) principal(r *http.Request) (principal, error) {
	c, err := a.v.verify(a.token(r))
	if err != nil {
		return principal{}, err
	}
	email := strings.ToLower(strings.TrimSpace(c.Email))
	if email == "" {
		return principal{}, errors.New("jwt: token sem email")
	}
	admin := a.admins.matches(email, c.Groups)
	publisher := admin || a.publishers.matches(email, c.Groups)
	if !publisher && !a.allow.empty() && !a.allow.matches(email, c.Groups) {
		return principal{}, errors.New("jwt: leitor fora da lista")
	}
	return principal{user: email, publisher: publisher, admin: admin}, nil
}

func (a jwtAuth) authenticate(r *http.Request) (string, error) {
	p, err := a.principal(r)
	return p.user, err
}
