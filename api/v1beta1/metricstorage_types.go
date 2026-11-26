/*
Copyright 2022.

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

package v1beta1

import (
	infranetworkv1 "github.com/openstack-k8s-operators/infra-operator/apis/network/v1beta1"
	condition "github.com/openstack-k8s-operators/lib-common/modules/common/condition"
	tls "github.com/openstack-k8s-operators/lib-common/modules/common/tls"
	"github.com/openstack-k8s-operators/lib-common/modules/common/util"
	obov1 "github.com/rhobs/observability-operator/pkg/apis/monitoring/v1alpha1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// AetosContainerImage - default fall-back image for Aetos
	AetosContainerImage = "quay.io/openstack-s2i-containers/openstack-aetos:master-latest"
)

// PersistentStorage defines storage options used for persistent storage
type PersistentStorage struct {
	// PvcStorageRequest The amount of storage to request in PVC
	// +kubebuilder:validation:Optional
	// +kubebuilder:default="20G"
	PvcStorageRequest string `json:"pvcStorageRequest"`

	// PvcStorageSelector The Label selector to specify in PVCs
	// +kubebuilder:validation:Optional
	PvcStorageSelector metav1.LabelSelector `json:"pvcStorageSelector,omitempty"`

	// PvcStorageClass The storage class to use for storing metrics
	// +kubebuilder:validation:Optional
	PvcStorageClass string `json:"pvcStorageClass,omitempty"`
}

// Storage defines the options used for storage of metrics
type Storage struct {
	// Strategy to use for storage. Can be "persistent", "ephemeral"
	// or empty, in which case a COO default is used
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Enum=persistent;ephemeral
	// +kubebuilder:default=persistent
	Strategy string `json:"strategy"`

	// Retention time for metrics
	// +kubebuilder:validation:Optional
	// +kubebuilder:default="24h"
	Retention string `json:"retention"`

	// Used to specify the options of persistent storage when
	// strategy = "persistent"
	// +kubebuilder:validation:Optional
	Persistent *PersistentStorage `json:"persistent,omitempty"`
}

// MonitoringStack defines the options for a Red Hat supported metric storage
type MonitoringStack struct {
	// AlertingEnabled allows to enable or disable alertmanager
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=true
	AlertingEnabled bool `json:"alertingEnabled"`

	// ScrapeInterval sets the interval between scrapes
	// +kubebuilder:validation:Optional
	// +kubebuilder:default="30s"
	ScrapeInterval string `json:"scrapeInterval"`

	// Storage allows to define options for how to store metrics
	// +kubebuilder:validation:Optional
	// +kubebuilder:default={strategy: persistent, retention: "24h", persistent: {pvcStorageRequest: "20G"}}
	Storage `json:"storage"`

	// +kubebuilder:validation:Optional
	// NodeSelector to target subset of worker nodes running this service
	NodeSelector *map[string]string `json:"nodeSelector,omitempty"`
}

// AetosCore defines the Aetos sidecar spec without container image fields.
// This version is used by the OpenStackControlplane (no image parameters).
type AetosCore struct {
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=60
	// APITimeout for Route and Apache
	APITimeout int `json:"apiTimeout"`

	// +kubebuilder:validation:Optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec
	// TLS - Parameters related to the Aetos API TLS. The certificates for
	// the internal and public endpoints are provided by the OpenStackControlplane.
	TLS tls.API `json:"tls,omitempty"`

	// ServiceUser - optional username used for aetos service to register in keystone
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=aetos
	ServiceUser string `json:"serviceUser"`

	// Secret containing OpenStack password information for aetos
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=osp-secret
	Secret string `json:"secret"`

	// PasswordSelectors - Selectors to identify the aetos service from the Secret
	// +kubebuilder:default:={aetosService: AetosPassword}
	PasswordSelectors PasswordsSelector `json:"passwordSelector,omitempty"`

	// +kubebuilder:validation:Optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec
	// Auth - authentication settings for aetos-keystone integration
	Auth AuthSpec `json:"auth,omitempty"`

	// +kubebuilder:validation:Optional
	// Override, provides the ability to override the generated manifest of several child resources.
	Override APIOverrideSpec `json:"override,omitempty"`
}

// Aetos defines the Aetos sidecar spec including the container image.
type Aetos struct {
	AetosCore `json:",inline"`

	// +kubebuilder:validation:Optional
	Image string `json:"image"`
}

// TracingObjectStorageSpec defines the object storage used by the Tempo tracing database
type TracingObjectStorageSpec struct {
	// Secret for object storage authentication.
	// Name of a secret in the same namespace as the MetricStorage custom resource.
	// Type needs to be one of: s3, azure, gcs
	//
	// +kubebuilder:validation:Optional
	Secret ObjectStorageSecretSpec `json:"secret"`

	// TLS configuration for reaching the object storage endpoint.
	//
	// +kubebuilder:validation:Optional
	TLS *ObjectStorageTLSSpec `json:"tls,omitempty"`
}

// TracingStack defines the options for a Tempo tracing database (TempoStack)
type TracingStack struct {
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=false
	// +operator-sdk:csv:customresourcedefinitions:type=spec,xDescriptors={"urn:alm:descriptor:com.tectonic.ui:booleanSwitch"}
	// Enabled - Whether a Tempo tracing database should be deployed and managed
	Enabled *bool `json:"enabled"`

	// Object storage configuration passed to the TempoStack
	// +kubebuilder:validation:Optional
	// +kubebuilder:default={secret: {name: "tracing-tempo-s3", type: "s3"}}
	Storage TracingObjectStorageSpec `json:"storage"`

	// StorageClassName used for the Tempo persistent volumes (WAL)
	// +kubebuilder:validation:Optional
	StorageClassName string `json:"storageClassName,omitempty"`

	// StorageSize for the Tempo persistent volumes (WAL)
	// +kubebuilder:validation:Optional
	// +kubebuilder:default="10Gi"
	StorageSize resource.Quantity `json:"storageSize"`

	// Retention defines how long traces are kept in the storage
	// +kubebuilder:validation:Optional
	// +kubebuilder:default="48h"
	Retention metav1.Duration `json:"retention"`

	// JaegerQueryEnabled enables the Jaeger query UI in the TempoStack query-frontend
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=true
	JaegerQueryEnabled bool `json:"jaegerQueryEnabled"`

	// +kubebuilder:validation:Optional
	// NodeSelector to target subset of worker nodes running the Tempo components
	NodeSelector *map[string]string `json:"nodeSelector,omitempty"`
}

// MetricStorageSpec defines the desired state of MetricStorage
type MetricStorageSpec struct {
	MetricStorageSpecBase `json:",inline"`

	// +kubebuilder:default={apiTimeout: 60, serviceUser: aetos, secret: osp-secret, passwordSelector: {aetosService: AetosPassword}}
	// Aetos - Parameters related to the Aetos sidecar
	Aetos Aetos `json:"aetos,omitempty"`
}

// MetricStorageSpecCore defines the desired state of MetricStorage. This version is used by the OpenStackControlplane (no image parameters)
type MetricStorageSpecCore struct {
	MetricStorageSpecBase `json:",inline"`

	// +kubebuilder:default={apiTimeout: 60, serviceUser: aetos, secret: osp-secret, passwordSelector: {aetosService: AetosPassword}}
	// Aetos - Parameters related to the Aetos sidecar
	Aetos AetosCore `json:"aetos,omitempty"`
}

// MetricStorageSpecBase defines shared MetricStorage fields (everything except Aetos)
type MetricStorageSpecBase struct {
	// DashboardsEnabled allows to enable or disable dashboards and related artifacts
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=false
	DashboardsEnabled bool `json:"dashboardsEnabled"`

	// DisabledDashboards is a list of dashboard names that should not be
	// created even when DashboardsEnabled is true. Valid names match the
	// dashboards managed by the operator (for example "openstack-cloud",
	// "openstack-node", "openstack-vm"). Names that match no managed
	// dashboard disable nothing and are reported in the
	// DashboardDefinitionReady condition message.
	// +kubebuilder:validation:Optional
	// +listType=atomic
	DisabledDashboards []string `json:"disabledDashboards,omitempty"`

	// DataplaneNetwork defines the network that will be used to scrape dataplane node_exporter endpoints
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=ctlplane
	DataplaneNetwork *infranetworkv1.NetNameStr `json:"dataplaneNetwork"`

	// NetworkAttachments is a list of NetworkAttachment resource names to expose the services to the given network
	// +kubebuilder:validation:Optional
	// +listType=atomic
	// +kubebuilder:default:={"ctlplane"}
	NetworkAttachments []string `json:"networkAttachments"`

	// MonitoringStack allows to define a metric storage with
	// options supported by Red Hat
	// +kubebuilder:validation:Optional
	// +nullable
	MonitoringStack *MonitoringStack `json:"monitoringStack,omitempty"`

	// CustomMonitoringStack allows to deploy a custom monitoring
	// stack when the options in "MonitoringStack" aren't
	// enough
	// +kubebuilder:validation:Optional
	// +nullable
	CustomMonitoringStack *obov1.MonitoringStackSpec `json:"customMonitoringStack,omitempty"`

	// TracingStack allows to deploy a Tempo tracing database (TempoStack).
	// Tracing is deployed only when tracingStack.enabled is true.
	// Requires the Tempo Operator.
	// +kubebuilder:validation:Optional
	// +nullable
	TracingStack *TracingStack `json:"tracingStack,omitempty"`

	// +kubebuilder:validation:Optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec
	// TLS - Parameters related to the Prometheus TLS
	PrometheusTLS tls.SimpleService `json:"prometheusTls,omitempty"`

	// +kubebuilder:validation:Optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec
	// PrometheusClientCertSecret - Secret containing client cert and key
	// (tls.crt, tls.key) for Prometheus to present when scraping targets
	// that require mTLS.
	PrometheusClientCertSecret tls.GenericService `json:"prometheusClientCertSecret,omitempty"`

	// OpenStackLightspeedNamespace defines the namespace where OpenStack Lightspeed
	// is deployed. Used for discovering Lightspeed metrics services.
	// +kubebuilder:validation:Optional
	// +kubebuilder:default="openstack-lightspeed"
	OpenStackLightspeedNamespace string `json:"openStackLightspeedNamespace"`

	// +kubebuilder:validation:Optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec
	// TLS - Parameters related to the Alertmanager TLS.
	// The value of caBundleSecretName is currently ignored.
	AlertmanagerTLS tls.SimpleService `json:"alertmanagerTls,omitempty"`
}

// MetricStorageStatus defines the observed state of MetricStorage
type MetricStorageStatus struct {
	Conditions condition.Conditions `json:"conditions,omitempty" optional:"true"`
	// Deprecated: used only for upgrade migration from the old direct Prometheus CR
	// TLS patching to the new MonitoringStack WebTLSConfig API. Can be removed once
	// all deployments have upgraded past this version.
	PrometheusTLSPatched bool `json:"prometheusTLSPatched,omitempty" optional:"true"`
	// ObservedGeneration - the most recent generation observed for this
	// service. If the observed generation is less than the spec generation,
	// then the controller has not processed the latest changes injected by
	// the openstack-operator in the top-level CR (e.g. the ContainerImage)
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// NetworkAttachments status of the Prometheus pods
	NetworkAttachments map[string]string `json:"networkAttachments,omitempty"`
	// ApplicationCredentialSecret - the AC secret Aetos is currently consuming
	ApplicationCredentialSecret string `json:"applicationCredentialSecret,omitempty"`
	// TracingOTLPGRPCEndpoint - in-cluster OTLP gRPC endpoint of the Tempo distributor
	TracingOTLPGRPCEndpoint string `json:"tracingOtlpGrpcEndpoint,omitempty"`
	// TracingOTLPHTTPEndpoint - in-cluster OTLP HTTP endpoint of the Tempo distributor
	TracingOTLPHTTPEndpoint string `json:"tracingOtlpHttpEndpoint,omitempty"`
}

//+kubebuilder:object:root=true
//+kubebuilder:subresource:status
//+kubebuilder:printcolumn:name="NetworkAttachments",type="string",JSONPath=".status.networkAttachments",description="NetworkAttachments"
//+kubebuilder:printcolumn:name="Status",type="string",JSONPath=".status.conditions[0].status",description="Status"
//+kubebuilder:printcolumn:name="Message",type="string",JSONPath=".status.conditions[0].message",description="Message"

// MetricStorage is the Schema for the metricstorages API
type MetricStorage struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MetricStorageSpec   `json:"spec,omitempty"`
	Status MetricStorageStatus `json:"status,omitempty"`
}

//+kubebuilder:object:root=true

// MetricStorageList contains a list of MetricStorage
type MetricStorageList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MetricStorage `json:"items"`
}

func init() {
	SchemeBuilder.Register(&MetricStorage{}, &MetricStorageList{})
}

// IsReady - returns true if MetricStorage is reconciled successfully
func (instance MetricStorage) IsReady() bool {
	return instance.Status.Conditions.IsTrue(condition.ReadyCondition)
}

// SetupDefaultsMetricStorage - initializes any CRD field defaults based on environment variables (the defaulting mechanism itself is implemented via webhooks)
func SetupDefaultsMetricStorage() {
	metricStorageDefaults := MetricStorageDefaults{
		AetosContainerImageURL: util.GetEnvVar("RELATED_IMAGE_AETOS_IMAGE_URL_DEFAULT", AetosContainerImage),
	}

	SetupMetricStorageDefaults(metricStorageDefaults)
}
