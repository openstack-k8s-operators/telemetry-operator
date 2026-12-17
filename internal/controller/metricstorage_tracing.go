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

package controller

import (
	"context"
	"fmt"

	k8s_errors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"

	condition "github.com/openstack-k8s-operators/lib-common/modules/common/condition"
	helper "github.com/openstack-k8s-operators/lib-common/modules/common/helper"

	telemetryv1 "github.com/openstack-k8s-operators/telemetry-operator/api/v1beta1"
	metricstorage "github.com/openstack-k8s-operators/telemetry-operator/internal/metricstorage"
	utils "github.com/openstack-k8s-operators/telemetry-operator/internal/utils"
)

//+kubebuilder:rbac:groups=tempo.grafana.com,resources=tempostacks,verbs=get;list;watch;create;update;patch;delete

// reconcileTracingStack deploys (or removes) the TempoStack requested through
// .spec.tracingStack
func (r *MetricStorageReconciler) reconcileTracingStack(
	ctx context.Context,
	instance *telemetryv1.MetricStorage,
	helper *helper.Helper,
	eventHandler handler.EventHandler,
	serviceLabels map[string]string,
) (ctrl.Result, error) {
	Log := r.GetLogger(ctx)

	ts := instance.Spec.TracingStack
	if ts == nil || ts.Enabled == nil || !*ts.Enabled {
		// Tracing disabled, remove a previously created TempoStack (if any).
		// If the Tempo Operator isn't installed there is nothing to delete.
		err := r.Delete(ctx, metricstorage.NewTempoStack(instance))
		if err != nil && !k8s_errors.IsNotFound(err) && !meta.IsNoMatchError(err) {
			return ctrl.Result{}, err
		}
		instance.Status.TracingOTLPGRPCEndpoint = ""
		instance.Status.TracingOTLPHTTPEndpoint = ""
		instance.Status.Conditions.MarkTrue(telemetryv1.TempoStackReadyCondition, telemetryv1.TracingStackNotEnabledMessage)
		return ctrl.Result{}, nil
	}

	// Start watching TempoStacks only once the Tempo Operator CRD exists
	err := utils.EnsureWatches(
		ctx, (*utils.ConditionalWatchingReconciler)(r),
		metricstorage.TempoStackCRDName,
		metricstorage.NewTempoStack(instance), eventHandler, helper,
	)
	if err != nil {
		instance.Status.Conditions.MarkFalse(telemetryv1.TempoStackReadyCondition,
			condition.Reason("Can't own TempoStack resource. The Tempo Operator probably isn't installed"),
			condition.SeverityError,
			telemetryv1.TempoStackUnableToOwnMessage, err)
		Log.Info("Can't own TempoStack resource. The Tempo Operator probably isn't installed")
		return ctrl.Result{RequeueAfter: telemetryv1.PauseBetweenWatchAttempts}, nil
	}

	tempoSpec, err := metricstorage.TempoStackSpec(instance)
	if err != nil {
		instance.Status.Conditions.MarkFalse(telemetryv1.TempoStackReadyCondition,
			condition.ErrorReason,
			condition.SeverityError,
			telemetryv1.TempoStackReadyErrorMessage, err.Error())
		// invalid spec, wait for the user to fix it
		return ctrl.Result{}, nil
	}

	tempoStack := metricstorage.NewTempoStack(instance)
	op, err := controllerutil.CreateOrPatch(ctx, r.Client, tempoStack, func() error {
		metricstorage.MergeTempoStackSpec(tempoStack, tempoSpec)
		labels := tempoStack.GetLabels()
		if labels == nil {
			labels = map[string]string{}
		}
		for k, v := range serviceLabels {
			labels[k] = v
		}
		tempoStack.SetLabels(labels)
		return controllerutil.SetControllerReference(instance, tempoStack, r.Scheme)
	})
	if err != nil {
		instance.Status.Conditions.MarkFalse(telemetryv1.TempoStackReadyCondition,
			condition.ErrorReason,
			condition.SeverityError,
			telemetryv1.TempoStackReadyErrorMessage, err.Error())
		return ctrl.Result{}, err
	}
	if op != controllerutil.OperationResultNone {
		Log.Info(fmt.Sprintf("TempoStack %s successfully changed - operation: %s", tempoStack.GetName(), string(op)))
	}

	ready, msg := metricstorage.IsTempoStackReady(tempoStack)
	if !ready {
		if msg == "" {
			msg = telemetryv1.TempoStackReadyRunningMessage
		}
		instance.Status.Conditions.MarkFalse(telemetryv1.TempoStackReadyCondition,
			condition.RequestedReason,
			condition.SeverityInfo,
			"%s", msg)
		instance.Status.TracingOTLPGRPCEndpoint = ""
		instance.Status.TracingOTLPHTTPEndpoint = ""
		return ctrl.Result{}, nil
	}

	distributor := fmt.Sprintf("%s.%s.svc", metricstorage.TempoDistributorServiceName(instance), instance.Namespace)
	instance.Status.TracingOTLPGRPCEndpoint = fmt.Sprintf("%s:%d", distributor, metricstorage.TempoOTLPGRPCPort)
	instance.Status.TracingOTLPHTTPEndpoint = fmt.Sprintf("%s:%d", distributor, metricstorage.TempoOTLPHTTPPort)
	instance.Status.Conditions.MarkTrue(telemetryv1.TempoStackReadyCondition, telemetryv1.TempoStackReadyMessage)

	return ctrl.Result{}, nil
}
