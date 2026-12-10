package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	clockLeeway   = 60 * time.Second
	keysMaxAge    = time.Hour
	keysMinRetry  = time.Minute
	keysColdRetry = 10 * time.Second
	keysHardLimit = 24 * time.Hour
	maxTokenBytes = 16 << 10
)

type jwtVerifier struct {
	issuer      string
	aud         string
	certsURL    string
	alg         string
	hd          string
	groupsClaim string
	client      *http.Client
	now         func() time.Time

	mu      sync.Mutex
	keys    map[string]crypto.PublicKey
	fetched time.Time
	tried   time.Time
}

type accessVerifier = jwtVerifier

type accessClaims struct {
	Email      string
	CommonName string
	Groups     []string
}

func newAccessVerifier(team, aud string) *accessVerifier {
	issuer := "https://" + team
	return &jwtVerifier{
		issuer:   issuer,
		aud:      aud,
		certsURL: issuer + "/cdn-cgi/access/certs",
		alg:      "RS256",
		client:   newHTTPClient(),
		now:      time.Now,
	}
}

func newOIDCVerifier(issuer, aud, jwksURL, alg, hd, groupsClaim string) (*jwtVerifier, error) {
	hd = strings.ToLower(strings.TrimSpace(hd))
	if hd == "" {
		return nil, errors.New("hd obrigatório")
	}
	client := *newHTTPClient()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errors.New("redirect para fora de https")
		}
		if len(via) >= 3 {
			return errors.New("redirects demais")
		}
		return nil
	}
	return &jwtVerifier{
		issuer:      issuer,
		aud:         aud,
		certsURL:    jwksURL,
		alg:         alg,
		hd:          hd,
		groupsClaim: groupsClaim,
		client:      &client,
		now:         time.Now,
	}, nil
}

func b64(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

func (v *jwtVerifier) verify(token string) (accessClaims, error) {
	var out accessClaims
	if token == "" {
		return out, errors.New("sem token")
	}
	if len(token) > maxTokenBytes {
		return out, errors.New("token grande demais")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return out, errors.New("token malformado")
	}
	hb, err := b64(parts[0])
	if err != nil {
		return out, errors.New("header inválido")
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(hb, &header); err != nil {
		return out, errors.New("header inválido")
	}
	if header.Alg != v.alg {
		return out, fmt.Errorf("alg não aceito: %q", header.Alg)
	}
	sig, err := b64(parts[2])
	if err != nil {
		return out, errors.New("assinatura inválida")
	}
	key, err := v.key(header.Kid)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !verifySignature(v.alg, key, sum[:], sig) {
		return out, errors.New("assinatura não confere")
	}
	cb, err := b64(parts[1])
	if err != nil {
		return out, errors.New("claims inválidas")
	}
	var claims struct {
		Iss        string          `json:"iss"`
		Aud        json.RawMessage `json:"aud"`
		Exp        *float64        `json:"exp"`
		Nbf        *float64        `json:"nbf"`
		Email      string          `json:"email"`
		Verified   json.RawMessage `json:"email_verified"`
		HD         *string         `json:"hd"`
		CommonName string          `json:"common_name"`
	}
	if err := json.Unmarshal(cb, &claims); err != nil {
		return out, errors.New("claims inválidas")
	}
	if claims.Iss != v.issuer {
		return out, errors.New("issuer não confere")
	}
	if !audContains(claims.Aud, v.aud) {
		return out, errors.New("aud não confere")
	}
	now := v.now()
	if claims.Exp == nil || now.After(time.Unix(int64(*claims.Exp), 0).Add(clockLeeway)) {
		return out, errors.New("token expirado")
	}
	if claims.Nbf != nil && now.Add(clockLeeway).Before(time.Unix(int64(*claims.Nbf), 0)) {
		return out, errors.New("token ainda não vale")
	}
	if v.hd != "" {
		if claims.HD == nil || strings.ToLower(*claims.HD) != v.hd {
			return out, errors.New("hd não confere")
		}
		if claims.Verified != nil && !verifiedTrue(claims.Verified) {
			return out, errors.New("email não verificado")
		}
	}
	if v.groupsClaim != "" {
		var all map[string]json.RawMessage
		if json.Unmarshal(cb, &all) == nil {
			out.Groups = stringList(all[v.groupsClaim])
		}
	}
	out.Email = claims.Email
	out.CommonName = claims.CommonName
	return out, nil
}

func verifySignature(alg string, key crypto.PublicKey, sum, sig []byte) bool {
	switch alg {
	case "RS256":
		k, ok := key.(*rsa.PublicKey)
		return ok && rsa.VerifyPKCS1v15(k, crypto.SHA256, sum, sig) == nil
	case "ES256":
		k, ok := key.(*ecdsa.PublicKey)
		if !ok || len(sig) != 64 {
			return false
		}
		r := new(big.Int).SetBytes(sig[:32])
		s := new(big.Int).SetBytes(sig[32:])
		return ecdsa.Verify(k, sum, r, s)
	}
	return false
}

func verifiedTrue(raw json.RawMessage) bool {
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	var s string
	return json.Unmarshal(raw, &s) == nil && s == "true"
}

func stringList(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		return many
	}
	return nil
}

func audContains(raw json.RawMessage, want string) bool {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return one == want
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		for _, a := range many {
			if a == want {
				return true
			}
		}
	}
	return false
}

func (v *jwtVerifier) key(kid string) (crypto.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.now()
	if k, ok := v.keys[kid]; ok && now.Sub(v.fetched) < keysMaxAge {
		return k, nil
	}
	retry := keysMinRetry
	if v.keys == nil {
		retry = keysColdRetry
	}
	if v.tried.IsZero() || now.Sub(v.tried) >= retry {
		v.tried = now
		if keys, err := v.fetch(); err == nil {
			v.keys = keys
			v.fetched = now
		} else if v.keys == nil {
			return nil, fmt.Errorf("chaves do Access indisponíveis: %w", err)
		}
	}
	if v.keys == nil {
		return nil, errors.New("chaves do Access indisponíveis")
	}
	if now.Sub(v.fetched) > keysHardLimit {
		return nil, errors.New("chaves do Access vencidas e sem renovação")
	}
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	return nil, errors.New("kid desconhecido")
}

func (v *jwtVerifier) fetch() (map[string]crypto.PublicKey, error) {
	resp, err := v.client.Get(v.certsURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("certs: %s", resp.Status)
	}
	var doc struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Y   string `json:"y"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return nil, err
	}
	keys := map[string]crypto.PublicKey{}
	for _, k := range doc.Keys {
		if k.Kid == "" {
			continue
		}
		switch {
		case v.alg == "RS256" && k.Kty == "RSA":
			nb, err1 := b64(k.N)
			eb, err2 := b64(k.E)
			if err1 != nil || err2 != nil || len(eb) == 0 || len(eb) > 4 {
				continue
			}
			e := 0
			for _, c := range eb {
				e = e<<8 | int(c)
			}
			keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: e}
		case v.alg == "ES256" && k.Kty == "EC" && k.Crv == "P-256":
			xb, err1 := b64(k.X)
			yb, err2 := b64(k.Y)
			if err1 != nil || err2 != nil || len(xb) != 32 || len(yb) != 32 {
				continue
			}
			pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(xb), Y: new(big.Int).SetBytes(yb)}
			if _, err := pub.ECDH(); err != nil {
				continue
			}
			keys[k.Kid] = pub
		}
	}
	if len(keys) == 0 {
		return nil, errors.New("nenhuma chave compatível")
	}
	return keys, nil
}
