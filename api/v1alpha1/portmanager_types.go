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

package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

const (
	DefaultTCPPortRangeStart int32 = 33000
	DefaultTCPPortRangeEnd   int32 = 33199
	DefaultUDPPortRangeStart int32 = 33200
	DefaultUDPPortRangeEnd   int32 = 33219
)

// PortRange defines TCP and UDP port pools.
// +kubebuilder:validation:XValidation:rule="self.tcp.end < self.udp.start || self.udp.end < self.tcp.start",message="tcp and udp ranges must not overlap"
type PortRange struct {
	// TCP defines the managed TCP port range.
	// +kubebuilder:default:={start:33000,end:33199}
	TCP PortProtocolRange `json:"tcp,omitempty"`
	// UDP defines the managed UDP port range.
	// +kubebuilder:default:={start:33200,end:33219}
	UDP PortProtocolRange `json:"udp,omitempty"`
}

// PortProtocolRange defines an inclusive port range for one L4 protocol.
// +kubebuilder:validation:XValidation:rule="self.start <= self.end",message="start must be less than or equal to end"
type PortProtocolRange struct {
	// Start is the inclusive lower bound of the port range.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	Start int32 `json:"start"`
	// End is the inclusive upper bound of the port range.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	End int32 `json:"end"`
}

// PortManagerSpec defines the desired state of PortManager.
type PortManagerSpec struct {
	// IngressClassName identifies the shared APISIX ingress class this pool belongs to.
	// +kubebuilder:validation:MinLength=1
	IngressClassName string `json:"ingressClassName"`
	// PortRange defines the TCP and UDP pools used for automatic allocation and validation.
	// +kubebuilder:default:={tcp:{start:33000,end:33199},udp:{start:33200,end:33219}}
	PortRange PortRange `json:"portRange,omitempty"`
}

// PortManagerStatus defines the observed state of PortManager.
type PortManagerStatus struct {
	// AllocatedPorts contains the currently used L4 ports derived from actual ApisixRoute objects.
	// +listType=set
	// +optional
	AllocatedPorts []int32 `json:"allocatedPorts,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster,shortName=pm
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="IngressClass",type="string",JSONPath=".spec.ingressClassName",description="IngressClass name",priority=0
// +kubebuilder:printcolumn:name="Allocated",type="string",JSONPath=".status.allocatedPorts",description="Allocated ports",priority=1

// PortManager is the Schema for the portmanagers API.
type PortManager struct {
	metav1.TypeMeta `json:",inline"`

	// Metadata is a standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// Spec defines the desired state of PortManager.
	// +required
	Spec PortManagerSpec `json:"spec"`

	// Status defines the observed state of PortManager.
	// +optional
	Status PortManagerStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// PortManagerList contains a list of PortManager.
type PortManagerList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []PortManager `json:"items"`
}

func init() {
	SchemeBuilder.Register(&PortManager{}, &PortManagerList{})
}
