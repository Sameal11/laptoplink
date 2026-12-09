package ca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestCAPersistsAndIssues(t *testing.T) {
	dir := t.TempDir()
	c, err := LoadOrCreate(dir, "h")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := LoadOrCreate(dir, "h")
	if err != nil || c2.Fingerprint() != c.Fingerprint() {
		t.Fatal("CA not reloaded from disk")
	}
	if st, _ := os.Stat(filepath.Join(dir, "ca.key")); st.Mode().Perm() != 0o600 {
		t.Fatalf("ca.key mode %v", st.Mode().Perm())
	}
	ips := []net.IP{net.ParseIP("100.64.0.1")}
	s1, err := c.EnsureServerCert([]string{"a.ts.net"}, ips)
	if err != nil {
		t.Fatal(err)
	}
	s2, _ := c.EnsureServerCert([]string{"a.ts.net"}, ips)
	if string(s1.Certificate[0]) != string(s2.Certificate[0]) {
		t.Fatal("server cert re-issued although SANs are unchanged")
	}
	s3, _ := c.EnsureServerCert([]string{"b.ts.net"}, ips)
	if string(s1.Certificate[0]) == string(s3.Certificate[0]) {
		t.Fatal("server cert not re-issued for new SANs")
	}
	if len(s3.Certificate) != 2 {
		t.Fatal("chain must be [leaf, CA]")
	}
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	csr, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, k)
	der, serial, err := c.IssueClient(csr, "dev-1")
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	if leaf.Subject.CommonName != "dev-1" || SerialHex(leaf.SerialNumber) != serial {
		t.Fatal("client cert content")
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: c.Pool(), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatal(err)
	}
	// a CSR with a tampered signature is refused
	bad := append([]byte{}, csr...)
	bad[len(bad)-3] ^= 0xff
	if _, _, err := c.IssueClient(bad, "x"); err == nil {
		t.Fatal("tampered CSR accepted")
	}
	// half a CA on disk is never overwritten
	os.Remove(filepath.Join(dir, "ca.crt"))
	if _, err := LoadOrCreate(dir, "h"); err == nil {
		t.Fatal("overwrote a CA key")
	}
}
