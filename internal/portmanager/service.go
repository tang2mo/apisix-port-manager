package portmanager

import (
	"context"
	"fmt"
	"slices"
	"sort"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	apisixapacheorgv1alpha1 "port-manager/api/v1alpha1"
	apisixapacheorgv2 "port-manager/api/v2"
)

const (
	ProtocolTCP = "TCP"
	ProtocolUDP = "UDP"
)

type Service struct {
	client.Client
}

type StreamPortRef struct {
	Protocol   string
	Port       int32
	StreamName string
	Index      int
}

func (s Service) ExtractStreamPorts(route *apisixapacheorgv2.ApisixRoute) []StreamPortRef {
	if route == nil {
		return nil
	}

	refs := make([]StreamPortRef, 0, len(route.Spec.Stream))
	for idx, stream := range route.Spec.Stream {
		if !isSupportedProtocol(stream.Protocol) {
			continue
		}
		refs = append(refs, StreamPortRef{
			Protocol:   stream.Protocol,
			Port:       stream.Match.IngressPort,
			StreamName: stream.Name,
			Index:      idx,
		})
	}

	return refs
}

func (s Service) HasL4Port(route *apisixapacheorgv2.ApisixRoute) bool {
	return len(s.ExtractStreamPorts(route)) > 0
}

func (s Service) EnsurePortManager(ctx context.Context, ingressClassName string) (*apisixapacheorgv1alpha1.PortManager, error) {
	if ingressClassName == "" {
		return nil, fmt.Errorf("ingressClassName is required")
	}

	key := types.NamespacedName{Name: ingressClassName}
	pm, exists, err := s.loadPortManager(ctx, ingressClassName)
	if err == nil && !exists {
		if createErr := s.Create(ctx, pm); createErr != nil {
			if apierrors.IsAlreadyExists(createErr) {
				existing := &apisixapacheorgv1alpha1.PortManager{}
				if getErr := s.Get(ctx, key, existing); getErr != nil {
					return nil, getErr
				}
				return existing, nil
			}
			return nil, createErr
		}
		return pm, nil
	}
	if err != nil {
		return nil, err
	}
	return pm, nil
}

func (s Service) LoadPortManager(ctx context.Context, ingressClassName string) (*apisixapacheorgv1alpha1.PortManager, error) {
	pm, _, err := s.loadPortManager(ctx, ingressClassName)
	return pm, err
}

func (s Service) loadPortManager(ctx context.Context, ingressClassName string) (*apisixapacheorgv1alpha1.PortManager, bool, error) {
	if ingressClassName == "" {
		return nil, false, fmt.Errorf("ingressClassName is required")
	}

	key := types.NamespacedName{Name: ingressClassName}
	pm := &apisixapacheorgv1alpha1.PortManager{}
	if err := s.Get(ctx, key, pm); err == nil {
		return pm, true, nil
	} else if !apierrors.IsNotFound(err) {
		return nil, false, err
	}

	return defaultPortManager(ingressClassName), false, nil
}

func (s Service) AllocateMissingPorts(ctx context.Context, route *apisixapacheorgv2.ApisixRoute) error {
	if !s.HasL4Port(route) {
		return nil
	}
	if route.Spec.IngressClassName == "" {
		return fmt.Errorf("spec.ingressClassName is required for L4 routes")
	}

	pm, err := s.EnsurePortManager(ctx, route.Spec.IngressClassName)
	if err != nil {
		return err
	}

	usedPorts, err := s.UsedPortsByProtocol(ctx, route.Spec.IngressClassName, client.ObjectKeyFromObject(route))
	if err != nil {
		return err
	}

	for idx := range route.Spec.Stream {
		stream := &route.Spec.Stream[idx]
		if !isSupportedProtocol(stream.Protocol) || stream.Match.IngressPort != 0 {
			continue
		}

		next, allocErr := FirstAvailablePort(pm, stream.Protocol, usedPorts[stream.Protocol])
		if allocErr != nil {
			return fmt.Errorf("allocate port for stream %q: %w", stream.Name, allocErr)
		}
		stream.Match.IngressPort = next
		usedPorts[stream.Protocol][next] = struct{}{}
	}

	return nil
}

func (s Service) ValidateRoute(ctx context.Context, route, oldRoute *apisixapacheorgv2.ApisixRoute) error {
	refs := s.ExtractStreamPorts(route)
	if len(refs) == 0 {
		return nil
	}
	if route.Spec.IngressClassName == "" {
		return fmt.Errorf("spec.ingressClassName is required for L4 routes")
	}

	pm, err := s.LoadPortManager(ctx, route.Spec.IngressClassName)
	if err != nil {
		return err
	}

	exclude := client.ObjectKeyFromObject(route)
	if route.Name == "" {
		exclude = types.NamespacedName{}
	}
	usedPorts, err := s.UsedPortsByProtocol(ctx, route.Spec.IngressClassName, exclude)
	if err != nil {
		return err
	}

	if oldRoute != nil && oldRoute.Spec.IngressClassName != "" && oldRoute.Spec.IngressClassName != route.Spec.IngressClassName {
		// nothing special is needed here; we only validate against the new ingress class.
	}

	for _, ref := range refs {
		if ref.Port == 0 {
			return fmt.Errorf("stream %q has no available ingress port", ref.StreamName)
		}
		if !PortInRange(pm, ref.Protocol, ref.Port) {
			return fmt.Errorf("stream %q port %d is outside the %s range", ref.StreamName, ref.Port, ref.Protocol)
		}
		if _, exists := usedPorts[ref.Protocol][ref.Port]; exists {
			return fmt.Errorf("stream %q port %d is already allocated in ingress class %q", ref.StreamName, ref.Port, route.Spec.IngressClassName)
		}
		usedPorts[ref.Protocol][ref.Port] = struct{}{}
	}

	return nil
}

func (s Service) RecalculateAllocatedPorts(ctx context.Context, ingressClassName string) ([]int32, error) {
	usedPorts, err := s.UsedPortsByProtocol(ctx, ingressClassName, types.NamespacedName{})
	if err != nil {
		return nil, err
	}

	ports := make([]int32, 0, len(usedPorts[ProtocolTCP])+len(usedPorts[ProtocolUDP]))
	for port := range usedPorts[ProtocolTCP] {
		ports = append(ports, port)
	}
	for port := range usedPorts[ProtocolUDP] {
		ports = append(ports, port)
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i] < ports[j] })
	return ports, nil
}

func (s Service) UsedPortsByProtocol(ctx context.Context, ingressClassName string, exclude types.NamespacedName) (map[string]map[int32]struct{}, error) {
	result := map[string]map[int32]struct{}{
		ProtocolTCP: {},
		ProtocolUDP: {},
	}

	var routes apisixapacheorgv2.ApisixRouteList
	if err := s.List(ctx, &routes); err != nil {
		return nil, err
	}

	for idx := range routes.Items {
		route := &routes.Items[idx]
		if route.Spec.IngressClassName != ingressClassName {
			continue
		}
		if exclude.Name != "" && route.Namespace == exclude.Namespace && route.Name == exclude.Name {
			continue
		}
		for _, ref := range s.ExtractStreamPorts(route) {
			if ref.Port == 0 {
				continue
			}
			result[ref.Protocol][ref.Port] = struct{}{}
		}
	}

	return result, nil
}

func FirstAvailablePort(pm *apisixapacheorgv1alpha1.PortManager, protocol string, used map[int32]struct{}) (int32, error) {
	start, end, err := ProtocolBounds(pm, protocol)
	if err != nil {
		return 0, err
	}

	for port := start; port <= end; port++ {
		if _, exists := used[port]; !exists {
			return port, nil
		}
	}

	return 0, fmt.Errorf("%s port pool is exhausted", protocol)
}

func ProtocolBounds(pm *apisixapacheorgv1alpha1.PortManager, protocol string) (int32, int32, error) {
	switch protocol {
	case ProtocolTCP:
		return pm.Spec.PortRange.TCP.Start, pm.Spec.PortRange.TCP.End, nil
	case ProtocolUDP:
		return pm.Spec.PortRange.UDP.Start, pm.Spec.PortRange.UDP.End, nil
	default:
		return 0, 0, fmt.Errorf("unsupported protocol %q", protocol)
	}
}

func PortInRange(pm *apisixapacheorgv1alpha1.PortManager, protocol string, port int32) bool {
	start, end, err := ProtocolBounds(pm, protocol)
	if err != nil {
		return false
	}
	return port >= start && port <= end
}

func ReconcileRequestsForRoute(route *apisixapacheorgv2.ApisixRoute) []ctrl.Request {
	if route == nil {
		return nil
	}
	if route.Spec.IngressClassName == "" {
		return nil
	}
	if len(route.Spec.Stream) == 0 {
		return nil
	}

	return []ctrl.Request{{NamespacedName: types.NamespacedName{Name: route.Spec.IngressClassName}}}
}

func ReconcileRequestsForRouteUpdate(oldRoute, newRoute *apisixapacheorgv2.ApisixRoute) []ctrl.Request {
	requests := ReconcileRequestsForRoute(newRoute)
	if oldRoute == nil || oldRoute.Spec.IngressClassName == "" || len(oldRoute.Spec.Stream) == 0 {
		return requests
	}

	oldReq := ctrl.Request{NamespacedName: types.NamespacedName{Name: oldRoute.Spec.IngressClassName}}
	if !slices.Contains(requests, oldReq) {
		requests = append(requests, oldReq)
	}
	return requests
}

func isSupportedProtocol(protocol string) bool {
	return protocol == ProtocolTCP || protocol == ProtocolUDP
}

func defaultPortManager(ingressClassName string) *apisixapacheorgv1alpha1.PortManager {
	return &apisixapacheorgv1alpha1.PortManager{
		ObjectMeta: metav1.ObjectMeta{
			Name: ingressClassName,
		},
		Spec: apisixapacheorgv1alpha1.PortManagerSpec{
			IngressClassName: ingressClassName,
			PortRange: apisixapacheorgv1alpha1.PortRange{
				TCP: apisixapacheorgv1alpha1.PortProtocolRange{
					Start: apisixapacheorgv1alpha1.DefaultTCPPortRangeStart,
					End:   apisixapacheorgv1alpha1.DefaultTCPPortRangeEnd,
				},
				UDP: apisixapacheorgv1alpha1.PortProtocolRange{
					Start: apisixapacheorgv1alpha1.DefaultUDPPortRangeStart,
					End:   apisixapacheorgv1alpha1.DefaultUDPPortRangeEnd,
				},
			},
		},
	}
}
