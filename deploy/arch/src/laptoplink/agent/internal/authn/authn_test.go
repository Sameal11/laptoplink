package authn

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"testing"
	"time"
)

func key(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	return k, der
}

func sign(t *testing.T, k *ecdsa.PrivateKey, msg []byte) []byte {
	h := sha256.Sum256(msg)
	s, err := ecdsa.SignASN1(rand.Reader, k, h[:])
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMessageFormat(t *testing.T) {
	got := string(Message("unlock", "dev", "sess", []byte{0xff}))
	if got != "laptoplink/v1\nunlock\ndev\nsess\n\xff" {
		t.Fatalf("%q", got)
	}
}

func TestCheckHappyAndReplay(t *testing.T) {
	s := NewStore()
	k, pub := key(t)
	c := s.New("unlock", "")
	sig := sign(t, k, Message("unlock", "dev1", c.SessionID, c.Nonce))
	if err := s.Check(c.Nonce, sig, pub, "unlock", "dev1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Check(c.Nonce, sig, pub, "unlock", "dev1"); err != ErrUnknownNonce {
		t.Fatalf("replay: %v", err)
	}
}

func TestExpired(t *testing.T) {
	s := NewStore()
	now := time.Now()
	s.SetClock(func() time.Time { return now })
	k, pub := key(t)
	c := s.New("unlock", "")
	sig := sign(t, k, Message("unlock", "d", c.SessionID, c.Nonce))
	now = now.Add(31 * time.Second)
	if err := s.Check(c.Nonce, sig, pub, "unlock", "d"); err != ErrExpired {
		t.Fatalf("%v", err)
	}
}

func TestWrongDeviceKeyAndPurpose(t *testing.T) {
	s := NewStore()
	k, pub := key(t)
	_, otherPub := key(t)
	c := s.New("approve:/x", "dev1")
	sig := sign(t, k, Message("approve:/x", "dev1", c.SessionID, c.Nonce))
	if err := s.Check(c.Nonce, sig, pub, "approve:/x", "dev2"); err != ErrWrongDevice {
		t.Fatalf("device: %v", err)
	}
	if err := s.Check(c.Nonce, sig, pub, "approve:/y", "dev1"); err != ErrWrongPurpose {
		t.Fatalf("purpose: %v", err)
	}
	if err := s.Check(c.Nonce, sig, otherPub, "approve:/x", "dev1"); err != ErrBadSignature {
		t.Fatalf("key: %v", err)
	}
	// a failed attempt must not burn the nonce
	if err := s.Check(c.Nonce, sig, pub, "approve:/x", "dev1"); err != nil {
		t.Fatalf("legit use after failures: %v", err)
	}
}

func TestSignatureBoundToDevice(t *testing.T) {
	s := NewStore()
	k, pub := key(t)
	c := s.New("unlock", "")
	sigForA := sign(t, k, Message("unlock", "devA", c.SessionID, c.Nonce))
	if err := s.Check(c.Nonce, sigForA, pub, "unlock", "devB"); err != ErrBadSignature {
		t.Fatalf("%v", err)
	}
}
