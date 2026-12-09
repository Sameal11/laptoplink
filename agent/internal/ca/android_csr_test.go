package ca

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"testing"
)

// tlv mirrors CsrBuilder.tlv in android/.../crypto/CsrBuilder.kt.
func tlv(tag byte, v []byte) []byte {
	out := []byte{tag}
	if len(v) < 0x80 {
		out = append(out, byte(len(v)))
	} else {
		n := 0
		for t := len(v); t > 0; t >>= 8 {
			n++
		}
		out = append(out, byte(0x80|n))
		for i := n - 1; i >= 0; i-- {
			out = append(out, byte(len(v)>>(8*i)))
		}
	}
	return append(out, v...)
}

// TestAndroidStyleCSR builds the CSR with the same byte layout as the Kotlin CsrBuilder
// and checks the agent accepts it and issues a certificate.
func TestAndroidStyleCSR(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	spki, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	cat := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

	version := tlv(0x02, []byte{0x00})
	cn := tlv(0x0C, []byte("Pixel 8"))
	atv := tlv(0x30, cat(tlv(0x06, []byte{0x55, 0x04, 0x03}), cn))
	subject := tlv(0x30, tlv(0x31, atv))
	info := tlv(0x30, cat(version, subject, spki, []byte{0xA0, 0x00}))
	h := sha256.Sum256(info)
	sig, _ := ecdsa.SignASN1(rand.Reader, key, h[:])
	sigAlg := tlv(0x30, tlv(0x06, []byte{0x2A, 0x86, 0x48, 0xCE, 0x3D, 0x04, 0x03, 0x02}))
	csr := tlv(0x30, cat(info, sigAlg, tlv(0x03, append([]byte{0x00}, sig...))))

	c, err := LoadOrCreate(t.TempDir(), "h")
	if err != nil {
		t.Fatal(err)
	}
	der, _, err := c.IssueClient(csr, "dev-android")
	if err != nil {
		t.Fatalf("agent rejected the Android-style CSR: %v", err)
	}
	leaf, _ := x509.ParseCertificate(der)
	if !leaf.PublicKey.(*ecdsa.PublicKey).Equal(&key.PublicKey) {
		t.Fatal("issued certificate has a different key")
	}
}
