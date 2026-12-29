package sources

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"
)

// Some publishers' servers send their own certificate without the issuer's
// (the "intermediate"). Browsers fetch the missing one from the address the
// certificate names (Authority Information Access, "CA Issuers"); Go does
// not, and refuses the connection. chainCompletingTransport does what the
// browsers do. Nothing is trusted that was not trusted before: a fetched
// certificate is only a link in the chain, and the chain must still end in
// one of the system's root certificates and match the server's name.

// maxFetchedIssuers is how many missing links are fetched for one connection.
const maxFetchedIssuers = 3

// chainCompletingTransport gives a transport that completes a short chain.
// roots is nil for the system's roots, and fetch nil for fetching over the
// public internet (tests give their own of both).
func chainCompletingTransport(roots *x509.CertPool, fetch func(url string) (*x509.Certificate, error)) *http.Transport {
	if fetch == nil {
		issuers := publicOnlyClient()
		fetch = func(url string) (*x509.Certificate, error) { return fetchIssuer(issuers, url) }
	}
	return &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			// Go's own check is replaced by VerifyConnection below, which
			// checks the same things after completing the chain.
			InsecureSkipVerify: true,
			VerifyConnection: func(state tls.ConnectionState) error {
				return verifyCompletingChain(state.PeerCertificates, state.ServerName, roots, time.Now(), fetch)
			},
		},
	}
}

// publicOnlyClient gives a client that connects to public addresses only and
// follows no redirects. The address of an issuer comes out of a certificate
// not yet verified, so it must not be able to point the fetch at this
// machine or its network.
func publicOnlyClient() *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil {
				return err
			}
			ip = ip.Unmap()
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				return fmt.Errorf("%s is not a public address", host)
			}
			return nil
		},
	}
	return &http.Client{
		Timeout:       15 * time.Second,
		Transport:     &http.Transport{DialContext: dialer.DialContext, Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// verifyCompletingChain checks the server's certificates for the name asked
// for, and when the chain does not reach a root, fetches the issuer the last
// certificate names and tries again.
func verifyCompletingChain(sent []*x509.Certificate, name string, roots *x509.CertPool, now time.Time, fetch func(url string) (*x509.Certificate, error)) error {
	if len(sent) == 0 {
		return errors.New("the server sent no certificate")
	}
	intermediates := x509.NewCertPool()
	for _, c := range sent[1:] {
		intermediates.AddCert(c)
	}
	last := sent[len(sent)-1]
	for fetched := 0; ; fetched++ {
		_, err := sent[0].Verify(x509.VerifyOptions{DNSName: name, Roots: roots, Intermediates: intermediates, CurrentTime: now})
		if err == nil {
			return nil
		}
		var unknown x509.UnknownAuthorityError
		if !errors.As(err, &unknown) || fetched == maxFetchedIssuers {
			return err
		}
		issuer, fetchErr := issuerOf(last, fetch)
		if fetchErr != nil {
			return fmt.Errorf("%w (and the missing issuer could not be fetched: %v)", err, fetchErr)
		}
		intermediates.AddCert(issuer)
		last = issuer
	}
}

// issuerOf fetches the certificate that signed c, from the addresses c names.
func issuerOf(c *x509.Certificate, fetch func(url string) (*x509.Certificate, error)) (*x509.Certificate, error) {
	if len(c.IssuingCertificateURL) == 0 {
		return nil, errors.New("the certificate names no address for its issuer")
	}
	var last error
	for _, url := range c.IssuingCertificateURL {
		issuer, err := fetch(url)
		if err != nil {
			last = err
			continue
		}
		if err := c.CheckSignatureFrom(issuer); err != nil {
			last = fmt.Errorf("%s: not the issuer: %w", url, err)
			continue
		}
		return issuer, nil
	}
	return nil, last
}

// fetchIssuer downloads one certificate (DER, or PEM) over plain HTTP, as
// the addresses in certificates are: what comes back is checked by its
// signature, not by where it came from.
func fetchIssuer(client *http.Client, url string) (*x509.Certificate, error) {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return nil, fmt.Errorf("%s: not a web address", url)
	}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	if block, _ := pem.Decode(body); block != nil {
		body = block.Bytes
	}
	return x509.ParseCertificate(body)
}
