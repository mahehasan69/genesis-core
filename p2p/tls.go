package p2p

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"time"
)

func makeNodeTLSCertificate(privateKey ed25519.PrivateKey) (tls.Certificate, error) {
	if len(privateKey) != ed25519.PrivateKeySize {
		return tls.Certificate{}, ErrInvalidMessage
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serial,
		NotBefore: now.Add(-5 * time.Minute),
		NotAfter: now.AddDate(10, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA: true,
	}
	publicKey := privateKey.Public().(ed25519.PublicKey)
	der, err := x509.CreateCertificate(rand.Reader, template, template, publicKey, privateKey)
	if err != nil {
		return tls.Certificate{}, err
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return tls.Certificate{}, err
	}
	certificate, err := tls.X509KeyPair(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER}),
	)
	if err != nil {
		return tls.Certificate{}, err
	}
	certificate.Leaf, err = x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	return certificate, nil
}

// verifyNodeCertificate accepts only a self-signed Ed25519 node certificate.
// The application hello signature then binds this certificate key to the
// advertised peer ID. This avoids trusting DNS, public CAs, or forwarded headers.
func verifyNodeCertificate(rawCerts [][]byte) error {
	if len(rawCerts) != 1 {
		return errors.New("expected exactly one node certificate")
	}
	certificate, err := x509.ParseCertificate(rawCerts[0])
	if err != nil {
		return err
	}
	if _, ok := certificate.PublicKey.(ed25519.PublicKey); !ok {
		return errors.New("node certificate must use Ed25519")
	}
	if !certificate.IsCA || certificate.CheckSignatureFrom(certificate) != nil {
		return errors.New("node certificate must be self-signed")
	}
	if certificate.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return errors.New("node certificate must permit digital signatures")
	}
	hasServerAuth, hasClientAuth := false, false
	for _, usage := range certificate.ExtKeyUsage {
		if usage == x509.ExtKeyUsageServerAuth { hasServerAuth = true }
		if usage == x509.ExtKeyUsageClientAuth { hasClientAuth = true }
	}
	if !hasServerAuth || !hasClientAuth {
		return errors.New("node certificate must permit both server and client authentication")
	}
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	if _, err := certificate.Verify(x509.VerifyOptions{
		Roots: roots,
		CurrentTime: time.Now(),
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return err
	}
	return nil
}

func verifyTLSPeerIdentity(conn interface{ ConnectionState() tls.ConnectionState }, peerID string) error {
	state := conn.ConnectionState()
	if state.Version != tls.VersionTLS13 || len(state.PeerCertificates) != 1 {
		return errors.New("peer did not negotiate TLS 1.3 with one node certificate")
	}
	publicKey, ok := state.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	if !ok || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("peer certificate has an invalid identity key")
	}
	if peerID != encodeNodeID(publicKey) {
		return errors.New("TLS certificate identity does not match peer ID")
	}
	return nil
}

func encodeNodeID(publicKey ed25519.PublicKey) string {
	const hexDigits = "0123456789abcdef"
	out := make([]byte, len(publicKey)*2)
	for i, b := range publicKey {
		out[i*2] = hexDigits[b>>4]
		out[i*2+1] = hexDigits[b&15]
	}
	return string(out)
}

func (n *Node) serverTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		Certificates: []tls.Certificate{n.tlsCertificate},
		ClientAuth: tls.RequireAnyClientCert,
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			return verifyNodeCertificate(rawCerts)
		},
	}
}

func (n *Node) clientTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		Certificates: []tls.Certificate{n.tlsCertificate},
		InsecureSkipVerify: true, // The custom verifier below validates the self-signed node identity.
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			return verifyNodeCertificate(rawCerts)
		},
	}
}
