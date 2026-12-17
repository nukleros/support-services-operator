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
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/nukleros/operator-builder-tools/pkg/controller/workload"

	platformv1alpha1 "github.com/nukleros/support-services-operator/apis/platform/v1alpha1"
	setupv1alpha1 "github.com/nukleros/support-services-operator/apis/setup/v1alpha1"
)

// +kubebuilder:rbac:groups=core,resources=secrets,verbs=get

// MutateStatefulSetNamespaceOpenbao mutates the StatefulSet resource with name openbao.
func MutateStatefulSetNamespaceOpenbao(
	original client.Object,
	parent *platformv1alpha1.SecretsComponent, collection *setupv1alpha1.SupportServices,
	reconciler workload.Reconciler, req *workload.Request,
) ([]client.Object, error) {
	// if either the reconciler or request are found to be nil, return the base object.
	if reconciler == nil || req == nil {
		return []client.Object{original}, nil
	}

	u, ok := original.(*unstructured.Unstructured)
	if !ok {
		return nil, fmt.Errorf("expected *unstructured.Unstructured, got %T", original)
	}

	// An empty storageClassName explicitly disables dynamic provisioning in
	// Kubernetes - that's different from omitting the field, which lets the
	// cluster's default StorageClass apply. Remove the key entirely when the
	// user hasn't set a class, so an unset field behaves like an unset field.
	classByVolumeName := map[string]string{
		"data":  parent.Spec.Openbao.Storage.Data.Class,
		"audit": parent.Spec.Openbao.Storage.Audit.Class,
	}

	templates, found, err := unstructured.NestedFieldNoCopy(u.Object, "spec", "volumeClaimTemplates")
	if err != nil {
		return nil, fmt.Errorf("unable to read spec.volumeClaimTemplates: %w", err)
	}

	if found {
		templateSlice, ok := templates.([]any)
		if !ok {
			return nil, fmt.Errorf("expected spec.volumeClaimTemplates to be a slice, got %T", templates)
		}

		for _, template := range templateSlice {
			templateMap, ok := template.(map[string]any)
			if !ok {
				continue
			}

			name, _, _ := unstructured.NestedString(templateMap, "metadata", "name")

			class, tracked := classByVolumeName[name]
			if !tracked || class != "" {
				continue
			}

			specMap, ok := templateMap["spec"].(map[string]any)
			if !ok {
				continue
			}

			delete(specMap, "storageClassName")
		}
	}

	if err := mutateOpenbaoScheduling(u, parent); err != nil {
		return nil, err
	}

	if parent.Spec.Openbao.Tls.Enabled {
		if parent.Spec.Openbao.Tls.IssuerRef.Type == "unmanaged" {
			if err := validateOpenbaoTLSSecret(parent, reconciler, req); err != nil {
				return nil, err
			}
		}

		if err := mutateOpenbaoTLS(u); err != nil {
			return nil, err
		}
	}

	return []client.Object{u}, nil
}

const (
	openbaoTLSSecretName = "openbao-tls"
	openbaoTLSVolumeName = "openbao-tls"
	openbaoTLSCAKey      = "ca.crt"

	// cert-manager records the issuer of a certificate on its Secret.
	certManagerIssuerNameAnnotation = "cert-manager.io/issuer-name"
	certManagerIssuerKindAnnotation = "cert-manager.io/issuer-kind"

	// SIGHUP is the only way OpenBao reloads a listener certificate, so a
	// background loop signals the server whenever cert-manager renews it.  the
	// server runs under sh -e, which the subshell inherits, so every cksum read is
	// guarded: one failed read would otherwise end the watcher for the life of
	// the pod, with nothing logged.
	openbaoTLSReloadWatcher = `(last=$(cksum ` + openbaoTLSDir + `/tls.crt 2>/dev/null || true)
while sleep 60; do
  cur=$(cksum ` + openbaoTLSDir + `/tls.crt 2>/dev/null || true)
  if [ -n "$cur" ] && [ "$cur" != "$last" ]; then
    last="$cur"
    kill -HUP $(pidof bao) || true
  fi
done) &
`
)

// validateOpenbaoTLSSecret checks that the unmanaged issuer wrote the issuing CA to
// key ca.crt of the openbao-tls Secret, which the raft join (leader_ca_cert_file)
// and the bao CLI (BAO_CACERT) trust.  cert-manager only writes ca.crt for issuer
// types that know their issuing CA, such as ca and vault.  A Secret that does not
// exist yet is not an error: cert-manager has not issued the certificate, and the
// openbao-tls volume keeps the pods from starting until ca.crt is there.
//
// Only a Secret issued by the configured issuer is checked.  Any error here keeps
// every resource from being applied, the openbao-tls Certificate included, so
// failing on a Secret from a previous issuer would keep a corrected issuerRef from
// ever reaching cert-manager.  cert-manager reissues that Secret from the
// configured issuer, and the volume keeps the pods waiting meanwhile.
func validateOpenbaoTLSSecret(
	parent *platformv1alpha1.SecretsComponent,
	reconciler workload.Reconciler, req *workload.Request,
) error {
	key := client.ObjectKey{Namespace: parent.Spec.Namespace, Name: openbaoTLSSecretName}

	secret := &unstructured.Unstructured{}
	secret.SetAPIVersion("v1")
	secret.SetKind("Secret")

	if err := reconciler.Get(req.Context, key, secret); err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}

		return fmt.Errorf("unable to look up Secret %s: %w", key, err)
	}

	issuerRef := parent.Spec.Openbao.Tls.IssuerRef

	annotations := secret.GetAnnotations()
	if annotations[certManagerIssuerNameAnnotation] != issuerRef.Name ||
		annotations[certManagerIssuerKindAnnotation] != issuerRef.Kind {
		return nil
	}

	if ca, _, _ := unstructured.NestedString(secret.Object, "data", openbaoTLSCAKey); ca == "" {
		return fmt.Errorf("secret %s has no %s key: the unmanaged %s %s (openbao.tls.issuerRef) "+
			"must write the issuing CA to %s, as the ca and vault issuer types do",
			key, openbaoTLSCAKey, issuerRef.Kind, issuerRef.Name, openbaoTLSCAKey)
	}

	return nil
}

// mutateOpenbaoTLS mounts the openbao-tls Secret and points the server and the
// init container at the https listener, trusting the CA from the same Secret.
func mutateOpenbaoTLS(u *unstructured.Unstructured) error {
	rawPodSpec, found, err := unstructured.NestedFieldNoCopy(u.Object, "spec", "template", "spec")
	if err != nil || !found {
		return fmt.Errorf("pod spec not found in the openbao StatefulSet, unable to enable tls: %v", err)
	}

	podSpec, ok := rawPodSpec.(map[string]any)
	if !ok {
		return fmt.Errorf("expected the openbao StatefulSet pod spec to be a map, got %T", rawPodSpec)
	}

	volumes, _ := podSpec["volumes"].([]any)
	podSpec["volumes"] = append(volumes, map[string]any{
		"name": openbaoTLSVolumeName,
		"secret": map[string]any{
			"secretName":  openbaoTLSSecretName,
			"defaultMode": int64(0o440),
			// listing the keys makes the kubelet refuse to mount the volume, and so
			// start the pod, until every key exists.  without them, a Secret that has
			// no ca.crt would start openbao with a missing leader_ca_cert_file.
			"items": []any{
				map[string]any{"key": "tls.crt", "path": "tls.crt"},
				map[string]any{"key": "tls.key", "path": "tls.key"},
				map[string]any{"key": openbaoTLSCAKey, "path": openbaoTLSCAKey},
			},
		},
	})

	for _, field := range []string{"initContainers", "containers"} {
		containers, _ := podSpec[field].([]any)

		for _, raw := range containers {
			container, _ := raw.(map[string]any)

			name, _ := container["name"].(string)
			if name != "openbao" && name != "bao-init" {
				continue
			}

			if err := mutateOpenbaoTLSContainer(container, name); err != nil {
				return err
			}
		}
	}

	return nil
}

func mutateOpenbaoTLSContainer(container map[string]any, name string) error {
	mounts, _ := container["volumeMounts"].([]any)
	container["volumeMounts"] = append(mounts, map[string]any{
		"name":      openbaoTLSVolumeName,
		"mountPath": openbaoTLSDir,
		"readOnly":  true,
	})

	// BAO_API_ADDR refers to BAO_K8S_POD_NAME, which has to be defined before it.
	env, _ := container["env"].([]any)
	out := make([]any, 0, len(env)+1)

	var podName, addr, apiAddr bool

	for _, raw := range env {
		entry, _ := raw.(map[string]any)

		switch entry["name"] {
		case "BAO_K8S_POD_NAME":
			podName = true

			out = append(out, entry)
		case "BAO_ADDR":
			addr = true
			entry["value"] = "https://127.0.0.1:8200"

			out = append(out, entry, map[string]any{
				"name":  "BAO_CACERT",
				"value": openbaoTLSDir + "/" + openbaoTLSCAKey,
			})
		case "BAO_API_ADDR":
			apiAddr = true

			if !podName {
				return fmt.Errorf("BAO_K8S_POD_NAME must be defined before BAO_API_ADDR in the %s container", name)
			}

			entry["value"] = "https://$(BAO_K8S_POD_NAME).openbao-internal:8200"

			out = append(out, entry)
		default:
			out = append(out, entry)
		}
	}

	if !addr || !apiAddr {
		return fmt.Errorf("env BAO_ADDR and BAO_API_ADDR not found in the %s container, unable to enable tls", name)
	}

	container["env"] = out

	if name != "openbao" {
		return nil
	}

	return mutateOpenbaoServerTLS(container)
}

// mutateOpenbaoServerTLS verifies the readiness probe against the CA and starts
// the certificate reload watcher in front of the server script.
func mutateOpenbaoServerTLS(container map[string]any) error {
	const (
		plainProbe = "bao status -tls-skip-verify"
		tlsProbe   = "bao status"
	)

	command, _, _ := unstructured.NestedFieldNoCopy(container, "readinessProbe", "exec", "command")

	probe, _ := command.([]any)
	if len(probe) == 0 || probe[len(probe)-1] != plainProbe {
		return fmt.Errorf("readiness probe %q not found in the openbao container, unable to enable tls", plainProbe)
	}

	probe[len(probe)-1] = tlsProbe

	args, _ := container["args"].([]any)

	if len(args) == 0 {
		return fmt.Errorf("server script not found in the openbao container args, unable to enable tls")
	}

	script, ok := args[0].(string)
	if !ok {
		return fmt.Errorf("expected the openbao container script to be a string, got %T", args[0])
	}

	args[0] = openbaoTLSReloadWatcher + script

	return nil
}

var openbaoTolerationEffects = map[string]bool{
	"NoSchedule":       true,
	"PreferNoSchedule": true,
	"NoExecute":        true,
}

// mutateOpenbaoScheduling applies the node selector, tolerations and zone
// spread of the OpenBao spec to the pod template.
func mutateOpenbaoScheduling(u *unstructured.Unstructured, parent *platformv1alpha1.SecretsComponent) error {
	spec := parent.Spec.Openbao
	podSpecPath := []string{"spec", "template", "spec"}

	if len(spec.NodeSelector) > 0 {
		selector, _, err := unstructured.NestedStringMap(u.Object, append(podSpecPath, "nodeSelector")...)
		if err != nil {
			return fmt.Errorf("unable to read the pod nodeSelector: %w", err)
		}

		if selector == nil {
			selector = map[string]string{}
		}

		for k, v := range spec.NodeSelector {
			selector[k] = v
		}

		if err := unstructured.SetNestedStringMap(u.Object, selector, append(podSpecPath, "nodeSelector")...); err != nil {
			return fmt.Errorf("unable to set the pod nodeSelector: %w", err)
		}
	}

	if len(spec.Tolerations) > 0 {
		raw, _, err := unstructured.NestedFieldNoCopy(u.Object, append(podSpecPath, "tolerations")...)
		if err != nil {
			return fmt.Errorf("unable to read the pod tolerations: %w", err)
		}

		tolerations, _ := raw.([]any)

		for _, entry := range spec.Tolerations {
			toleration, err := parseOpenbaoToleration(entry)
			if err != nil {
				return err
			}

			tolerations = append(tolerations, toleration)
		}

		if err := unstructured.SetNestedField(u.Object, tolerations, append(podSpecPath, "tolerations")...); err != nil {
			return fmt.Errorf("unable to set the pod tolerations: %w", err)
		}
	}

	if spec.ZoneSpread {
		return spreadOpenbaoAcrossZones(u, podSpecPath, int64(spec.Replicas))
	}

	return nil
}

// parseOpenbaoToleration turns 'key=value:Effect' (operator Equal) or
// 'key:Effect' (operator Exists) into a pod toleration.
func parseOpenbaoToleration(entry string) (map[string]any, error) {
	idx := strings.LastIndex(entry, ":")
	if idx < 0 {
		return nil, fmt.Errorf("invalid openbao.tolerations entry %q, expected key=value:Effect or key:Effect", entry)
	}

	taint, effect := entry[:idx], entry[idx+1:]
	if !openbaoTolerationEffects[effect] {
		return nil, fmt.Errorf("invalid openbao.tolerations entry %q: effect %q must be NoSchedule, PreferNoSchedule or NoExecute",
			entry, effect)
	}

	key, value, hasValue := strings.Cut(taint, "=")
	if key == "" {
		return nil, fmt.Errorf("invalid openbao.tolerations entry %q: key is empty", entry)
	}

	toleration := map[string]any{
		"key":      key,
		"operator": "Exists",
		"effect":   effect,
	}

	if hasValue {
		toleration["operator"] = "Equal"
		toleration["value"] = value
	}

	return toleration, nil
}

// spreadOpenbaoAcrossZones requires every replica on its own node and zone.  The
// label selector of the vendored preferred anti-affinity term is reused so both
// stay in step with the pod labels.
func spreadOpenbaoAcrossZones(u *unstructured.Unstructured, podSpecPath []string, replicas int64) error {
	// the generated objects hold plain ints (e.g. the term weight) that the
	// copying unstructured helpers cannot deep copy, so read without copying.
	rawTerms, found, err := unstructured.NestedFieldNoCopy(u.Object,
		append(podSpecPath, "affinity", "podAntiAffinity", "preferredDuringSchedulingIgnoredDuringExecution")...)
	if err != nil {
		return fmt.Errorf("unable to read the pod anti-affinity: %w", err)
	}

	terms, _ := rawTerms.([]any)
	if !found || len(terms) == 0 {
		return fmt.Errorf("pod anti-affinity term not found in the openbao StatefulSet, unable to spread across zones")
	}

	term, _ := terms[0].(map[string]any)

	selector, found, err := unstructured.NestedMap(term, "podAffinityTerm", "labelSelector")
	if err != nil || !found {
		return fmt.Errorf("pod anti-affinity labelSelector not found in the openbao StatefulSet, unable to spread across zones: %v", err)
	}

	err = unstructured.SetNestedField(u.Object, map[string]any{
		"requiredDuringSchedulingIgnoredDuringExecution": []any{
			map[string]any{
				"labelSelector": runtime.DeepCopyJSONValue(selector),
				"topologyKey":   "kubernetes.io/hostname",
			},
		},
	}, append(podSpecPath, "affinity", "podAntiAffinity")...)
	if err != nil {
		return fmt.Errorf("unable to set the pod anti-affinity: %w", err)
	}

	constraint := map[string]any{
		"maxSkew":            int64(1),
		"topologyKey":        "topology.kubernetes.io/zone",
		"whenUnsatisfiable":  "DoNotSchedule",
		"nodeAffinityPolicy": "Honor",
		"nodeTaintsPolicy":   "Honor",
		"labelSelector":      runtime.DeepCopyJSONValue(selector),
	}

	if replicas > 0 {
		constraint["minDomains"] = replicas
	}

	if err := unstructured.SetNestedField(u.Object, []any{constraint},
		append(podSpecPath, "topologySpreadConstraints")...); err != nil {
		return fmt.Errorf("unable to set the pod topologySpreadConstraints: %w", err)
	}

	return nil
}
