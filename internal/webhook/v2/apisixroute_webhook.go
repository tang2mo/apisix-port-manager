/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v2

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	apisixapacheorgv2 "port-manager/api/v2"
	pmservice "port-manager/internal/portmanager"
)

// nolint:unused
// log is for logging in this package.
var apisixroutelog = logf.Log.WithName("apisixroute-resource")

var webhookClient client.Client

// SetupApisixRouteWebhookWithManager registers the webhook for ApisixRoute in the manager.
func SetupApisixRouteWebhookWithManager(mgr ctrl.Manager) error {
	webhookClient = mgr.GetClient()
	return ctrl.NewWebhookManagedBy(mgr).
		For(&apisixapacheorgv2.ApisixRoute{}).
		WithValidator(&ApisixRouteCustomValidator{Client: mgr.GetClient()}).
		WithDefaulter(&ApisixRouteCustomDefaulter{Client: mgr.GetClient()}).
		Complete()
}

// TODO(user): EDIT THIS FILE!  THIS IS SCAFFOLDING FOR YOU TO OWN!

// +kubebuilder:webhook:path=/mutate-apisix-apache-org-v2-apisixroute,mutating=true,failurePolicy=fail,sideEffects=NoneOnDryRun,groups=apisix.apache.org,resources=apisixroutes,verbs=create;update,versions=v2,name=mapisixroute-v2.kb.io,admissionReviewVersions=v1

// ApisixRouteCustomDefaulter struct is responsible for setting default values on the custom resource of the
// Kind ApisixRoute when those are created or updated.
//
// NOTE: The +kubebuilder:object:generate=false marker prevents controller-gen from generating DeepCopy methods,
// as it is used only for temporary operations and does not need to be deeply copied.
type ApisixRouteCustomDefaulter struct {
	Client client.Client
}

// Default implements webhook.CustomDefaulter so a webhook will be registered for the Kind ApisixRoute.
func (d *ApisixRouteCustomDefaulter) Default(ctx context.Context, obj runtime.Object) error {
	route, ok := obj.(*apisixapacheorgv2.ApisixRoute)
	if !ok {
		return fmt.Errorf("default expected *v2.ApisixRoute but got %T", obj)
	}

	apisixroutelog.Info("Defaulting for ApisixRoute", "name", route.GetName())

	service := pmservice.Service{Client: d.client()}
	if err := service.AllocateMissingPorts(ctx, route); err != nil {
		return fmt.Errorf("default ApisixRoute ports: %w", err)
	}

	return nil
}

// TODO(user): change verbs to "verbs=create;update;delete" if you want to enable deletion validation.
// NOTE: If you want to customise the 'path', use the flags '--defaulting-path' or '--validation-path'.
// +kubebuilder:webhook:path=/validate-apisix-apache-org-v2-apisixroute,mutating=false,failurePolicy=fail,sideEffects=NoneOnDryRun,groups=apisix.apache.org,resources=apisixroutes,verbs=create;update,versions=v2,name=vapisixroute-v2.kb.io,admissionReviewVersions=v1

// ApisixRouteCustomValidator struct is responsible for validating the ApisixRoute resource
// when it is created, updated, or deleted.
//
// NOTE: The +kubebuilder:object:generate=false marker prevents controller-gen from generating DeepCopy methods,
// as this struct is used only for temporary operations and does not need to be deeply copied.
type ApisixRouteCustomValidator struct {
	Client client.Client
}

// ValidateCreate implements webhook.CustomValidator so a webhook will be registered for the type ApisixRoute.
func (v *ApisixRouteCustomValidator) ValidateCreate(ctx context.Context, obj runtime.Object) (admission.Warnings, error) {
	route, ok := obj.(*apisixapacheorgv2.ApisixRoute)
	if !ok {
		return nil, fmt.Errorf("validate create expected *v2.ApisixRoute but got %T", obj)
	}

	apisixroutelog.Info("Validation for ApisixRoute upon creation", "name", route.GetName())

	service := pmservice.Service{Client: v.client()}
	if err := service.ValidateRoute(ctx, route, nil); err != nil {
		return nil, err
	}

	return nil, nil
}

// ValidateUpdate implements webhook.CustomValidator so a webhook will be registered for the type ApisixRoute.
func (v *ApisixRouteCustomValidator) ValidateUpdate(ctx context.Context, oldObj, newObj runtime.Object) (admission.Warnings, error) {
	oldRoute, ok := oldObj.(*apisixapacheorgv2.ApisixRoute)
	if !ok {
		return nil, fmt.Errorf("validate update expected old *v2.ApisixRoute but got %T", oldObj)
	}
	newRoute, ok := newObj.(*apisixapacheorgv2.ApisixRoute)
	if !ok {
		return nil, fmt.Errorf("validate update expected new *v2.ApisixRoute but got %T", newObj)
	}

	apisixroutelog.Info("Validation for ApisixRoute upon update", "name", newRoute.GetName())

	service := pmservice.Service{Client: v.client()}
	if err := service.ValidateRoute(ctx, newRoute, oldRoute); err != nil {
		return nil, err
	}

	return nil, nil
}

// ValidateDelete implements webhook.CustomValidator so a webhook will be registered for the type ApisixRoute.
func (v *ApisixRouteCustomValidator) ValidateDelete(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	route, ok := obj.(*apisixapacheorgv2.ApisixRoute)
	if !ok {
		return nil, fmt.Errorf("validate delete expected *v2.ApisixRoute but got %T", obj)
	}

	apisixroutelog.Info("Validation for ApisixRoute upon deletion", "name", route.GetName())

	return nil, nil
}

func (d *ApisixRouteCustomDefaulter) client() client.Client {
	if d.Client != nil {
		return d.Client
	}
	return webhookClient
}

func (v *ApisixRouteCustomValidator) client() client.Client {
	if v.Client != nil {
		return v.Client
	}
	return webhookClient
}
