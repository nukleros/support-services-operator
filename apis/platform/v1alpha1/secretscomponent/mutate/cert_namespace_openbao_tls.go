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

package mutate

import (
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/nukleros/operator-builder-tools/pkg/controller/workload"

	platformv1alpha1 "github.com/nukleros/support-services-operator/apis/platform/v1alpha1"
	"github.com/nukleros/support-services-operator/apis/platform/v1alpha1/secretscomponent/constants"
	setupv1alpha1 "github.com/nukleros/support-services-operator/apis/setup/v1alpha1"
)

// +kubebuilder:rbac:groups=cert-manager.io,resources=issuers;clusterissuers,verbs=get

// MutateCertNamespaceOpenbaoTls mutates the Certificate resource with name openbao-tls.
func MutateCertNamespaceOpenbaoTls(
	original client.Object,
	parent *platformv1alpha1.SecretsComponent, collection *setupv1alpha1.SupportServices,
	reconciler workload.Reconciler, req *workload.Request,
) ([]client.Object, error) {
	u, ok := original.(*unstructured.Unstructured)
	if !ok {
		return nil, fmt.Errorf("expected *unstructured.Unstructured, got %T", original)
	}

	// a managed issuer is always the openbao-ca Issuer this component creates, regardless of
	// openbao.tls.issuerRef.name and openbao.tls.issuerRef.kind.  this runs before the nil
	// check below so the companion cli renders the same issuerRef as the controller.
	if parent.Spec.Openbao.Tls.IssuerRef.Type == "managed" {
		issuerRef := map[string]interface{}{
			"name": constants.IssuerNamespaceOpenbaoCa,
			"kind": "Issuer",
		}

		if err := unstructured.SetNestedMap(u.Object, issuerRef, "spec", "issuerRef"); err != nil {
			return nil, fmt.Errorf("unable to set spec.issuerRef: %w", err)
		}
	}

	// if either the reconciler or request are found to be nil, return the base object.
	if reconciler == nil || req == nil {
		return []client.Object{u}, nil
	}

	// the names depend on the namespace the services are created in
	ns := parent.Spec.Namespace

	if parent.Spec.Openbao.Tls.IssuerRef.Type == "unmanaged" {
		if err := validateUnmanagedIssuer(parent.Spec.Openbao.Tls.IssuerRef, ns, reconciler, req); err != nil {
			return nil, err
		}
	}

	dnsNames := []string{
		"localhost",
		"openbao",
		fmt.Sprintf("openbao.%s", ns),
		fmt.Sprintf("openbao.%s.svc", ns),
		fmt.Sprintf("openbao.%s.svc.cluster.local", ns),
		"openbao-active",
		fmt.Sprintf("openbao-active.%s.svc", ns),
		fmt.Sprintf("openbao-active.%s.svc.cluster.local", ns),
		"openbao-standby",
		fmt.Sprintf("openbao-standby.%s.svc", ns),
		fmt.Sprintf("openbao-standby.%s.svc.cluster.local", ns),
		"openbao-ui",
		fmt.Sprintf("openbao-ui.%s.svc", ns),
		fmt.Sprintf("openbao-ui.%s.svc.cluster.local", ns),
		"openbao-internal",
		fmt.Sprintf("openbao-internal.%s.svc", ns),
		"*.openbao-internal",
		fmt.Sprintf("*.openbao-internal.%s.svc", ns),
		fmt.Sprintf("*.openbao-internal.%s.svc.cluster.local", ns),
	}

	if err := unstructured.SetNestedStringSlice(u.Object, dnsNames, "spec", "dnsNames"); err != nil {
		return nil, fmt.Errorf("unable to set spec.dnsNames: %w", err)
	}

	return []client.Object{u}, nil
}

// validateUnmanagedIssuer validates that the consumer-provided issuer referenced by
// openbao.tls.issuerRef exists: an Issuer in the openbao namespace, or a ClusterIssuer.
func validateUnmanagedIssuer(
	issuerRef platformv1alpha1.SecretsComponentSpecOpenbaoTlsIssuerRef,
	namespace string,
	reconciler workload.Reconciler, req *workload.Request,
) error {
	key := client.ObjectKey{Name: issuerRef.Name}
	if issuerRef.Kind == "Issuer" {
		key.Namespace = namespace
	}

	existing := &unstructured.Unstructured{}
	existing.SetAPIVersion("cert-manager.io/v1")
	existing.SetKind(issuerRef.Kind)

	if err := reconciler.Get(req.Context, key, existing); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("unmanaged %s %s (openbao.tls.issuerRef) was not found", issuerRef.Kind, key)
		}

		return fmt.Errorf("unable to look up unmanaged %s %s: %w", issuerRef.Kind, key, err)
	}

	return nil
}
