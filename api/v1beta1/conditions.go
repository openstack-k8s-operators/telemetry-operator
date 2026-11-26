/*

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
	condition "github.com/openstack-k8s-operators/lib-common/modules/common/condition"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// PersesResourceAvailable reports whether the given PersesDatasource or
// PersesDashboard resource is attached to a Perses instance, by checking its
// "Available" condition. It returns true when Available is True, otherwise
// false with the condition's reason and message (or a default when unset).
func PersesResourceAvailable(conditions []metav1.Condition) (bool, string, string) {
	available := meta.FindStatusCondition(conditions, "Available")
	if available == nil {
		return false, "PersesReconciling", "Waiting for the Perses operator to reconcile the object; no Perses instance may be available"
	}
	if available.Status != metav1.ConditionTrue {
		reason := available.Reason
		if reason == "" {
			reason = "PersesBackendNotReady"
		}
		return false, reason, available.Message
	}
	return true, "", ""
}

// Telemetry Condition Types used by API objects.
const (
	// CeilometerReadyCondition Status=True condition which indicates if the Ceilometer is configured and operational
	CeilometerReadyCondition condition.Type = "CeilometerReady"

	// AutoscalingReadyCondition Status=True condition which indicates if the Autoscaling is configured and operational
	AutoscalingReadyCondition condition.Type = "AutoscalingReady"

	// MetricStorageReadyCondition Status=True condition which indicates if the MetricStorage is configured and operational
	MetricStorageReadyCondition condition.Type = "MetricStorageReady"

	// HeatReadyCondition Status=True condition which indicates if the Heat is configured and operational
	HeatReadyCondition condition.Type = "HeatReady"

	// MonitoringStackReadyCondition Status=True condition which indicates if the MonitoringStack is configured and operational
	MonitoringStackReadyCondition condition.Type = "MonitoringStackReady"

	// ScrapeConfigReadyCondition Status=True condition which indicates if the ScrapeConfig is configured and operational
	ScrapeConfigReadyCondition condition.Type = "ScrapeConfigReady"

	// PrometheusReadyCondition Status=True condition which indicates if the Prometheus watch is operational
	PrometheusReadyCondition condition.Type = "PrometheusReady"

	// LoggingReadyCondition Status=True condition which indicates if the Logging is configured and operational
	LoggingReadyCondition condition.Type = "LoggingReady"

	// CloudKittyReadyCondition Status=True condition which indicates if the CloudKitty is configured and operational
	CloudKittyReadyCondition condition.Type = "CloudKittyReady"

	// CloudKittyAPIReadyCondition Status=True condition which indicates if the CloudKitty API is configured and operational
	CloudKittyAPIReadyCondition condition.Type = "CloudKittyAPIReady"

	// CloudKittyProcReadyCondition Status=True condition which indicates if the CloudKitty Processor is configured and operational
	CloudKittyProcReadyCondition condition.Type = "CloudKittyProcReady"

	// CloudKittyStorageInitReadyCondition Status=True condition which indicates if the CloudKitty Storage Init process has ran
	CloudKittyStorageInitReadyCondition condition.Type = "CloudKittyStorageInitReady"

	// CloudKittyClientCertReadyCondition Status=True condition which indicates if the CloudKitty client certificate is ready for use
	CloudKittyClientCertReadyCondition condition.Type = "CloudKittyClientCertReady"

	// CloudKittyLokiStackReadyCondition Status=True condition which indicates if the CloudKitty LokiStack is ready
	CloudKittyLokiStackReadyCondition condition.Type = "CloudKittyLokiStackReady"

	// LoggingCLONamespaceReadyCondition Status=True condition which indicates if the cluster-logging-operator namespace is created
	LoggingCLONamespaceReadyCondition condition.Type = "LoggingCLONamespaceReady"

	// TempoStackReadyCondition Status=True condition which indicates if the MetricStorage TempoStack is ready
	TempoStackReadyCondition condition.Type = "TempoStackReady"

	DashboardPrometheusRuleReadyCondition condition.Type = "DashboardPrometheusRuleReady"

	DashboardDatasourceReadyCondition condition.Type = "DashboardDatasourceReady"

	DashboardDefinitionReadyCondition condition.Type = "DashboardDefinitionReady"

	// KSMTLSInputReadyCondition Status=True condition when required TLS sources are ready for KSM
	KSMTLSInputReadyCondition condition.Type = "KSMTLSInputReady"

	// KSMDeploymentReadyCondition Status=True condition when KSM statefulset created ok
	KSMDeploymentReadyCondition condition.Type = "KSMDeploymentReady"

	// KSMServiceConfigReadyCondition Status=True Condition which indicates that all service config got rendered ok
	KSMServiceConfigReadyCondition condition.Type = "KSMServiceConfigReady"

	// KSMCreateServiceReadyCondition Status=True condition when k8s service for the KSM created ok
	KSMCreateServiceReadyCondition condition.Type = "KSMCreateServiceReady"

	// AetosReadyCondition Status=True condition which indicates if the Aetos sidecar is configured and operational
	AetosReadyCondition condition.Type = "AetosReady"

	// AetosKeystoneServiceReadyCondition Status=True condition which indicates if the Aetos Keystone service is registered
	AetosKeystoneServiceReadyCondition condition.Type = "AetosKeystoneServiceReady"

	// AetosKeystoneEndpointReadyCondition Status=True condition which indicates if the Aetos Keystone endpoint is registered
	AetosKeystoneEndpointReadyCondition condition.Type = "AetosKeystoneEndpointReady"

	// MysqldExporter conditions
	MysqldExporterDBReadyCondition condition.Type = "MysqldExporterDBReady"

	MysqldExporterDeploymentReadyCondition condition.Type = "MysqldExporterDeploymentReady"

	MysqldExporterMariaDBAccountReadyCondition condition.Type = "MysqldExporterMariaDBAccountReady"

	MysqldExporterServiceConfigReadyCondition condition.Type = "MysqldExporterServiceConfigReady"

	MysqldExporterTLSInputReadyCondition condition.Type = "MysqldExporterTLSInputReady"
)

// Telemetry Reasons used by API objects.
const ()

// Common Messages used by API objects.
const (
	//
	// CeilometerReady condition messages
	//
	// CeilometerReadyInitMessage
	CeilometerReadyInitMessage = "Ceilometer not started"

	// CeilometerReadyMessage
	CeilometerReadyMessage = "Ceilometer completed"

	// CeilometerReadyErrorMessage
	CeilometerReadyErrorMessage = "Ceilometer error occured %s"

	// CeilometerReadyRunningMessage
	CeilometerReadyRunningMessage = "Ceilometer in progress"

	//
	// AutoscalingReady condition messages
	//
	// AutoscalingReadyInitMessage
	AutoscalingReadyInitMessage = "Autoscaling not started"

	// AutoscalingReadyMessage
	AutoscalingReadyMessage = "Autoscaling completed"

	// AutoscalingReadyErrorMessage
	AutoscalingReadyErrorMessage = "Autoscaling error occured %s"

	// AutoscalingReadyRunningMessage
	AutoscalingReadyRunningMessage = "Autoscaling in progress"

	//
	// MetricStorageReady condition messages
	//
	// MetricStorageReadyInitMessage
	MetricStorageReadyInitMessage = "MetricStorage not started"

	// MetricStorageReadyMessage
	MetricStorageReadyMessage = "MetricStorage completed"

	// MetricStorageReadyErrorMessage
	MetricStorageReadyErrorMessage = "MetricStorage error occured %s"

	// MetricStorageReadyRunningMessage
	MetricStorageReadyRunningMessage = "MetricStorage in progress"

	//
	// HeatReady condition messages
	//
	// HeatReadyInitMessage
	HeatReadyInitMessage = "Heat not started"

	// HeatReadyErrorMessage
	HeatReadyErrorMessage = "Heat error occured %s"

	// HeatReadyNotFoundMessage
	HeatReadyNotFoundMessage = "Heat has not been found"

	// HeatReadyUnreadyMessage
	HeatReadyUnreadyMessage = "Heat isn't ready yet"

	//
	// MonitoringStackReady condition messages
	//
	// MonitoringStackReadyInitMessage
	MonitoringStackReadyInitMessage = "MonitoringStack not started"

	// MonitoringStackUnableToOwnMessage
	MonitoringStackUnableToOwnMessage = "Error occured when trying to own: %s"

	// MonitoringStackReadyErrorMessage
	MonitoringStackReadyErrorMessage = "MonitoringStack error occured %s"

	// MonitoringStackReadyMisconfiguredMessage
	MonitoringStackReadyMisconfiguredMessage = "MonitoringStack isn't configured properly: %s"

	//
	// ScrapeConfigReady condition messages
	//
	// ScrapeConfigReadyInitMessage
	ScrapeConfigReadyInitMessage = "ScrapeConfig not started"

	// ScrapeConfigUnableToOwnMessage
	ScrapeConfigUnableToOwnMessage = "Error occured when trying to own %s"

	//
	//
	// AetosReady condition messages
	//
	// AetosReadyInitMessage
	AetosReadyInitMessage = "Aetos sidecar not started"

	// AetosReadyImageMissingMessage
	AetosReadyImageMissingMessage = "Aetos container image is not set. Ensure the MetricStorage webhook is running and the aetos.image field is defaulted."

	// AetosReadyErrorMessage
	AetosReadyErrorMessage = "Aetos sidecar error occurred: %s"

	// AetosKeystoneServiceReadyInitMessage
	AetosKeystoneServiceReadyInitMessage = "Aetos Keystone service not started"

	// AetosKeystoneEndpointReadyInitMessage
	AetosKeystoneEndpointReadyInitMessage = "Aetos Keystone endpoint not started"

	// PrometheusReady condition messages
	//
	// PrometheusReadyInitMessage
	PrometheusReadyInitMessage = "Prometheus not ready"

	// PrometheusUnableToWatchMessage
	PrometheusUnableToWatchMessage = "Error occured when trying to watch %s"

	// PrometheusUnableToRemoveTLSMessage
	PrometheusUnableToRemoveTLSMessage = "Error occured when trying to remove TLS config: %s"

	// PrometheusUnableToRemoveNADMessage
	PrometheusUnableToRemoveNADMessage = "Error occured when trying to remove NAD config: %s"

	//
	// LoggingReady condition messages
	//
	// LoggingReadyInitMessage
	LoggingReadyInitMessage = "Logging not started"

	// LoggingReadyMessage
	LoggingReadyMessage = "Logging completed"

	// LoggingReadyErrorMessage
	LoggingReadyErrorMessage = "Logging error occured %s"

	// LoggingReadyRunningMessage
	LoggingReadyRunningMessage = "Logging in progress"

	// LoggingCLONamespaceFailedMessage
	LoggingCLONamespaceFailedMessage = "CLO Namespace %s does not exist"

	//
	// CloudKittyReady condition messages
	//
	// CloudKittyReadyInitMessage
	CloudKittyReadyInitMessage = "CloudKitty not started"

	// CloudKittyReadyMessage
	CloudKittyReadyMessage = "CloudKitty completed"

	// CloudKittyReadyErrorMessage
	CloudKittyReadyErrorMessage = "CloudKitty error occured %s"

	//
	// CloudKittyStorageInit condition messages
	//
	// CloudKittyStorageInitReadyInitMessage
	CloudKittyStorageInitReadyInitMessage = "CloudKittyStorageInit not started"

	// CloudKittyStorageInitReadyMessage
	CloudKittyStorageInitReadyMessage = "CloudKittyStorageInit completed"

	// CloudKittyStorageInitReadyRunning
	CloudKittyStorageInitReadyRunningMessage = "CloudKittyStorageInit job still running"

	// CloudKittyStorageInitReadyErrorMessage
	CloudKittyStorageInitReadyErrorMessage = "CloudKittyStorageInit job error occurred %s"

	//
	// CloudKittyAPIReady condition messages
	//
	// CloudKittyAPIReadyInitMessage
	CloudKittyAPIReadyInitMessage = "CloudKittyAPI not started"

	// CloudKittyAPIReadyMessage
	CloudKittyAPIReadyMessage = "CloudKittyAPI completed"

	// CloudKittyAPIReadyErrorMessage
	CloudKittyAPIReadyErrorMessage = "CloudKittyAPI error occured %s"

	// CloudKittyAPIReadyRunningMessage
	CloudKittyAPIReadyRunningMessage = "CloudKittyAPI in progress"

	//
	// CloudKittyProcReady condition messages
	//
	// CloudKittyProcReadyInitMessage
	CloudKittyProcReadyInitMessage = "CloudKittyProc not started"

	// CloudKittyProcReadyMessage
	CloudKittyProcReadyMessage = "CloudKittyProc completed"

	// CloudKittyProcReadyErrorMessage
	CloudKittyProcReadyErrorMessage = "CloudKittyProc error occured %s"

	// CloudKittyProcReadyRunningMessage
	CloudKittyProcReadyRunningMessage = "CloudKittyProc in progress"

	//
	// CloudKittyClientCertReady condition messages
	//
	// CloudKittyClientCertReadyInitMessage
	CloudKittyClientCertReadyInitMessage = "CloudKittyClientCert not created"

	// CloudKittyClientCertReadyMessage
	CloudKittyClientCertReadyMessage = "CloudKittyClientCert ready for use"

	// CloudKittyClientCertReadyErrorMessage
	CloudKittyClientCertReadyErrorMessage = "CloudKittyClientCert error occured %s"

	// CloudKittyClientCertReadyRunningMessage
	CloudKittyClientCertReadyRunningMessage = "CloudKittyClientCert in progress"

	//
	// CloudKittyLokiStackReady condition messages
	//
	// CloudKittyLokiStackReadyInitMessage
	CloudKittyLokiStackReadyInitMessage = "CloudKittyLokiStack not created"

	// CloudKittyLokiStackReadyMessage
	CloudKittyLokiStackReadyMessage = "CloudKittyLokiStack ready for use"

	// CloudKittyLokiStackReadyErrorMessage
	CloudKittyLokiStackReadyErrorMessage = "CloudKittyLokiStack error occured %s"

	// CloudKittyLokiStackReadyRunningMessage
	CloudKittyLokiStackReadyRunningMessage = "CloudKittyLokiStack in progress"
	// CloudKittyLokiStackReadyRunningMessage
	CloudKittyLokiStackUnableToOwnMessage = "Error occured when trying to own %s"

	//
	// TempoStackReady condition messages
	//
	// TempoStackReadyInitMessage
	TempoStackReadyInitMessage = "TempoStack not created"

	// TempoStackReadyMessage
	TempoStackReadyMessage = "TempoStack ready for use"

	// TempoStackReadyErrorMessage
	TempoStackReadyErrorMessage = "TempoStack error occured %s"

	// TempoStackReadyRunningMessage
	TempoStackReadyRunningMessage = "TempoStack in progress"

	// TempoStackUnableToOwnMessage
	TempoStackUnableToOwnMessage = "Error occured when trying to own TempoStack: %s"

	// TracingStackNotEnabledMessage
	TracingStackNotEnabledMessage = "TracingStack was not enabled, so no actions required"

	DashboardsNotEnabledMessage = "Dashboarding was not enabled, so no actions required"

	DashboardPrometheusRuleReadyInitMessage   = "Dashboard PrometheusRule not started"
	DashboardPrometheusRuleUnableToOwnMessage = "Error occured when trying to own %s"

	DashboardDatasourceReadyInitMessage = "Dashboard Datasource not started"
	DashboardDatasourceFailedMessage    = "Error occured when trying to install the dashboard datasource: %s"
	// DashboardDatasourceNotManagedMessage is set, with the condition True,
	// when a same-named datasource not controlled by the MetricStorage exists
	DashboardDatasourceNotManagedMessage = "PersesDatasource %s not managed by the operator, as a same-named object not controlled by the MetricStorage exists; delete or rename it so the operator can manage it"
	// DashboardDatasourceCRDNotAvailableMessage is set, with the condition
	// True, when the perses.dev CRDs are not installed, so the PersesDatasource
	// cannot be created
	DashboardDatasourceCRDNotAvailableMessage = "PersesDatasource not created, as the perses.dev CRDs are not available; install the Cluster Observability Operator to use the Perses dashboards. Retrying: %s"

	DashboardDefinitionReadyInitMessage = "Dashboard Definition not started"
	DashboardDefinitionFailedMessage    = "Error occured when trying to install the dashboard definitions: %s"
	// DashboardDefinitionNotManagedMessage is set, with the condition True,
	// when same-named dashboards not controlled by the MetricStorage exist
	DashboardDefinitionNotManagedMessage = "PersesDashboards not managed by the operator, as same-named objects not controlled by the MetricStorage exist; delete or rename them so the operator can manage them: %s"
	// DashboardDefinitionDatasourceNotManagedMessage is set, with the condition
	// True, when the dashboards are not reconciled because the datasource they
	// reference is not managed by the operator
	DashboardDefinitionDatasourceNotManagedMessage = "PersesDashboards not reconciled, as the PersesDatasource %s they reference is not managed by the operator"
	// DashboardDefinitionCRDNotAvailableMessage is set, with the condition
	// True, when the perses.dev CRDs are not installed, so the PersesDashboards
	// cannot be created
	DashboardDefinitionCRDNotAvailableMessage = "PersesDashboards not created, as the perses.dev CRDs are not available; install the Cluster Observability Operator to use the Perses dashboards. Retrying: %s"
	// DashboardsUnknownDisabledMessage is appended to the
	// DashboardDefinitionReady condition message when disabledDashboards names
	// dashboards the operator does not manage, which disable nothing. The
	// first placeholder is the unknown names, the second the known ones
	DashboardsUnknownDisabledMessage = " Ignoring names in disabledDashboards that match no dashboard managed by the operator and disable nothing: %s; the dashboards that can be disabled are: %s"

	//
	// KSMReady condition messages
	//
	// KSMDisabledMessage
	KSMDisabledMessage = "kube-state-metrics is disabled"

	//
	// mysqld_exporter condition messages
	//
	// MysqldExporterDisabledMessage
	MysqldExporterDisabledMessage = "mysqld_exporter is disabled"
)
