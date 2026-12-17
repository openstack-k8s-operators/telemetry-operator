package controller

import (
	"context"
	"testing"

	"github.com/go-logr/logr"
	"github.com/onsi/gomega"
	infranetworkv1 "github.com/openstack-k8s-operators/infra-operator/apis/network/v1beta1"
	helper "github.com/openstack-k8s-operators/lib-common/modules/common/helper"
	telemetryv1 "github.com/openstack-k8s-operators/telemetry-operator/api/v1beta1"
	monv1alpha1 "github.com/rhobs/obo-prometheus-operator/pkg/apis/monitoring/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	k8s_errors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func newScrapeConfigTestReconciler(t *testing.T) (*MetricStorageReconciler, *helper.Helper) {
	g := gomega.NewWithT(t)

	scheme := runtime.NewScheme()
	g.Expect(telemetryv1.AddToScheme(scheme)).To(gomega.Succeed())
	g.Expect(corev1.AddToScheme(scheme)).To(gomega.Succeed())
	g.Expect(infranetworkv1.AddToScheme(scheme)).To(gomega.Succeed())
	g.Expect(monv1alpha1.AddToScheme(scheme)).To(gomega.Succeed())

	instance := &telemetryv1.MetricStorage{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "telemetry-kuttl",
			Namespace: "test",
		},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()
	h, err := helper.NewHelper(instance, fakeClient, nil, scheme, logr.Discard())
	g.Expect(err).To(gomega.Succeed())

	return &MetricStorageReconciler{Client: fakeClient, Scheme: scheme}, h
}

// Without a prometheusTls.caBundleSecretName the -tls ScrapeConfig would
// carry an empty CA secret reference, which the prometheus operator rejects
// with "resource name may not be empty". It must not be created, and a
// leftover from a config that previously had TLS enabled must be removed.
func TestCreateComputeScrapeConfigWithoutCA(t *testing.T) {
	g := gomega.NewWithT(t)
	r, h := newScrapeConfigTestReconciler(t)
	ctx := context.Background()

	instance := &telemetryv1.MetricStorage{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "telemetry-kuttl",
			Namespace: "test",
		},
	}

	leftover := &monv1alpha1.ScrapeConfig{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "telemetry-node-exporter-tls",
			Namespace: "test",
		},
	}
	g.Expect(r.Client.Create(ctx, leftover)).To(gomega.Succeed())

	err := r.createComputeScrapeConfig(ctx, instance, h, "telemetry", "node-exporter", 9100, nil)
	g.Expect(err).ToNot(gomega.HaveOccurred())

	scrapeConfig := &monv1alpha1.ScrapeConfig{}
	err = r.Get(ctx, types.NamespacedName{Name: "telemetry-node-exporter", Namespace: "test"}, scrapeConfig)
	g.Expect(err).ToNot(gomega.HaveOccurred())
	g.Expect(scrapeConfig.Spec.TLSConfig).To(gomega.BeNil())

	err = r.Get(ctx, types.NamespacedName{Name: "telemetry-node-exporter-tls", Namespace: "test"}, scrapeConfig)
	g.Expect(k8s_errors.IsNotFound(err)).To(gomega.BeTrue())
}

func TestCreateComputeScrapeConfigWithCA(t *testing.T) {
	g := gomega.NewWithT(t)
	r, h := newScrapeConfigTestReconciler(t)
	ctx := context.Background()

	instance := &telemetryv1.MetricStorage{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "telemetry-kuttl",
			Namespace: "test",
		},
	}
	instance.Spec.PrometheusTLS.CaBundleSecretName = "combined-ca-bundle"

	err := r.createComputeScrapeConfig(ctx, instance, h, "telemetry", "node-exporter", 9100, nil)
	g.Expect(err).ToNot(gomega.HaveOccurred())

	scrapeConfig := &monv1alpha1.ScrapeConfig{}
	err = r.Get(ctx, types.NamespacedName{Name: "telemetry-node-exporter-tls", Namespace: "test"}, scrapeConfig)
	g.Expect(err).ToNot(gomega.HaveOccurred())
	g.Expect(scrapeConfig.Spec.TLSConfig).ToNot(gomega.BeNil())
	g.Expect(scrapeConfig.Spec.TLSConfig.CA.Secret.Name).To(gomega.Equal("combined-ca-bundle"))
}
