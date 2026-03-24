package controller

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"

	apisixapacheorgv1alpha1 "port-manager/api/v1alpha1"
	apisixapacheorgv2 "port-manager/api/v2"
	pmservice "port-manager/internal/portmanager"
)

// PortManagerReconciler reconciles a PortManager object.
type PortManagerReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=apisix.apache.org,resources=portmanagers,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=apisix.apache.org,resources=portmanagers/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=apisix.apache.org,resources=portmanagers/finalizers,verbs=update
// +kubebuilder:rbac:groups=apisix.apache.org,resources=apisixroutes,verbs=get;list;watch

func (r *PortManagerReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	pm := &apisixapacheorgv1alpha1.PortManager{}
	if err := r.Get(ctx, req.NamespacedName, pm); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	service := pmservice.Service{Client: r.Client}
	ports, err := service.RecalculateAllocatedPorts(ctx, pm.Spec.IngressClassName)
	if err != nil {
		return ctrl.Result{}, err
	}

	if equalInt32Slice(pm.Status.AllocatedPorts, ports) {
		return ctrl.Result{}, nil
	}

	pm.Status.AllocatedPorts = ports
	if err := r.Status().Update(ctx, pm); err != nil {
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

func (r *PortManagerReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&apisixapacheorgv1alpha1.PortManager{}).
		Watches(
			&apisixapacheorgv2.ApisixRoute{},
			handler.Funcs{
				CreateFunc: func(_ context.Context, e event.TypedCreateEvent[client.Object], q workqueue.TypedRateLimitingInterface[ctrl.Request]) {
					enqueueRoute(q, e.Object)
				},
				UpdateFunc: func(_ context.Context, e event.TypedUpdateEvent[client.Object], q workqueue.TypedRateLimitingInterface[ctrl.Request]) {
					oldRoute, _ := e.ObjectOld.(*apisixapacheorgv2.ApisixRoute)
					newRoute, _ := e.ObjectNew.(*apisixapacheorgv2.ApisixRoute)
					for _, req := range pmservice.ReconcileRequestsForRouteUpdate(oldRoute, newRoute) {
						q.Add(req)
					}
				},
				DeleteFunc: func(_ context.Context, e event.TypedDeleteEvent[client.Object], q workqueue.TypedRateLimitingInterface[ctrl.Request]) {
					enqueueRoute(q, e.Object)
				},
			},
		).
		Named("portmanager").
		Complete(r)
}

func enqueueRoute(q workqueue.TypedRateLimitingInterface[ctrl.Request], obj client.Object) {
	route, ok := obj.(*apisixapacheorgv2.ApisixRoute)
	if !ok {
		return
	}
	for _, req := range pmservice.ReconcileRequestsForRoute(route) {
		q.Add(req)
	}
}

func equalInt32Slice(left, right []int32) bool {
	if len(left) != len(right) {
		return false
	}
	for idx := range left {
		if left[idx] != right[idx] {
			return false
		}
	}
	return true
}
