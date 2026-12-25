package main

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

type keyAccount struct {
	ID          []byte                `json:"id"`
	Credentials []webauthn.Credential `json:"credentials"`
}

func (a *keyAccount) WebAuthnID() []byte                         { return a.ID }
func (a *keyAccount) WebAuthnName() string                       { return "Backroom" }
func (a *keyAccount) WebAuthnDisplayName() string                { return "Backroom" }
func (a *keyAccount) WebAuthnCredentials() []webauthn.Credential { return a.Credentials }

type keyTicket struct {
	Role, SID, Kind, IP string
	Data                *webauthn.SessionData
	Expires             time.Time
}

var keyMu sync.Mutex
var keyAccounts = map[string]*keyAccount{}
var keyTickets = map[string]keyTicket{}
var keys *webauthn.WebAuthn

func initPasskeys() error {
	u, e := url.Parse(origin)
	if e != nil {
		return e
	}
	keys, e = webauthn.New(&webauthn.Config{RPID: u.Hostname(), RPDisplayName: "Backroom", RPOrigins: []string{origin}, AuthenticatorSelection: protocol.AuthenticatorSelection{ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired}})
	if e != nil {
		return e
	}
	if e = load(db+"/passkeys.json", &keyAccounts); e != nil && !strings.Contains(e.Error(), "no such file") {
		return e
	}
	if keyAccounts == nil {
		keyAccounts = map[string]*keyAccount{}
	}
	return nil
}
func newTicket(k keyTicket) string {
	keyMu.Lock()
	defer keyMu.Unlock()
	for id, v := range keyTickets {
		if time.Now().After(v.Expires) {
			delete(keyTickets, id)
		}
	}
	if len(keyTickets) >= 64 {
		return ""
	}
	id := token()
	k.Expires = time.Now().Add(3 * time.Minute)
	keyTickets[id] = k
	return id
}
func takeTicket(id, kind, role, sid, ip string) (*webauthn.SessionData, bool) {
	keyMu.Lock()
	defer keyMu.Unlock()
	t, ok := keyTickets[id]
	delete(keyTickets, id)
	return t.Data, ok && t.Kind == kind && t.Role == role && t.SID == sid && (kind != "login" || t.IP == ip) && time.Now().Before(t.Expires)
}
func passkeyList(w http.ResponseWriter, role string) {
	keyMu.Lock()
	defer keyMu.Unlock()
	ids := []string{}
	if a := keyAccounts[role]; a != nil {
		for _, c := range a.Credentials {
			ids = append(ids, hex.EncodeToString(c.ID))
		}
	}
	out(w, ids)
}
func passkeyHandler(w http.ResponseWriter, r *http.Request, path string) {
	var q struct {
		Role, Password, Ticket, ID string
		Response                   json.RawMessage
	}
	if json.NewDecoder(r.Body).Decode(&q) != nil {
		fail(w, 400)
		return
	}
	if q.Role != "admin" {
		fail(w, 400)
		return
	}
	if strings.HasPrefix(path, "/api/passkeys/login/") {
		select {
		case loginSlot <- true:
			defer func() { <-loginSlot }()
		default:
			fail(w, 429)
			return
		}
		ip := clientIP(r)
		x := attemptsByIP[ip]
		if time.Now().After(x.End) {
			x = attempts{End: time.Now().Add(5 * time.Minute)}
		}
		if x.N >= 6 {
			fail(w, 429)
			return
		}
		keyMu.Lock()
		a := keyAccounts[q.Role]
		keyMu.Unlock()
		if a == nil || len(a.Credentials) == 0 {
			fail(w, 401)
			return
		}
		if path == "/api/passkeys/login/begin" {
			opts, data, e := keys.BeginLogin(a, webauthn.WithUserVerification(protocol.VerificationRequired))
			if e != nil {
				fail(w, 500)
				return
			}
			id := newTicket(keyTicket{Role: q.Role, Kind: "login", IP: ip, Data: data})
			if id == "" {
				fail(w, 429)
				return
			}
			out(w, M{"ticket": id, "options": opts})
			return
		}
		if path != "/api/passkeys/login/finish" {
			fail(w, 404)
			return
		}
		data, ok := takeTicket(q.Ticket, "login", q.Role, "", ip)
		if !ok {
			fail(w, 403)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(q.Response))
		credential, e := keys.FinishLogin(a, *data, r)
		if e != nil {
			x.N++
			attemptsByIP[ip] = x
			audit(q.Role, "passkey-login", ip, false)
			fail(w, 401)
			return
		}
		keyMu.Lock()
		for i := range a.Credentials {
			if bytes.Equal(a.Credentials[i].ID, credential.ID) {
				a.Credentials[i] = *credential
				break
			}
		}
		e = save(db+"/passkeys.json", keyAccounts)
		keyMu.Unlock()
		if e != nil {
			fail(w, 500)
			return
		}
		delete(attemptsByIP, ip)
		createSession(w, q.Role, ip)
		return
	}
	select {
	case loginSlot <- true:
		defer func() { <-loginSlot }()
	default:
		fail(w, 429)
		return
	}
	s, sid := session(r)
	if sid == "" {
		fail(w, 401)
		return
	}
	if r.Header.Get("X-CSRF") != s.CSRF || s.Role != q.Role {
		fail(w, 403)
		return
	}
	if path == "/api/passkeys/register/begin" {
		u, ok := users[q.Role]
		if !ok || len(q.Password) > 1024 || subtle.ConstantTimeCompare([]byte(hash(q.Password, u.Salt)), []byte(u.Hash)) != 1 {
			fail(w, 403)
			return
		}
		keyMu.Lock()
		a := keyAccounts[q.Role]
		if a == nil {
			b := make([]byte, 32)
			if _, e := rand.Read(b); e != nil {
				keyMu.Unlock()
				fail(w, 500)
				return
			}
			a = &keyAccount{ID: b}
		}
		opts, data, e := keys.BeginRegistration(a, webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired))
		keyMu.Unlock()
		if e != nil {
			fail(w, 500)
			return
		}
		id := newTicket(keyTicket{Role: q.Role, SID: sid, Kind: "register", Data: data})
		if id == "" {
			fail(w, 429)
			return
		}
		out(w, M{"ticket": id, "options": opts})
		return
	}
	if path == "/api/passkeys/register/finish" {
		data, ok := takeTicket(q.Ticket, "register", q.Role, sid, "")
		if !ok {
			fail(w, 403)
			return
		}
		keyMu.Lock()
		defer keyMu.Unlock()
		a := keyAccounts[q.Role]
		if a == nil {
			a = &keyAccount{ID: data.UserID}
		}
		r.Body = io.NopCloser(bytes.NewReader(q.Response))
		credential, e := keys.FinishRegistration(a, *data, r)
		if e != nil {
			fail(w, 400)
			return
		}
		a.Credentials = append(a.Credentials, *credential)
		keyAccounts[q.Role] = a
		if save(db+"/passkeys.json", keyAccounts) != nil {
			fail(w, 500)
			return
		}
		audit(q.Role, "passkey-register", "", true)
		out(w, true)
		return
	}
	if path == "/api/passkeys/delete" {
		u, ok := users[q.Role]
		if !ok || subtle.ConstantTimeCompare([]byte(hash(q.Password, u.Salt)), []byte(u.Hash)) != 1 {
			fail(w, 403)
			return
		}
		id, e := hex.DecodeString(q.ID)
		if e != nil {
			fail(w, 400)
			return
		}
		keyMu.Lock()
		defer keyMu.Unlock()
		a := keyAccounts[q.Role]
		if a == nil {
			fail(w, 404)
			return
		}
		found := false
		next := a.Credentials[:0]
		for _, c := range a.Credentials {
			if bytes.Equal(c.ID, id) {
				found = true
			} else {
				next = append(next, c)
			}
		}
		if !found {
			fail(w, 404)
			return
		}
		a.Credentials = next
		if save(db+"/passkeys.json", keyAccounts) != nil {
			fail(w, 500)
			return
		}
		audit(q.Role, "passkey-delete", q.ID, true)
		out(w, true)
		return
	}
	fail(w, 404)
}
