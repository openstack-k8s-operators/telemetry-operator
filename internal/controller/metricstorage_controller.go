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

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	k8s_errors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	logr "github.com/go-logr/logr"
	"github.com/openstack-k8s-operators/lib-common/modules/ansible"
	common "github.com/openstack-k8s-operators/lib-common/modules/common"
	condition "github.com/openstack-k8s-operators/lib-common/modules/common/condition"
	endpoint "github.com/openstack-k8s-operators/lib-common/modules/common/endpoint"
	env "github.com/openstack-k8s-operators/lib-common/modules/common/env"
	helper "github.com/openstack-k8s-operators/lib-common/modules/common/helper"
	nad "github.com/openstack-k8s-operators/lib-common/modules/common/networkattachment"
	object "github.com/openstack-k8s-operators/lib-common/modules/common/object"
	secret "github.com/openstack-k8s-operators/lib-common/modules/common/secret"
	service "github.com/openstack-k8s-operators/lib-common/modules/common/service"
	tls "github.com/openstack-k8s-operators/lib-common/modules/common/tls"
	util "github.com/openstack-k8s-operators/lib-common/modules/common/util"

	networkv1 "github.com/k8snetworkplumbingwg/network-attachment-definition-client/pkg/apis/k8s.cni.cncf.io/v1"
	infranetworkv1 "github.com/openstack-k8s-operators/infra-operator/apis/network/v1beta1"
	rabbitmqv1 "github.com/openstack-k8s-operators/infra-operator/apis/rabbitmq/v1beta1"
	keystonev1 "github.com/openstack-k8s-operators/keystone-operator/api/v1beta1"
	ovnv1 "github.com/openstack-k8s-operators/ovn-operator/api/v1beta1"
	telemetryv1 "github.com/openstack-k8s-operators/telemetry-operator/api/v1beta1"
	availability "github.com/openstack-k8s-operators/telemetry-operator/internal/availability"
	ceilometer "github.com/openstack-k8s-operators/telemetry-operator/internal/ceilometer"
	"github.com/openstack-k8s-operators/telemetry-operator/internal/dashboards"
	metricstorage "github.com/openstack-k8s-operators/telemetry-operator/internal/metricstorage"
	telemetry "github.com/openstack-k8s-operators/telemetry-operator/internal/telemetry"
	utils "github.com/openstack-k8s-operators/telemetry-operator/internal/utils"
	persesv1alpha1 "github.com/perses/perses-operator/api/v1alpha1"
	monv1 "github.com/rhobs/obo-prometheus-operator/pkg/apis/monitoring/v1"
	monv1alpha1 "github.com/rhobs/obo-prometheus-operator/pkg/apis/monitoring/v1alpha1"
	obov1 "github.com/rhobs/observability-operator/pkg/apis/monitoring/v1alpha1"
)

// fields to index to reconcile when change
const (
	prometheusCaBundleSecretNameField   = ".spec.prometheusTls.caBundleSecretName"
	prometheusTLSField                  = ".spec.prometheusTls.secretName"
	prometheusClientCertSecretField     = ".spec.prometheusClientCertSecret.secretName"
	alertmanagerCaBundleSecretNameField = ".spec.alertmanagerTls.caBundleSecretName" //nolint:gosec
	alertmanagerTLSField                = ".spec.alertmanagerTls.secretName"
	aetosCaBundleSecretNameField        = ".spec.aetos.tls.caBundleSecretName" //nolint:gosec
	aetosInternalTLSField               = ".spec.aetos.tls.api.internal.secretName"
	aetosPublicTLSField                 = ".spec.aetos.tls.api.public.secretName"
	aetosPasswordSecretField            = ".spec.aetos.secret"                           //nolint:gosec
	aetosAuthAppCredSecretField         = ".spec.aetos.auth.applicationCredentialSecret" //nolint:gosec
)

var (
	metricStorageWatchFields = []string{
		aetosPasswordSecretField,
		aetosCaBundleSecretNameField,
		prometheusCaBundleSecretNameField,
		prometheusTLSField,
		prometheusClientCertSecretField,
		alertmanagerCaBundleSecretNameField,
		alertmanagerTLSField,
		aetosInternalTLSField,
		aetosPublicTLSField,
		aetosAuthAppCredSecretField,
	}
)

// MetricStorageReconciler reconciles a MetricStorage object
type MetricStorageReconciler utils.ConditionalWatchingReconciler

// ConnectionInfo holds information about connection to a compute node
type ConnectionInfo struct {
	IP       string
	Hostname string
	TLS      bool
	FQDN     string
}

// GetLogger returns a logger object with a prefix of "conroller.name" and aditional controller context fields
func (r *MetricStorageReconciler) GetLogger(ctx context.Context) logr.Logger {
	return log.FromContext(ctx).WithName("Controllers").WithName("MetricStorage")
}

//+kubebuilder:rbac:groups=telemetry.openstack.org,resources=metricstorages,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=telemetry.openstack.org,resources=metricstorages/status,verbs=get;update;patch
//+kubebuilder:rbac:groups=telemetry.openstack.org,resources=metricstorages/finalizers,verbs=update;patch
//+kubebuilder:rbac:groups=monitoring.rhobs,resources=monitoringstacks,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=monitoring.rhobs,resources=servicemonitors,verbs=get;list;delete
//+kubebuilder:rbac:groups=monitoring.rhobs,resources=scrapeconfigs,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=monitoring.rhobs,resources=prometheusrules,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=monitoring.rhobs,resources=prometheuses,verbs=get;list;watch;update;patch;delete
//+kubebuilder:rbac:groups=monitoring.rhobs,resources=alertmanagers,verbs=get;list;watch;update;patch;delete
//+kubebuilder:rbac:groups=network.openstack.org,resources=ipsets,verbs=get;list;watch
//+kubebuilder:rbac:groups=rabbitmq.openstack.org,resources=rabbitmqs,verbs=get;list;watch
//+kubebuilder:rbac:groups=ovn.openstack.org,resources=ovnnorthds,verbs=get;list;watch
//+kubebuilder:rbac:groups=perses.dev,resources=persesdashboards;persesdatasources,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=core,resources=configmaps,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=core,resources=secrets,verbs=get;list;watch;create;update;patch
//+kubebuilder:rbac:groups=core,resources=serviceaccounts,verbs=get;list;watch;create;update;patch
//+kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=clusterrolebindings,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:urls=/ls-access,verbs=get
//+kubebuilder:rbac:groups=keystone.openstack.org,resources=keystoneapis,verbs=get;list;watch
//+kubebuilder:rbac:groups=keystone.openstack.org,resources=keystoneservices,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=keystone.openstack.org,resources=keystoneendpoints,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=discovery.k8s.io,resources=endpointslices,verbs=get;list;watch
//+kubebuilder:rbac:groups=k8s.cni.cncf.io,resources=network-attachment-definitions,verbs=get;list;watch

// Reconcile reconciles MetricStorage
func (r *MetricStorageReconciler) Reconcile(ctx context.Context, req ctrl.Request) (result ctrl.Result, _err error) {
	Log := r.GetLogger(ctx)

	// Fetch the MetricStorage instance
	instance := &telemetryv1.MetricStorage{}
	err := r.Get(ctx, req.NamespacedName, instance)
	if err != nil {
		if k8s_errors.IsNotFound(err) {
			// Request object not found, could have been deleted after reconcile request.
			// Owned objects are automatically garbage collected.
			// For additional cleanup logic use finalizers. Return and don't requeue.
			return ctrl.Result{}, nil
		}
		// Error reading the object - requeue the request.
		return ctrl.Result{}, err
	}

	helper, err := helper.NewHelper(
		instance,
		r.Client,
		r.Kclient,
		r.Scheme,
		Log,
	)
	if err != nil {
		return ctrl.Result{}, err
	}

	// initialize status if Conditions is nil, but do not reset if it already
	// exists
	isNewInstance := instance.Status.Conditions == nil
	if isNewInstance {
		instance.Status.Conditions = condition.Conditions{}
	}

	// Save a copy of the condtions so that we can restore the LastTransitionTime
	// when a condition's state doesn't change.
	savedConditions := instance.Status.Conditions.DeepCopy()

	// Always patch the instance status when exiting this function so we can
	// persist any changes.
	defer func() {
		// Don't update the status, if reconciler Panics
		if r := recover(); r != nil {
			Log.Info(fmt.Sprintf("panic during reconcile %v\n", r))
			panic(r)
		}
		condition.RestoreLastTransitionTimes(
			&instance.Status.Conditions, savedConditions)
		if instance.Status.Conditions.IsUnknown(condition.ReadyCondition) {
			instance.Status.Conditions.Set(
				instance.Status.Conditions.Mirror(condition.ReadyCondition))
		}
		err := helper.PatchInstance(ctx, instance)
		if err != nil {
			_err = err
			return
		}
	}()

	//
	// initialize status
	//
	cl := condition.CreateList(
		condition.UnknownCondition(condition.ReadyCondition, condition.InitReason, condition.ReadyInitMessage),
		condition.UnknownCondition(telemetryv1.MonitoringStackReadyCondition, condition.InitReason, telemetryv1.MonitoringStackReadyInitMessage),
		condition.UnknownCondition(telemetryv1.ScrapeConfigReadyCondition, condition.InitReason, telemetryv1.ScrapeConfigReadyInitMessage),
		condition.UnknownCondition(telemetryv1.DashboardPrometheusRuleReadyCondition, condition.InitReason, telemetryv1.DashboardPrometheusRuleReadyInitMessage),
		condition.UnknownCondition(telemetryv1.DashboardDatasourceReadyCondition, condition.InitReason, telemetryv1.DashboardDatasourceReadyInitMessage),
		condition.UnknownCondition(telemetryv1.DashboardDefinitionReadyCondition, condition.InitReason, telemetryv1.DashboardDefinitionReadyInitMessage),
		condition.UnknownCondition(telemetryv1.PrometheusReadyCondition, condition.InitReason, telemetryv1.PrometheusReadyInitMessage),
		condition.UnknownCondition(telemetryv1.AetosReadyCondition, condition.InitReason, telemetryv1.AetosReadyInitMessage),
		condition.UnknownCondition(telemetryv1.AetosKeystoneServiceReadyCondition, condition.InitReason, telemetryv1.AetosKeystoneServiceReadyInitMessage),
		condition.UnknownCondition(telemetryv1.AetosKeystoneEndpointReadyCondition, condition.InitReason, telemetryv1.AetosKeystoneEndpointReadyInitMessage),
		condition.UnknownCondition(condition.InputReadyCondition, condition.InitReason, condition.InputReadyInitMessage),
		condition.UnknownCondition(condition.TLSInputReadyCondition, condition.InitReason, condition.InputReadyInitMessage),
		condition.UnknownCondition(condition.NetworkAttachmentsReadyCondition, condition.InitReason, condition.NetworkAttachmentsReadyInitMessage),
	)

	instance.Status.Conditions.Init(&cl)
	instance.Status.ObservedGeneration = instance.Generation

	// If we're not deleting this and the service object doesn't have our finalizer, add it.
	if instance.DeletionTimestamp.IsZero() && controllerutil.AddFinalizer(instance, helper.GetFinalizer()) || isNewInstance {
		return ctrl.Result{}, nil
	}

	// Handle service delete
	if !instance.DeletionTimestamp.IsZero() {
		return r.reconcileDelete(ctx, instance, helper)
	}

	// Handle non-deleted clusters
	return r.reconcileNormal(ctx, instance, helper, savedConditions)
}

func (r *MetricStorageReconciler) reconcileDelete(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
) (ctrl.Result, error) {
	Log := r.GetLogger(ctx)
	Log.Info("Reconciling Service delete")

	if res, err := metricstorage.DeleteDashboardObjects(ctx, instance, helper); err != nil {
		return res, err
	}
	// The legacy ConfigMap-based dashboards live in another namespace and have
	// no owner references, so remove them here too in case the CR is deleted
	// before reconcileNormal ever cleaned them up after an upgrade.
	if res, err := metricstorage.CleanupLegacyDashboardConfigMaps(ctx, instance, helper); err != nil {
		return res, err
	}
	// The instance is going away, so forget that its cleanup ran: a
	// MetricStorage recreated with the same name starts from a clean slate.
	metricstorage.ForgetLegacyDashboardCleanup(instance)

	crbName := fmt.Sprintf("%s-%s", metricstorage.OpenStackLightspeedAccessCRName, instance.Namespace)
	crb := &rbacv1.ClusterRoleBinding{}
	err := r.Get(ctx, types.NamespacedName{Name: crbName}, crb)
	if err != nil {
		if !k8s_errors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
	} else {
		if err := r.Delete(ctx, crb); err != nil && !k8s_errors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
		Log.Info(fmt.Sprintf("Deleted OpenStack Lightspeed ClusterRoleBinding %s", crbName))
	}

	// Remove the finalizer from our KeystoneService CR
	keystoneService, err := keystonev1.GetKeystoneServiceWithName(ctx, helper, metricstorage.AetosServiceName, instance.Namespace)
	if err != nil && !k8s_errors.IsNotFound(err) {
		return ctrl.Result{}, err
	}
	if err == nil {
		if controllerutil.RemoveFinalizer(keystoneService, helper.GetFinalizer()) {
			err = r.Update(ctx, keystoneService)
			if err != nil && !k8s_errors.IsNotFound(err) {
				return ctrl.Result{}, err
			}
			util.LogForObject(helper, "Removed finalizer from aetos KeystoneService", instance)
		}
	}

	// Remove the finalizer from our KeystoneEndpoint CR
	keystoneEndpoint, err := keystonev1.GetKeystoneEndpointWithName(ctx, helper, metricstorage.AetosServiceName, instance.Namespace)
	if err != nil && !k8s_errors.IsNotFound(err) {
		return ctrl.Result{}, err
	}
	if err == nil {
		if controllerutil.RemoveFinalizer(keystoneEndpoint, helper.GetFinalizer()) {
			err = r.Update(ctx, keystoneEndpoint)
			if err != nil && !k8s_errors.IsNotFound(err) {
				return ctrl.Result{}, err
			}
			util.LogForObject(helper, "Removed finalizer from aetos KeystoneEndpoint", instance)
		}
	}

	// Remove AC consumer finalizer from both status-tracked and spec-tracked secrets.
	for _, secretName := range []string{
		instance.Status.ApplicationCredentialSecret,
		instance.Spec.Aetos.Auth.ApplicationCredentialSecret,
	} {
		if err := object.RemoveSecretConsumerFinalizer(ctx, helper, instance.Namespace,
			secretName, metricstorage.ACConsumerFinalizer); err != nil {
			return ctrl.Result{}, err
		}
	}
	// Release any finalizer stranded on secrets superseded during rotation.
	if err := object.PruneSecretConsumerFinalizers(
		ctx, helper, instance.Namespace, metricstorage.ACConsumerFinalizer,
	); err != nil {
		return ctrl.Result{}, err
	}

	// Service is deleted so remove the finalizer.
	controllerutil.RemoveFinalizer(instance, helper.GetFinalizer())
	Log.Info(fmt.Sprintf("Reconciled Service '%s' delete successfully", instance.Name))

	return ctrl.Result{}, nil
}

func (r *MetricStorageReconciler) reconcileInit(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	serviceLabels map[string]string,
) (ctrl.Result, error) {
	Log := r.GetLogger(ctx)
	Log.Info("Reconciling Service init")

	_, _, err := secret.GetSecret(ctx, helper, instance.Spec.Aetos.Secret, instance.Namespace)
	if err != nil {
		if k8s_errors.IsNotFound(err) {
			Log.Info(fmt.Sprintf("OpenStack secret %s not found", instance.Spec.Aetos.Secret))
			return ctrl.Result{RequeueAfter: time.Duration(10) * time.Second}, nil
		}
		return ctrl.Result{}, err
	}

	ksSvcSpec := keystonev1.KeystoneServiceSpec{
		ServiceType:        metricstorage.AetosServiceType,
		ServiceName:        metricstorage.AetosServiceName,
		ServiceDescription: "OpenStack Aetos Service",
		Enabled:            true,
		ServiceUser:        instance.Spec.Aetos.ServiceUser,
		Secret:             instance.Spec.Aetos.Secret,
		PasswordSelector:   instance.Spec.Aetos.PasswordSelectors.AetosService,
	}

	ksSvc := keystonev1.NewKeystoneService(ksSvcSpec, instance.Namespace, serviceLabels, time.Duration(10)*time.Second)
	ctrlResult, err := ksSvc.CreateOrPatch(ctx, helper)
	if err != nil {
		return ctrlResult, err
	}

	c := ksSvc.GetConditions().Mirror(telemetryv1.AetosKeystoneServiceReadyCondition)
	if c != nil {
		instance.Status.Conditions.Set(c)
	}

	if (ctrlResult != ctrl.Result{}) {
		return ctrlResult, nil
	}

	Log.Info("Reconciled Service init successfully")
	return ctrl.Result{}, nil
}

// TODO: call the function appropriately
//
//nolint:all
func (r *MetricStorageReconciler) reconcileUpdate(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
) (ctrl.Result, error) {
	Log := r.GetLogger(ctx)
	Log.Info("Reconciling Service update")

	err := r.deleteOldServiceMonitors(ctx, instance)
	if err != nil {
		return ctrl.Result{}, err
	}

	// Remove Kepler ScrapeConfig and dashboard left over from previous versions
	keplerScrapeConfig := &monv1alpha1.ScrapeConfig{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fmt.Sprintf("%s-kepler", telemetry.ServiceName),
			Namespace: instance.Namespace,
		},
	}
	if res, err := utils.EnsureDeleted(ctx, helper, keplerScrapeConfig); err != nil {
		return res, err
	}
	keplerDashboardCM := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "grafana-dashboard-openstack-kepler",
			Namespace: metricstorage.DashboardArtifactsNamespace,
		},
	}
	if res, err := utils.EnsureDeleted(ctx, helper, keplerDashboardCM); err != nil {
		return res, err
	}

	Log.Info(fmt.Sprintf("Reconciled Service '%s' update successfully", instance.Name))

	return ctrl.Result{}, nil
}

// Delete old ServiceMonitors
// ServiceMonitors were used when deploying with RHOSO 18 GA telemetry-operator.
//
//nolint:all
func (r *MetricStorageReconciler) deleteOldServiceMonitors(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
) error {
	monitorList := &monv1.ServiceMonitorList{}
	listOpts := []client.ListOption{
		client.InNamespace(instance.GetNamespace()),
	}
	err := r.Client.List(ctx, monitorList, listOpts...)
	if err != nil && !k8s_errors.IsNotFound(err) {
		return err
	}
	for _, monitor := range monitorList.Items {
		if object.CheckOwnerRefExist(instance.ObjectMeta.UID, monitor.ObjectMeta.OwnerReferences) {
			err = r.Client.Delete(ctx, monitor)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *MetricStorageReconciler) reconcileNormal(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	savedConditions condition.Conditions,
) (ctrl.Result, error) {
	Log := r.GetLogger(ctx)
	Log.Info(fmt.Sprintf("Reconciling Service '%s'", instance.Name))

	serviceLabels := map[string]string{
		common.AppSelector: "metricStorage",
	}

	eventHandler := handler.EnqueueRequestForOwner(
		r.Scheme,
		r.RESTMapper,
		&telemetryv1.MetricStorage{},
		handler.OnlyControllerOwner(),
	)

	// Upgrade safety: objects stored before the Aetos image field existed
	// will not have been re-admitted, so the webhook default was never applied.
	if instance.Spec.Aetos.Image == "" {
		instance.Spec.Aetos.Image = util.GetEnvVar("RELATED_IMAGE_AETOS_IMAGE_URL_DEFAULT", telemetryv1.AetosContainerImage)
	}

	// Aetos is mandatory: without an image we can't deploy it, so fail fast
	// before creating any keystone resources or the monitoring stack.
	if instance.Spec.Aetos.Image == "" {
		instance.Status.Conditions.MarkFalse(telemetryv1.AetosReadyCondition,
			condition.ErrorReason,
			condition.SeverityError,
			telemetryv1.AetosReadyImageMissingMessage)
		Log.Info("AetosImage is not set, skipping Aetos sidecar deployment")
		return ctrl.Result{}, nil
	}

	//
	// check for required OpenStack secret holding the password for the aetos service user
	//
	// Associate to PasswordSelectors.AetosService field a password validator to
	// ensure pwd invalid detected patterns are rejected.
	validateFields := map[string]secret.Validator{
		instance.Spec.Aetos.PasswordSelectors.AetosService: secret.PasswordValidator{},
	}

	_, ctrlResult, err := ensureSecret(
		ctx,
		types.NamespacedName{
			Namespace: instance.Namespace,
			Name:      instance.Spec.Aetos.Secret,
		},
		validateFields,
		helper.GetClient(),
		&instance.Status.Conditions,
		&map[string]env.Setter{},
		time.Duration(10)*time.Second,
	)
	if err != nil {
		return ctrlResult, err
	} else if (ctrlResult != ctrl.Result{}) {
		return ctrlResult, nil
	}
	instance.Status.Conditions.MarkTrue(condition.InputReadyCondition, condition.InputReadyMessage)
	// run check OpenStack secret - end

	ctrlResult, err = r.reconcileInit(ctx, instance, helper, serviceLabels)
	if err != nil {
		return ctrlResult, err
	} else if (ctrlResult != ctrl.Result{}) {
		return ctrlResult, nil
	}

	if instance.Spec.CustomMonitoringStack == nil && instance.Spec.MonitoringStack == nil {
		Log.Info("Both fields: \"customMonitoringStack\", \"monitoringStack\" aren't set. Setting at least one is required.")
		instance.Status.Conditions.MarkFalse(telemetryv1.MonitoringStackReadyCondition,
			condition.Reason("MonitoringStack isn't configured properly"),
			condition.SeverityError,
			telemetryv1.MonitoringStackReadyMisconfiguredMessage, "Either \"customMonitoringStack\" or \"monitoringStack\" must be set, but both are nil.")
		return ctrl.Result{}, nil
	}

	// Deploy monitoring stack

	err = utils.EnsureWatches(
		ctx, (*utils.ConditionalWatchingReconciler)(r),
		"monitoringstacks.monitoring.rhobs",
		&obov1.MonitoringStack{}, eventHandler, helper,
	)
	if err != nil {
		instance.Status.Conditions.MarkFalse(telemetryv1.MonitoringStackReadyCondition,
			condition.Reason("Can't own MonitoringStack resource. The Cluster Observability Operator probably isn't installed"),
			condition.SeverityError,
			telemetryv1.MonitoringStackUnableToOwnMessage, err)
		Log.Info("Can't own MonitoringStack resource. The Cluster Observability Operator probably isn't installed")
		return ctrl.Result{RequeueAfter: telemetryv1.PauseBetweenWatchAttempts}, nil
	}

	// Upgrade migration: if TLS was previously patched directly on the Prometheus CR
	// (old implementation), delete the CR so COO can recreate it with proper TLS
	// config from the MonitoringStack spec.
	if instance.Status.PrometheusTLSPatched { //nolint:staticcheck
		prometheus := monv1.Prometheus{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: instance.Namespace,
				Name:      instance.Name,
			},
		}
		err = r.Delete(context.Background(), &prometheus)
		if err != nil && !k8s_errors.IsNotFound(err) {
			instance.Status.Conditions.MarkFalse(telemetryv1.PrometheusReadyCondition,
				condition.Reason("Can't delete old Prometheus CR to migrate TLS to MonitoringStack API"),
				condition.SeverityError,
				telemetryv1.PrometheusUnableToRemoveTLSMessage, err)
			Log.Error(err, "Can't delete old Prometheus CR to migrate TLS configuration to MonitoringStack API")
			return ctrl.Result{}, err
		}
		instance.Status.PrometheusTLSPatched = false //nolint:staticcheck
	}

	monitoringStack := &obov1.MonitoringStack{
		ObjectMeta: metav1.ObjectMeta{
			Name:      instance.Name,
			Namespace: instance.Namespace,
		},
	}
	op, err := controllerutil.CreateOrPatch(ctx, r.Client, monitoringStack, func() error {
		if reflect.DeepEqual(instance.Spec.CustomMonitoringStack, &obov1.MonitoringStackSpec{}) || instance.Spec.CustomMonitoringStack == nil {
			Log.Info(fmt.Sprintf("Using MetricStorage exposed options for MonitoringStack %s definition", monitoringStack.Name))
			desiredMonitoringStack, err := metricstorage.MonitoringStack(instance, serviceLabels)
			if err != nil {
				return err
			}
			desiredMonitoringStack.Spec.DeepCopyInto(&monitoringStack.Spec)
		} else {
			Log.Info(fmt.Sprintf("Using CustomMonitoringStack for MonitoringStack %s definition", monitoringStack.Name))
			instance.Spec.CustomMonitoringStack.DeepCopyInto(&monitoringStack.Spec)
		}
		if instance.Spec.PrometheusTLS.Enabled() {
			if monitoringStack.Spec.PrometheusConfig == nil {
				monitoringStack.Spec.PrometheusConfig = &obov1.PrometheusConfig{}
			}
			monitoringStack.Spec.PrometheusConfig.WebTLSConfig = &obov1.WebTLSConfig{
				PrivateKey: obov1.SecretKeySelector{
					Name: *instance.Spec.PrometheusTLS.SecretName,
					Key:  tls.PrivateKey,
				},
				Certificate: obov1.SecretKeySelector{
					Name: *instance.Spec.PrometheusTLS.SecretName,
					Key:  tls.CertKey,
				},
				CertificateAuthority: obov1.SecretKeySelector{
					Name: instance.Spec.PrometheusTLS.CaBundleSecretName,
					Key:  tls.CABundleKey,
				},
			}
		} else if monitoringStack.Spec.PrometheusConfig != nil {
			monitoringStack.Spec.PrometheusConfig.WebTLSConfig = nil
		}
		if instance.Spec.AlertmanagerTLS.Enabled() {
			monitoringStack.Spec.AlertmanagerConfig.WebTLSConfig = &obov1.WebTLSConfig{
				PrivateKey: obov1.SecretKeySelector{
					Name: *instance.Spec.AlertmanagerTLS.SecretName,
					Key:  tls.PrivateKey,
				},
				Certificate: obov1.SecretKeySelector{
					Name: *instance.Spec.AlertmanagerTLS.SecretName,
					Key:  tls.CertKey,
				},
				// CertificateAuthority uses the cert secret itself (ca.crt key)
				// instead of the shared CA bundle because COO has an issue when
				// Prometheus and Alertmanager reference the same CA bundle secret
				// name. The exact CA value shouldn't matter, since Alertmanager
				// doesn't initiate outbound TLS connections at the moment.
				CertificateAuthority: obov1.SecretKeySelector{
					Name: *instance.Spec.AlertmanagerTLS.SecretName,
					Key:  "ca.crt",
				},
			}
		} else {
			monitoringStack.Spec.AlertmanagerConfig.WebTLSConfig = nil
		}
		monitoringStack.Labels = serviceLabels
		err := controllerutil.SetControllerReference(instance, monitoringStack, r.Scheme)
		return err
	})
	if err != nil {
		return ctrl.Result{}, err
	}
	if op != controllerutil.OperationResultNone {
		Log.Info(fmt.Sprintf("MonitoringStack %s successfully changed - operation: %s", monitoringStack.Name, string(op)))
	}

	// Create the PrometheusEndpoint secret that contains the details for Prometheus API endpoint
	if err := r.prometheusEndpointSecret(ctx, instance, helper, serviceLabels); err != nil {
		return ctrl.Result{}, err
	}

	instance.Status.Conditions.MarkTrue(telemetryv1.PrometheusReadyCondition, condition.ReadyMessage)

	// Patch Prometheus service to add route creation
	prometheusServicePatch := metricstorage.PrometheusService(instance)
	err = r.Patch(context.Background(), &prometheusServicePatch, client.Apply, client.FieldOwner("telemetry-operator"))
	if err != nil {
		Log.Error(err, "Can't patch Prometheus service resource")
		return ctrl.Result{}, err
	}

	// Patch Alertmanager service to add route creation
	if instance.Spec.MonitoringStack != nil && instance.Spec.MonitoringStack.AlertingEnabled {
		alertmanagerServicePatch := metricstorage.AlertmanagerService(instance)
		err = r.Patch(context.Background(), &alertmanagerServicePatch, client.Apply, client.FieldOwner("telemetry-operator"))
		if err != nil {
			Log.Error(err, "Can't patch Alertmanager service resource")
			return ctrl.Result{}, err
		}
	}

	// Server-Side Apply (SSA) patch Prometheus web.tlsConfig min/maxVersion TLS
	// when PrometheusTLS is enabled. COO owns cert/key via ForceOwnership, but never
	// sets these params, so they survive under FieldOwner "telemetry-operator".
	// Do not set Status.PrometheusTLSPatched - that flag triggers the migration delete path.
	prometheusWatchFn := func(_ context.Context, o client.Object) []reconcile.Request {
		name := client.ObjectKey{
			Namespace: o.GetNamespace(),
			Name:      o.GetName(),
		}
		return []reconcile.Request{{NamespacedName: name}}
	}
	err = utils.EnsureWatches(
		ctx, (*utils.ConditionalWatchingReconciler)(r),
		"prometheuses.monitoring.rhobs",
		&monv1.Prometheus{},
		handler.EnqueueRequestsFromMapFunc(prometheusWatchFn),
		helper,
	)
	if err != nil {
		instance.Status.Conditions.MarkFalse(telemetryv1.PrometheusReadyCondition,
			condition.Reason("Can't watch prometheus resource. The Cluster Observability Operator probably isn't installed"),
			condition.SeverityError,
			telemetryv1.PrometheusUnableToWatchMessage, err)
		Log.Info("Can't watch Prometheus resource. The Cluster Observability Operator probably isn't installed")
		return ctrl.Result{RequeueAfter: telemetryv1.PauseBetweenWatchAttempts}, nil
	}
	prometheusTLSMinVersionPatch := metricstorage.PrometheusTLSMinVersion(instance)
	err = r.Patch(context.Background(), &prometheusTLSMinVersionPatch, client.Apply, client.FieldOwner("telemetry-operator"))
	if err != nil {
		if k8s_errors.IsNotFound(err) {
			Log.Info("Prometheus CR not found yet, requeueing for TLS version patch")
			return ctrl.Result{RequeueAfter: telemetryv1.PauseBetweenWatchAttempts}, nil
		}
		Log.Error(err, "Can't patch Prometheus TLS min/maxVersion")
		return ctrl.Result{}, err
	}

	// Create Aetos K8s Services (internal + public) and collect their
	// endpoint URLs for Keystone registration. The public Service requests an
	// ingress/route so it is reachable from outside the cluster.
	aetosEndpoints := map[string]string{}
	for _, endpointType := range []service.Endpoint{service.EndpointInternal, service.EndpointPublic} {
		svcOverride := instance.Spec.Aetos.Override.Service[endpointType]
		if svcOverride.EmbeddedLabelsAnnotations == nil {
			svcOverride.EmbeddedLabelsAnnotations = &service.EmbeddedLabelsAnnotations{}
		}

		aetosSvc, err := metricstorage.AetosService(instance, endpointType, serviceLabels, svcOverride)
		if err != nil {
			return ctrl.Result{}, err
		}

		ctrlResult, err = aetosSvc.CreateOrPatch(ctx, helper)
		if err != nil {
			return ctrlResult, err
		} else if (ctrlResult != ctrl.Result{}) {
			return ctrlResult, nil
		}

		var aetosProto *service.Protocol
		if instance.Spec.Aetos.TLS.API.Enabled(endpointType) {
			aetosProto = ptr.To(service.ProtocolHTTPS)
		}
		aetosEndpoints[string(endpointType)], err = aetosSvc.GetAPIEndpoint(svcOverride.EndpointURL, aetosProto, "")
		if err != nil {
			return ctrl.Result{}, err
		}
	}

	// Create Keystone endpoint for Aetos
	ksEndpointSpec := keystonev1.KeystoneEndpointSpec{
		ServiceName: metricstorage.AetosServiceName,
		Endpoints:   aetosEndpoints,
	}
	ksEndptObj := keystonev1.NewKeystoneEndpoint(metricstorage.AetosServiceName, instance.Namespace, ksEndpointSpec, serviceLabels, time.Duration(10)*time.Second)
	ctrlResult, err = ksEndptObj.CreateOrPatch(ctx, helper)
	if err != nil {
		return ctrlResult, err
	}
	c := ksEndptObj.GetConditions().Mirror(telemetryv1.AetosKeystoneEndpointReadyCondition)
	if c != nil {
		instance.Status.Conditions.Set(c)
	}
	if (ctrlResult != ctrl.Result{}) {
		return ctrlResult, nil
	}

	// Early phase of the AC split pattern: add finalizer to the new AC secret
	if instance.Spec.Aetos.Auth.ApplicationCredentialSecret != "" {
		if err := object.ManageSecretConsumerFinalizer(ctx, helper, instance.Namespace,
			instance.Spec.Aetos.Auth.ApplicationCredentialSecret,
			metricstorage.ACConsumerFinalizer); err != nil {
			instance.Status.Conditions.Set(condition.FalseCondition(
				telemetryv1.AetosReadyCondition,
				condition.ErrorReason,
				condition.SeverityWarning,
				telemetryv1.AetosReadyErrorMessage,
				err.Error()))
			return ctrl.Result{}, err
		}
	}

	monitoringStackReady := true
	for _, c := range monitoringStack.Status.Conditions {
		if c.Status != "True" {
			instance.Status.Conditions.MarkFalse(telemetryv1.MonitoringStackReadyCondition,
				condition.Reason(c.Reason),
				condition.SeverityError,
				"%s", c.Message)
			monitoringStackReady = false
			break
		}
	}
	if len(monitoringStack.Status.Conditions) == 0 {
		monitoringStackReady = false
	}
	if monitoringStackReady {
		instance.Status.Conditions.MarkTrue(telemetryv1.MonitoringStackReadyCondition, condition.ReadyMessage)
	}

	// Deploy ScrapeConfigs
	if res, err := r.createScrapeConfigs(ctx, instance, eventHandler, helper, serviceLabels); err != nil {
		return res, err
	}

	// Remove the legacy ConfigMap-based dashboard artifacts created by earlier
	// versions of the operator in the openshift-config-managed namespace. This
	// is called regardless of DashboardsEnabled so upgrades converge either way;
	// it does the work once per instance and returns immediately after that.
	if res, err := metricstorage.CleanupLegacyDashboardConfigMaps(ctx, instance, helper); err != nil {
		return res, err
	}

	var dashboardsResult ctrl.Result
	if !instance.Spec.DashboardsEnabled {
		if res, err := metricstorage.DeleteDashboardObjects(ctx, instance, helper); err != nil {
			return res, err
		}
		instance.Status.Conditions.MarkTrue(telemetryv1.DashboardPrometheusRuleReadyCondition, telemetryv1.DashboardsNotEnabledMessage)
		instance.Status.Conditions.MarkTrue(telemetryv1.DashboardDatasourceReadyCondition, telemetryv1.DashboardsNotEnabledMessage)
		instance.Status.Conditions.MarkTrue(telemetryv1.DashboardDefinitionReadyCondition, telemetryv1.DashboardsNotEnabledMessage)
	} else {
		// Keep the result to honour any requeue requested by the dashboard
		// reconciliation once the rest of the MetricStorage is reconciled.
		dashboardsResult, err = r.createDashboardObjects(ctx, instance, helper, eventHandler, serviceLabels, savedConditions)
		if err != nil {
			return dashboardsResult, err
		}
	}
	//
	// TLS input validation
	//
	// Validate the CA cert secret if provided
	if instance.Spec.PrometheusTLS.CaBundleSecretName != "" {
		_, err := tls.ValidateCACertSecret(
			ctx,
			helper.GetClient(),
			types.NamespacedName{
				Name:      instance.Spec.PrometheusTLS.CaBundleSecretName,
				Namespace: instance.Namespace,
			},
		)
		if err != nil {
			if k8s_errors.IsNotFound(err) {
				// Since the CA cert secret should have been manually created by the user and provided in the spec,
				// we treat this as a warning because it means that the service will not be able to start.
				instance.Status.Conditions.Set(condition.FalseCondition(
					condition.TLSInputReadyCondition,
					condition.ErrorReason,
					condition.SeverityWarning,
					condition.TLSInputReadyWaitingMessage, instance.Spec.PrometheusTLS.CaBundleSecretName))
				return ctrl.Result{}, nil
			}
			instance.Status.Conditions.Set(condition.FalseCondition(
				condition.TLSInputReadyCondition,
				condition.ErrorReason,
				condition.SeverityWarning,
				condition.TLSInputErrorMessage,
				err.Error()))
			return ctrl.Result{}, err
		}
	}

	// Validate API service certs secrets
	if instance.Spec.PrometheusTLS.Enabled() {
		_, err := instance.Spec.PrometheusTLS.ValidateCertSecret(ctx, helper, instance.Namespace)
		if err != nil {
			if k8s_errors.IsNotFound(err) {
				// Since the TLS cert secret should have been automatically created by the encompassing OpenStackControlPlane,
				// we treat this as an info.
				instance.Status.Conditions.Set(condition.FalseCondition(
					condition.TLSInputReadyCondition,
					condition.RequestedReason,
					condition.SeverityInfo,
					condition.TLSInputReadyWaitingMessage, err.Error()))
				return ctrl.Result{}, nil
			}
			instance.Status.Conditions.Set(condition.FalseCondition(
				condition.TLSInputReadyCondition,
				condition.ErrorReason,
				condition.SeverityWarning,
				condition.TLSInputErrorMessage,
				err.Error()))
			return ctrl.Result{}, err
		}
		// Validate Prometheus client cert secret for mTLS if provided
		if instance.Spec.PrometheusClientCertSecret.Enabled() {
			_, err := instance.Spec.PrometheusClientCertSecret.ValidateCertSecret(ctx, helper, instance.Namespace)
			if err != nil {
				if k8s_errors.IsNotFound(err) {
					instance.Status.Conditions.Set(condition.FalseCondition(
						condition.TLSInputReadyCondition,
						condition.RequestedReason,
						condition.SeverityInfo,
						condition.TLSInputReadyWaitingMessage, err.Error()))
					return ctrl.Result{}, nil
				}
				instance.Status.Conditions.Set(condition.FalseCondition(
					condition.TLSInputReadyCondition,
					condition.ErrorReason,
					condition.SeverityWarning,
					condition.TLSInputErrorMessage,
					err.Error()))
				return ctrl.Result{}, err
			}
		}
	}

	// Validate the Alertmanager CA cert secret if provided
	if instance.Spec.AlertmanagerTLS.CaBundleSecretName != "" {
		_, err := tls.ValidateCACertSecret(
			ctx,
			helper.GetClient(),
			types.NamespacedName{
				Name:      instance.Spec.AlertmanagerTLS.CaBundleSecretName,
				Namespace: instance.Namespace,
			},
		)
		if err != nil {
			if k8s_errors.IsNotFound(err) {
				instance.Status.Conditions.Set(condition.FalseCondition(
					condition.TLSInputReadyCondition,
					condition.ErrorReason,
					condition.SeverityWarning,
					condition.TLSInputReadyWaitingMessage, instance.Spec.AlertmanagerTLS.CaBundleSecretName))
				return ctrl.Result{}, nil
			}
			instance.Status.Conditions.Set(condition.FalseCondition(
				condition.TLSInputReadyCondition,
				condition.ErrorReason,
				condition.SeverityWarning,
				condition.TLSInputErrorMessage,
				err.Error()))
			return ctrl.Result{}, err
		}
	}

	// Validate Alertmanager cert secret
	if instance.Spec.AlertmanagerTLS.Enabled() {
		_, err := instance.Spec.AlertmanagerTLS.ValidateCertSecret(ctx, helper, instance.Namespace)
		if err != nil {
			if k8s_errors.IsNotFound(err) {
				instance.Status.Conditions.Set(condition.FalseCondition(
					condition.TLSInputReadyCondition,
					condition.RequestedReason,
					condition.SeverityInfo,
					condition.TLSInputReadyWaitingMessage, err.Error()))
				return ctrl.Result{}, nil
			}
			instance.Status.Conditions.Set(condition.FalseCondition(
				condition.TLSInputReadyCondition,
				condition.ErrorReason,
				condition.SeverityWarning,
				condition.TLSInputErrorMessage,
				err.Error()))
			return ctrl.Result{}, err
		}
	}

	// Validate the Aetos CA cert secret and capture its content hash so we can
	// restart the sidecar when the bundle is rotated (subPath mounts do not
	// auto-refresh).
	var aetosCaBundleHash string
	if instance.Spec.Aetos.TLS.CaBundleSecretName != "" {
		hash, err := tls.ValidateCACertSecret(
			ctx,
			helper.GetClient(),
			types.NamespacedName{
				Name:      instance.Spec.Aetos.TLS.CaBundleSecretName,
				Namespace: instance.Namespace,
			},
		)
		if err != nil {
			if k8s_errors.IsNotFound(err) {
				instance.Status.Conditions.Set(condition.FalseCondition(
					condition.TLSInputReadyCondition,
					condition.ErrorReason,
					condition.SeverityWarning,
					condition.TLSInputReadyWaitingMessage, instance.Spec.Aetos.TLS.CaBundleSecretName))
				return ctrl.Result{}, nil
			}
			instance.Status.Conditions.Set(condition.FalseCondition(
				condition.TLSInputReadyCondition,
				condition.ErrorReason,
				condition.SeverityWarning,
				condition.TLSInputErrorMessage,
				err.Error()))
			return ctrl.Result{}, err
		}
		aetosCaBundleHash = hash
	}

	// Validate Aetos API service cert secrets (no-op when TLS is not configured)
	aetosCertsHash, err := instance.Spec.Aetos.TLS.API.ValidateCertSecrets(ctx, helper, instance.Namespace)
	if err != nil {
		if k8s_errors.IsNotFound(err) {
			// The TLS cert secrets should have been created by the encompassing
			// OpenStackControlPlane, so we treat their absence as an info.
			instance.Status.Conditions.Set(condition.FalseCondition(
				condition.TLSInputReadyCondition,
				condition.RequestedReason,
				condition.SeverityInfo,
				condition.TLSInputReadyWaitingMessage, err.Error()))
			return ctrl.Result{}, nil
		}
		instance.Status.Conditions.Set(condition.FalseCondition(
			condition.TLSInputReadyCondition,
			condition.ErrorReason,
			condition.SeverityWarning,
			condition.TLSInputErrorMessage,
			err.Error()))
		return ctrl.Result{}, err
	}

	// all cert input checks out so report InputReady
	instance.Status.Conditions.MarkTrue(condition.TLSInputReadyCondition, condition.InputReadyMessage)

	// Create the Aetos config secret and inject the Aetos sidecar into the
	// Prometheus CR. The Prometheus CR is created asynchronously by the Cluster
	// Observability Operator from the MonitoringStack, so it may not exist yet
	// during the first reconciles; wait for it instead of treating its absence
	// as an error. This also keeps the sidecar patch after TLS validation, so
	// its cert mounts reference secrets that are known to exist.
	prometheusCR := &monv1.Prometheus{}
	err = r.Get(ctx, types.NamespacedName{Name: instance.Name, Namespace: instance.Namespace}, prometheusCR)
	if err != nil {
		if k8s_errors.IsNotFound(err) {
			instance.Status.Conditions.Set(condition.FalseCondition(
				telemetryv1.AetosReadyCondition,
				condition.RequestedReason,
				condition.SeverityInfo,
				telemetryv1.AetosReadyInitMessage))
			Log.Info("Prometheus CR not created by the Cluster Observability Operator yet, waiting before injecting the Aetos sidecar")
			return ctrl.Result{RequeueAfter: time.Duration(10) * time.Second}, nil
		}
		return ctrl.Result{}, err
	}

	aetosConfigHash, err := r.createAetosConfigSecret(ctx, instance, helper, serviceLabels)
	if err != nil {
		instance.Status.Conditions.Set(condition.FalseCondition(
			telemetryv1.AetosReadyCondition,
			condition.ErrorReason,
			condition.SeverityWarning,
			telemetryv1.AetosReadyErrorMessage,
			err.Error()))
		return ctrl.Result{}, err
	}

	if aetosCaBundleHash != "" {
		aetosConfigHash = aetosConfigHash + aetosCaBundleHash
	}
	if aetosCertsHash != "" {
		aetosConfigHash = aetosConfigHash + aetosCertsHash
	}

	aetosPatch, err := metricstorage.PrometheusAetosSidecar(instance, aetosConfigHash)
	if err != nil {
		instance.Status.Conditions.Set(condition.FalseCondition(
			telemetryv1.AetosReadyCondition,
			condition.ErrorReason,
			condition.SeverityWarning,
			telemetryv1.AetosReadyErrorMessage,
			err.Error()))
		return ctrl.Result{}, err
	}
	err = r.Patch(ctx, &aetosPatch, client.Merge, client.FieldOwner("telemetry-operator"))
	if err != nil {
		instance.Status.Conditions.Set(condition.FalseCondition(
			telemetryv1.AetosReadyCondition,
			condition.ErrorReason,
			condition.SeverityWarning,
			telemetryv1.AetosReadyErrorMessage,
			err.Error()))
		Log.Error(err, "Can't patch Prometheus resource with Aetos sidecar")
		return ctrl.Result{}, err
	}
	// Wait until the Prometheus CR reports the current Aetos config as available.
	prometheusStatus := &monv1.Prometheus{}
	// re-fetch a new version of the Prometheus CR after it got updated above. If we don't do this,
	// we would be checking stale data in the prometheusAetosReady function called below.
	if err := r.Get(ctx, types.NamespacedName{Name: instance.Name, Namespace: instance.Namespace}, prometheusStatus); err != nil {
		return ctrl.Result{}, err
	}
	aetosRolloutReady := prometheusAetosReady(prometheusStatus, aetosConfigHash)
	if aetosRolloutReady {
		instance.Status.Conditions.MarkTrue(telemetryv1.AetosReadyCondition, condition.ReadyMessage)
	} else {
		instance.Status.Conditions.Set(condition.FalseCondition(
			telemetryv1.AetosReadyCondition,
			condition.RequestedReason,
			condition.SeverityInfo,
			telemetryv1.AetosReadyInitMessage))
		Log.Info("Waiting for Prometheus pods to roll out the current Aetos configuration")
	}

	//
	// NAD
	//

	// Get networks to attach to the Prometheus pod
	nadList := []networkv1.NetworkAttachmentDefinition{}

	for _, netAtt := range instance.Spec.NetworkAttachments {
		nad, err := nad.GetNADWithName(ctx, helper, netAtt, instance.Namespace)
		if err != nil {
			if k8s_errors.IsNotFound(err) {
				// Since the net-attach-def CR should have been manually created by the user and referenced in the spec,
				// we treat this as a warning because it means that the service will not be able to start.
				instance.Status.Conditions.Set(condition.FalseCondition(
					condition.NetworkAttachmentsReadyCondition,
					condition.ErrorReason,
					condition.SeverityWarning,
					condition.NetworkAttachmentsReadyWaitingMessage,
					netAtt))
				return ctrl.Result{RequeueAfter: time.Second * 10}, fmt.Errorf("%w: %s", telemetry.ErrNetworkAttachmentDefinitionNotFound, netAtt)
			}
			instance.Status.Conditions.Set(condition.FalseCondition(
				condition.NetworkAttachmentsReadyCondition,
				condition.ErrorReason,
				condition.SeverityWarning,
				condition.NetworkAttachmentsReadyErrorMessage,
				err.Error()))
			return ctrl.Result{}, err
		}
		if nad != nil {
			nadList = append(nadList, *nad)
		}
	}

	networkAnnotations, err := nad.EnsureNetworksAnnotation(nadList)
	if err != nil {
		err = fmt.Errorf("failed create network annotation from %s: %w", instance.Spec.NetworkAttachments, err)
		instance.Status.Conditions.MarkFalse(
			condition.NetworkAttachmentsReadyCondition,
			condition.ErrorReason,
			condition.SeverityWarning,
			condition.NetworkAttachmentsReadyErrorMessage,
			err)
		return ctrl.Result{}, err
	}

	// Set NAD annotation to the Prometheus pod
	if len(instance.Spec.NetworkAttachments) != 0 {
		prometheusNADPatch := metricstorage.PrometheusNAD(instance, networkAnnotations)
		err = r.Patch(context.Background(), &prometheusNADPatch, client.Merge, client.FieldOwner("telemetry-operator"))
		if err != nil {
			Log.Error(err, "Can't patch Prometheus resource")
			return ctrl.Result{}, err
		}
		instance.Status.NetworkAttachments = networkAnnotations
	} else if len(instance.Status.NetworkAttachments) != 0 {
		// Delete the prometheus CR, so it can be automatically restored without the NAD patch
		prometheus := monv1.Prometheus{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: instance.Namespace,
				Name:      instance.Name,
			},
		}
		err = r.Delete(context.Background(), &prometheus)
		if err != nil && !k8s_errors.IsNotFound(err) {
			instance.Status.Conditions.MarkFalse(telemetryv1.PrometheusReadyCondition,
				condition.Reason("Can't delete old Prometheus CR to remove NAD configuration"),
				condition.SeverityError,
				telemetryv1.PrometheusUnableToRemoveNADMessage, err)
			Log.Error(err, "Can't delete old Prometheus CR to remove NAD configuration")
			return ctrl.Result{}, err
		}
		instance.Status.NetworkAttachments = map[string]string{}
	}

	// when job passed, mark NetworkAttachmentsReadyCondition ready
	instance.Status.Conditions.MarkTrue(condition.NetworkAttachmentsReadyCondition, condition.NetworkAttachmentsReadyMessage)

	// Late phase of the AC split pattern: remove old AC secret finalizer
	// and update status only after all sub-conditions are true.
	acSecretName, err := object.FinalizeSecretRotation(
		ctx, helper, instance.Namespace,
		instance.Status.ApplicationCredentialSecret,
		instance.Spec.Aetos.Auth.ApplicationCredentialSecret,
		metricstorage.ACConsumerFinalizer,
		instance.Status.Conditions.AllSubConditionIsTrue(),
	)
	if err != nil {
		return ctrl.Result{}, err
	}
	instance.Status.ApplicationCredentialSecret = acSecretName

	if instance.Status.Conditions.AllSubConditionIsTrue() {
		if err := object.PruneSecretConsumerFinalizers(
			ctx, helper, instance.Namespace, metricstorage.ACConsumerFinalizer,
			instance.Status.ApplicationCredentialSecret,
			instance.Spec.Aetos.Auth.ApplicationCredentialSecret,
		); err != nil {
			return ctrl.Result{}, err
		}
	}

	if instance.Status.Conditions.AllSubConditionIsTrue() {
		instance.Status.Conditions.MarkTrue(
			condition.ReadyCondition, condition.ReadyMessage)
	}
	Log.Info("Reconciled Service successfully")
	return dashboardsResult, nil
}

// PrometheusEndpointSecret creates a Secret that contains the details for Prometheus API endpoint
func (r *MetricStorageReconciler) prometheusEndpointSecret(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	labels map[string]string,
) error {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fmt.Sprintf("%s-prometheus-endpoint", instance.Name),
			Namespace: instance.Namespace,
			Labels:    labels,
		},
	}

	secret.Data = map[string][]byte{
		metricstorage.PrometheusHost: fmt.Appendf(nil, "%s-prometheus.%s.svc", telemetryv1.DefaultServiceName, instance.Namespace),
		metricstorage.PrometheusPort: []byte(strconv.Itoa(telemetryv1.DefaultPrometheusPort)),
	}

	if _, err := controllerutil.CreateOrUpdate(context.TODO(), helper.GetClient(), secret, func() error {
		secret.Type = corev1.SecretTypeOpaque

		err := controllerutil.SetControllerReference(instance, secret, helper.GetScheme())
		if err != nil {
			return err
		}

		return nil
	}); err != nil {
		return err
	}

	if instance.Spec.PrometheusTLS.Enabled() {
		tlsSecret := &corev1.Secret{
			Data: map[string][]byte{
				metricstorage.PrometheusCaCertSecret: []byte(*instance.Spec.PrometheusTLS.SecretName),
				metricstorage.PrometheusCaCertKey:    []byte(tls.CAKey),
			},
		}

		patch, err := json.Marshal(tlsSecret)
		if err != nil {
			return err
		}

		if err := r.Patch(ctx, secret, client.RawPatch(types.StrategicMergePatchType, patch)); err != nil {
			return err
		}
	}

	return nil
}

// createAetosConfigSecret creates a Secret with the rendered Aetos config templates
func (r *MetricStorageReconciler) createAetosConfigSecret(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	h *helper.Helper,
	labels map[string]string,
) (string, error) {
	keystoneAPI, err := keystonev1.GetKeystoneAPI(ctx, h, instance.Namespace, map[string]string{})
	if err != nil {
		return "", err
	}
	keystoneInternalURL, err := keystoneAPI.GetEndpoint(endpoint.EndpointInternal)
	if err != nil {
		return "", err
	}

	ospSecret, _, err := secret.GetSecret(ctx, h, instance.Spec.Aetos.Secret, instance.Namespace)
	if err != nil {
		return "", err
	}

	templateParameters := map[string]any{
		"KeystoneInternalURL": keystoneInternalURL,
		"PrometheusTLS":       instance.Spec.PrometheusTLS.Enabled(),
		"ServiceUser":         instance.Spec.Aetos.ServiceUser,
		"ServicePassword":     string(ospSecret.Data[instance.Spec.Aetos.PasswordSelectors.AetosService]),
		"AetosPort":           metricstorage.AetosPort,
	}

	// Per-endpoint httpd vhost config. Both the internal and public Services
	// target the single Aetos httpd listener, so each endpoint gets its own
	// vhost (selected via SNI) with its own cert when TLS is enabled.
	httpdVhostConfig := map[string]any{}
	for _, endpt := range []service.Endpoint{service.EndpointInternal, service.EndpointPublic} {
		defaultName := fmt.Sprintf("%s-%s.%s.svc", metricstorage.AetosServiceName, endpt.String(), instance.Namespace)
		serverName, serverAliases, err := service.GetVHostServerName(instance.Spec.Aetos.Override.Service[endpt], defaultName)
		if err != nil {
			return "", err
		}
		endptConfig := map[string]any{
			"ServerName":    serverName,
			"ServerAliases": serverAliases,
			// set TLS to false as the default. It's overwritten a few lines below if TLS is supposed to be enabled.
			"TLS": false,
		}
		if instance.Spec.Aetos.TLS.API.Enabled(endpt) {
			endptConfig["TLS"] = true
			endptConfig["SSLCertificateFile"] = fmt.Sprintf("/etc/pki/tls/certs/%s.crt", endpt.String())
			endptConfig["SSLCertificateKeyFile"] = fmt.Sprintf("/etc/pki/tls/private/%s.key", endpt.String())
		}
		httpdVhostConfig[endpt.String()] = endptConfig
	}
	templateParameters["VHosts"] = httpdVhostConfig

	if instance.Spec.Aetos.Auth.ApplicationCredentialSecret != "" {
		acSecretObj, _, err := secret.GetSecret(ctx, h, instance.Spec.Aetos.Auth.ApplicationCredentialSecret, instance.Namespace)
		if err != nil {
			if k8s_errors.IsNotFound(err) {
				return "", fmt.Errorf("%w: %s", ErrACSecretNotFound, instance.Spec.Aetos.Auth.ApplicationCredentialSecret)
			}
			return "", err
		}
		acID, okID := acSecretObj.Data[keystonev1.ACIDSecretKey]
		acSecretData, okSecret := acSecretObj.Data[keystonev1.ACSecretSecretKey]
		if !okID || len(acID) == 0 || !okSecret || len(acSecretData) == 0 {
			return "", fmt.Errorf("%w: %s", ErrACSecretMissingKeys, instance.Spec.Aetos.Auth.ApplicationCredentialSecret)
		}
		templateParameters["ACID"] = string(acID)
		templateParameters["ACSecret"] = string(acSecretData)
	}

	cms := []util.Template{
		{
			Name:            metricstorage.AetosConfigSecret,
			Namespace:       instance.Namespace,
			Type:            util.TemplateTypeConfig,
			InstanceType:    "metricstorage",
			ConfigOptions:   templateParameters,
			Labels:          labels,
			CommonTemplates: []string{"ssl.conf"},
		},
	}

	envVars := make(map[string]env.Setter)
	err = secret.EnsureSecrets(ctx, h, instance, cms, &envVars)
	if err != nil {
		return "", err
	}

	// EnsureSecrets keys the returned setters by the template (secret) name, so
	// look up our config secret's hash directly instead of relying on map
	// iteration order.
	configHash := ""
	if setter, ok := envVars[metricstorage.AetosConfigSecret]; ok {
		var envVar corev1.EnvVar
		setter(&envVar)
		configHash = envVar.Value
	}

	return configHash, nil
}

func (r *MetricStorageReconciler) createServiceScrapeConfig(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	log logr.Logger,
	description string,
	serviceName string,
	desiredScrapeConfig *monv1alpha1.ScrapeConfig,
) error {
	scrapeConfig := &monv1alpha1.ScrapeConfig{
		ObjectMeta: metav1.ObjectMeta{
			Name:      serviceName,
			Namespace: instance.Namespace,
		},
	}
	op, err := controllerutil.CreateOrPatch(ctx, r.Client, scrapeConfig, func() error {
		desiredScrapeConfig.Spec.DeepCopyInto(&scrapeConfig.Spec)
		scrapeConfig.Labels = desiredScrapeConfig.Labels
		err := controllerutil.SetControllerReference(instance, scrapeConfig, r.Scheme)
		return err
	})

	if err == nil && op != controllerutil.OperationResultNone {
		log.Info(fmt.Sprintf("%s ScrapeConfig %s successfully changed - operation: %s", description, scrapeConfig.GetName(), string(op)))
	}
	return err
}

func (r *MetricStorageReconciler) createScrapeConfigs(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	eventHandler handler.EventHandler,
	helper *helper.Helper,
	serviceLabels map[string]string,
) (ctrl.Result, error) {
	Log := r.GetLogger(ctx)
	err := utils.EnsureWatches(
		ctx, (*utils.ConditionalWatchingReconciler)(r),
		"scrapeconfigs.monitoring.rhobs",
		&monv1alpha1.ScrapeConfig{}, eventHandler, helper,
	)
	if err != nil {
		instance.Status.Conditions.MarkFalse(telemetryv1.ScrapeConfigReadyCondition,
			condition.Reason("Can't own ScrapeConfig resource. The Cluster Observability Operator probably isn't installed"),
			condition.SeverityError,
			telemetryv1.ScrapeConfigUnableToOwnMessage, err)
		Log.Info("Can't own ScrapeConfig resource. The Cluster Observability Operator probably isn't installed")
		return ctrl.Result{RequeueAfter: telemetryv1.PauseBetweenWatchAttempts}, nil
	}

	// ScrapeConfig for ceilometer monitoring
	ceilometerRoute := fmt.Sprintf("%s-internal.%s.svc", ceilometer.ServiceName, instance.Namespace)
	ceilometerTarget := []string{net.JoinHostPort(ceilometerRoute, strconv.Itoa(ceilometer.CeilometerPrometheusPort))}
	ceilometerCfgName := fmt.Sprintf("%s-ceilometer", telemetry.ServiceName)
	desiredScrapeConfig := metricstorage.ScrapeConfig(
		instance,
		serviceLabels,
		ceilometerTarget,
		instance.Spec.PrometheusTLS.Enabled(),
	)
	err = r.createServiceScrapeConfig(ctx, instance, Log, "Ceilometer",
		ceilometerCfgName, desiredScrapeConfig)
	if err != nil {
		return ctrl.Result{}, err
	}

	// ScrapeConfig for kube-state-metrics
	ksmRoute := fmt.Sprintf("%s.%s.svc", availability.KSMServiceName, instance.Namespace)
	ksmTarget := []string{net.JoinHostPort(ksmRoute, strconv.Itoa(availability.KSMMetricsPort))}
	ksmCfgName := fmt.Sprintf("%s-ksm", telemetry.ServiceName)
	desiredScrapeConfig = metricstorage.ScrapeConfig(
		instance,
		serviceLabels,
		ksmTarget,
		instance.Spec.PrometheusTLS.Enabled(),
	)
	err = r.createServiceScrapeConfig(ctx, instance, Log, "kube-state-metrics",
		ksmCfgName, desiredScrapeConfig)
	if err != nil {
		return ctrl.Result{}, err
	}

	// ScrapeConfigs for RabbitMQ monitoring
	rabbitList := &rabbitmqv1.RabbitMqList{}
	listOpts := []client.ListOption{
		client.InNamespace(instance.GetNamespace()),
	}
	err = r.List(ctx, rabbitList, listOpts...)
	if err != nil && !k8s_errors.IsNotFound(err) {
		return ctrl.Result{}, err
	}
	for _, rabbit := range rabbitList.Items {
		desiredScrapeConfig, err = metricstorage.ScrapeConfigRabbitMQ(
			ctx,
			instance,
			serviceLabels,
			helper,
			rabbit,
			instance.Spec.PrometheusTLS.Enabled(),
		)
		if err != nil {
			Log.Info(fmt.Sprintf("Cannot build rabbitMQ scrape config. Scrape configs not created. Error: %s", err))
			return ctrl.Result{}, err
		}
		rabbitCfgName := fmt.Sprintf("%s-%s", telemetry.ServiceName, rabbit.Name)
		err = r.createServiceScrapeConfig(ctx, instance, Log, "RabbitMQ",
			rabbitCfgName, desiredScrapeConfig)
		if err != nil {
			return ctrl.Result{}, err
		}
	}

	// mysqld exporter
	ceilometerNamespacedName := types.NamespacedName{
		Name:      ceilometer.ServiceName,
		Namespace: instance.Namespace,
	}
	ceilometerInstance := &telemetryv1.Ceilometer{}

	err = r.Get(ctx, ceilometerNamespacedName, ceilometerInstance)
	if err != nil && !k8s_errors.IsNotFound(err) {
		Log.Info(fmt.Sprintf("Cannot get ceilometer. Scrape configs not created. Error: %s", err))
	}

	mysqldExporterCfgName := fmt.Sprintf("%s-mysqld-exporter", telemetry.ServiceName)

	if !k8s_errors.IsNotFound(err) && len(ceilometerInstance.Status.MysqldExporterExportedGaleras) > 0 {
		exportedGaleras := ceilometerInstance.Status.MysqldExporterExportedGaleras
		desiredScrapeConfig, err = metricstorage.ScrapeConfigMysqldExporter(
			ctx,
			instance,
			serviceLabels,
			helper,
			exportedGaleras,
			ceilometerInstance.Spec.MysqldExporterTLS.Enabled(),
		)
		if err != nil {
			return ctrl.Result{}, err
		}
		err = r.createServiceScrapeConfig(ctx, instance, Log, "mysqld_exporter", mysqldExporterCfgName, desiredScrapeConfig)
		if err != nil {
			return ctrl.Result{}, err
		}
	} else {
		mysqldExporterScrapeConfig := &monv1alpha1.ScrapeConfig{
			ObjectMeta: metav1.ObjectMeta{
				Name:      mysqldExporterCfgName,
				Namespace: instance.Namespace,
			},
		}
		if res, err := utils.EnsureDeleted(ctx, helper, mysqldExporterScrapeConfig); err != nil {
			return res, err
		}
	}

	// compute nodes' exporters
	err = r.createComputeScrapeConfig(ctx, instance, helper, telemetry.ServiceName, "node-exporter", telemetryv1.DefaultNodeExporterPort, serviceLabels)
	if err != nil {
		return ctrl.Result{}, err
	}
	// openstack network' exporters
	err = r.createComputeScrapeConfig(ctx, instance, helper, telemetry.ServiceName, "openstack-network-exporter", telemetryv1.DefaultOpenStackNetworkExporterPort, serviceLabels)
	if err != nil {
		return ctrl.Result{}, err
	}
	// openstack Ceilometer Compute's prom exporters
	err = r.createComputeScrapeConfig(ctx, instance, helper, telemetry.ServiceName, "ceilometer-compute-prom-exporter", telemetryv1.DefaultCeilometerComputePromExporterPort, serviceLabels)
	if err != nil {
		return ctrl.Result{}, err
	}
	// openstack Ceilometer IPMI's prom exporters
	err = r.createComputeScrapeConfig(ctx, instance, helper, telemetry.ServiceName, "ceilometer-ipmi-prom-exporter", telemetryv1.DefaultCeilometerIpmiPromExporterPort, serviceLabels)
	if err != nil {
		return ctrl.Result{}, err
	}

	err = r.createComputeScrapeConfig(ctx, instance, helper, telemetry.ServiceName, "podman-exporter", telemetryv1.DefaultPodmanExporterPort, serviceLabels)
	if err != nil {
		return ctrl.Result{}, err
	}
	// ScrapeConfig for OVN Northd metrics
	err = r.createOVNNorthdScrapeConfig(ctx, instance, helper, serviceLabels)
	if err != nil {
		return ctrl.Result{}, err
	}

	// ScrapeConfig for OVN Controller metrics
	err = r.createOVNControllerScrapeConfig(ctx, instance, helper, serviceLabels)
	if err != nil {
		return ctrl.Result{}, err
	}

	// ScrapeConfig for OVS DB Server NB metrics
	err = r.createOVSDBServerNBScrapeConfig(ctx, instance, helper, serviceLabels)
	if err != nil {
		return ctrl.Result{}, err
	}

	// ScrapeConfig for OVS DB Server SB metrics
	err = r.createOVSDBServerSBScrapeConfig(ctx, instance, helper, serviceLabels)
	if err != nil {
		return ctrl.Result{}, err
	}

	err = r.createOpenStackLightspeedScrapeConfig(ctx, instance, helper, serviceLabels)
	if err != nil {
		return ctrl.Result{}, err
	}

	// ScrapeConfig for InstanceHA metrics
	err = r.createInstanceHAScrapeConfig(ctx, instance, helper, serviceLabels)
	if err != nil {
		return ctrl.Result{}, err
	}

	instance.Status.Conditions.MarkTrue(telemetryv1.ScrapeConfigReadyCondition, condition.ReadyMessage)
	return ctrl.Result{}, nil
}

func getExporterTargets(nodes []ConnectionInfo, port int) ([]metricstorage.LabeledTarget, []metricstorage.LabeledTarget) {
	tls := []metricstorage.LabeledTarget{}
	nonTLS := []metricstorage.LabeledTarget{}
	for _, node := range nodes {
		target := metricstorage.LabeledTarget{
			IP:   net.JoinHostPort(node.IP, strconv.Itoa(port)),
			FQDN: node.FQDN,
		}
		if node.TLS {
			tls = append(tls, target)
		} else {
			nonTLS = append(nonTLS, target)
		}
	}
	return tls, nonTLS
}

func (r *MetricStorageReconciler) createComputeScrapeConfig(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	serviceName string,
	exporterName string,
	exporterPort int,
	serviceLabels map[string]string,
) error {
	Log := r.GetLogger(ctx)

	connectionInfo, err := getComputeNodesConnectionInfo(instance, helper, serviceName)
	if err != nil {
		Log.Info(fmt.Sprintf("Cannot get compute node connection info. Scrape configs not created. Error: %s", err))
	}
	targetsTLS, targetsNonTLS := getExporterTargets(connectionInfo, exporterPort)

	fullServiceName := fmt.Sprintf("%s-%s", telemetry.ServiceName, exporterName)
	desiredScrapeConfig := metricstorage.ScrapeConfig(
		instance,
		serviceLabels,
		targetsNonTLS,
		false,
	)
	err = r.createServiceScrapeConfig(ctx, instance, Log, exporterName, fullServiceName, desiredScrapeConfig)
	if err != nil {
		return err
	}

	fullServiceNameTLS := fmt.Sprintf("%s-%s-tls", telemetry.ServiceName, exporterName)
	desiredScrapeConfigTLS := metricstorage.ScrapeConfig(
		instance,
		serviceLabels,
		targetsTLS,
		true,
	)
	err = r.createServiceScrapeConfig(ctx, instance, Log, exporterName, fullServiceNameTLS, desiredScrapeConfigTLS)
	if err != nil {
		return err
	}

	return nil
}

func (r *MetricStorageReconciler) createServiceScrapeConfigFromLabelSelector(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	serviceLabels map[string]string,
	targetNamespace string,
	labelSelector map[string]string,
	portName string,
	scrapeConfigName string,
	description string,
	scrapeConfigBuilder func(*telemetryv1.MetricStorage, map[string]string, []string) *monv1alpha1.ScrapeConfig,
) error {
	Log := r.GetLogger(ctx)

	// Discover metrics services using label selectors
	serviceList := &corev1.ServiceList{}
	listOpts := []client.ListOption{
		client.InNamespace(targetNamespace),
		client.MatchingLabels(labelSelector),
	}
	err := helper.GetClient().List(ctx, serviceList, listOpts...)
	if err != nil {
		Log.Info(fmt.Sprintf("Cannot get %s metrics services. Scrape configs not created. Error: %s", description, err))
		return nil
	}

	if len(serviceList.Items) == 0 {
		Log.Info(fmt.Sprintf("No %s metrics services found", description))
		return nil
	}

	// Create targets from discovered services
	var targets []string
	for _, svc := range serviceList.Items {
		// Find the specified port
		for _, port := range svc.Spec.Ports {
			if port.Name == portName {
				serviceRoute := fmt.Sprintf("%s.%s.svc", svc.Name, svc.Namespace)
				target := net.JoinHostPort(serviceRoute, strconv.Itoa(int(port.Port)))
				targets = append(targets, target)
				Log.Info(fmt.Sprintf("Found %s metrics service: %s", description, target))
				break
			}
		}
	}

	if len(targets) == 0 {
		Log.Info(fmt.Sprintf("No valid %s metrics targets found", description))
		return nil
	}

	var desiredScrapeConfig *monv1alpha1.ScrapeConfig
	if scrapeConfigBuilder != nil {
		desiredScrapeConfig = scrapeConfigBuilder(instance, serviceLabels, targets)
	} else {
		desiredScrapeConfig = metricstorage.ScrapeConfig(
			instance,
			serviceLabels,
			targets,
			instance.Spec.PrometheusTLS.Enabled(),
		)
	}
	return r.createServiceScrapeConfig(ctx, instance, Log, description,
		scrapeConfigName, desiredScrapeConfig)
}

// createOVNNorthdScrapeConfig creates a scrape configuration for OVN Northd metrics
// This function discovers OVN Northd metrics services using label selectors
func (r *MetricStorageReconciler) createOVNNorthdScrapeConfig(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	serviceLabels map[string]string,
) error {
	labelSelector := map[string]string{
		"metrics": "enabled",
		"service": "ovn-northd",
	}
	ovnNorthdCfgName := fmt.Sprintf("%s-ovn-northd", telemetry.ServiceName)
	return r.createServiceScrapeConfigFromLabelSelector(
		ctx, instance, helper, serviceLabels, instance.Namespace,
		labelSelector, "metrics", ovnNorthdCfgName, "OVN Northd", nil,
	)
}

// createOVNControllerScrapeConfig creates a scrape configuration for OVN Controller metrics
// This function discovers OVN Controller metrics services using label selectors
func (r *MetricStorageReconciler) createOVNControllerScrapeConfig(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	serviceLabels map[string]string,
) error {
	labelSelector := map[string]string{
		"metrics": "enabled",
		"service": "ovn-controller-metrics",
	}
	ovnControllerCfgName := fmt.Sprintf("%s-ovn-controller", telemetry.ServiceName)
	return r.createServiceScrapeConfigFromLabelSelector(
		ctx, instance, helper, serviceLabels, instance.Namespace,
		labelSelector, "metrics", ovnControllerCfgName, "OVN Controller", nil,
	)
}

// createOVSDBServerNBScrapeConfig creates a scrape configuration for OVS DB Server NB metrics
// This function discovers OVS DB Server NB metrics services using label selectors
func (r *MetricStorageReconciler) createOVSDBServerNBScrapeConfig(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	serviceLabels map[string]string,
) error {
	labelSelector := map[string]string{
		"metrics": "enabled",
		"service": "ovsdbserver-nb",
	}
	ovsdbServerNBCfgName := fmt.Sprintf("%s-ovsdbserver-nb", telemetry.ServiceName)
	return r.createServiceScrapeConfigFromLabelSelector(
		ctx, instance, helper, serviceLabels, instance.Namespace,
		labelSelector, "metrics", ovsdbServerNBCfgName, "OVS DB server NB", nil,
	)
}

// openStackLightspeedServiceLabels select the OpenStack Lightspeed metrics
// services, whose presence in the OpenStackLightspeedNamespace indicates that
// OpenStack Lightspeed is deployed.
var openStackLightspeedServiceLabels = map[string]string{
	"metrics": "enabled",
	"service": "lightspeed-app-server",
}

// openStackLightspeedMetricsPortName is the name of the OpenStack Lightspeed
// metrics services port scraped by Prometheus.
const openStackLightspeedMetricsPortName = "https"

// listOpenStackLightspeedServices returns the OpenStack Lightspeed metrics
// services in the namespace configured in the MetricStorage.
func listOpenStackLightspeedServices(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
) (*corev1.ServiceList, error) {
	serviceList := &corev1.ServiceList{}
	listOpts := []client.ListOption{
		client.InNamespace(instance.Spec.OpenStackLightspeedNamespace),
		client.MatchingLabels(openStackLightspeedServiceLabels),
	}
	if err := helper.GetClient().List(ctx, serviceList, listOpts...); err != nil {
		return nil, err
	}
	return serviceList, nil
}

// hasServicePort returns whether any of the services exposes a port with the
// given name.
func hasServicePort(services []corev1.Service, portName string) bool {
	for _, svc := range services {
		for _, port := range svc.Spec.Ports {
			if port.Name == portName {
				return true
			}
		}
	}
	return false
}

// createOpenStackLightspeedScrapeConfig creates a scrape configuration for OpenStack Lightspeed metrics.
// It creates a ConfigMap with the service.beta.openshift.io/inject-cabundle annotation so that the
// OpenShift service CA operator populates it with the CA cert used by the Lightspeed serving cert,
// a ServiceAccount and a bound token Secret for bearer-token authentication, and then creates a
// ScrapeConfig that references both for TLS verification and authorization.
func (r *MetricStorageReconciler) createOpenStackLightspeedScrapeConfig(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	serviceLabels map[string]string,
) error {
	Log := r.GetLogger(ctx)

	serviceList, err := listOpenStackLightspeedServices(ctx, instance, helper)
	if err != nil {
		Log.Info(fmt.Sprintf("Cannot get OpenStack Lightspeed metrics services. Scrape configs not created. Error: %s", err))
		return nil
	}
	if len(serviceList.Items) == 0 {
		Log.Info("No OpenStack Lightspeed metrics services found")
		return nil
	}

	caConfigMap := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      metricstorage.OpenStackLightspeedCABundleConfigMapName,
			Namespace: instance.Namespace,
		},
	}
	op, err := controllerutil.CreateOrPatch(ctx, r.Client, caConfigMap, func() error {
		if caConfigMap.Annotations == nil {
			caConfigMap.Annotations = map[string]string{}
		}
		caConfigMap.Annotations["service.beta.openshift.io/inject-cabundle"] = "true"
		return controllerutil.SetControllerReference(instance, caConfigMap, r.Scheme)
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		Log.Info(fmt.Sprintf("OpenStack Lightspeed CA bundle ConfigMap %s successfully changed - operation: %s", caConfigMap.Name, string(op)))
	}

	sa := &corev1.ServiceAccount{
		ObjectMeta: metav1.ObjectMeta{
			Name:      metricstorage.OpenStackLightspeedSAName,
			Namespace: instance.Namespace,
		},
	}
	op, err = controllerutil.CreateOrPatch(ctx, r.Client, sa, func() error {
		return controllerutil.SetControllerReference(instance, sa, r.Scheme)
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		Log.Info(fmt.Sprintf("OpenStack Lightspeed metrics ServiceAccount %s successfully changed - operation: %s", sa.Name, string(op)))
	}

	tokenSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      metricstorage.OpenStackLightspeedTokenSecretName,
			Namespace: instance.Namespace,
		},
	}
	op, err = controllerutil.CreateOrPatch(ctx, r.Client, tokenSecret, func() error {
		tokenSecret.Type = corev1.SecretTypeServiceAccountToken
		if tokenSecret.Annotations == nil {
			tokenSecret.Annotations = map[string]string{}
		}
		tokenSecret.Annotations["kubernetes.io/service-account.name"] = metricstorage.OpenStackLightspeedSAName
		return controllerutil.SetControllerReference(instance, tokenSecret, r.Scheme)
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		Log.Info(fmt.Sprintf("OpenStack Lightspeed metrics token Secret %s successfully changed - operation: %s", tokenSecret.Name, string(op)))
	}

	crbName := fmt.Sprintf("%s-%s", metricstorage.OpenStackLightspeedAccessCRName, instance.Namespace)
	crb := &rbacv1.ClusterRoleBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name: crbName,
		},
	}
	op, err = controllerutil.CreateOrPatch(ctx, r.Client, crb, func() error {
		crb.RoleRef = rbacv1.RoleRef{
			APIGroup: "rbac.authorization.k8s.io",
			Kind:     "ClusterRole",
			Name:     metricstorage.OpenStackLightspeedAccessCRName,
		}
		crb.Subjects = []rbacv1.Subject{
			{
				Kind:      "ServiceAccount",
				Name:      metricstorage.OpenStackLightspeedSAName,
				Namespace: instance.Namespace,
			},
		}
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		Log.Info(fmt.Sprintf("OpenStack Lightspeed metrics ClusterRoleBinding %s successfully changed - operation: %s", crb.Name, string(op)))
	}

	openStackLightspeedCfgName := fmt.Sprintf("%s-openstack-lightspeed", telemetry.ServiceName)
	return r.createServiceScrapeConfigFromLabelSelector(
		ctx, instance, helper, serviceLabels, instance.Spec.OpenStackLightspeedNamespace,
		openStackLightspeedServiceLabels, openStackLightspeedMetricsPortName, openStackLightspeedCfgName, "OpenStack Lightspeed",
		metricstorage.ScrapeConfigOpenStackLightspeed,
	)
}

// createOVSDBServerSBScrapeConfig creates a scrape configuration for OVS DB Server SB metrics
// This function discovers OVS DB Server SB metrics services using label selectors
func (r *MetricStorageReconciler) createOVSDBServerSBScrapeConfig(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	serviceLabels map[string]string,
) error {
	labelSelector := map[string]string{
		"metrics": "enabled",
		"service": "ovsdbserver-sb",
	}
	ovsdbServerSBCfgName := fmt.Sprintf("%s-ovsdbserver-sb", telemetry.ServiceName)
	return r.createServiceScrapeConfigFromLabelSelector(
		ctx, instance, helper, serviceLabels, instance.Namespace,
		labelSelector, "metrics", ovsdbServerSBCfgName, "OVS DB server SB", nil,
	)
}

// createInstanceHAScrapeConfig creates a scrape configuration for InstanceHA metrics
// This function discovers InstanceHA metrics services using label selectors
func (r *MetricStorageReconciler) createInstanceHAScrapeConfig(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	serviceLabels map[string]string,
) error {
	labelSelector := map[string]string{
		"metrics": "enabled",
		"service": "instanceha",
	}
	instancehaCfgName := fmt.Sprintf("%s-instanceha", telemetry.ServiceName)
	return r.createServiceScrapeConfigFromLabelSelector(
		ctx, instance, helper, serviceLabels, instance.Namespace,
		labelSelector, "metrics", instancehaCfgName, "InstanceHA", nil,
	)
}

// markDashboardObjectReady marks a dashboard-related condition True once the
// telemetry-operator has created and owns the object, which is the full extent
// of this operator's responsibility: the Perses backend (instance/UIPlugin) is
// managed outside the telemetry-operator and is an optional prerequisite. The
// perses-operator's attachment state is folded into the condition message (and
// logged, but only when it changes, to avoid per-reconcile log spam) so a missing
// backend is visible via `oc describe`/status without gating the overall
// MetricStorage/Telemetry readiness on something this operator does not manage.
//
// note carries anything else worth reporting on the condition, currently the
// names in spec.disabledDashboards that disable nothing; it is appended to the
// message so it is visible whether or not the backend is attached.
func (r *MetricStorageReconciler) markDashboardObjectReady(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	savedConditions condition.Conditions,
	condType condition.Type,
	available bool,
	reason, message, describe, note string,
) {
	msg := condition.ReadyMessage
	if !available {
		msg = fmt.Sprintf("%s created; Perses backend not attached yet (%s): %s", describe, reason, message)
	}
	msg += note
	// Compare against the conditions saved before they were reset by Init at
	// the start of the reconcile, which hold the previous message, so anything
	// the message reports is logged when it appears rather than on every
	// reconcile.
	changed := false
	if existing := savedConditions.Get(condType); existing == nil || existing.Message != msg {
		changed = true
	}
	if changed && !available {
		r.GetLogger(ctx).Info(fmt.Sprintf("%s is not attached to a Perses backend yet (%s): %s", describe, reason, message))
	}
	if changed && note != "" {
		r.GetLogger(ctx).Info(strings.TrimSpace(note))
	}
	instance.Status.Conditions.MarkTrue(condType, "%s", msg)
}

// unknownDisabledDashboards returns the names in spec.disabledDashboards that
// match no dashboard the operator manages, sorted, so the reported set is
// deterministic. Such names disable nothing and are most likely typos.
func unknownDisabledDashboards(instance *telemetryv1.MetricStorage, builders map[string]dashboards.PersesDashboardBuilder) []string {
	var unknown []string
	for _, name := range instance.Spec.DisabledDashboards {
		if _, managed := builders[name]; !managed {
			unknown = append(unknown, name)
		}
	}
	sort.Strings(unknown)
	return unknown
}

func (r *MetricStorageReconciler) createDashboardObjects(ctx context.Context, instance *telemetryv1.MetricStorage, helper *helper.Helper, eventHandler handler.EventHandler, serviceLabels map[string]string, savedConditions condition.Conditions) (ctrl.Result, error) {
	Log := r.GetLogger(ctx)

	// Deploy PrometheusRule for dashboards
	err := utils.EnsureWatches(
		ctx, (*utils.ConditionalWatchingReconciler)(r),
		"prometheusrules.monitoring.rhobs",
		&monv1.PrometheusRule{}, eventHandler, helper,
	)
	if err != nil {
		instance.Status.Conditions.MarkFalse(telemetryv1.DashboardPrometheusRuleReadyCondition,
			condition.Reason("Can't own PrometheusRule resource. The Cluster Observability Operator probably isn't installed"),
			condition.SeverityError,
			telemetryv1.DashboardPrometheusRuleUnableToOwnMessage, err)
		Log.Info("Can't own PrometheusRule resource. The Cluster Observability Operator probably isn't installed")
		return ctrl.Result{RequeueAfter: telemetryv1.PauseBetweenWatchAttempts}, nil
	}
	prometheusRule := &monv1.PrometheusRule{
		ObjectMeta: metav1.ObjectMeta{
			Name:      instance.Name,
			Namespace: instance.Namespace,
		},
	}
	op, err := controllerutil.CreateOrPatch(ctx, r.Client, prometheusRule, func() error {
		desiredPrometheusRule := metricstorage.DashboardPrometheusRule(instance, serviceLabels)
		desiredPrometheusRule.Spec.DeepCopyInto(&prometheusRule.Spec)
		prometheusRule.Labels = desiredPrometheusRule.Labels
		return controllerutil.SetControllerReference(instance, prometheusRule, r.Scheme)
	})
	if err != nil {
		return ctrl.Result{}, err
	}
	if op != controllerutil.OperationResultNone {
		Log.Info(fmt.Sprintf("Prometheus Rules %s successfully changed - operation: %s", prometheusRule.Name, string(op)))
	}
	instance.Status.Conditions.MarkTrue(telemetryv1.DashboardPrometheusRuleReadyCondition, condition.ReadyMessage)

	// Deploy PersesDatasource pointing the dashboards at the MetricStorage Prometheus
	err = utils.EnsureWatches(
		ctx, (*utils.ConditionalWatchingReconciler)(r),
		"persesdatasources.perses.dev",
		&persesv1alpha1.PersesDatasource{}, eventHandler, helper,
	)
	if err != nil {
		// The perses.dev CRDs are not installed, so neither the datasource nor
		// the dashboards that reference it can be created. Both conditions are
		// True: the dashboards are an optional feature, rendered by a Perses
		// backend this operator does not own, so a missing prerequisite must
		// not block the MetricStorage readiness, which bubbles up to the
		// OpenStackControlPlane Ready condition and could mask other problems.
		// The reason is reported in the condition messages, and the reconcile
		// is requeued so the dashboards appear once the CRDs are installed.
		Log.Info("Can't own PersesDatasource resource. Ensure the monitoring plugin in COO is enabled to use Perses dashboards.")
		instance.Status.Conditions.MarkTrue(telemetryv1.DashboardDatasourceReadyCondition,
			telemetryv1.DashboardDatasourceCRDNotAvailableMessage, err)
		instance.Status.Conditions.MarkTrue(telemetryv1.DashboardDefinitionReadyCondition,
			telemetryv1.DashboardDefinitionCRDNotAvailableMessage, err)
		return ctrl.Result{RequeueAfter: telemetryv1.PauseBetweenWatchAttempts}, nil
	}
	datasource := &persesv1alpha1.PersesDatasource{
		ObjectMeta: metav1.ObjectMeta{
			Name:      metricstorage.PrometheusDatasourceName,
			Namespace: instance.Namespace,
		},
	}
	op, err = controllerutil.CreateOrPatch(ctx, r.Client, datasource, func() error {
		if err := metricstorage.EnsureAdoptable(instance, datasource); err != nil {
			return err
		}
		desired := metricstorage.DashboardDatasource(instance, serviceLabels)
		datasource.Labels = desired.Labels
		datasource.Spec = desired.Spec
		return controllerutil.SetControllerReference(instance, datasource, r.Scheme)
	})
	if errors.Is(err, metricstorage.ErrNotControlledByMetricStorage) {
		// A PersesDatasource with the same name was created by someone else.
		// Leave it alone, and the dashboards too: they are bound to it by
		// name, so creating them would point them at a datasource of unknown
		// configuration. This is reported in the condition messages, but the
		// conditions are True:
		// the optional dashboards must not block the MetricStorage readiness,
		// which bubbles up to the OpenStackControlPlane Ready condition and
		// could mask other problems.
		Log.Info(fmt.Sprintf("Not managing PersesDatasource %s: %s", datasource.Name, err))
		instance.Status.Conditions.MarkTrue(telemetryv1.DashboardDatasourceReadyCondition,
			telemetryv1.DashboardDatasourceNotManagedMessage, datasource.Name)
		instance.Status.Conditions.MarkTrue(telemetryv1.DashboardDefinitionReadyCondition,
			telemetryv1.DashboardDefinitionDatasourceNotManagedMessage, datasource.Name)
		// Only owned objects are watched, so requeue to notice when the
		// conflicting object is removed and the datasource can be managed.
		return ctrl.Result{RequeueAfter: telemetryv1.PauseBetweenWatchAttempts}, nil
	}
	if err != nil {
		Log.Error(err, fmt.Sprintf("Failed to update PersesDatasource %s", datasource.Name))
		instance.Status.Conditions.MarkFalse(telemetryv1.DashboardDatasourceReadyCondition,
			condition.Reason("Can't create PersesDatasource"),
			condition.SeverityError,
			telemetryv1.DashboardDatasourceFailedMessage, err)
		return ctrl.Result{}, err
	}
	if op != controllerutil.OperationResultNone {
		Log.Info(fmt.Sprintf("PersesDatasource %s successfully changed - operation: %s", datasource.Name, string(op)))
	}
	// Creating and owning the PersesDatasource is this operator's responsibility,
	// so the condition is Ready once that succeeds. Whether the perses-operator
	// has attached it to a Perses instance is surfaced via the condition message
	// but does not gate readiness (the Perses backend is managed elsewhere).
	dsAvailable, dsReason, dsMessage := telemetryv1.PersesResourceAvailable(datasource.Status.Conditions)
	r.markDashboardObjectReady(ctx, instance, savedConditions, telemetryv1.DashboardDatasourceReadyCondition,
		dsAvailable, dsReason, dsMessage, fmt.Sprintf("PersesDatasource %s", datasource.Name), "")

	// Deploy PersesDashboards
	err = utils.EnsureWatches(
		ctx, (*utils.ConditionalWatchingReconciler)(r),
		"persesdashboards.perses.dev",
		&persesv1alpha1.PersesDashboard{}, eventHandler, helper,
	)
	if err != nil {
		// As above, a missing perses.dev CRD leaves the condition True and is
		// reported in its message, so the optional dashboards do not block the
		// MetricStorage readiness.
		Log.Info("Can't own PersesDashboard resource. Ensure the monitoring plugin in COO is enabled to use Perses dashboards.")
		instance.Status.Conditions.MarkTrue(telemetryv1.DashboardDefinitionReadyCondition,
			telemetryv1.DashboardDefinitionCRDNotAvailableMessage, err)
		return ctrl.Result{RequeueAfter: telemetryv1.PauseBetweenWatchAttempts}, nil
	}

	disabledDashboards := make(map[string]bool, len(instance.Spec.DisabledDashboards))
	for _, name := range instance.Spec.DisabledDashboards {
		disabledDashboards[name] = true
	}
	// At least one nodeset must have the telemetry-power-monitoring service
	// enabled for the ceilometer-ipmi dashboard to be created. Otherwise it is
	// handled like a disabled dashboard, so it is also removed when power
	// monitoring is no longer deployed. If the nodesets cannot be inspected,
	// the dashboard is left as is rather than removed, so a transient error
	// does not make it flap.
	skippedDashboards := map[string]bool{}
	connectionInfo, err := getComputeNodesConnectionInfo(instance, helper, telemetryv1.TelemetryPowerMonitoring)
	if err != nil {
		Log.Info(fmt.Sprintf("Cannot get compute node connection info. Power monitoring dashboard not reconciled. Error: %s", err))
		skippedDashboards[dashboards.OpenstackCeilometerIpmiName] = true
	} else if len(connectionInfo) == 0 {
		disabledDashboards[dashboards.OpenstackCeilometerIpmiName] = true
	}
	// Likewise, the openstack-lightspeed dashboard is only created when the
	// OpenStack Lightspeed metrics services are found, i.e. when OpenStack
	// Lightspeed is deployed, and is left as is if they cannot be listed. As
	// for the Lightspeed scrape config, the services must expose the metrics
	// port, otherwise the dashboard would have no data.
	lightspeedServices, err := listOpenStackLightspeedServices(ctx, instance, helper)
	if err != nil {
		Log.Info(fmt.Sprintf("Cannot get OpenStack Lightspeed metrics services. Lightspeed dashboard not reconciled. Error: %s", err))
		skippedDashboards[dashboards.OpenstackLightspeedName] = true
	} else if !hasServicePort(lightspeedServices.Items, openStackLightspeedMetricsPortName) {
		disabledDashboards[dashboards.OpenstackLightspeedName] = true
	}

	builders := dashboards.PersesDashboards()
	// Iterate the registry in a stable order so the reported unavailable
	// dashboard (and the derived condition message/log) is deterministic
	// regardless of Go's random map iteration order.
	dashboardNames := make([]string, 0, len(builders))
	for name := range builders {
		dashboardNames = append(dashboardNames, name)
	}
	sort.Strings(dashboardNames)

	// Names in spec.disabledDashboards that match no dashboard the operator
	// manages disable nothing, so report them rather than letting a typo look
	// like a dashboard was turned off.
	unknownDisabledNote := ""
	if unknown := unknownDisabledDashboards(instance, builders); len(unknown) > 0 {
		unknownDisabledNote = fmt.Sprintf(telemetryv1.DashboardsUnknownDisabledMessage,
			strings.Join(unknown, ", "), strings.Join(dashboardNames, ", "))
	}

	// Track whether every managed dashboard has been attached to a Perses
	// instance by the perses-operator. Creating and owning the PersesDashboard
	// objects is this operator's responsibility; the perses-operator's attachment
	// state is surfaced via the condition message (reporting the first unattached
	// dashboard) but does not gate readiness, since the Perses backend is managed
	// elsewhere.
	dashboardsAvailable := true
	var unavailableReason, unavailableMessage, unavailableName string
	// Dashboards that could not be managed because same-named objects not
	// controlled by the MetricStorage exist.
	var notControlled []string

	// Iterate over the implemented dashboards registry, the single source of
	// truth for the dashboards the operator manages. A dashboard is created
	// unless the administrator disabled it by name, in which case any previously
	// created object is removed, or it is skipped, in which case any existing
	// object is left untouched.
	for _, dashboardName := range dashboardNames {
		builder := builders[dashboardName]
		if disabledDashboards[dashboardName] {
			existing := &persesv1alpha1.PersesDashboard{
				ObjectMeta: metav1.ObjectMeta{
					Name:      dashboardName,
					Namespace: instance.Namespace,
				},
			}
			if res, err := metricstorage.EnsureControlledDeleted(ctx, helper, instance, existing); err != nil {
				return res, err
			}
			continue
		}
		if skippedDashboards[dashboardName] {
			continue
		}

		dashboard := &persesv1alpha1.PersesDashboard{
			ObjectMeta: metav1.ObjectMeta{
				Name:      dashboardName,
				Namespace: instance.Namespace,
			},
		}
		op, err = controllerutil.CreateOrPatch(ctx, r.Client, dashboard, func() error {
			if err := metricstorage.EnsureAdoptable(instance, dashboard); err != nil {
				return err
			}
			desired, err := builder(metricstorage.PrometheusDatasourceName, instance.Namespace, serviceLabels)
			if err != nil {
				return err
			}
			dashboard.Labels = desired.Labels
			dashboard.Spec = desired.Spec
			return controllerutil.SetControllerReference(instance, dashboard, r.Scheme)
		})
		if errors.Is(err, metricstorage.ErrNotControlledByMetricStorage) {
			// A PersesDashboard with the same name was created by someone
			// else. Leave it alone, keep reconciling the other dashboards and
			// report it in the condition message, without blocking readiness.
			Log.Info(fmt.Sprintf("Not managing PersesDashboard %s: %s", dashboard.Name, err))
			notControlled = append(notControlled, dashboard.Name)
			continue
		}
		if err != nil {
			Log.Error(err, fmt.Sprintf("Failed to update PersesDashboard %s", dashboard.Name))
			instance.Status.Conditions.MarkFalse(telemetryv1.DashboardDefinitionReadyCondition,
				condition.Reason("Can't create PersesDashboard"),
				condition.SeverityError,
				telemetryv1.DashboardDefinitionFailedMessage, err)
			return ctrl.Result{}, err
		}
		if op != controllerutil.OperationResultNone {
			Log.Info(fmt.Sprintf("PersesDashboard %s successfully changed - operation: %s", dashboard.Name, string(op)))
		}
		if available, reason, message := telemetryv1.PersesResourceAvailable(dashboard.Status.Conditions); !available && dashboardsAvailable {
			dashboardsAvailable = false
			unavailableReason, unavailableMessage, unavailableName = reason, message, dashboard.Name
		}
	}
	if len(notControlled) > 0 {
		notManaged := fmt.Sprintf(telemetryv1.DashboardDefinitionNotManagedMessage,
			strings.Join(notControlled, ", ")) + unknownDisabledNote
		instance.Status.Conditions.MarkTrue(telemetryv1.DashboardDefinitionReadyCondition, "%s", notManaged)
		// Only owned objects are watched, so requeue to notice when the
		// conflicting objects are removed and the dashboards can be managed.
		return ctrl.Result{RequeueAfter: telemetryv1.PauseBetweenWatchAttempts}, nil
	}
	describe := "PersesDashboards"
	if unavailableName != "" {
		describe = fmt.Sprintf("PersesDashboard %s", unavailableName)
	}
	r.markDashboardObjectReady(ctx, instance, savedConditions, telemetryv1.DashboardDefinitionReadyCondition,
		dashboardsAvailable, unavailableReason, unavailableMessage, describe, unknownDisabledNote)

	return ctrl.Result{}, nil
}

func getComputeNodesConnectionInfo(
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	telemetryServiceName string,
) ([]ConnectionInfo, error) {
	ipSetList, err := getIPSetList(instance, helper)
	if err != nil {
		return []ConnectionInfo{}, err
	}
	inventorySecretList, err := getInventorySecretList(instance, helper)
	if err != nil {
		return []ConnectionInfo{}, err
	}
	var address string
	connectionInfo := []ConnectionInfo{}
	for _, secret := range inventorySecretList.Items {
		inventory, err := ansible.UnmarshalYAML(secret.Data["inventory"])
		if err != nil {
			return []ConnectionInfo{}, err
		}
		nodeSetName, exists := secret.Labels["openstackdataplanenodeset"]
		if !exists {
			continue // Skip this secret if it doesn't have the required label
		}
		nodeSetGroup, exists := inventory.Groups[nodeSetName]
		if !exists {
			continue // Skip if the group doesn't exist in inventory
		}
		containsTargetService := false
		if services, ok := nodeSetGroup.Vars["edpm_services"].([]any); ok {
			for _, svc := range services {
				if svcStr, ok := svc.(string); ok {
					if svcStr == telemetryServiceName {
						containsTargetService = true
						break
					}
				}
			}
		}
		if !containsTargetService {
			// If Telemetry|TelemetryPowerMonitoring isn't
			// deployed on this nodeset there is no reason
			// to include these nodes for scraping by prometheus
			continue
		}
		for name, item := range nodeSetGroup.Hosts {
			if len(ipSetList.Items) > 0 {
				// if we have IPSets, lets go to search for the IPs there
				address, _ = getAddressFromIPSet(instance, &item, helper)
			} else if _, ok := item.Vars["ansible_host"]; ok {
				address, _ = getAddressFromAnsibleHost(&item)
			} else {
				// we were unable to find an IP or HostName for a node, so we do not go further
				return connectionInfo, fmt.Errorf("%w %s", telemetry.ErrNodeIPOrHostnameNotFound, name)
			}
			if address == "" {
				// we were unable to find an IP or HostName for a node, so we do not go further
				return connectionInfo, fmt.Errorf("%w %s", telemetry.ErrNodeIPOrHostnameNotFound, name)
			}

			fqdn, _ := getCanonicalHostname(&item)

			if TLSEnabled, ok := nodeSetGroup.Vars["edpm_tls_certs_enabled"].(bool); ok && TLSEnabled {
				connectionInfo = append(connectionInfo, ConnectionInfo{
					IP:       address,
					Hostname: name,
					TLS:      true,
					FQDN:     fqdn,
				})
			} else {
				connectionInfo = append(connectionInfo, ConnectionInfo{
					IP:       address,
					Hostname: name,
					TLS:      false,
					FQDN:     fqdn,
				})
			}
		}
	}
	return connectionInfo, nil
}

func getIPSetList(instance *telemetryv1.MetricStorage, helper *helper.Helper) (*infranetworkv1.IPSetList, error) {
	ipSets := &infranetworkv1.IPSetList{}
	listOpts := []client.ListOption{
		client.InNamespace(instance.GetNamespace()),
	}
	err := helper.GetClient().List(context.Background(), ipSets, listOpts...)
	return ipSets, err
}

func getInventorySecretList(instance *telemetryv1.MetricStorage, helper *helper.Helper) (*corev1.SecretList, error) {
	secrets := &corev1.SecretList{}
	labelSelector := map[string]string{
		"openstack.org/operator-name": "dataplane",
		"inventory":                   "true",
	}
	listOpts := []client.ListOption{
		client.InNamespace(instance.GetNamespace()),
		client.MatchingLabels(labelSelector),
	}
	err := helper.GetClient().List(context.Background(), secrets, listOpts...)
	return secrets, err
}

func getAddressFromIPSet(
	instance *telemetryv1.MetricStorage,
	item *ansible.Host,
	helper *helper.Helper,
) (string, discoveryv1.AddressType) {
	ansibleHost, ok := item.Vars["ansible_host"].(string)
	if !ok {
		helper.GetLogger().Info("ansible_host is not a string or is missing")
		return "", ""
	}
	canonicalHostname, _ := getCanonicalHostname(item)
	ctlplaneDNSDomain := ""

	domains, ok := item.Vars["dns_search_domains"].([]any)
	if ok {
		for _, domain := range domains {
			domainString, ok := domain.(string)
			if ok && strings.HasPrefix(domainString, "ctlplane") {
				ctlplaneDNSDomain = domainString
			}
		}
	}
	// we go search for an IPSet
	namespacedName := &types.NamespacedName{
		Name:      canonicalHostname,
		Namespace: instance.GetNamespace(),
	}
	ipset := &infranetworkv1.IPSet{}
	err := helper.GetClient().Get(context.Background(), *namespacedName, ipset)
	if err != nil {
		// No IPsets found, lets try the shorter version of the IPSet name
		namespacedName := &types.NamespacedName{
			Name:      strings.TrimSuffix(canonicalHostname, "."+ctlplaneDNSDomain),
			Namespace: instance.GetNamespace(),
		}
		err = helper.GetClient().Get(context.Background(), *namespacedName, ipset)
		if err != nil {
			// No IPsets found, lets try to get the HostName as last resource
			if isValidDomain(ansibleHost) {
				return ansibleHost, discoveryv1.AddressTypeFQDN
			}
			// No IP address or valid hostname found anywhere
			helper.GetLogger().Info("Did not find a valid hostname or IP address")
			return "", ""
		}
	}
	// check that the reservations list is not empty
	if len(ipset.Status.Reservation) > 0 {
		// search for the network specified in the Spec
		for _, reservation := range ipset.Status.Reservation {
			if instance.Spec.DataplaneNetwork != nil && reservation.Network == *instance.Spec.DataplaneNetwork {
				return reservation.Address, discoveryv1.AddressTypeIPv4
			}
		}
	}
	// if the reservations list is empty, we go find if AnsibleHost exists
	return getAddressFromAnsibleHost(item)
}

func getAddressFromAnsibleHost(item *ansible.Host) (string, discoveryv1.AddressType) {
	ansibleHost, ok := item.Vars["ansible_host"].(string)
	if !ok {
		return "", ""
	}
	// check if ansiblehost is an IP
	addr := net.ParseIP(ansibleHost)
	if addr != nil {
		// it is an ip
		return ansibleHost, discoveryv1.AddressTypeIPv4
	}
	// it is not an ip, is it a valid hostname?
	if isValidDomain(ansibleHost) {
		// it is an valid domain name
		return ansibleHost, discoveryv1.AddressTypeFQDN
	}
	return "", ""
}

func prometheusAetosReady(prom *monv1.Prometheus, configHash string) bool {
	if prom == nil || configHash == "" {
		return false
	}

	aetosConfigApplied := false
	for _, container := range prom.Spec.Containers {
		if container.Name != "aetos" {
			continue
		}
		for _, variable := range container.Env {
			if variable.Name == "CONFIG_HASH" && variable.Value == configHash {
				aetosConfigApplied = true
				break
			}
		}
		break
	}
	if !aetosConfigApplied {
		return false
	}

	// All replicas must be running the current revision before we report
	// readiness, so that credential rotation does not release a secret
	// that old-revision pods still use.
	if prom.Status.UpdatedReplicas != prom.Status.Replicas ||
		prom.Status.UnavailableReplicas != 0 {
		return false
	}

	for _, condition := range prom.Status.Conditions {
		if condition.Type == monv1.Available &&
			condition.Status == monv1.ConditionTrue &&
			condition.ObservedGeneration >= prom.Generation {
			return true
		}
	}
	return false
}

func getCanonicalHostname(item *ansible.Host) (string, discoveryv1.AddressType) {
	canonicalHostname, ok := item.Vars["canonical_hostname"].(string)
	// is it a valid hostname?
	if ok && isValidDomain(canonicalHostname) {
		// it is an valid domain name
		return canonicalHostname, discoveryv1.AddressTypeFQDN
	}
	return "", ""
}

// isValidDomain returns true if the domain is valid.
func isValidDomain(domain string) bool {
	domainRegexp := regexp.MustCompile(`^(?i)[a-z0-9-]+(\.[a-z0-9-]+)+\.?$`)
	return domainRegexp.MatchString(domain)
}

// SetupWithManager sets up the controller with the Manager.
func (r *MetricStorageReconciler) SetupWithManager(ctx context.Context, mgr ctrl.Manager) error {
	Log := r.GetLogger(ctx)
	prometheusServiceWatchFn := func(_ context.Context, o client.Object) []reconcile.Request {
		result := []reconcile.Request{}

		// get all metricstorage CRs
		metricStorages := &telemetryv1.MetricStorageList{}
		listOpts := []client.ListOption{
			client.InNamespace(o.GetNamespace()),
		}
		if err := r.List(context.Background(), metricStorages, listOpts...); err != nil {
			Log.Error(err, "Unable to retrieve MetricStorage CRs %w")
			return nil
		}

		for _, cr := range metricStorages.Items {
			if o.GetName() == fmt.Sprintf("%s-prometheus", cr.Name) {
				name := client.ObjectKey{
					Namespace: o.GetNamespace(),
					Name:      cr.Name,
				}
				Log.Info(fmt.Sprintf("Prometheus service %s is used by MetricStorage CR %s", o.GetName(), cr.Name))
				result = append(result, reconcile.Request{NamespacedName: name})
			}
		}
		if len(result) > 0 {
			return result
		}
		return nil
	}

	metricsServiceWatchFn := func(_ context.Context, o client.Object) []reconcile.Request {
		result := []reconcile.Request{}

		if labels := o.GetLabels(); labels != nil {
			if labels["metrics"] == "enabled" && (labels["service"] == "ovn-northd" || labels["service"] == "ovn-controller-metrics" || labels["service"] == "ovsdbserver-nb" || labels["service"] == "ovsdbserver-sb" || labels["service"] == "instanceha") {
				metricStorages := &telemetryv1.MetricStorageList{}
				listOpts := []client.ListOption{
					client.InNamespace(o.GetNamespace()),
				}
				if err := r.List(context.Background(), metricStorages, listOpts...); err != nil {
					Log.Error(err, "Unable to retrieve MetricStorage CRs %w")
					return nil
				}

				for _, cr := range metricStorages.Items {
					name := client.ObjectKey{
						Namespace: o.GetNamespace(),
						Name:      cr.Name,
					}
					Log.Info(fmt.Sprintf("Metrics service %s changed, reconciling MetricStorage CR %s", o.GetName(), cr.Name))
					result = append(result, reconcile.Request{NamespacedName: name})
				}
			}
		}
		return result
	}

	// OpenStack Lightspeed is deployed in its own namespace, so its metrics
	// services are mapped to the MetricStorages, in any namespace, configured
	// to discover them there. This creates the Lightspeed scrape config and
	// dashboard when OpenStack Lightspeed is deployed after the MetricStorage,
	// and removes the dashboard when OpenStack Lightspeed is removed.
	lightspeedServiceWatchFn := func(ctx context.Context, o client.Object) []reconcile.Request {
		labels := o.GetLabels()
		for k, v := range openStackLightspeedServiceLabels {
			if labels[k] != v {
				return nil
			}
		}
		metricStorages := &telemetryv1.MetricStorageList{}
		if err := r.List(ctx, metricStorages); err != nil {
			Log.Error(err, "Unable to retrieve MetricStorage CRs")
			return nil
		}
		result := []reconcile.Request{}
		for _, cr := range metricStorages.Items {
			if cr.Spec.OpenStackLightspeedNamespace != o.GetNamespace() {
				continue
			}
			Log.Info(fmt.Sprintf("OpenStack Lightspeed metrics service %s changed, reconciling MetricStorage CR %s", o.GetName(), cr.Name))
			result = append(result, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&cr)})
		}
		return result
	}

	reconcileAllMetricStoragesWatchFn := func(_ context.Context, o client.Object) []reconcile.Request {
		result := []reconcile.Request{}

		// get all metricstorage CRs
		metricStorages := &telemetryv1.MetricStorageList{}
		listOpts := []client.ListOption{
			client.InNamespace(o.GetNamespace()),
		}
		if err := r.List(context.Background(), metricStorages, listOpts...); err != nil {
			Log.Error(err, "Unable to retrieve MetricStorage CRs %w")
			return nil
		}

		for _, cr := range metricStorages.Items {
			// Reconcile all metricstorages
			name := client.ObjectKey{
				Namespace: o.GetNamespace(),
				Name:      cr.Name,
			}
			result = append(result, reconcile.Request{NamespacedName: name})
		}
		if len(result) > 0 {
			return result
		}
		return nil
	}

	// index aetosPasswordSecretField
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &telemetryv1.MetricStorage{}, aetosPasswordSecretField, func(rawObj client.Object) []string {
		cr := rawObj.(*telemetryv1.MetricStorage)
		if cr.Spec.Aetos.Secret == "" {
			return nil
		}
		return []string{cr.Spec.Aetos.Secret}
	}); err != nil {
		return err
	}

	// index prometheusCaBundleSecretNameField
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &telemetryv1.MetricStorage{}, prometheusCaBundleSecretNameField, func(rawObj client.Object) []string {
		// Extract the secret name from the spec, if one is provided
		cr := rawObj.(*telemetryv1.MetricStorage)
		if cr.Spec.PrometheusTLS.CaBundleSecretName == "" {
			return nil
		}
		return []string{cr.Spec.PrometheusTLS.CaBundleSecretName}
	}); err != nil {
		return err
	}

	// index prometheusTlsField
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &telemetryv1.MetricStorage{}, prometheusTLSField, func(rawObj client.Object) []string {
		// Extract the secret name from the spec, if one is provided
		cr := rawObj.(*telemetryv1.MetricStorage)
		if cr.Spec.PrometheusTLS.SecretName == nil {
			return nil
		}
		return []string{*cr.Spec.PrometheusTLS.SecretName}
	}); err != nil {
		return err
	}

	// index alertmanagerCaBundleSecretNameField
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &telemetryv1.MetricStorage{}, alertmanagerCaBundleSecretNameField, func(rawObj client.Object) []string {
		cr := rawObj.(*telemetryv1.MetricStorage)
		if cr.Spec.AlertmanagerTLS.CaBundleSecretName == "" {
			return nil
		}
		return []string{cr.Spec.AlertmanagerTLS.CaBundleSecretName}
	}); err != nil {
		return err
	}

	// index alertmanagerTLSField
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &telemetryv1.MetricStorage{}, alertmanagerTLSField, func(rawObj client.Object) []string {
		cr := rawObj.(*telemetryv1.MetricStorage)
		if cr.Spec.AlertmanagerTLS.SecretName == nil {
			return nil
		}
		return []string{*cr.Spec.AlertmanagerTLS.SecretName}
	}); err != nil {
		return err
	}

	// index prometheusClientCertSecretField
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &telemetryv1.MetricStorage{}, prometheusClientCertSecretField, func(rawObj client.Object) []string {
		cr := rawObj.(*telemetryv1.MetricStorage)
		if cr.Spec.PrometheusClientCertSecret.SecretName == nil {
			return nil
		}
		return []string{*cr.Spec.PrometheusClientCertSecret.SecretName}
	}); err != nil {
		return err
	}

	// index aetosCaBundleSecretNameField
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &telemetryv1.MetricStorage{}, aetosCaBundleSecretNameField, func(rawObj client.Object) []string {
		cr := rawObj.(*telemetryv1.MetricStorage)
		if cr.Spec.Aetos.TLS.CaBundleSecretName == "" {
			return nil
		}
		return []string{cr.Spec.Aetos.TLS.CaBundleSecretName}
	}); err != nil {
		return err
	}

	// index aetosInternalTLSField
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &telemetryv1.MetricStorage{}, aetosInternalTLSField, func(rawObj client.Object) []string {
		cr := rawObj.(*telemetryv1.MetricStorage)
		if cr.Spec.Aetos.TLS.API.Internal.SecretName == nil {
			return nil
		}
		return []string{*cr.Spec.Aetos.TLS.API.Internal.SecretName}
	}); err != nil {
		return err
	}

	// index aetosPublicTLSField
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &telemetryv1.MetricStorage{}, aetosPublicTLSField, func(rawObj client.Object) []string {
		cr := rawObj.(*telemetryv1.MetricStorage)
		if cr.Spec.Aetos.TLS.API.Public.SecretName == nil {
			return nil
		}
		return []string{*cr.Spec.Aetos.TLS.API.Public.SecretName}
	}); err != nil {
		return err
	}

	// index aetosAuthAppCredSecretField
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &telemetryv1.MetricStorage{}, aetosAuthAppCredSecretField, func(rawObj client.Object) []string {
		cr := rawObj.(*telemetryv1.MetricStorage)
		if cr.Spec.Aetos.Auth.ApplicationCredentialSecret == "" {
			return nil
		}
		return []string{cr.Spec.Aetos.Auth.ApplicationCredentialSecret}
	}); err != nil {
		return err
	}

	inventoryPredicator, err := predicate.LabelSelectorPredicate(
		metav1.LabelSelector{
			MatchLabels: map[string]string{
				"openstack.org/operator-name": "dataplane",
				"inventory":                   "true",
			},
		},
	)
	if err != nil {
		return err
	}
	control, err := ctrl.NewControllerManagedBy(mgr).
		For(&telemetryv1.MetricStorage{}).
		Owns(&keystonev1.KeystoneService{}).
		Owns(&keystonev1.KeystoneEndpoint{}).
		Owns(&corev1.Service{}).
		Watches(&keystonev1.KeystoneAPI{},
			handler.EnqueueRequestsFromMapFunc(reconcileAllMetricStoragesWatchFn),
			builder.WithPredicates(keystonev1.KeystoneAPIStatusChangedPredicate)).
		Watches(&corev1.Service{},
			handler.EnqueueRequestsFromMapFunc(prometheusServiceWatchFn)).
		Watches(&corev1.Service{},
			handler.EnqueueRequestsFromMapFunc(metricsServiceWatchFn)).
		Watches(&corev1.Service{},
			handler.EnqueueRequestsFromMapFunc(lightspeedServiceWatchFn)).
		Watches(
			&corev1.Secret{},
			handler.EnqueueRequestsFromMapFunc(r.findObjectsForSrc),
			builder.WithPredicates(predicate.ResourceVersionChangedPredicate{}),
		).
		Watches(
			&corev1.Secret{},
			handler.EnqueueRequestsFromMapFunc(r.nodeSetWatchFn),
			builder.WithPredicates(inventoryPredicator),
		).
		Watches(
			&ovnv1.OVNNorthd{},
			handler.EnqueueRequestsFromMapFunc(reconcileAllMetricStoragesWatchFn),
			builder.WithPredicates(predicate.ResourceVersionChangedPredicate{}),
		).
		Watches(
			&telemetryv1.Ceilometer{},
			handler.EnqueueRequestsFromMapFunc(reconcileAllMetricStoragesWatchFn),
			builder.WithPredicates(predicate.ResourceVersionChangedPredicate{}),
		).
		Watches(
			&discoveryv1.EndpointSlice{},
			handler.EnqueueRequestsFromMapFunc(reconcileAllMetricStoragesWatchFn),
			builder.WithPredicates(
				predicate.ResourceVersionChangedPredicate{},
				// Don't call the WatchFn on unrelated Endpointslices changes
				predicate.NewPredicateFuncs(func(o client.Object) bool {
					labels := o.GetLabels()
					return labels["app.kubernetes.io/component"] == "rabbitmq" ||
						strings.HasSuffix(labels["kubernetes.io/service-name"], "-galera")
				}),
			),
		).
		Build(r)
	r.Controller = control
	return err
}

func (r *MetricStorageReconciler) findObjectsForSrc(ctx context.Context, src client.Object) []reconcile.Request {
	requests := []reconcile.Request{}

	Log := r.GetLogger(ctx)

	for _, field := range metricStorageWatchFields {
		crList := &telemetryv1.MetricStorageList{}
		listOps := &client.ListOptions{
			FieldSelector: fields.OneTermEqualSelector(field, src.GetName()),
			Namespace:     src.GetNamespace(),
		}
		err := r.List(ctx, crList, listOps)
		if err != nil {
			return []reconcile.Request{}
		}

		for _, item := range crList.Items {
			Log.Info(fmt.Sprintf("input source %s changed, reconcile: %s - %s", src.GetName(), item.GetName(), item.GetNamespace()))

			requests = append(requests,
				reconcile.Request{
					NamespacedName: types.NamespacedName{
						Name:      item.GetName(),
						Namespace: item.GetNamespace(),
					},
				},
			)
		}
	}

	return requests
}

func (r *MetricStorageReconciler) nodeSetWatchFn(ctx context.Context, o client.Object) []reconcile.Request {
	Log := r.GetLogger(ctx)
	// Reconcile all metricstorages when a nodeset changes
	result := []reconcile.Request{}

	// get all MetricStorage CRs
	metricstorages := &telemetryv1.MetricStorageList{}
	listOpts := []client.ListOption{
		client.InNamespace(o.GetNamespace()),
	}
	if err := r.List(ctx, metricstorages, listOpts...); err != nil {
		Log.Error(err, "Unable to retrieve MetricStorage CRs %v")
		return nil
	}
	for _, cr := range metricstorages.Items {
		name := client.ObjectKey{
			Namespace: o.GetNamespace(),
			Name:      cr.Name,
		}
		result = append(result, reconcile.Request{NamespacedName: name})
	}
	if len(result) > 0 {
		return result
	}
	return nil
}
