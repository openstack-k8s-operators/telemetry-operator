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
	"testing"
	"time"

	. "github.com/onsi/gomega"
	infranetworkv1 "github.com/openstack-k8s-operators/infra-operator/apis/network/v1beta1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

const (
	testAetosHAProxyTimeoutAnno = "haproxy.router.openshift.io/timeout"
	testAetosTimeoutAnno        = "api.aetos.openstack.org/timeout"
)

func newAetosCoreWithAPITimeout(apiTimeout int) *AetosCore {
	spec := &AetosCore{}
	spec.APITimeout = apiTimeout
	return spec
}

func TestAetosSetDefaultRouteAnnotations(t *testing.T) {
	g := NewWithT(t)

	annotations := map[string]string{}
	newAetosCoreWithAPITimeout(300).SetDefaultRouteAnnotations(annotations)

	g.Expect(annotations).To(HaveKeyWithValue(testAetosHAProxyTimeoutAnno, "300s"))
	g.Expect(annotations).To(HaveKeyWithValue(testAetosTimeoutAnno, "300s"))
}

func TestAetosSetDefaultRouteAnnotationsUpdatesDefaultedTimeout(t *testing.T) {
	g := NewWithT(t)

	annotations := map[string]string{
		testAetosHAProxyTimeoutAnno: "60s",
		testAetosTimeoutAnno:        "60s",
	}
	newAetosCoreWithAPITimeout(120).SetDefaultRouteAnnotations(annotations)

	g.Expect(annotations).To(HaveKeyWithValue(testAetosHAProxyTimeoutAnno, "120s"))
	g.Expect(annotations).To(HaveKeyWithValue(testAetosTimeoutAnno, "120s"))
}

func TestAetosSetDefaultRouteAnnotationsKeepsManualTimeout(t *testing.T) {
	g := NewWithT(t)

	annotations := map[string]string{
		testAetosHAProxyTimeoutAnno: "600s",
	}
	newAetosCoreWithAPITimeout(60).SetDefaultRouteAnnotations(annotations)

	g.Expect(annotations).To(HaveKeyWithValue(testAetosHAProxyTimeoutAnno, "600s"))
	g.Expect(annotations).NotTo(HaveKey(testAetosTimeoutAnno))
}

func TestAetosSetDefaultRouteAnnotationsDropsFlagOnManualChange(t *testing.T) {
	g := NewWithT(t)

	annotations := map[string]string{
		testAetosHAProxyTimeoutAnno: "600s",
		testAetosTimeoutAnno:        "60s",
	}
	newAetosCoreWithAPITimeout(60).SetDefaultRouteAnnotations(annotations)

	g.Expect(annotations).To(HaveKeyWithValue(testAetosHAProxyTimeoutAnno, "600s"))
	g.Expect(annotations).NotTo(HaveKey(testAetosTimeoutAnno))
}

func TestAetosSetDefaultRouteAnnotationsNoAPITimeout(t *testing.T) {
	g := NewWithT(t)

	annotations := map[string]string{}
	newAetosCoreWithAPITimeout(0).SetDefaultRouteAnnotations(annotations)

	g.Expect(annotations).To(BeEmpty())
}

func newMetricStorageSpec() *MetricStorageSpecBase {
	return &MetricStorageSpecBase{
		DataplaneNetwork: ptr.To(infranetworkv1.NetNameStr("ctlplane")),
	}
}

func TestMetricStorageSpecBaseDefaultNilTracingStack(t *testing.T) {
	g := NewWithT(t)

	spec := newMetricStorageSpec()
	spec.Default()

	g.Expect(spec.TracingStack).ToNot(BeNil(), "tracingStack should be defaulted when nil")
	g.Expect(spec.TracingStack.Enabled).To(Equal(ptr.To(false)), "tracing should be disabled by default")
	g.Expect(spec.TracingStack.Storage.Secret.Name).To(Equal("tracing-tempo-s3"))
	g.Expect(spec.TracingStack.Storage.Secret.Type).To(Equal("s3"))
	g.Expect(spec.TracingStack.StorageSize.Equal(resource.MustParse("10Gi"))).To(BeTrue())
	g.Expect(spec.TracingStack.Retention.Duration).To(Equal(48 * time.Hour))
	g.Expect(spec.TracingStack.JaegerQueryEnabled).To(BeTrue())
}

func TestMetricStorageSpecBaseDefaultKeepsUserTracingStack(t *testing.T) {
	g := NewWithT(t)

	spec := newMetricStorageSpec()
	spec.TracingStack = &TracingStack{
		Enabled: ptr.To(true),
		Storage: TracingObjectStorageSpec{
			Secret: ObjectStorageSecretSpec{Name: "my-azure-secret", Type: "azure"},
		},
		StorageSize:        resource.MustParse("50Gi"),
		Retention:          metav1.Duration{Duration: 24 * time.Hour},
		JaegerQueryEnabled: false,
	}
	spec.Default()

	g.Expect(spec.TracingStack.Enabled).To(Equal(ptr.To(true)))
	g.Expect(spec.TracingStack.Storage.Secret.Name).To(Equal("my-azure-secret"))
	g.Expect(spec.TracingStack.Storage.Secret.Type).To(Equal("azure"))
	g.Expect(spec.TracingStack.StorageSize.Equal(resource.MustParse("50Gi"))).To(BeTrue())
	g.Expect(spec.TracingStack.Retention.Duration).To(Equal(24 * time.Hour))
	g.Expect(spec.TracingStack.JaegerQueryEnabled).To(BeFalse(),
		"an explicit jaegerQueryEnabled: false must not be overridden")
}

func TestTracingStackDefaultFillsMissingFields(t *testing.T) {
	g := NewWithT(t)

	ts := &TracingStack{Enabled: ptr.To(true)}
	ts.Default()

	g.Expect(ts.Enabled).To(Equal(ptr.To(true)))
	g.Expect(ts.Storage.Secret.Name).To(Equal("tracing-tempo-s3"))
	g.Expect(ts.Storage.Secret.Type).To(Equal("s3"))
	g.Expect(ts.StorageSize.Equal(resource.MustParse("10Gi"))).To(BeTrue())
	g.Expect(ts.Retention.Duration).To(Equal(48 * time.Hour))
}
