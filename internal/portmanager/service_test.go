package portmanager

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

func TestAllocateMissingPortsUsesSmallestFreePort(t *testing.T) {
	t.Parallel()

	service := Service{Client: fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(
		newPortManager("apisix", 33000, 33002, 33200, 33202),
		newRoute("default", "used", "apisix", ProtocolTCP, 33000),
		newRoute("default", "used-udp", "apisix", ProtocolUDP, 33200),
	).Build()}

	route := newRoute("default", "candidate", "apisix", ProtocolTCP, 0)
	route.Spec.Stream = append(route.Spec.Stream, apisixapacheorgv2.ApisixRouteStream{
		Name:     "udp",
		Protocol: ProtocolUDP,
		Match: apisixapacheorgv2.ApisixRouteStreamMatch{
			IngressPort: 0,
		},
		Backend: apisixapacheorgv2.ApisixRouteStreamBackend{
			ServiceName: "svc",
			ServicePort: intstr.FromInt(80),
		},
	})

	if err := service.AllocateMissingPorts(context.Background(), route); err != nil {
		t.Fatalf("AllocateMissingPorts() error = %v", err)
	}

	if got := route.Spec.Stream[0].Match.IngressPort; got != 33001 {
		t.Fatalf("expected first TCP free port 33001, got %d", got)
	}
	if got := route.Spec.Stream[1].Match.IngressPort; got != 33201 {
		t.Fatalf("expected first UDP free port 33201, got %d", got)
	}
}

func TestAllocateMissingPortsExhaustedPool(t *testing.T) {
	t.Parallel()

	service := Service{Client: fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(
		newPortManager("apisix", 33000, 33000, 33200, 33200),
		newRoute("default", "used", "apisix", ProtocolTCP, 33000),
	).Build()}

	route := newRoute("default", "candidate", "apisix", ProtocolTCP, 0)
	if err := service.AllocateMissingPorts(context.Background(), route); err == nil {
		t.Fatal("expected pool exhaustion error")
	}
}

func TestValidateRouteRejectsConflictAndRangeViolation(t *testing.T) {
	t.Parallel()

	service := Service{Client: fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(
		newPortManager("apisix", 33000, 33010, 33200, 33210),
		newRoute("default", "used", "apisix", ProtocolTCP, 33001),
	).Build()}

	conflict := newRoute("default", "candidate", "apisix", ProtocolTCP, 33001)
	if err := service.ValidateRoute(context.Background(), conflict, nil); err == nil {
		t.Fatal("expected port conflict error")
	}

	outOfRange := newRoute("default", "candidate-2", "apisix", ProtocolUDP, 34000)
	if err := service.ValidateRoute(context.Background(), outOfRange, nil); err == nil {
		t.Fatal("expected range validation error")
	}
}

func TestValidateRouteAllowsSameObjectUpdate(t *testing.T) {
	t.Parallel()

	route := newRoute("default", "candidate", "apisix", ProtocolTCP, 33001)
	service := Service{Client: fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(
		newPortManager("apisix", 33000, 33010, 33200, 33210),
		route.DeepCopy(),
	).Build()}

	if err := service.ValidateRoute(context.Background(), route, route.DeepCopy()); err != nil {
		t.Fatalf("ValidateRoute() unexpected error = %v", err)
	}
}

func TestRecalculateAllocatedPortsDeduplicatesAcrossRoutes(t *testing.T) {
	t.Parallel()

	service := Service{Client: fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(
		newPortManager("apisix", 33000, 33010, 33200, 33210),
		newRoute("default", "one", "apisix", ProtocolTCP, 33000),
		newRoute("default", "two", "apisix", ProtocolTCP, 33000),
		newRoute("default", "three", "apisix", ProtocolUDP, 33200),
		newRoute("default", "other-class", "other", ProtocolTCP, 33005),
	).Build()}

	got, err := service.RecalculateAllocatedPorts(context.Background(), "apisix")
	if err != nil {
		t.Fatalf("RecalculateAllocatedPorts() error = %v", err)
	}

	want := []int32{33000, 33200}
	if len(got) != len(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("expected %v, got %v", want, got)
		}
	}
}

func testScheme(t *testing.T) *runtime.Scheme {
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

func newPortManager(name string, tcpStart, tcpEnd, udpStart, udpEnd int32) *apisixapacheorgv1alpha1.PortManager {
	return &apisixapacheorgv1alpha1.PortManager{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: apisixapacheorgv1alpha1.PortManagerSpec{
			IngressClassName: name,
			PortRange: apisixapacheorgv1alpha1.PortRange{
				TCP: apisixapacheorgv1alpha1.PortProtocolRange{Start: tcpStart, End: tcpEnd},
				UDP: apisixapacheorgv1alpha1.PortProtocolRange{Start: udpStart, End: udpEnd},
			},
		},
	}
}

func newRoute(namespace, name, ingressClassName, protocol string, port int32) *apisixapacheorgv2.ApisixRoute {
	return &apisixapacheorgv2.ApisixRoute{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: namespace,
			Name:      name,
		},
		Spec: apisixapacheorgv2.ApisixRouteSpec{
			IngressClassName: ingressClassName,
			Stream: []apisixapacheorgv2.ApisixRouteStream{
				{
					Name:     protocol,
					Protocol: protocol,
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
