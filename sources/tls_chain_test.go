package sources

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A root, an intermediate it signed, and a server certificate the
// intermediate signed that names where the intermediate is to be had.
type testChain struct {
	root, intermediate, leaf *x509.Certificate
	leafKey                  *ecdsa.PrivateKey
	roots                    *x509.CertPool
}

const testIssuerURL = "http://issuer.example/intermediate.crt"

func newTestChain(t *testing.T, name string) testChain {
	t.Helper()
	serial := int64(0)
	make := func(subject string, ca bool, parent *x509.Certificate, parentKey *ecdsa.PrivateKey, edit func(*x509.Certificate)) (*x509.Certificate, *ecdsa.PrivateKey) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		serial++
		template := &x509.Certificate{
			SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: subject},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
			IsCA: ca, BasicConstraintsValid: true,
			KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		}
		if edit != nil {
			edit(template)
		}
		if parent == nil {
			parent, parentKey = template, key
		}
		der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, parentKey)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return cert, key
	}
	root, rootKey := make("test root", true, nil, nil, nil)
	intermediate, intermediateKey := make("test intermediate", true, root, rootKey, nil)
	leaf, leafKey := make(name, false, intermediate, intermediateKey, func(c *x509.Certificate) {
		c.DNSNames = []string{name}
		c.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)}
		c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		c.IssuingCertificateURL = []string{testIssuerURL}
	})
	roots := x509.NewCertPool()
	roots.AddCert(root)
	return testChain{root: root, intermediate: intermediate, leaf: leaf, leafKey: leafKey, roots: roots}
}

func TestVerifyCompletingChain(t *testing.T) {
	chain := newTestChain(t, "statistics.example")
	fetches := 0
	fetch := func(url string) (*x509.Certificate, error) {
		fetches++
		if url != testIssuerURL {
			t.Errorf("asked for %s", url)
		}
		return chain.intermediate, nil
	}
	none := func(string) (*x509.Certificate, error) { return nil, errors.New("no network") }
	now := time.Now()

	// The whole chain sent: nothing is fetched.
	if err := verifyCompletingChain([]*x509.Certificate{chain.leaf, chain.intermediate}, "statistics.example", chain.roots, now, fetch); err != nil || fetches != 0 {
		t.Errorf("whole chain: %v, %d fetches", err, fetches)
	}
	// Only the server's own certificate sent: the issuer is fetched.
	if err := verifyCompletingChain([]*x509.Certificate{chain.leaf}, "statistics.example", chain.roots, now, fetch); err != nil || fetches != 1 {
		t.Errorf("short chain: %v, %d fetches", err, fetches)
	}
	// The issuer cannot be had: refused.
	if err := verifyCompletingChain([]*x509.Certificate{chain.leaf}, "statistics.example", chain.roots, now, none); err == nil {
		t.Error("a short chain passed without its issuer")
	}
	// Another server's name: refused, also with the chain completed.
	if err := verifyCompletingChain([]*x509.Certificate{chain.leaf}, "other.example", chain.roots, now, fetch); err == nil {
		t.Error("a certificate for another name passed")
	}
	// A root this machine does not trust: refused.
	if err := verifyCompletingChain([]*x509.Certificate{chain.leaf}, "statistics.example", x509.NewCertPool(), now, fetch); err == nil {
		t.Error("a chain to an unknown root passed")
	}
	// A certificate that is not the issuer, offered as it: refused.
	stranger := newTestChain(t, "stranger.example")
	wrong := func(string) (*x509.Certificate, error) { return stranger.intermediate, nil }
	if err := verifyCompletingChain([]*x509.Certificate{chain.leaf}, "statistics.example", chain.roots, now, wrong); err == nil {
		t.Error("a chain completed with a stranger's certificate passed")
	}
	// Expired: refused.
	if err := verifyCompletingChain([]*x509.Certificate{chain.leaf}, "statistics.example", chain.roots, now.Add(48*time.Hour), fetch); err == nil {
		t.Error("an expired certificate passed")
	}
}

// A server that sends only its own certificate is reached through the
// transport, and not through a plain client with the same roots.
func TestChainCompletingTransportReachesAServerWithAShortChain(t *testing.T) {
	chain := newTestChain(t, "127.0.0.1")
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) }))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{chain.leaf.Raw}, PrivateKey: chain.leafKey}}}
	server.StartTLS()
	defer server.Close()

	plain := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: chain.roots}}}
	if resp, err := plain.Get(server.URL); err == nil {
		resp.Body.Close()
		t.Fatal("the test server's chain is not short: a plain client reached it")
	}
	fetch := func(string) (*x509.Certificate, error) { return chain.intermediate, nil }
	client := &http.Client{Transport: chainCompletingTransport(chain.roots, fetch)}
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

// The issuer is fetched from public addresses only.
func TestIssuersAreNotFetchedFromThisMachine(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("secret")) }))
	defer local.Close()
	if _, err := fetchIssuer(publicOnlyClient(), local.URL); err == nil {
		t.Error("an issuer was fetched from a local address")
	}
}
