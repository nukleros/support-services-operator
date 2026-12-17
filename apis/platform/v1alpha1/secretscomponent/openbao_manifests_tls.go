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

package secretscomponent

import (
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/nukleros/operator-builder-tools/pkg/controller/workload"

	platformv1alpha1 "github.com/nukleros/support-services-operator/apis/platform/v1alpha1"
	"github.com/nukleros/support-services-operator/apis/platform/v1alpha1/secretscomponent/mutate"
	setupv1alpha1 "github.com/nukleros/support-services-operator/apis/setup/v1alpha1"
)

// +kubebuilder:rbac:groups=cert-manager.io,resources=issuers,verbs=get;list;watch;create;update;patch;delete

// CreateIssuerNamespaceOpenbaoSelfsigned creates the Issuer resource with name openbao-selfsigned.
func CreateIssuerNamespaceOpenbaoSelfsigned(
	parent *platformv1alpha1.SecretsComponent,
	collection *setupv1alpha1.SupportServices,
	reconciler workload.Reconciler,
	req *workload.Request,
) ([]client.Object, error) {

	if parent.Spec.Openbao.Tls.Enabled != true {
		return []client.Object{}, nil
	}

	if parent.Spec.Openbao.Tls.IssuerRef.Type != "managed" {
		return []client.Object{}, nil
	}

	var resourceObj = &unstructured.Unstructured{
		Object: map[string]interface{}{
			// +operator-builder:resource:field=openbao.tls.enabled,value=true,include
			// +operator-builder:resource:field=openbao.tls.issuerRef.type,value="managed",include
			"apiVersion": "cert-manager.io/v1",
			"kind":       "Issuer",
			"metadata": map[string]interface{}{
				"name":      "openbao-selfsigned",
				"namespace": parent.Spec.Namespace, //  controlled by field: namespace
				"labels": map[string]interface{}{
					"app.kubernetes.io/name":        "openbao",
					"app.kubernetes.io/instance":    "openbao",
					"platform.nukleros.io/category": "secrets",
					"platform.nukleros.io/project":  "openbao",
				},
			},
			"spec": map[string]interface{}{
				"selfSigned": map[string]interface{}{},
			},
		},
	}

	return mutate.MutateIssuerNamespaceOpenbaoSelfsigned(resourceObj, parent, collection, reconciler, req)
}

// +kubebuilder:rbac:groups=cert-manager.io,resources=certificates,verbs=get;list;watch;create;update;patch;delete

// CreateCertNamespaceOpenbaoCa creates the Certificate resource with name openbao-ca.
func CreateCertNamespaceOpenbaoCa(
	parent *platformv1alpha1.SecretsComponent,
	collection *setupv1alpha1.SupportServices,
	reconciler workload.Reconciler,
	req *workload.Request,
) ([]client.Object, error) {

	if parent.Spec.Openbao.Tls.Enabled != true {
		return []client.Object{}, nil
	}

	if parent.Spec.Openbao.Tls.IssuerRef.Type != "managed" {
		return []client.Object{}, nil
	}

	var resourceObj = &unstructured.Unstructured{
		Object: map[string]interface{}{
			// +operator-builder:resource:field=openbao.tls.enabled,value=true,include
			// +operator-builder:resource:field=openbao.tls.issuerRef.type,value="managed",include
			"apiVersion": "cert-manager.io/v1",
			"kind":       "Certificate",
			"metadata": map[string]interface{}{
				"name":      "openbao-ca",
				"namespace": parent.Spec.Namespace, //  controlled by field: namespace
				"labels": map[string]interface{}{
					"app.kubernetes.io/name":        "openbao",
					"app.kubernetes.io/instance":    "openbao",
					"platform.nukleros.io/category": "secrets",
					"platform.nukleros.io/project":  "openbao",
				},
			},
			"spec": map[string]interface{}{
				"isCA":        true,
				"commonName":  "openbao-ca",
				"secretName":  "openbao-ca",
				"duration":    "87600h",
				"renewBefore": "720h",
				"privateKey": map[string]interface{}{
					"algorithm":      "ECDSA",
					"size":           256,
					"rotationPolicy": "Always",
				},
				"issuerRef": map[string]interface{}{
					"name": "openbao-selfsigned",
					"kind": "Issuer",
				},
			},
		},
	}

	return mutate.MutateCertNamespaceOpenbaoCa(resourceObj, parent, collection, reconciler, req)
}

// +kubebuilder:rbac:groups=cert-manager.io,resources=issuers,verbs=get;list;watch;create;update;patch;delete

// CreateIssuerNamespaceOpenbaoCa creates the Issuer resource with name openbao-ca.
func CreateIssuerNamespaceOpenbaoCa(
	parent *platformv1alpha1.SecretsComponent,
	collection *setupv1alpha1.SupportServices,
	reconciler workload.Reconciler,
	req *workload.Request,
) ([]client.Object, error) {

	if parent.Spec.Openbao.Tls.Enabled != true {
		return []client.Object{}, nil
	}

	if parent.Spec.Openbao.Tls.IssuerRef.Type != "managed" {
		return []client.Object{}, nil
	}

	var resourceObj = &unstructured.Unstructured{
		Object: map[string]interface{}{
			// +operator-builder:resource:field=openbao.tls.enabled,value=true,include
			// +operator-builder:resource:field=openbao.tls.issuerRef.type,value="managed",include
			"apiVersion": "cert-manager.io/v1",
			"kind":       "Issuer",
			"metadata": map[string]interface{}{
				"name":      "openbao-ca",
				"namespace": parent.Spec.Namespace, //  controlled by field: namespace
				"labels": map[string]interface{}{
					"app.kubernetes.io/name":        "openbao",
					"app.kubernetes.io/instance":    "openbao",
					"platform.nukleros.io/category": "secrets",
					"platform.nukleros.io/project":  "openbao",
				},
			},
			"spec": map[string]interface{}{
				"ca": map[string]interface{}{
					"secretName": "openbao-ca",
				},
			},
		},
	}

	return mutate.MutateIssuerNamespaceOpenbaoCa(resourceObj, parent, collection, reconciler, req)
}

// +kubebuilder:rbac:groups=cert-manager.io,resources=certificates,verbs=get;list;watch;create;update;patch;delete

// CreateCertNamespaceOpenbaoTls creates the Certificate resource with name openbao-tls.
func CreateCertNamespaceOpenbaoTls(
	parent *platformv1alpha1.SecretsComponent,
	collection *setupv1alpha1.SupportServices,
	reconciler workload.Reconciler,
	req *workload.Request,
) ([]client.Object, error) {

	if parent.Spec.Openbao.Tls.Enabled != true {
		return []client.Object{}, nil
	}

	var resourceObj = &unstructured.Unstructured{
		Object: map[string]interface{}{
			// +operator-builder:resource:field=openbao.tls.enabled,value=true,include
			"apiVersion": "cert-manager.io/v1",
			"kind":       "Certificate",
			"metadata": map[string]interface{}{
				"name":      "openbao-tls",
				"namespace": parent.Spec.Namespace, //  controlled by field: namespace
				"labels": map[string]interface{}{
					"app.kubernetes.io/name":        "openbao",
					"app.kubernetes.io/instance":    "openbao",
					"platform.nukleros.io/category": "secrets",
					"platform.nukleros.io/project":  "openbao",
				},
			},
			"spec": map[string]interface{}{
				"secretName":  "openbao-tls",
				"commonName":  "openbao",
				"duration":    "2160h",
				"renewBefore": "720h",
				"privateKey": map[string]interface{}{
					"algorithm":      "ECDSA",
					"size":           256,
					"rotationPolicy": "Always",
				},
				"usages": []interface{}{
					"server auth",
					"client auth",
					"digital signature",
					"key encipherment",
				},
				"issuerRef": map[string]interface{}{
					// controlled by field: openbao.tls.issuerRef.type

					// controlled by field: openbao.tls.issuerRef.name
					//  Who provides the issuer of the server certificate.  One of 'managed' or 'unmanaged'.

					//  managed: this component creates a self-signed CA (the openbao-selfsigned Issuer,
					//  and the openbao-ca Certificate, Secret and Issuer) and issues the server
					//  certificate from it.  The server certificate always uses the openbao-ca Issuer,
					//  regardless of openbao.tls.issuerRef.name and openbao.tls.issuerRef.kind.

					//  unmanaged: the issuer named by openbao.tls.issuerRef.name and
					//  openbao.tls.issuerRef.kind is provided by the consumer and must already exist.
					//  No CA is created.  The issuer must write the issuing CA to key ca.crt of the
					//  openbao-tls Secret, as the ca and vault issuer types do, because the raft
					//  join and the bao CLI trust that file.  OpenBao is not started until the
					//  Secret has a ca.crt key.

					//  +kubebuilder:validation:Enum=managed;unmanaged
					//  Name of the issuer of the server certificate.  Only used when
					//  openbao.tls.issuerRef.type is unmanaged.  When managed, the name is always
					//  openbao-ca regardless of this value.
					"name": parent.Spec.Openbao.Tls.IssuerRef.Name,
					// controlled by field: openbao.tls.issuerRef.kind
					//  Kind of the issuer of the server certificate.  One of 'Issuer' or 'ClusterIssuer'.
					//  Only used when openbao.tls.issuerRef.type is unmanaged.  When managed, the kind
					//  is always Issuer regardless of this value.

					//  +kubebuilder:validation:Enum=Issuer;ClusterIssuer
					"kind": parent.Spec.Openbao.Tls.IssuerRef.Kind,
				},
				"dnsNames": []interface{}{
					"localhost",
				},
				"ipAddresses": []interface{}{
					"127.0.0.1",
				},
			},
		},
	}

	return mutate.MutateCertNamespaceOpenbaoTls(resourceObj, parent, collection, reconciler, req)
}
