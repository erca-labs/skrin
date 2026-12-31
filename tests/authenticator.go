package tests

// Authenticator is adapted from the software authenticator in
// github.com/WendellAdriel/laravel-go-passkeys (MIT licensed).

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/url"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/google/uuid"
)

// Authenticator is a software passkey authenticator used in tests.
type Authenticator struct {
	t      testing.TB
	origin string
	rpID   string
}

// SoftPasskey is a passkey held by an Authenticator.
type SoftPasskey struct {
	id         []byte
	key        *ecdsa.PrivateKey
	userHandle []byte
	counter    uint32
}

// NewAuthenticator returns an authenticator for appURL, matching APP_URL.
func NewAuthenticator(t testing.TB, appURL string) *Authenticator {
	t.Helper()

	parsed, err := url.Parse(appURL)
	if err != nil {
		t.Fatal(err)
	}

	return &Authenticator{t: t, origin: parsed.Scheme + "://" + parsed.Host, rpID: parsed.Hostname()}
}

// Create answers creation options as navigator.credentials.create does.
func (a *Authenticator) Create(options json.RawMessage) (json.RawMessage, *SoftPasskey) {
	a.t.Helper()

	var opts struct {
		Challenge string `json:"challenge"`
		User      struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	a.must(json.Unmarshal(options, &opts))

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	a.must(err)
	passkey := &SoftPasskey{id: randomBytes(16), key: key, userHandle: a.decoded(opts.User.ID)}

	aaguid := uuid.MustParse("fbfc3007-154e-4ecc-8c0b-6e020557d7bd")
	attested := binary.BigEndian.AppendUint16(aaguid[:], uint16(len(passkey.id)))
	attested = append(attested, passkey.id...)
	attested = append(attested, a.cosePublicKey(&key.PublicKey)...)
	object, err := webauthncbor.Marshal(map[string]any{
		"fmt":      "none",
		"attStmt":  map[string]any{},
		"authData": a.authData(0x01|0x04|0x08|0x10|0x40, 0, attested),
	})
	a.must(err)

	return a.credential(passkey.id, map[string]any{
		"clientDataJSON":    a.clientData("webauthn.create", opts.Challenge),
		"attestationObject": encoded(object),
		"transports":        []string{"internal", "hybrid"},
	}), passkey
}

// Sign answers request options with passkey as navigator.credentials.get does.
func (a *Authenticator) Sign(options json.RawMessage, passkey *SoftPasskey) json.RawMessage {
	a.t.Helper()

	var opts struct {
		Challenge string `json:"challenge"`
	}
	a.must(json.Unmarshal(options, &opts))

	passkey.counter++
	authData := a.authData(0x01|0x04|0x08|0x10, passkey.counter, nil)
	clientData := a.clientData("webauthn.get", opts.Challenge)
	hash := sha256.Sum256(a.decoded(clientData))
	digest := sha256.Sum256(append(authData, hash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, passkey.key, digest[:])
	a.must(err)

	return a.credential(passkey.id, map[string]any{
		"clientDataJSON":    clientData,
		"authenticatorData": encoded(authData),
		"signature":         encoded(signature),
		"userHandle":        encoded(passkey.userHandle),
	})
}

func (a *Authenticator) authData(flags byte, counter uint32, attested []byte) []byte {
	rpIDHash := sha256.Sum256([]byte(a.rpID))
	data := append(rpIDHash[:], flags)
	data = binary.BigEndian.AppendUint32(data, counter)

	return append(data, attested...)
}

func (a *Authenticator) clientData(kind, challenge string) string {
	data, err := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": a.origin, "crossOrigin": false})
	a.must(err)

	return encoded(data)
}

func (a *Authenticator) credential(id []byte, response map[string]any) json.RawMessage {
	data, err := json.Marshal(map[string]any{
		"id":                      encoded(id),
		"rawId":                   encoded(id),
		"type":                    "public-key",
		"response":                response,
		"clientExtensionResults":  map[string]any{},
		"authenticatorAttachment": "platform",
	})
	a.must(err)

	return data
}

func (a *Authenticator) cosePublicKey(key *ecdsa.PublicKey) []byte {
	point, err := key.Bytes()
	a.must(err)
	data, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: point[1:33], -3: point[33:]})
	a.must(err)

	return data
}

func (a *Authenticator) decoded(text string) []byte {
	data, err := base64.RawURLEncoding.DecodeString(text)
	a.must(err)

	return data
}

func (a *Authenticator) must(err error) {
	a.t.Helper()
	if err != nil {
		a.t.Fatal(err)
	}
}

func randomBytes(n int) []byte {
	data := make([]byte, n)
	_, _ = rand.Read(data)

	return data
}

func encoded(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}
