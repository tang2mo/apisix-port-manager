package v2

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	apisixapacheorgv1alpha1 "port-manager/api/v1alpha1"
	apisixapacheorgv2 "port-manager/api/v2"
)

func TestDefaulterAllocatesMissingPort(t *testing.T) {
	t.Parallel()

	defaulter := &ApisixRouteCustomDefaulter{
		Client: fake.NewClientBuilder().WithScheme(webhookTestScheme(t)).WithObjects(
			&apisixapacheorgv1alpha1.PortManager{
				ObjectMeta: metav1.ObjectMeta{Name: "apisix"},
				Spec: apisixapacheorgv1alpha1.PortManagerSpec{
					IngressClassName: "apisix",
					PortRange: apisixapacheorgv1alpha1.PortRange{
						TCP: apisixapacheorgv1alpha1.PortProtocolRange{Start: 33000, End: 33010},
						UDP: apisixapacheorgv1alpha1.PortProtocolRange{Start: 33200, End: 33210},
					},
				},
			},
			newWebhookRoute("existing", "apisix", 33000),
		).Build(),
	}

	route := newWebhookRoute("candidate", "apisix", 0)
	if err := defaulter.Default(context.Background(), route); err != nil {
		t.Fatalf("Default() error = %v", err)
	}
	if got := route.Spec.Stream[0].Match.IngressPort; got != 33001 {
		t.Fatalf("expected allocated port 33001, got %d", got)
	}
}

func TestValidatorRejectsConflict(t *testing.T) {
	t.Parallel()

	validator := &ApisixRouteCustomValidator{
		Client: fake.NewClientBuilder().WithScheme(webhookTestScheme(t)).WithObjects(
			&apisixapacheorgv1alpha1.PortManager{
				ObjectMeta: metav1.ObjectMeta{Name: "apisix"},
				Spec: apisixapacheorgv1alpha1.PortManagerSpec{
					IngressClassName: "apisix",
					PortRange: apisixapacheorgv1alpha1.PortRange{
						TCP: apisixapacheorgv1alpha1.PortProtocolRange{Start: 33000, End: 33010},
						UDP: apisixapacheorgv1alpha1.PortProtocolRange{Start: 33200, End: 33210},
					},
				},
			},
			newWebhookRoute("existing", "apisix", 33000),
		).Build(),
	}

	if _, err := validator.ValidateCreate(context.Background(), newWebhookRoute("candidate", "apisix", 33000)); err == nil {
		t.Fatal("expected conflict validation error")
	}
}

func webhookTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()

	scheme := runtime.NewScheme()
	if err := apisixapacheorgv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatalf("add v1alpha1 scheme: %v", err)
	}
	if err := apisixapacheorgv2.AddToScheme(scheme); err != nil {
		t.Fatalf("add v2 scheme: %v", err)
	}
	return scheme
}

func newWebhookRoute(name, ingressClassName string, port int32) *apisixapacheorgv2.ApisixRoute {
	return &apisixapacheorgv2.ApisixRoute{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default",
			Name:      name,
		},
		Spec: apisixapacheorgv2.ApisixRouteSpec{
			IngressClassName: ingressClassName,
			Stream: []apisixapacheorgv2.ApisixRouteStream{
				{
					Name:     "tcp",
					Protocol: "TCP",
					Match: apisixapacheorgv2.ApisixRouteStreamMatch{
						IngressPort: port,
					},
					Backend: apisixapacheorgv2.ApisixRouteStreamBackend{
						ServiceName: "svc",
						ServicePort: intstr.FromInt(80),
					},
				},
			},
		},
	}
}
