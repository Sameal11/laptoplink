// Package authn implements nonce challenges and fingerprint-signature checks.
package authn

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

const NonceTTL = 30 * time.Second

var (
	ErrUnknownNonce = errors.New("unknown or used nonce")
	ErrExpired      = errors.New("nonce expired")
	ErrWrongDevice  = errors.New("nonce was issued to another device")
	ErrWrongPurpose = errors.New("nonce was issued for another purpose")
	ErrBadSignature = errors.New("invalid signature")
)

// Message builds the bytes that the phone signs (see docs/pairing-protocol.md section 5).
func Message(purpose, deviceID, sessionID string, nonce []byte) []byte {
	m := []byte("laptoplink/v1\n" + purpose + "\n" + deviceID + "\n" + sessionID + "\n")
	return append(m, nonce...)
}

// Verify checks an ASN.1 DER ECDSA P-256 / SHA-256 signature against an X.509 SPKI public key.
func Verify(pubDER, msg, sig []byte) error {
	k, err := x509.ParsePKIXPublicKey(pubDER)
	if err != nil {
		return err
	}
	pub, ok := k.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return errors.New("approval key must be ECDSA P-256")
	}
	h := sha256.Sum256(msg)
	if !ecdsa.VerifyASN1(pub, h[:], sig) {
		return ErrBadSignature
	}
	return nil
}

// ParsePublicKey validates that der is an ECDSA P-256 SPKI key.
func ParsePublicKey(der []byte) error {
	k, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return err
	}
	if pub, ok := k.(*ecdsa.PublicKey); !ok || pub.Curve != elliptic.P256() {
		return errors.New("approval key must be ECDSA P-256")
	}
	return nil
}

type Challenge struct {
	Nonce     []byte
	SessionID string
	Purpose   string
	DeviceID  string // empty for a broadcast challenge (unlock)
	Expires   time.Time
}

type Store struct {
	mu  sync.Mutex
	m   map[string]*Challenge
	now func() time.Time
}

func NewStore() *Store { return &Store{m: map[string]*Challenge{}, now: time.Now} }

// SetClock replaces the clock; for tests.
func (s *Store) SetClock(f func() time.Time) { s.mu.Lock(); s.now = f; s.mu.Unlock() }

func (s *Store) New(purpose, deviceID string) Challenge {
	nonce := make([]byte, 32)
	sess := make([]byte, 8)
	rand.Read(nonce)
	rand.Read(sess)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, c := range s.m { // drop expired entries
		if now.After(c.Expires) {
			delete(s.m, k)
		}
	}
	c := &Challenge{Nonce: nonce, SessionID: hex.EncodeToString(sess), Purpose: purpose, DeviceID: deviceID, Expires: now.Add(NonceTTL)}
	s.m[string(nonce)] = c
	return *c
}

// Lookup validates a nonce without consuming it.
func (s *Store) Lookup(nonce []byte, purpose, deviceID string) (Challenge, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.m[string(nonce)]
	if !ok {
		return Challenge{}, ErrUnknownNonce
	}
	if s.now().After(c.Expires) {
		delete(s.m, string(nonce))
		return Challenge{}, ErrExpired
	}
	if c.Purpose != purpose {
		return Challenge{}, ErrWrongPurpose
	}
	if c.DeviceID != "" && c.DeviceID != deviceID {
		return Challenge{}, ErrWrongDevice
	}
	return *c, nil
}

// Use consumes a nonce; only one caller can succeed.
func (s *Store) Use(nonce []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[string(nonce)]; !ok {
		return ErrUnknownNonce
	}
	delete(s.m, string(nonce))
	return nil
}

// Check looks up the nonce, verifies the signature over the right message, then consumes it.
func (s *Store) Check(nonce, sig, pubDER []byte, purpose, deviceID string) error {
	c, err := s.Lookup(nonce, purpose, deviceID)
	if err != nil {
		return err
	}
	if err := Verify(pubDER, Message(purpose, deviceID, c.SessionID, nonce), sig); err != nil {
		return err
	}
	return s.Use(nonce)
}
