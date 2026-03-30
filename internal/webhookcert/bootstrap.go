package webhookcert

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
	ctrl "sigs.k8s.io/controller-runtime"
)

const (
	defaultCertName = "tls.crt"
	defaultKeyName  = "tls.key"
)

// Bootstrapper generates serving certificates for the webhook server and injects
// the matching CA bundle into webhook configurations.
type Bootstrapper struct {
	Client kubernetes.Interface

	CertDir  string
	CertName string
	KeyName  string

	ServiceName      string
	ServiceNamespace string

	MutatingWebhookConfigurationName   string
	ValidatingWebhookConfigurationName string
}

func (b Bootstrapper) Prepare(ctx context.Context) error {
	if b.Client == nil {
		return fmt.Errorf("prepare webhook certificates: client is required")
	}
	if b.CertDir == "" {
		return fmt.Errorf("prepare webhook certificates: cert dir is required")
	}
	if b.ServiceName == "" || b.ServiceNamespace == "" {
		return fmt.Errorf("prepare webhook certificates: webhook service name and namespace are required")
	}

	certName := b.CertName
	if certName == "" {
		certName = defaultCertName
	}
	keyName := b.KeyName
	if keyName == "" {
		keyName = defaultKeyName
	}

	caPEM, serverCertPEM, serverKeyPEM, err := generateServingBundle(b.ServiceName, b.ServiceNamespace)
	if err != nil {
		return fmt.Errorf("prepare webhook certificates: %w", err)
	}
	if err := os.MkdirAll(b.CertDir, 0o700); err != nil {
		return fmt.Errorf("create webhook cert dir: %w", err)
	}
	if err := os.WriteFile(filepath.Join(b.CertDir, certName), serverCertPEM, 0o600); err != nil {
		return fmt.Errorf("write webhook certificate: %w", err)
	}
	if err := os.WriteFile(filepath.Join(b.CertDir, keyName), serverKeyPEM, 0o600); err != nil {
		return fmt.Errorf("write webhook key: %w", err)
	}

	if err := b.patchCABundles(ctx, caPEM); err != nil {
		return err
	}

	log := ctrl.Log.WithName("webhook-cert-bootstrap")
	log.Info("Prepared webhook certificates",
		"service", fmt.Sprintf("%s.%s", b.ServiceName, b.ServiceNamespace),
		"certDir", b.CertDir)
	return nil
}

func (b Bootstrapper) patchCABundles(ctx context.Context, caPEM []byte) error {
	log := ctrl.Log.WithName("webhook-cert-bootstrap")
	return wait.PollUntilContextTimeout(ctx, time.Second, 30*time.Second, true, func(ctx context.Context) (bool, error) {
		waiting := false

		if b.MutatingWebhookConfigurationName != "" {
			done, err := b.patchMutatingWebhookConfiguration(ctx, caPEM)
			if err != nil {
				return false, err
			}
			waiting = waiting || !done
		}

		if b.ValidatingWebhookConfigurationName != "" {
			done, err := b.patchValidatingWebhookConfiguration(ctx, caPEM)
			if err != nil {
				return false, err
			}
			waiting = waiting || !done
		}

		if waiting {
			log.Info("Waiting for webhook configurations before injecting CA bundle")
			return false, nil
		}

		return true, nil
	})
}

func (b Bootstrapper) patchMutatingWebhookConfiguration(ctx context.Context, caPEM []byte) (bool, error) {
	cfg, err := b.Client.AdmissionregistrationV1().MutatingWebhookConfigurations().Get(
		ctx,
		b.MutatingWebhookConfigurationName,
		metav1.GetOptions{},
	)
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get mutating webhook configuration %q: %w", b.MutatingWebhookConfigurationName, err)
	}

	changed := updateMutatingWebhookCABundles(cfg, caPEM)
	if !changed {
		return true, nil
	}

	if _, err := b.Client.AdmissionregistrationV1().MutatingWebhookConfigurations().Update(ctx, cfg, metav1.UpdateOptions{}); err != nil {
		return false, fmt.Errorf("update mutating webhook configuration %q: %w", b.MutatingWebhookConfigurationName, err)
	}
	return true, nil
}

func (b Bootstrapper) patchValidatingWebhookConfiguration(ctx context.Context, caPEM []byte) (bool, error) {
	cfg, err := b.Client.AdmissionregistrationV1().ValidatingWebhookConfigurations().Get(
		ctx,
		b.ValidatingWebhookConfigurationName,
		metav1.GetOptions{},
	)
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get validating webhook configuration %q: %w", b.ValidatingWebhookConfigurationName, err)
	}

	changed := updateValidatingWebhookCABundles(cfg, caPEM)
	if !changed {
		return true, nil
	}

	if _, err := b.Client.AdmissionregistrationV1().ValidatingWebhookConfigurations().Update(ctx, cfg, metav1.UpdateOptions{}); err != nil {
		return false, fmt.Errorf("update validating webhook configuration %q: %w", b.ValidatingWebhookConfigurationName, err)
	}
	return true, nil
}

func updateMutatingWebhookCABundles(cfg *admissionregistrationv1.MutatingWebhookConfiguration, caPEM []byte) bool {
	changed := false
	for idx := range cfg.Webhooks {
		if string(cfg.Webhooks[idx].ClientConfig.CABundle) == string(caPEM) {
			continue
		}
		cfg.Webhooks[idx].ClientConfig.CABundle = append([]byte(nil), caPEM...)
		changed = true
	}
	return changed
}

func updateValidatingWebhookCABundles(cfg *admissionregistrationv1.ValidatingWebhookConfiguration, caPEM []byte) bool {
	changed := false
	for idx := range cfg.Webhooks {
		if string(cfg.Webhooks[idx].ClientConfig.CABundle) == string(caPEM) {
			continue
		}
		cfg.Webhooks[idx].ClientConfig.CABundle = append([]byte(nil), caPEM...)
		changed = true
	}
	return changed
}

func generateServingBundle(serviceName, serviceNamespace string) ([]byte, []byte, []byte, error) {
	now := time.Now().UTC()

	caKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("generate CA key: %w", err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          serialNumber(),
		Subject:               pkix.Name{CommonName: fmt.Sprintf("%s.%s webhook CA", serviceName, serviceNamespace)},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("create CA certificate: %w", err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})

	serverKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("generate server key: %w", err)
	}

	dnsNames := []string{
		serviceName,
		fmt.Sprintf("%s.%s", serviceName, serviceNamespace),
		fmt.Sprintf("%s.%s.svc", serviceName, serviceNamespace),
		fmt.Sprintf("%s.%s.svc.cluster.local", serviceName, serviceNamespace),
	}

	serverTemplate := &x509.Certificate{
		SerialNumber: serialNumber(),
		Subject: pkix.Name{
			CommonName: fmt.Sprintf("%s.%s.svc", serviceName, serviceNamespace),
		},
		DNSNames:    dnsNames,
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:   now.Add(-time.Hour),
		NotAfter:    now.Add(365 * 24 * time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
	}

	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parse CA certificate: %w", err)
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, serverTemplate, caCert, &serverKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("create server certificate: %w", err)
	}

	serverCertPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: serverDER})
	serverKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(serverKey)})
	return caPEM, serverCertPEM, serverKeyPEM, nil
}

func serialNumber() *big.Int {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return big.NewInt(time.Now().UnixNano())
	}
	return n
}
